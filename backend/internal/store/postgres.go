package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"solvanta/backend/internal/domain"
	"solvanta/backend/migrations"
)

// Postgres is a Store implementation backed by PostgreSQL. It uses the schema
// in migrations/001_init.sql, which stores the same camelCase enum strings and
// display-level date/time strings the Flutter client sends and renders.
//
// Payload writes return an error, so a caller can decline to report success
// for a row that was never stored. Reads still cannot fail loudly — they fall
// back to empty/zero values — so anything that must know whether a read
// failed (a connection dropping mid-query) asks StoreErrors, or the health
// endpoint, instead of the individual call.
type Postgres struct {
	db *sql.DB

	// Writes return their error, but the detail (SQL, driver text) belongs in
	// a log rather than in an API response, and reads have no channel at all.
	// Every method therefore records here as well as returning where it can —
	// so a failure survives even where a caller deliberately ignores the
	// returned error (the seeder and most of this package's tests do), and the
	// boot path, /health and the tests can all ask whether anything failed.
	errMu     sync.Mutex
	errCount  int
	errLast   error
	errLastAt time.Time
}

// NewPostgres opens a PostgreSQL connection (DSN e.g.
// postgres://user:pass@host/db?sslmode=disable), applies the embedded schema
// and — when seed is true — loads the same development dataset the in-memory
// store ships with.
func NewPostgres(dsn string, seed bool) (*Postgres, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	// database/sql starts with an UNLIMITED number of open connections and only
	// two idle. That is harmless against an in-process server but against a
	// remote pooler (Supabase's session pooler, PgBouncer, RDS Proxy) a load
	// spike opens connections until the server's limit is exhausted and starts
	// refusing the app outright. The Store contract is many short queries with
	// no long-held transactions, so a small bounded pool is plenty.
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	p := &Postgres{db: db}
	if err := applyMigrations(db); err != nil {
		db.Close()
		return nil, err
	}
	if seed {
		// Seeding writes hundreds of rows through Store methods that cannot
		// report failure. Verify afterwards rather than boot an empty
		// application and call it healthy.
		before, _, _ := p.StoreErrors()
		Seed(p)
		if after, last, _ := p.StoreErrors(); after != before {
			db.Close()
			return nil, fmt.Errorf("seed: %w", last)
		}
	}
	return p, nil
}

// applyMigrations runs each migration file not yet recorded in this schema's
// schema_migrations, each in its own transaction with its record, so a failed
// file leaves nothing half-applied and is retried on the next boot.
func applyMigrations(db *sql.DB) error {
	ctx := contextTODO()
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version     TEXT PRIMARY KEY,
		applied_at  TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("migrations table: %w", err)
	}
	for _, f := range migrations.Files() {
		var done bool
		if err := db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, f.Name).Scan(&done); err != nil {
			return fmt.Errorf("migration %s: %w", f.Name, err)
		}
		if done {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("migration %s: %w", f.Name, err)
		}
		if _, err := tx.ExecContext(ctx, f.SQL); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", f.Name, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version) VALUES ($1)`, f.Name); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", f.Name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration %s: %w", f.Name, err)
		}
	}
	return nil
}

// Close releases the underlying connection pool.
func (p *Postgres) Close() error { return p.db.Close() }

// p.errLog is the single choke point for storage failures. It logs for the
// operator and latches the failure, so reads (which have no channel at all)
// and writes whose error a caller chose to ignore can still be audited
// afterwards rather than passing unnoticed.
func (p *Postgres) errLog(verb string, err error) {
	log.Printf("postgres %s: %v", verb, err)
	p.errMu.Lock()
	defer p.errMu.Unlock()
	p.errCount++
	p.errLast = fmt.Errorf("%s: %w", verb, err)
	p.errLastAt = time.Now()
}

// StoreErrors reports how many storage operations have failed since this store
// was created, along with the most recent failure. A caller that cannot act on
// an individual error uses this instead of pretending the operation succeeded.
func (p *Postgres) StoreErrors() (count int, last error, at time.Time) {
	p.errMu.Lock()
	defer p.errMu.Unlock()
	return p.errCount, p.errLast, p.errLastAt
}

func contextTODO() context.Context { return context.Background() }

// toJSON marshals a Go value to a JSON string (NULL for empty values). Queries
// cast the result with ::jsonb so JSONB columns round-trip losslessly.
func toJSON(v any) any {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case []domain.Person:
		if len(x) == 0 {
			return nil
		}
	case []domain.Question:
		if len(x) == 0 {
			return nil
		}
	case []string:
		if len(x) == 0 {
			return nil
		}
	case map[string]string:
		if len(x) == 0 {
			return nil
		}
	case map[string]float64:
		if len(x) == 0 {
			return nil
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		log.Printf("postgres toJSON(%T): %v", v, err)
		return nil
	}
	return string(b)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// nullFloat yields SQL NULL for a nil *float64 (e.g. an assessment with no
// explicit max score), the value otherwise.
func nullFloat(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

// healthJSON marshals a student's optional health record to JSON, or SQL NULL
// when there is none.
func healthJSON(h *domain.StudentHealth) any {
	if h == nil {
		return nil
	}
	b, err := json.Marshal(h)
	if err != nil {
		return nil
	}
	return string(b)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// --- School & term ---

func (p *Postgres) School() domain.School {
	var s domain.School
	row := p.db.QueryRowContext(contextTODO(),
		`SELECT id, name, COALESCE(motto,''), COALESCE(address,''), COALESCE(phone,''), COALESCE(email,''), COALESCE(region,''), COALESCE(marking_mode,''), COALESCE(kind,'school'), COALESCE(owner_user_id,''), COALESCE(data_protection_accepted_at,''), COALESCE(archived,FALSE), COALESCE(result_release,'immediate') FROM schools ORDER BY id LIMIT 1`)
	err := row.Scan(&s.ID, &s.Name, &s.Motto, &s.Address, &s.Phone, &s.Email, &s.Region, &s.MarkingMode,
		&s.Kind, &s.OwnerUserID, &s.DataProtectionAcceptedAt, &s.Archived, &s.ResultRelease)
	if err != nil && err != sql.ErrNoRows {
		p.errLog("School", err)
	}
	return s
}

func (p *Postgres) SaveSchool(s domain.School) error {
	if s.ID == "" {
		s.ID = domain.DefaultSchoolID()
	}
	kind := s.Kind
	if kind == "" {
		kind = domain.SchoolKindSchool
	}
	release := s.ResultRelease
	if release == "" {
		release = domain.ResultReleaseImmediate
	}
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO schools (id, name, motto, address, phone, email, region, marking_mode, kind, owner_user_id, data_protection_accepted_at, archived, result_release)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, motto = EXCLUDED.motto, address = EXCLUDED.address,
			phone = EXCLUDED.phone, email = EXCLUDED.email, region = EXCLUDED.region,
			marking_mode = EXCLUDED.marking_mode, kind = EXCLUDED.kind,
			owner_user_id = EXCLUDED.owner_user_id,
			data_protection_accepted_at = EXCLUDED.data_protection_accepted_at,
			archived = EXCLUDED.archived, result_release = EXCLUDED.result_release`,
		s.ID, s.Name, nullStr(s.Motto), nullStr(s.Address), nullStr(s.Phone), nullStr(s.Email), nullStr(s.Region), nullStr(s.MarkingMode),
		kind, nullStr(s.OwnerUserID), nullStr(s.DataProtectionAcceptedAt), s.Archived, release)
	if err != nil {
		p.errLog("SaveSchool", err)
		return err
	}

	return nil
}

func (p *Postgres) GradingConfig(schoolID string) (domain.GradingConfig, bool) {
	var g domain.GradingConfig
	var data string
	err := p.db.QueryRowContext(contextTODO(),
		`SELECT data::text FROM grading_configs WHERE school_id = $1`, schoolID).Scan(&data)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("GradingConfig", err)
		}
		return g, false
	}
	if err := json.Unmarshal([]byte(data), &g); err != nil {
		p.errLog("GradingConfig decode", err)
		return g, false
	}
	return g, true
}

func (p *Postgres) SaveGradingConfig(g domain.GradingConfig) error {
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(contextTODO(), `
		INSERT INTO grading_configs (school_id, data, updated_at)
		VALUES ($1, $2::jsonb, $3)
		ON CONFLICT (school_id) DO UPDATE SET data = EXCLUDED.data, updated_at = EXCLUDED.updated_at`,
		g.SchoolID, string(data), g.UpdatedAt)
	if err != nil {
		p.errLog("SaveGradingConfig", err)
		return err
	}
	return nil
}

func (p *Postgres) FinishedTerms(schoolID string) []domain.FinishedTerm {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT data::text FROM finished_terms WHERE school_id = $1 ORDER BY start_date`, schoolID)
	if err != nil {
		p.errLog("FinishedTerms", err)
		return nil
	}
	defer rows.Close()
	var out []domain.FinishedTerm
	for rows.Next() {
		var data string
		var t domain.FinishedTerm
		if err := rows.Scan(&data); err != nil || json.Unmarshal([]byte(data), &t) != nil {
			p.errLog("FinishedTerms scan", err)
			continue
		}
		out = append(out, t)
	}
	return out
}

func (p *Postgres) SaveFinishedTerm(schoolID string, t domain.FinishedTerm) error {
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(contextTODO(), `
		INSERT INTO finished_terms (school_id, start_date, data)
		VALUES ($1, $2, $3::jsonb)
		ON CONFLICT (school_id, start_date) DO UPDATE SET data = EXCLUDED.data`,
		schoolID, t.Start, string(data))
	if err != nil {
		p.errLog("SaveFinishedTerm", err)
		return err
	}
	return nil
}

func (p *Postgres) Term() domain.SchoolTerm {
	var t domain.SchoolTerm
	row := p.db.QueryRowContext(contextTODO(),
		`SELECT year, name, start_date::text, end_date::text, COALESCE(next_start, '')
		 FROM school_terms ORDER BY id DESC LIMIT 1`)
	err := row.Scan(&t.Year, &t.Name, &t.Start, &t.End, &t.NextStart)
	if err != nil && err != sql.ErrNoRows {
		p.errLog("Term", err)
	}
	return t
}

func (p *Postgres) SaveTerm(t domain.SchoolTerm) error {
	_, err := p.db.ExecContext(contextTODO(),
		`INSERT INTO school_terms (school_id, year, name, start_date, end_date, next_start)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		domain.DefaultSchoolID(), t.Year, t.Name, t.Start, t.End, nullStr(t.NextStart))
	if err != nil {
		p.errLog("SaveTerm", err)
		return err
	}

	return nil
}

// --- Users (doc §9) ---

const userColumns = `id, name, email, COALESCE(phone,''), password, role,
	COALESCE(school_id,''), COALESCE(class_id,''), COALESCE(mfa_secret,''), COALESCE(mfa_enabled,FALSE),
	COALESCE(banned,FALSE), COALESCE(ban_reason,''), COALESCE(ban_expires::text,''), COALESCE(banned_at,''),
	COALESCE(token_version,0)`

func scanUser(row interface{ Scan(...any) error }) (domain.User, error) {
	var u domain.User
	err := row.Scan(&u.ID, &u.Name, &u.Email, &u.Phone, &u.Password, &u.Role, &u.SchoolID, &u.ClassID,
		&u.MFASecret, &u.MFAEnabled, &u.Banned, &u.BanReason, &u.BanExpires, &u.BannedAt,
		&u.TokenVersion)
	return u, err
}

func (p *Postgres) studentIDsForUser(ctx context.Context, id string) []string {
	rows, err := p.db.QueryContext(ctx, `SELECT student_id FROM user_students WHERE user_id = $1`, id)
	if err != nil {
		p.errLog("studentIDsForUser", err)
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			p.errLog("studentIDsForUser scan", err)
			continue
		}
		out = append(out, sid)
	}
	return out
}

func (p *Postgres) Users() []domain.User {
	rows, err := p.db.QueryContext(contextTODO(), `SELECT `+userColumns+` FROM users ORDER BY id`)
	if err != nil {
		p.errLog("Users", err)
		return nil
	}
	defer rows.Close()
	ctx := contextTODO()
	var out []domain.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			p.errLog("Users scan", err)
			continue
		}
		u.StudentIDs = p.studentIDsForUser(ctx, u.ID)
		out = append(out, u)
	}
	return out
}

func (p *Postgres) UserByID(id string) (domain.User, bool) {
	row := p.db.QueryRowContext(contextTODO(), `SELECT `+userColumns+` FROM users WHERE id = $1`, id)
	u, err := scanUser(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("UserByID", err)
		}
		return domain.User{}, false
	}
	u.StudentIDs = p.studentIDsForUser(contextTODO(), u.ID)
	return u, true
}

func (p *Postgres) UserByEmail(email string) (domain.User, bool) {
	row := p.db.QueryRowContext(contextTODO(), `SELECT `+userColumns+` FROM users WHERE lower(email) = lower($1)`, email)
	u, err := scanUser(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("UserByEmail", err)
		}
		return domain.User{}, false
	}
	u.StudentIDs = p.studentIDsForUser(contextTODO(), u.ID)
	return u, true
}

func (p *Postgres) SaveUser(u domain.User) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("SaveUser begin", err)
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO users (id, name, email, phone, password, role, school_id, class_id, mfa_secret, mfa_enabled,
			banned, ban_reason, ban_expires, banned_at, token_version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, email = EXCLUDED.email, phone = EXCLUDED.phone,
			password = EXCLUDED.password, role = EXCLUDED.role,
			school_id = EXCLUDED.school_id, class_id = EXCLUDED.class_id,
			mfa_secret = EXCLUDED.mfa_secret, mfa_enabled = EXCLUDED.mfa_enabled,
			banned = EXCLUDED.banned, ban_reason = EXCLUDED.ban_reason,
			ban_expires = EXCLUDED.ban_expires, banned_at = EXCLUDED.banned_at,
			token_version = EXCLUDED.token_version`,
		u.ID, u.Name, u.Email, nullStr(u.Phone), u.Password, u.Role, nullStr(u.SchoolID), nullStr(u.ClassID),
		nullStr(u.MFASecret), u.MFAEnabled, u.Banned, nullStr(u.BanReason), nullStr(u.BanExpires),
		nullStr(u.BannedAt), u.TokenVersion); err != nil {
		p.errLog("SaveUser", err)
		return err
	}
	if _, err := tx.ExecContext(contextTODO(), `DELETE FROM user_students WHERE user_id = $1`, u.ID); err != nil {
		p.errLog("SaveUser links delete", err)
		return err
	}
	// One statement for every link instead of one round trip per student: a
	// linked parent (all seven of the seed's do this) cost N round trips
	// against a remote pooler otherwise.
	if len(u.StudentIDs) > 0 {
		if _, err := tx.ExecContext(contextTODO(), `
			INSERT INTO user_students (user_id, student_id)
			SELECT $1, sid FROM jsonb_array_elements_text($2::jsonb) AS sid
			ON CONFLICT DO NOTHING`,
			u.ID, toJSON(u.StudentIDs)); err != nil {
			p.errLog("SaveUser link", err)
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SaveUser commit", err)
		return err
	}

	return nil
}

func (p *Postgres) DeleteUser(id string) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("DeleteUser begin", err)
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(contextTODO(), `DELETE FROM user_students WHERE user_id = $1`, id); err != nil {
		p.errLog("DeleteUser links", err)
		return err
	}
	if _, err := tx.ExecContext(contextTODO(), `DELETE FROM users WHERE id = $1`, id); err != nil {
		p.errLog("DeleteUser", err)
		return err
	}
	if err := tx.Commit(); err != nil {
		p.errLog("DeleteUser commit", err)
		return err
	}
	return nil
}

// --- Structure & people (parity Phase 1) ---

func (p *Postgres) AcademicYears() []domain.AcademicYear {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, COALESCE(start_date::text,''), COALESCE(end_date::text,''),
		       is_current, COALESCE(terms::text,'[]')
		FROM academic_years ORDER BY start_date DESC NULLS LAST, id`)
	if err != nil {
		p.errLog("AcademicYears", err)
		return nil
	}
	defer rows.Close()
	var out []domain.AcademicYear
	for rows.Next() {
		var y domain.AcademicYear
		var terms string
		if err := rows.Scan(&y.ID, &y.Name, &y.StartDate, &y.EndDate, &y.Current, &terms); err != nil {
			p.errLog("AcademicYears scan", err)
			continue
		}
		if terms != "" {
			if err := json.Unmarshal([]byte(terms), &y.Terms); err != nil {
				p.errLog("AcademicYears terms", err)
			}
		}
		out = append(out, y)
	}
	return out
}

func (p *Postgres) AcademicYearByID(id string) (domain.AcademicYear, bool) {
	var y domain.AcademicYear
	var terms string
	row := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, COALESCE(start_date::text,''), COALESCE(end_date::text,''),
		       is_current, COALESCE(terms::text,'[]')
		FROM academic_years WHERE id = $1`, id)
	err := row.Scan(&y.ID, &y.Name, &y.StartDate, &y.EndDate, &y.Current, &terms)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("AcademicYearByID", err)
		}
		return domain.AcademicYear{}, false
	}
	if terms != "" {
		if err := json.Unmarshal([]byte(terms), &y.Terms); err != nil {
			p.errLog("AcademicYearByID terms", err)
		}
	}
	return y, true
}

func (p *Postgres) SaveAcademicYear(y domain.AcademicYear) error {
	terms := toJSON(y.Terms)
	if terms == nil {
		terms = "[]"
	}
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO academic_years (id, name, start_date, end_date, is_current, terms)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, start_date = EXCLUDED.start_date, end_date = EXCLUDED.end_date,
			is_current = EXCLUDED.is_current, terms = EXCLUDED.terms`,
		y.ID, y.Name, nullStr(y.StartDate), nullStr(y.EndDate), y.Current, terms)
	if err != nil {
		p.errLog("SaveAcademicYear", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteAcademicYear(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM academic_years WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteAcademicYear", err)
		return err
	}
	return nil
}

func (p *Postgres) SetCurrentAcademicYear(id string) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("SetCurrentAcademicYear begin", err)
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(contextTODO(), `UPDATE academic_years SET is_current = FALSE WHERE is_current`); err != nil {
		p.errLog("SetCurrentAcademicYear clear", err)
		return err
	}
	if _, err := tx.ExecContext(contextTODO(), `UPDATE academic_years SET is_current = TRUE WHERE id = $1`, id); err != nil {
		p.errLog("SetCurrentAcademicYear", err)
		return err
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SetCurrentAcademicYear commit", err)
		return err
	}
	return nil
}

func (p *Postgres) ClassSubjects() []domain.ClassSubject {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT class_id, subject_id, academic_year_id FROM class_subjects
		ORDER BY class_id, subject_id`)
	if err != nil {
		p.errLog("ClassSubjects", err)
		return nil
	}
	defer rows.Close()
	var out []domain.ClassSubject
	for rows.Next() {
		var cs domain.ClassSubject
		if err := rows.Scan(&cs.ClassID, &cs.SubjectID, &cs.AcademicYearID); err != nil {
			p.errLog("ClassSubjects scan", err)
			continue
		}
		out = append(out, cs)
	}
	return out
}

func (p *Postgres) SaveClassSubject(cs domain.ClassSubject) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO class_subjects (class_id, subject_id, academic_year_id) VALUES ($1, $2, $3)
		ON CONFLICT (class_id, subject_id, academic_year_id) DO NOTHING`,
		cs.ClassID, cs.SubjectID, cs.AcademicYearID)
	if err != nil {
		p.errLog("SaveClassSubject", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteClassSubject(classID, subjectID, academicYearID string) error {
	_, err := p.db.ExecContext(contextTODO(), `
		DELETE FROM class_subjects WHERE class_id = $1 AND subject_id = $2 AND academic_year_id = $3`,
		classID, subjectID, academicYearID)
	if err != nil {
		p.errLog("DeleteClassSubject", err)
		return err
	}
	return nil
}

func (p *Postgres) Departments() []domain.Department {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, COALESCE(head_user_id,''), COALESCE(subject_ids::text,'[]'), COALESCE(notes,'')
		FROM departments ORDER BY name, id`)
	if err != nil {
		p.errLog("Departments", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Department
	for rows.Next() {
		var d domain.Department
		var subjects string
		if err := rows.Scan(&d.ID, &d.Name, &d.HeadUserID, &subjects, &d.Notes); err != nil {
			p.errLog("Departments scan", err)
			continue
		}
		if subjects != "" {
			if err := json.Unmarshal([]byte(subjects), &d.SubjectIDs); err != nil {
				p.errLog("Departments subjects", err)
			}
		}
		out = append(out, d)
	}
	return out
}

func (p *Postgres) DepartmentByID(id string) (domain.Department, bool) {
	var d domain.Department
	var subjects string
	row := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, COALESCE(head_user_id,''), COALESCE(subject_ids::text,'[]'), COALESCE(notes,'')
		FROM departments WHERE id = $1`, id)
	err := row.Scan(&d.ID, &d.Name, &d.HeadUserID, &subjects, &d.Notes)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("DepartmentByID", err)
		}
		return domain.Department{}, false
	}
	if subjects != "" {
		if err := json.Unmarshal([]byte(subjects), &d.SubjectIDs); err != nil {
			p.errLog("DepartmentByID subjects", err)
		}
	}
	return d, true
}

func (p *Postgres) SaveDepartment(d domain.Department) error {
	subjects := toJSON(d.SubjectIDs)
	if subjects == nil {
		subjects = "[]"
	}
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO departments (id, name, head_user_id, subject_ids, notes)
		VALUES ($1, $2, $3, $4::jsonb, $5)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, head_user_id = EXCLUDED.head_user_id,
			subject_ids = EXCLUDED.subject_ids, notes = EXCLUDED.notes`,
		d.ID, d.Name, nullStr(d.HeadUserID), subjects, nullStr(d.Notes))
	if err != nil {
		p.errLog("SaveDepartment", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteDepartment(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM departments WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteDepartment", err)
		return err
	}
	return nil
}

// --- Finance configuration (parity Phase 2) ---

func (p *Postgres) FeeTypes() []domain.FeeType {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, default_amount, applies_to, COALESCE(class_id,''),
		       COALESCE(description,''), active, created_at::text, updated_at::text
		FROM fee_types ORDER BY active DESC, name, id`)
	if err != nil {
		p.errLog("FeeTypes", err)
		return nil
	}
	defer rows.Close()
	var out []domain.FeeType
	for rows.Next() {
		var f domain.FeeType
		if err := rows.Scan(&f.ID, &f.Name, &f.DefaultAmount, &f.AppliesTo,
			&f.ClassID, &f.Description, &f.Active, &f.CreatedAt, &f.UpdatedAt); err != nil {
			p.errLog("FeeTypes scan", err)
			continue
		}
		out = append(out, f)
	}
	return out
}

func (p *Postgres) FeeTypeByID(id string) (domain.FeeType, bool) {
	var f domain.FeeType
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, default_amount, applies_to, COALESCE(class_id,''),
		       COALESCE(description,''), active, created_at::text, updated_at::text
		FROM fee_types WHERE id = $1`, id).
		Scan(&f.ID, &f.Name, &f.DefaultAmount, &f.AppliesTo, &f.ClassID,
			&f.Description, &f.Active, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("FeeTypeByID", err)
		}
		return domain.FeeType{}, false
	}
	return f, true
}

func (p *Postgres) SaveFeeType(f domain.FeeType) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO fee_types (id, name, default_amount, applies_to, class_id, description, active)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, default_amount = EXCLUDED.default_amount,
			applies_to = EXCLUDED.applies_to, class_id = EXCLUDED.class_id,
			description = EXCLUDED.description, active = EXCLUDED.active,
			updated_at = now()`,
		f.ID, f.Name, f.DefaultAmount, f.AppliesTo, nullStr(f.ClassID),
		nullStr(f.Description), f.Active)
	if err != nil {
		p.errLog("SaveFeeType", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteFeeType(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM fee_types WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteFeeType", err)
		return err
	}
	return nil
}

func (p *Postgres) FeeStructures() []domain.FeeStructure {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, class_id, amount, term, COALESCE(due_date::text,''),
		       COALESCE(fee_type_id,''), COALESCE(academic_year_id,''), active,
		       created_at::text, updated_at::text
		FROM fee_structures ORDER BY term DESC, class_id, name, id`)
	if err != nil {
		p.errLog("FeeStructures", err)
		return nil
	}
	defer rows.Close()
	var out []domain.FeeStructure
	for rows.Next() {
		var f domain.FeeStructure
		if err := rows.Scan(&f.ID, &f.Name, &f.ClassID, &f.Amount, &f.Term,
			&f.DueDate, &f.FeeTypeID, &f.AcademicYearID, &f.Active,
			&f.CreatedAt, &f.UpdatedAt); err != nil {
			p.errLog("FeeStructures scan", err)
			continue
		}
		out = append(out, f)
	}
	return out
}

func (p *Postgres) FeeStructureByID(id string) (domain.FeeStructure, bool) {
	var f domain.FeeStructure
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, class_id, amount, term, COALESCE(due_date::text,''),
		       COALESCE(fee_type_id,''), COALESCE(academic_year_id,''), active,
		       created_at::text, updated_at::text
		FROM fee_structures WHERE id = $1`, id).
		Scan(&f.ID, &f.Name, &f.ClassID, &f.Amount, &f.Term, &f.DueDate,
			&f.FeeTypeID, &f.AcademicYearID, &f.Active, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("FeeStructureByID", err)
		}
		return domain.FeeStructure{}, false
	}
	return f, true
}

func (p *Postgres) SaveFeeStructure(f domain.FeeStructure) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO fee_structures (id, name, class_id, amount, term, due_date,
		                            fee_type_id, academic_year_id, active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, class_id = EXCLUDED.class_id,
			amount = EXCLUDED.amount, term = EXCLUDED.term,
			due_date = EXCLUDED.due_date, fee_type_id = EXCLUDED.fee_type_id,
			academic_year_id = EXCLUDED.academic_year_id, active = EXCLUDED.active,
			updated_at = now()`,
		f.ID, f.Name, f.ClassID, f.Amount, f.Term, nullStr(f.DueDate),
		nullStr(f.FeeTypeID), f.AcademicYearID, f.Active)
	if err != nil {
		p.errLog("SaveFeeStructure", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteFeeStructure(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM fee_structures WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteFeeStructure", err)
		return err
	}
	return nil
}

// --- Canteen (parity Phase 6a) --------------------------------------------

func (p *Postgres) CanteenAccounts() []domain.CanteenAccount {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, student_id, class_id, term, term_fee, status,
		       created_at::text, updated_at::text
		FROM canteen_accounts ORDER BY term DESC, class_id, student_id, id`)
	if err != nil {
		p.errLog("CanteenAccounts", err)
		return nil
	}
	defer rows.Close()
	var out []domain.CanteenAccount
	for rows.Next() {
		var a domain.CanteenAccount
		if err := rows.Scan(&a.ID, &a.StudentID, &a.ClassID, &a.Term, &a.TermFee,
			&a.Status, &a.CreatedAt, &a.UpdatedAt); err != nil {
			p.errLog("CanteenAccounts scan", err)
			continue
		}
		out = append(out, a)
	}
	return out
}

func (p *Postgres) CanteenAccountByID(id string) (domain.CanteenAccount, bool) {
	var a domain.CanteenAccount
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, student_id, class_id, term, term_fee, status,
		       created_at::text, updated_at::text
		FROM canteen_accounts WHERE id = $1`, id).
		Scan(&a.ID, &a.StudentID, &a.ClassID, &a.Term, &a.TermFee, &a.Status,
			&a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("CanteenAccountByID", err)
		}
		return domain.CanteenAccount{}, false
	}
	return a, true
}

func (p *Postgres) CanteenAccountFor(studentID, term string) (domain.CanteenAccount, bool) {
	var a domain.CanteenAccount
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, student_id, class_id, term, term_fee, status,
		       created_at::text, updated_at::text
		FROM canteen_accounts WHERE student_id = $1 AND term = $2`, studentID, term).
		Scan(&a.ID, &a.StudentID, &a.ClassID, &a.Term, &a.TermFee, &a.Status,
			&a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("CanteenAccountFor", err)
		}
		return domain.CanteenAccount{}, false
	}
	return a, true
}

func (p *Postgres) SaveCanteenAccount(a domain.CanteenAccount) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO canteen_accounts (id, student_id, class_id, term, term_fee, status)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO UPDATE SET
			student_id = EXCLUDED.student_id, class_id = EXCLUDED.class_id,
			term = EXCLUDED.term, term_fee = EXCLUDED.term_fee,
			status = EXCLUDED.status, updated_at = now()`,
		a.ID, a.StudentID, a.ClassID, a.Term, a.TermFee,
		firstNonEmpty(a.Status, domain.CanteenStatusActive))
	if err != nil {
		// The unique (student_id, term) index is the last line of defence
		// against a second purse for the same pupil and term.
		p.errLog("SaveCanteenAccount", err)
		return err
	}
	return nil
}

func (p *Postgres) CanteenTransactions() []domain.CanteenTransaction {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, account_id, student_id, term, kind, direction, amount,
		       COALESCE(method,''), COALESCE(reference,''), COALESCE(note,''),
		       COALESCE(recorded_by,''), at
		FROM canteen_transactions ORDER BY at DESC, id DESC`)
	if err != nil {
		p.errLog("CanteenTransactions", err)
		return nil
	}
	defer rows.Close()
	var out []domain.CanteenTransaction
	for rows.Next() {
		var t domain.CanteenTransaction
		if err := rows.Scan(&t.ID, &t.AccountID, &t.StudentID, &t.Term, &t.Kind,
			&t.Direction, &t.Amount, &t.Method, &t.Reference, &t.Note,
			&t.RecordedBy, &t.At); err != nil {
			p.errLog("CanteenTransactions scan", err)
			continue
		}
		out = append(out, t)
	}
	return out
}

func (p *Postgres) CanteenTransactionsForAccount(accountID string) []domain.CanteenTransaction {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, account_id, student_id, term, kind, direction, amount,
		       COALESCE(method,''), COALESCE(reference,''), COALESCE(note,''),
		       COALESCE(recorded_by,''), at
		FROM canteen_transactions WHERE account_id = $1 ORDER BY at DESC, id DESC`,
		accountID)
	if err != nil {
		p.errLog("CanteenTransactionsForAccount", err)
		return nil
	}
	defer rows.Close()
	var out []domain.CanteenTransaction
	for rows.Next() {
		var t domain.CanteenTransaction
		if err := rows.Scan(&t.ID, &t.AccountID, &t.StudentID, &t.Term, &t.Kind,
			&t.Direction, &t.Amount, &t.Method, &t.Reference, &t.Note,
			&t.RecordedBy, &t.At); err != nil {
			p.errLog("CanteenTransactionsForAccount scan", err)
			continue
		}
		out = append(out, t)
	}
	return out
}

func (p *Postgres) SaveCanteenTransaction(t domain.CanteenTransaction) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO canteen_transactions (id, account_id, student_id, term, kind,
		                                  direction, amount, method, reference,
		                                  note, recorded_by, at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (id) DO NOTHING`,
		t.ID, t.AccountID, t.StudentID, t.Term, t.Kind, t.Direction, t.Amount,
		nullStr(t.Method), nullStr(t.Reference), nullStr(t.Note),
		nullStr(t.RecordedBy), t.At)
	if err != nil {
		p.errLog("SaveCanteenTransaction", err)
		return err
	}
	return nil
}

func (p *Postgres) CanteenTermFees() []domain.CanteenTermFee {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, class_id, term, amount, created_at::text, updated_at::text
		FROM canteen_term_fees ORDER BY term DESC, class_id, id`)
	if err != nil {
		p.errLog("CanteenTermFees", err)
		return nil
	}
	defer rows.Close()
	var out []domain.CanteenTermFee
	for rows.Next() {
		var f domain.CanteenTermFee
		if err := rows.Scan(&f.ID, &f.ClassID, &f.Term, &f.Amount,
			&f.CreatedAt, &f.UpdatedAt); err != nil {
			p.errLog("CanteenTermFees scan", err)
			continue
		}
		out = append(out, f)
	}
	return out
}

func (p *Postgres) CanteenTermFeeByID(id string) (domain.CanteenTermFee, bool) {
	var f domain.CanteenTermFee
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, class_id, term, amount, created_at::text, updated_at::text
		FROM canteen_term_fees WHERE id = $1`, id).
		Scan(&f.ID, &f.ClassID, &f.Term, &f.Amount, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("CanteenTermFeeByID", err)
		}
		return domain.CanteenTermFee{}, false
	}
	return f, true
}

func (p *Postgres) CanteenTermFeeFor(classID, term string) (domain.CanteenTermFee, bool) {
	var f domain.CanteenTermFee
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, class_id, term, amount, created_at::text, updated_at::text
		FROM canteen_term_fees
		WHERE term = $2 AND class_id IN ($1, '*')
		ORDER BY CASE WHEN class_id = $1 THEN 0 ELSE 1 END
		LIMIT 1`, classID, term).
		Scan(&f.ID, &f.ClassID, &f.Term, &f.Amount, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("CanteenTermFeeFor", err)
		}
		return domain.CanteenTermFee{}, false
	}
	return f, true
}

func (p *Postgres) SaveCanteenTermFee(f domain.CanteenTermFee) error {
	// One fee per class+term: the conflict target is the natural key, so the
	// existing id and row are updated instead of a second charge appearing.
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO canteen_term_fees (id, class_id, term, amount)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (class_id, term) DO UPDATE SET
			amount = EXCLUDED.amount, updated_at = now()`,
		f.ID, f.ClassID, f.Term, f.Amount)
	if err != nil {
		p.errLog("SaveCanteenTermFee", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteCanteenTermFee(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM canteen_term_fees WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteCanteenTermFee", err)
		return err
	}
	return nil
}

// --- Inventory (parity Phase 6b) ------------------------------------------

func (p *Postgres) InventoryCategories() []domain.InventoryCategory {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, COALESCE(description,''), active,
		       created_at::text, updated_at::text
		FROM inventory_categories ORDER BY name, id`)
	if err != nil {
		p.errLog("InventoryCategories", err)
		return nil
	}
	defer rows.Close()
	var out []domain.InventoryCategory
	for rows.Next() {
		var c domain.InventoryCategory
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &c.Active,
			&c.CreatedAt, &c.UpdatedAt); err != nil {
			p.errLog("InventoryCategories scan", err)
			continue
		}
		out = append(out, c)
	}
	return out
}

func (p *Postgres) InventoryCategoryByID(id string) (domain.InventoryCategory, bool) {
	var c domain.InventoryCategory
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, COALESCE(description,''), active,
		       created_at::text, updated_at::text
		FROM inventory_categories WHERE id = $1`, id).
		Scan(&c.ID, &c.Name, &c.Description, &c.Active, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("InventoryCategoryByID", err)
		}
		return domain.InventoryCategory{}, false
	}
	return c, true
}

func (p *Postgres) SaveInventoryCategory(c domain.InventoryCategory) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO inventory_categories (id, name, description, active)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, description = EXCLUDED.description,
			active = EXCLUDED.active, updated_at = now()`,
		c.ID, c.Name, c.Description, c.Active)
	if err != nil {
		p.errLog("SaveInventoryCategory", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteInventoryCategory(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM inventory_categories WHERE id = $1`, id); err != nil {
		p.errLog("DeleteInventoryCategory", err)
		return err
	}
	return nil
}

func (p *Postgres) InventoryProducts() []domain.InventoryProduct {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, COALESCE(sku,''), name, COALESCE(category_id,''), COALESCE(unit,''),
		       cost_price, sale_price, reorder_level, active,
		       created_at::text, updated_at::text
		FROM inventory_products ORDER BY name, id`)
	if err != nil {
		p.errLog("InventoryProducts", err)
		return nil
	}
	defer rows.Close()
	var out []domain.InventoryProduct
	for rows.Next() {
		var pr domain.InventoryProduct
		if err := rows.Scan(&pr.ID, &pr.SKU, &pr.Name, &pr.CategoryID, &pr.Unit,
			&pr.CostPrice, &pr.SalePrice, &pr.ReorderLevel, &pr.Active,
			&pr.CreatedAt, &pr.UpdatedAt); err != nil {
			p.errLog("InventoryProducts scan", err)
			continue
		}
		out = append(out, pr)
	}
	return out
}

func (p *Postgres) InventoryProductByID(id string) (domain.InventoryProduct, bool) {
	var pr domain.InventoryProduct
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, COALESCE(sku,''), name, COALESCE(category_id,''), COALESCE(unit,''),
		       cost_price, sale_price, reorder_level, active,
		       created_at::text, updated_at::text
		FROM inventory_products WHERE id = $1`, id).
		Scan(&pr.ID, &pr.SKU, &pr.Name, &pr.CategoryID, &pr.Unit, &pr.CostPrice,
			&pr.SalePrice, &pr.ReorderLevel, &pr.Active, &pr.CreatedAt, &pr.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("InventoryProductByID", err)
		}
		return domain.InventoryProduct{}, false
	}
	return pr, true
}

func (p *Postgres) SaveInventoryProduct(pr domain.InventoryProduct) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO inventory_products (id, sku, name, category_id, unit,
		                                cost_price, sale_price, reorder_level, active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (id) DO UPDATE SET
			sku = EXCLUDED.sku, name = EXCLUDED.name,
			category_id = EXCLUDED.category_id, unit = EXCLUDED.unit,
			cost_price = EXCLUDED.cost_price, sale_price = EXCLUDED.sale_price,
			reorder_level = EXCLUDED.reorder_level, active = EXCLUDED.active,
			updated_at = now()`,
		pr.ID, pr.SKU, pr.Name, pr.CategoryID, pr.Unit, pr.CostPrice,
		pr.SalePrice, pr.ReorderLevel, pr.Active)
	if err != nil {
		p.errLog("SaveInventoryProduct", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteInventoryProduct(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM inventory_products WHERE id = $1`, id); err != nil {
		p.errLog("DeleteInventoryProduct", err)
		return err
	}
	return nil
}

func (p *Postgres) InventoryBatches() []domain.InventoryBatch {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, product_id, batch_no, unit_cost, received_at,
		       COALESCE(expiry_date,''), COALESCE(note,''),
		       created_at::text, updated_at::text
		FROM inventory_batches ORDER BY received_at DESC, id`)
	if err != nil {
		p.errLog("InventoryBatches", err)
		return nil
	}
	defer rows.Close()
	var out []domain.InventoryBatch
	for rows.Next() {
		var b domain.InventoryBatch
		if err := rows.Scan(&b.ID, &b.ProductID, &b.BatchNo, &b.UnitCost,
			&b.ReceivedAt, &b.ExpiryDate, &b.Note, &b.CreatedAt, &b.UpdatedAt); err != nil {
			p.errLog("InventoryBatches scan", err)
			continue
		}
		out = append(out, b)
	}
	return out
}

func (p *Postgres) InventoryBatchByID(id string) (domain.InventoryBatch, bool) {
	var b domain.InventoryBatch
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, product_id, batch_no, unit_cost, received_at,
		       COALESCE(expiry_date,''), COALESCE(note,''),
		       created_at::text, updated_at::text
		FROM inventory_batches WHERE id = $1`, id).
		Scan(&b.ID, &b.ProductID, &b.BatchNo, &b.UnitCost, &b.ReceivedAt,
			&b.ExpiryDate, &b.Note, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("InventoryBatchByID", err)
		}
		return domain.InventoryBatch{}, false
	}
	return b, true
}

func (p *Postgres) SaveInventoryBatch(b domain.InventoryBatch, opening domain.InventoryMovement) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(contextTODO(), `
		INSERT INTO inventory_batches (id, product_id, batch_no, unit_cost,
		                               received_at, expiry_date, note)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (id) DO NOTHING`,
		b.ID, b.ProductID, b.BatchNo, b.UnitCost, b.ReceivedAt, b.ExpiryDate, b.Note)
	if err != nil {
		p.errLog("SaveInventoryBatch", err)
		return err
	}
	// A batch id already present is the same receipt; adding its opening
	// movement again would double the stock.
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO inventory_movements (id, product_id, batch_id, direction,
		                                 quantity, reason, reference, note, recorded_by, at)
		VALUES ($1,$2,$3,'in',$4,$5,$6,$7,$8,$9)
		ON CONFLICT (id) DO NOTHING`,
		opening.ID, b.ProductID, b.ID, opening.Quantity, domain.InventoryReasonReceipt,
		opening.Reference, opening.Note, opening.RecordedBy, opening.At); err != nil {
		p.errLog("SaveInventoryBatch movement", err)
		return err
	}
	return tx.Commit()
}

func (p *Postgres) InventoryMovements() []domain.InventoryMovement {
	return p.inventoryMovements(``, ``)
}

func (p *Postgres) InventoryMovementsForProduct(productID string) []domain.InventoryMovement {
	return p.inventoryMovements(`product_id = $1`, productID)
}

func (p *Postgres) InventoryMovementsForBatch(batchID string) []domain.InventoryMovement {
	return p.inventoryMovements(`batch_id = $1`, batchID)
}

func (p *Postgres) inventoryMovements(where string, arg string) []domain.InventoryMovement {
	q := `SELECT id, product_id, COALESCE(batch_id,''), direction, quantity,
	             reason, COALESCE(reference,''), COALESCE(note,''),
	             COALESCE(recorded_by,''), at
	      FROM inventory_movements`
	args := []any{}
	if where != "" {
		q += ` WHERE ` + where
		args = append(args, arg)
	}
	q += ` ORDER BY at, id`
	rows, err := p.db.QueryContext(contextTODO(), q, args...)
	if err != nil {
		p.errLog("InventoryMovements", err)
		return nil
	}
	defer rows.Close()
	var out []domain.InventoryMovement
	for rows.Next() {
		var m domain.InventoryMovement
		if err := rows.Scan(&m.ID, &m.ProductID, &m.BatchID, &m.Direction,
			&m.Quantity, &m.Reason, &m.Reference, &m.Note, &m.RecordedBy, &m.At); err != nil {
			p.errLog("InventoryMovements scan", err)
			continue
		}
		out = append(out, m)
	}
	return out
}

func (p *Postgres) SaveInventoryMovement(m domain.InventoryMovement) error {
	// A movement id already present is the same movement; checking stock first
	// would refuse a retry of an issue that has already left the shelf.
	var exists bool
	if err := p.db.QueryRowContext(contextTODO(),
		`SELECT EXISTS(SELECT 1 FROM inventory_movements WHERE id = $1)`, m.ID).
		Scan(&exists); err != nil {
		p.errLog("SaveInventoryMovement exists", err)
		return err
	}
	if exists {
		return nil
	}
	if m.Direction == domain.InventoryDirectionOut {
		var stock int
		q := `SELECT COALESCE(SUM(CASE WHEN direction='in' THEN quantity ELSE -quantity END),0)
		      FROM inventory_movements WHERE product_id = $1`
		args := []any{m.ProductID}
		if m.BatchID != "" {
			q += ` AND batch_id = $2`
			args = append(args, m.BatchID)
		}
		if err := p.db.QueryRowContext(contextTODO(), q, args...).Scan(&stock); err != nil {
			p.errLog("SaveInventoryMovement stock", err)
			return err
		}
		if stock < m.Quantity {
			return ErrInsufficientStock
		}
	}
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO inventory_movements (id, product_id, batch_id, direction,
		                                 quantity, reason, reference, note, recorded_by, at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (id) DO NOTHING`,
		m.ID, m.ProductID, m.BatchID, m.Direction, m.Quantity, m.Reason,
		m.Reference, m.Note, m.RecordedBy, m.At)
	if err != nil {
		p.errLog("SaveInventoryMovement", err)
		return err
	}
	return nil
}

func (p *Postgres) InventoryGroups() []domain.InventoryGroup {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, product_ids::text, discount_pct, active,
		       created_at::text, updated_at::text
		FROM inventory_groups ORDER BY name, id`)
	if err != nil {
		p.errLog("InventoryGroups", err)
		return nil
	}
	defer rows.Close()
	var out []domain.InventoryGroup
	for rows.Next() {
		var g domain.InventoryGroup
		var ids string
		if err := rows.Scan(&g.ID, &g.Name, &ids, &g.DiscountPct, &g.Active,
			&g.CreatedAt, &g.UpdatedAt); err != nil {
			p.errLog("InventoryGroups scan", err)
			continue
		}
		_ = json.Unmarshal([]byte(ids), &g.ProductIDs)
		out = append(out, g)
	}
	return out
}

func (p *Postgres) InventoryGroupByID(id string) (domain.InventoryGroup, bool) {
	var g domain.InventoryGroup
	var ids string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, product_ids::text, discount_pct, active,
		       created_at::text, updated_at::text
		FROM inventory_groups WHERE id = $1`, id).
		Scan(&g.ID, &g.Name, &ids, &g.DiscountPct, &g.Active, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("InventoryGroupByID", err)
		}
		return domain.InventoryGroup{}, false
	}
	_ = json.Unmarshal([]byte(ids), &g.ProductIDs)
	return g, true
}

func (p *Postgres) SaveInventoryGroup(g domain.InventoryGroup) error {
	ids, _ := json.Marshal(g.ProductIDs)
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO inventory_groups (id, name, product_ids, discount_pct, active)
		VALUES ($1,$2,$3::jsonb,$4,$5)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, product_ids = EXCLUDED.product_ids,
			discount_pct = EXCLUDED.discount_pct, active = EXCLUDED.active,
			updated_at = now()`,
		g.ID, g.Name, string(ids), g.DiscountPct, g.Active)
	if err != nil {
		p.errLog("SaveInventoryGroup", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteInventoryGroup(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM inventory_groups WHERE id = $1`, id); err != nil {
		p.errLog("DeleteInventoryGroup", err)
		return err
	}
	return nil
}

func (p *Postgres) InventoryDiscounts() []domain.InventoryDiscount {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, scope, target_id, percent, active,
		       COALESCE(starts_at,''), COALESCE(ends_at,''),
		       created_at::text, updated_at::text
		FROM inventory_discounts ORDER BY name, id`)
	if err != nil {
		p.errLog("InventoryDiscounts", err)
		return nil
	}
	defer rows.Close()
	var out []domain.InventoryDiscount
	for rows.Next() {
		var d domain.InventoryDiscount
		if err := rows.Scan(&d.ID, &d.Name, &d.Scope, &d.TargetID, &d.Percent,
			&d.Active, &d.StartsAt, &d.EndsAt, &d.CreatedAt, &d.UpdatedAt); err != nil {
			p.errLog("InventoryDiscounts scan", err)
			continue
		}
		out = append(out, d)
	}
	return out
}

func (p *Postgres) InventoryDiscountByID(id string) (domain.InventoryDiscount, bool) {
	var d domain.InventoryDiscount
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, scope, target_id, percent, active,
		       COALESCE(starts_at,''), COALESCE(ends_at,''),
		       created_at::text, updated_at::text
		FROM inventory_discounts WHERE id = $1`, id).
		Scan(&d.ID, &d.Name, &d.Scope, &d.TargetID, &d.Percent, &d.Active,
			&d.StartsAt, &d.EndsAt, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("InventoryDiscountByID", err)
		}
		return domain.InventoryDiscount{}, false
	}
	return d, true
}

func (p *Postgres) SaveInventoryDiscount(d domain.InventoryDiscount) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO inventory_discounts (id, name, scope, target_id, percent,
		                                 active, starts_at, ends_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, scope = EXCLUDED.scope,
			target_id = EXCLUDED.target_id, percent = EXCLUDED.percent,
			active = EXCLUDED.active, starts_at = EXCLUDED.starts_at,
			ends_at = EXCLUDED.ends_at, updated_at = now()`,
		d.ID, d.Name, d.Scope, d.TargetID, d.Percent, d.Active, d.StartsAt, d.EndsAt)
	if err != nil {
		p.errLog("SaveInventoryDiscount", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteInventoryDiscount(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM inventory_discounts WHERE id = $1`, id); err != nil {
		p.errLog("DeleteInventoryDiscount", err)
		return err
	}
	return nil
}

func (p *Postgres) InventorySales() []domain.InventorySale {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, COALESCE(reference,''), COALESCE(customer,''), COALESCE(student_id,''),
		       lines::text, subtotal, discount, total, method, amount_paid,
		       change, status, COALESCE(sold_by,''), at, created_at::text
		FROM inventory_sales ORDER BY at DESC, id DESC`)
	if err != nil {
		p.errLog("InventorySales", err)
		return nil
	}
	defer rows.Close()
	var out []domain.InventorySale
	for rows.Next() {
		var s domain.InventorySale
		var lines string
		if err := rows.Scan(&s.ID, &s.Reference, &s.Customer, &s.StudentID,
			&lines, &s.Subtotal, &s.Discount, &s.Total, &s.Method,
			&s.AmountPaid, &s.Change, &s.Status, &s.SoldBy, &s.At,
			&s.CreatedAt); err != nil {
			p.errLog("InventorySales scan", err)
			continue
		}
		_ = json.Unmarshal([]byte(lines), &s.Lines)
		out = append(out, s)
	}
	return out
}

func (p *Postgres) InventorySaleByID(id string) (domain.InventorySale, bool) {
	var s domain.InventorySale
	var lines string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, COALESCE(reference,''), COALESCE(customer,''), COALESCE(student_id,''),
		       lines::text, subtotal, discount, total, method, amount_paid,
		       change, status, COALESCE(sold_by,''), at, created_at::text
		FROM inventory_sales WHERE id = $1`, id).
		Scan(&s.ID, &s.Reference, &s.Customer, &s.StudentID, &lines, &s.Subtotal,
			&s.Discount, &s.Total, &s.Method, &s.AmountPaid, &s.Change,
			&s.Status, &s.SoldBy, &s.At, &s.CreatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("InventorySaleByID", err)
		}
		return domain.InventorySale{}, false
	}
	_ = json.Unmarshal([]byte(lines), &s.Lines)
	return s, true
}

// SaveInventorySale writes the sale and its stock-out rows in one transaction.
// An id already present returns without touching stock, so a retried sale at
// the counter cannot take the goods twice.
func (p *Postgres) SaveInventorySale(s domain.InventorySale, movements []domain.InventoryMovement) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(contextTODO(),
		`SELECT EXISTS(SELECT 1 FROM inventory_sales WHERE id = $1)`, s.ID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	for _, m := range movements {
		var stock int
		q := `SELECT COALESCE(SUM(CASE WHEN direction='in' THEN quantity ELSE -quantity END),0)
		      FROM inventory_movements WHERE product_id = $1`
		args := []any{m.ProductID}
		if m.BatchID != "" {
			q += ` AND batch_id = $2`
			args = append(args, m.BatchID)
		}
		if err := tx.QueryRowContext(contextTODO(), q, args...).Scan(&stock); err != nil {
			return err
		}
		if stock < m.Quantity {
			return ErrInsufficientStock
		}
		if _, err := tx.ExecContext(contextTODO(), `
			INSERT INTO inventory_movements (id, product_id, batch_id, direction,
			                                 quantity, reason, reference, note, recorded_by, at)
			VALUES ($1,$2,$3,'out',$4,'sale',$5,$6,$7,$8)
			ON CONFLICT (id) DO NOTHING`,
			m.ID, m.ProductID, m.BatchID, m.Quantity, s.Reference, m.Note,
			m.RecordedBy, m.At); err != nil {
			p.errLog("SaveInventorySale movement", err)
			return err
		}
	}
	lines, _ := json.Marshal(s.Lines)
	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO inventory_sales (id, reference, customer, student_id, lines,
		                             subtotal, discount, total, method, amount_paid,
		                             change, status, sold_by, at)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		s.ID, s.Reference, s.Customer, s.StudentID, string(lines), s.Subtotal,
		s.Discount, s.Total, s.Method, s.AmountPaid, s.Change, s.Status,
		s.SoldBy, s.At); err != nil {
		p.errLog("SaveInventorySale", err)
		return err
	}
	return tx.Commit()
}

// --- Retail POS (parity Phase 6c) -----------------------------------------

func (p *Postgres) RetailDiscounts() []domain.RetailDiscount {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, kind, value, min_subtotal, active,
		       COALESCE(starts_at,''), COALESCE(ends_at,''),
		       created_at::text, updated_at::text
		FROM retail_discounts ORDER BY lower(name), id`)
	if err != nil {
		p.errLog("RetailDiscounts", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.RetailDiscount, 0)
	for rows.Next() {
		var d domain.RetailDiscount
		if err := rows.Scan(&d.ID, &d.Name, &d.Kind, &d.Value, &d.MinSubtotal,
			&d.Active, &d.StartsAt, &d.EndsAt, &d.CreatedAt,
			&d.UpdatedAt); err != nil {
			p.errLog("RetailDiscounts scan", err)
			continue
		}
		out = append(out, d)
	}
	return out
}

func (p *Postgres) RetailDiscountByID(id string) (domain.RetailDiscount, bool) {
	var d domain.RetailDiscount
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, kind, value, min_subtotal, active,
		       COALESCE(starts_at,''), COALESCE(ends_at,''),
		       created_at::text, updated_at::text
		FROM retail_discounts WHERE id = $1`, id).
		Scan(&d.ID, &d.Name, &d.Kind, &d.Value, &d.MinSubtotal, &d.Active,
			&d.StartsAt, &d.EndsAt, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("RetailDiscountByID", err)
		}
		return domain.RetailDiscount{}, false
	}
	return d, true
}

func (p *Postgres) SaveRetailDiscount(d domain.RetailDiscount) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO retail_discounts (id, name, kind, value, min_subtotal,
		                              active, starts_at, ends_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, kind = EXCLUDED.kind,
			value = EXCLUDED.value, min_subtotal = EXCLUDED.min_subtotal,
			active = EXCLUDED.active, starts_at = EXCLUDED.starts_at,
			ends_at = EXCLUDED.ends_at, updated_at = now()`,
		d.ID, d.Name, d.Kind, d.Value, d.MinSubtotal, d.Active,
		d.StartsAt, d.EndsAt)
	if err != nil {
		p.errLog("SaveRetailDiscount", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteRetailDiscount(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM retail_discounts WHERE id = $1`, id); err != nil {
		p.errLog("DeleteRetailDiscount", err)
		return err
	}
	return nil
}

const retailSaleColumns = `id, COALESCE(reference,''), COALESCE(note,''),
	COALESCE(customer,''), COALESCE(student_id,''), lines::text,
	subtotal, line_discount, basket_discount, discount, total, method,
	amount_paid, change, status, COALESCE(till_movement_id,''),
	COALESCE(sold_by,''), at, created_at::text`

func scanRetailSale(scan func(...any) error) (domain.RetailSale, error) {
	var s domain.RetailSale
	var lines string
	err := scan(&s.ID, &s.Reference, &s.Note, &s.Customer, &s.StudentID,
		&lines, &s.Subtotal, &s.LineDiscount, &s.BasketDiscount, &s.Discount,
		&s.Total, &s.Method, &s.AmountPaid, &s.Change, &s.Status,
		&s.TillMovementID, &s.SoldBy, &s.At, &s.CreatedAt)
	if err != nil {
		return domain.RetailSale{}, err
	}
	if lines != "" {
		_ = json.Unmarshal([]byte(lines), &s.Lines)
	}
	return s, nil
}

func (p *Postgres) RetailSales() []domain.RetailSale {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+retailSaleColumns+` FROM retail_sales ORDER BY at DESC, id DESC`)
	if err != nil {
		p.errLog("RetailSales", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.RetailSale, 0)
	for rows.Next() {
		s, err := scanRetailSale(rows.Scan)
		if err != nil {
			p.errLog("RetailSales scan", err)
			continue
		}
		out = append(out, s)
	}
	return out
}

func (p *Postgres) RetailSaleByID(id string) (domain.RetailSale, bool) {
	s, err := scanRetailSale(p.db.QueryRowContext(contextTODO(),
		`SELECT `+retailSaleColumns+` FROM retail_sales WHERE id = $1`, id).Scan)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("RetailSaleByID", err)
		}
		return domain.RetailSale{}, false
	}
	return s, true
}

func (p *Postgres) RetailTillMovements() []domain.RetailTillMovement {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, COALESCE(sale_id,''), direction, method, amount,
		       COALESCE(reference,''), COALESCE(recorded_by,''), at
		FROM retail_till_movements ORDER BY at, id`)
	if err != nil {
		p.errLog("RetailTillMovements", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.RetailTillMovement, 0)
	for rows.Next() {
		var m domain.RetailTillMovement
		if err := rows.Scan(&m.ID, &m.SaleID, &m.Direction, &m.Method,
			&m.Amount, &m.Reference, &m.RecordedBy, &m.At); err != nil {
			p.errLog("RetailTillMovements scan", err)
			continue
		}
		out = append(out, m)
	}
	return out
}

// SaveRetailSale writes the sale, its stock-out rows and its till movement in
// one transaction. The sale row is inserted first with ON CONFLICT DO NOTHING:
// a replayed id affects no row and returns before stock or money moves, so a
// retried sale cannot take the goods twice or add the cash twice. Any later
// failure rolls the sale row back with the rest.
func (p *Postgres) SaveRetailSale(s domain.RetailSale, stock []domain.InventoryMovement, till domain.RetailTillMovement) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	lines, _ := json.Marshal(s.Lines)
	res, err := tx.ExecContext(contextTODO(), `
		INSERT INTO retail_sales (id, reference, note, customer, student_id,
		                          lines, subtotal, line_discount,
		                          basket_discount, discount, total, method,
		                          amount_paid, change, status, till_movement_id,
		                          sold_by, at)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
		ON CONFLICT (id) DO NOTHING`,
		s.ID, s.Reference, s.Note, s.Customer, s.StudentID, string(lines),
		s.Subtotal, s.LineDiscount, s.BasketDiscount, s.Discount, s.Total,
		s.Method, s.AmountPaid, s.Change, s.Status, s.TillMovementID,
		s.SoldBy, s.At)
	if err != nil {
		p.errLog("SaveRetailSale", err)
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return tx.Commit()
	}

	for _, m := range stock {
		var onHand int
		q := `SELECT COALESCE(SUM(CASE WHEN direction='in' THEN quantity ELSE -quantity END),0)
		      FROM inventory_movements WHERE product_id = $1`
		args := []any{m.ProductID}
		if m.BatchID != "" {
			q += ` AND batch_id = $2`
			args = append(args, m.BatchID)
		}
		if err := tx.QueryRowContext(contextTODO(), q, args...).Scan(&onHand); err != nil {
			return err
		}
		if onHand < m.Quantity {
			return ErrInsufficientStock
		}
		if _, err := tx.ExecContext(contextTODO(), `
			INSERT INTO inventory_movements (id, product_id, batch_id, direction,
			                                 quantity, reason, reference, note, recorded_by, at)
			VALUES ($1,$2,$3,'out',$4,'sale',$5,$6,$7,$8)
			ON CONFLICT (id) DO NOTHING`,
			m.ID, m.ProductID, m.BatchID, m.Quantity, m.Reference, m.Note,
			m.RecordedBy, m.At); err != nil {
			p.errLog("SaveRetailSale movement", err)
			return err
		}
	}

	var tillExists bool
	if err := tx.QueryRowContext(contextTODO(),
		`SELECT EXISTS(SELECT 1 FROM retail_till_movements WHERE id = $1)`,
		till.ID).Scan(&tillExists); err != nil {
		return err
	}
	if tillExists {
		return ErrRetailTillExists
	}
	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO retail_till_movements (id, sale_id, direction, method,
		                                   amount, reference, recorded_by, at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		till.ID, till.SaleID, till.Direction, till.Method, till.Amount,
		till.Reference, till.RecordedBy, till.At); err != nil {
		p.errLog("SaveRetailSale till", err)
		return err
	}
	return tx.Commit()
}

// --- OMR bubble sheets (parity Phase 6d) -----------------------------------

const omrTemplateColumns = `id, name, description, grid::text,
	id_box::text, active, created_at::text, updated_at::text`

func scanOmrTemplate(scan func(...any) error) (domain.OmrTemplate, error) {
	var t domain.OmrTemplate
	var grid, box string
	err := scan(&t.ID, &t.Name, &t.Description, &grid, &box, &t.Active,
		&t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return domain.OmrTemplate{}, err
	}
	_ = json.Unmarshal([]byte(grid), &t.Grid)
	_ = json.Unmarshal([]byte(box), &t.IDBox)
	return t, nil
}

func (p *Postgres) OmrTemplates() []domain.OmrTemplate {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+omrTemplateColumns+` FROM omr_templates
		 ORDER BY active DESC, lower(name), id`)
	if err != nil {
		p.errLog("OmrTemplates", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.OmrTemplate, 0)
	for rows.Next() {
		t, err := scanOmrTemplate(rows.Scan)
		if err != nil {
			p.errLog("OmrTemplates scan", err)
			continue
		}
		out = append(out, t)
	}
	return out
}

func (p *Postgres) OmrTemplateByID(id string) (domain.OmrTemplate, bool) {
	t, err := scanOmrTemplate(p.db.QueryRowContext(contextTODO(),
		`SELECT `+omrTemplateColumns+` FROM omr_templates WHERE id = $1`, id).Scan)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("OmrTemplateByID", err)
		}
		return domain.OmrTemplate{}, false
	}
	return t, true
}

func (p *Postgres) SaveOmrTemplate(t domain.OmrTemplate) error {
	grid, _ := json.Marshal(t.Grid)
	box, _ := json.Marshal(t.IDBox)
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO omr_templates (id, name, description, grid, id_box, active)
		VALUES ($1,$2,$3,$4::jsonb,$5::jsonb,$6)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, description = EXCLUDED.description,
			grid = EXCLUDED.grid, id_box = EXCLUDED.id_box,
			active = EXCLUDED.active, updated_at = now()`,
		t.ID, t.Name, t.Description, string(grid), string(box), t.Active)
	if err != nil {
		p.errLog("SaveOmrTemplate", err)
		return err
	}
	return nil
}

const omrAssessmentColumns = `id, name, subject_id, class_id, year_id, term_id,
	type, max_score, assessment_date, draft_id, created_by,
	created_at::text, updated_at::text`

func scanOmrAssessment(scan func(...any) error) (domain.OmrAssessment, error) {
	var a domain.OmrAssessment
	err := scan(&a.ID, &a.Name, &a.SubjectID, &a.ClassID, &a.YearID, &a.TermID,
		&a.Type, &a.MaxScore, &a.Date, &a.DraftID, &a.CreatedBy,
		&a.CreatedAt, &a.UpdatedAt)
	return a, err
}

func (p *Postgres) OmrAssessments() []domain.OmrAssessment {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+omrAssessmentColumns+` FROM omr_assessments
		 ORDER BY created_at DESC, id DESC`)
	if err != nil {
		p.errLog("OmrAssessments", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.OmrAssessment, 0)
	for rows.Next() {
		a, err := scanOmrAssessment(rows.Scan)
		if err != nil {
			p.errLog("OmrAssessments scan", err)
			continue
		}
		out = append(out, a)
	}
	return out
}

func (p *Postgres) OmrAssessmentByID(id string) (domain.OmrAssessment, bool) {
	a, err := scanOmrAssessment(p.db.QueryRowContext(contextTODO(),
		`SELECT `+omrAssessmentColumns+` FROM omr_assessments WHERE id = $1`, id).Scan)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("OmrAssessmentByID", err)
		}
		return domain.OmrAssessment{}, false
	}
	return a, true
}

func (p *Postgres) SaveOmrAssessment(a domain.OmrAssessment) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO omr_assessments (id, name, subject_id, class_id, year_id,
		                             term_id, type, max_score, assessment_date,
		                             draft_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, subject_id = EXCLUDED.subject_id,
			class_id = EXCLUDED.class_id, year_id = EXCLUDED.year_id,
			term_id = EXCLUDED.term_id, type = EXCLUDED.type,
			max_score = EXCLUDED.max_score,
			assessment_date = EXCLUDED.assessment_date,
			draft_id = EXCLUDED.draft_id, updated_at = now()`,
		a.ID, a.Name, a.SubjectID, a.ClassID, a.YearID, a.TermID, a.Type,
		a.MaxScore, a.Date, a.DraftID, a.CreatedBy)
	if err != nil {
		p.errLog("SaveOmrAssessment", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteOmrAssessment(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM omr_assessments WHERE id = $1`, id); err != nil {
		p.errLog("DeleteOmrAssessment", err)
		return err
	}
	return nil
}

const omrKeyColumns = `id, assessment_id, template_id, answers::text,
	created_by, created_at::text, updated_at::text`

func scanOmrKey(scan func(...any) error) (domain.OmrAnswerKey, error) {
	var k domain.OmrAnswerKey
	var answers string
	err := scan(&k.ID, &k.AssessmentID, &k.TemplateID, &answers, &k.CreatedBy,
		&k.CreatedAt, &k.UpdatedAt)
	if err != nil {
		return domain.OmrAnswerKey{}, err
	}
	if answers != "" {
		_ = json.Unmarshal([]byte(answers), &k.Answers)
	}
	if k.Answers == nil {
		k.Answers = map[string]string{}
	}
	return k, nil
}

func (p *Postgres) OmrAnswerKeys() []domain.OmrAnswerKey {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+omrKeyColumns+` FROM omr_answer_keys ORDER BY created_at, id`)
	if err != nil {
		p.errLog("OmrAnswerKeys", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.OmrAnswerKey, 0)
	for rows.Next() {
		k, err := scanOmrKey(rows.Scan)
		if err != nil {
			p.errLog("OmrAnswerKeys scan", err)
			continue
		}
		out = append(out, k)
	}
	return out
}

func (p *Postgres) OmrAnswerKeyByID(id string) (domain.OmrAnswerKey, bool) {
	k, err := scanOmrKey(p.db.QueryRowContext(contextTODO(),
		`SELECT `+omrKeyColumns+` FROM omr_answer_keys WHERE id = $1`, id).Scan)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("OmrAnswerKeyByID", err)
		}
		return domain.OmrAnswerKey{}, false
	}
	return k, true
}

func (p *Postgres) OmrAnswerKeyForAssessment(assessmentID string) (domain.OmrAnswerKey, bool) {
	k, err := scanOmrKey(p.db.QueryRowContext(contextTODO(),
		`SELECT `+omrKeyColumns+` FROM omr_answer_keys WHERE assessment_id = $1`,
		assessmentID).Scan)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("OmrAnswerKeyForAssessment", err)
		}
		return domain.OmrAnswerKey{}, false
	}
	return k, true
}

func (p *Postgres) SaveOmrAnswerKey(k domain.OmrAnswerKey) error {
	answers, _ := json.Marshal(k.Answers)
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO omr_answer_keys (id, assessment_id, template_id, answers,
		                             created_by)
		VALUES ($1,$2,$3,$4::jsonb,$5)
		ON CONFLICT (id) DO UPDATE SET
			assessment_id = EXCLUDED.assessment_id,
			template_id = EXCLUDED.template_id, answers = EXCLUDED.answers,
			updated_at = now()`,
		k.ID, k.AssessmentID, k.TemplateID, string(answers), k.CreatedBy)
	if err != nil {
		p.errLog("SaveOmrAnswerKey", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteOmrAnswerKey(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM omr_answer_keys WHERE id = $1`, id); err != nil {
		p.errLog("DeleteOmrAnswerKey", err)
		return err
	}
	return nil
}

const omrJobColumns = `id, assessment_id, answer_key_id, status, error,
	reading::text, corrections::text, grade::text, student_id, student_index,
	attempts, reviewed_by, reviewed_at, created_by, at, updated_at`

func scanOmrJob(scan func(...any) error) (domain.OmrJob, error) {
	var j domain.OmrJob
	var reading, corrections, grade string
	err := scan(&j.ID, &j.AssessmentID, &j.AnswerKeyID, &j.Status, &j.Error,
		&reading, &corrections, &grade, &j.StudentID, &j.StudentIndex,
		&j.Attempts, &j.ReviewedBy, &j.ReviewedAt, &j.CreatedBy, &j.At,
		&j.UpdatedAt)
	if err != nil {
		return domain.OmrJob{}, err
	}
	if reading != "" {
		_ = json.Unmarshal([]byte(reading), &j.Reading)
	}
	if j.Reading.Answers == nil {
		j.Reading.Answers = map[string]string{}
	}
	if corrections != "" {
		_ = json.Unmarshal([]byte(corrections), &j.Corrections)
	}
	if grade != "" {
		_ = json.Unmarshal([]byte(grade), &j.Grade)
	}
	return j, nil
}

func (p *Postgres) OmrJobs() []domain.OmrJob {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+omrJobColumns+` FROM omr_jobs ORDER BY at DESC, id DESC`)
	if err != nil {
		p.errLog("OmrJobs", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.OmrJob, 0)
	for rows.Next() {
		j, err := scanOmrJob(rows.Scan)
		if err != nil {
			p.errLog("OmrJobs scan", err)
			continue
		}
		out = append(out, j)
	}
	return out
}

func (p *Postgres) OmrJobByID(id string) (domain.OmrJob, bool) {
	j, err := scanOmrJob(p.db.QueryRowContext(contextTODO(),
		`SELECT `+omrJobColumns+` FROM omr_jobs WHERE id = $1`, id).Scan)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("OmrJobByID", err)
		}
		return domain.OmrJob{}, false
	}
	return j, true
}

func (p *Postgres) OmrJobsForAssessment(assessmentID string) []domain.OmrJob {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+omrJobColumns+` FROM omr_jobs
		 WHERE assessment_id = $1 ORDER BY at DESC, id DESC`, assessmentID)
	if err != nil {
		p.errLog("OmrJobsForAssessment", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.OmrJob, 0)
	for rows.Next() {
		j, err := scanOmrJob(rows.Scan)
		if err != nil {
			p.errLog("OmrJobsForAssessment scan", err)
			continue
		}
		out = append(out, j)
	}
	return out
}

func (p *Postgres) SaveOmrJob(j domain.OmrJob) error {
	if j.Reading.Answers == nil {
		j.Reading.Answers = map[string]string{}
	}
	reading, _ := json.Marshal(j.Reading)
	corrections, _ := json.Marshal(j.Corrections)
	grade, _ := json.Marshal(j.Grade)
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO omr_jobs (id, assessment_id, answer_key_id, status, error,
		                      reading, corrections, grade, student_id,
		                      student_index, attempts, reviewed_by, reviewed_at,
		                      created_by, at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8::jsonb,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (id) DO UPDATE SET
			answer_key_id = EXCLUDED.answer_key_id, status = EXCLUDED.status,
			error = EXCLUDED.error, reading = EXCLUDED.reading,
			corrections = EXCLUDED.corrections, grade = EXCLUDED.grade,
			student_id = EXCLUDED.student_id,
			student_index = EXCLUDED.student_index,
			attempts = EXCLUDED.attempts, reviewed_by = EXCLUDED.reviewed_by,
			reviewed_at = EXCLUDED.reviewed_at,
			updated_at = EXCLUDED.updated_at`,
		j.ID, j.AssessmentID, j.AnswerKeyID, j.Status, j.Error, string(reading),
		string(corrections), string(grade), j.StudentID, j.StudentIndex,
		j.Attempts, j.ReviewedBy, j.ReviewedAt, j.CreatedBy, j.At, j.UpdatedAt)
	if err != nil {
		p.errLog("SaveOmrJob", err)
		return err
	}
	return nil
}

const omrScoreColumns = `id, assessment_id, student_id, score, source,
	job_id, recorded_by, at`

func scanOmrScore(scan func(...any) error) (domain.OmrScore, error) {
	var s domain.OmrScore
	err := scan(&s.ID, &s.AssessmentID, &s.StudentID, &s.Score, &s.Source,
		&s.JobID, &s.RecordedBy, &s.At)
	return s, err
}

func (p *Postgres) OmrScores() []domain.OmrScore {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+omrScoreColumns+` FROM omr_scores ORDER BY at DESC, id DESC`)
	if err != nil {
		p.errLog("OmrScores", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.OmrScore, 0)
	for rows.Next() {
		s, err := scanOmrScore(rows.Scan)
		if err != nil {
			p.errLog("OmrScores scan", err)
			continue
		}
		out = append(out, s)
	}
	return out
}

func (p *Postgres) OmrScoresForAssessment(assessmentID string) []domain.OmrScore {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+omrScoreColumns+` FROM omr_scores
		 WHERE assessment_id = $1 ORDER BY at DESC, id DESC`, assessmentID)
	if err != nil {
		p.errLog("OmrScoresForAssessment", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.OmrScore, 0)
	for rows.Next() {
		s, err := scanOmrScore(rows.Scan)
		if err != nil {
			p.errLog("OmrScoresForAssessment scan", err)
			continue
		}
		out = append(out, s)
	}
	return out
}

// SaveOmrScore keeps one current mark per pupil per assessment. A re-mark
// replaces the row (same assessment and pupil) rather than adding a second
// "latest" answer, and the audit chain records what changed.
func (p *Postgres) SaveOmrScore(s domain.OmrScore) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO omr_scores (id, assessment_id, student_id, score, source,
		                        job_id, recorded_by, at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (assessment_id, student_id) DO UPDATE SET
			id = EXCLUDED.id, score = EXCLUDED.score, source = EXCLUDED.source,
			job_id = EXCLUDED.job_id, recorded_by = EXCLUDED.recorded_by,
			at = EXCLUDED.at`,
		s.ID, s.AssessmentID, s.StudentID, s.Score, s.Source, s.JobID,
		s.RecordedBy, s.At)
	if err != nil {
		p.errLog("SaveOmrScore", err)
		return err
	}
	return nil
}

// --- Compliance reports (parity Phase 6e) ----------------------------------

const complianceReportColumns = `id, report_type, status, parameters::text,
	report_columns::text, data_rows::text, summary::text, generated_by,
	generated_at, error`

func scanComplianceReport(scan func(...any) error) (domain.ComplianceReport, error) {
	var r domain.ComplianceReport
	var params, columns, rows, summary string
	err := scan(&r.ID, &r.ReportType, &r.Status, &params, &columns, &rows,
		&summary, &r.GeneratedBy, &r.GeneratedAt, &r.Error)
	if err != nil {
		return domain.ComplianceReport{}, err
	}
	if params != "" {
		_ = json.Unmarshal([]byte(params), &r.Parameters)
	}
	if columns != "" {
		_ = json.Unmarshal([]byte(columns), &r.Columns)
	}
	if rows != "" {
		_ = json.Unmarshal([]byte(rows), &r.Rows)
	}
	if summary != "" {
		_ = json.Unmarshal([]byte(summary), &r.Summary)
	}
	if r.Rows == nil {
		r.Rows = []map[string]any{}
	}
	if r.Columns == nil {
		r.Columns = []string{}
	}
	return r, nil
}

func (p *Postgres) ComplianceReports() []domain.ComplianceReport {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+complianceReportColumns+` FROM compliance_reports
		 ORDER BY generated_at DESC, id DESC`)
	if err != nil {
		p.errLog("ComplianceReports", err)
		return nil
	}
	defer rows.Close()
	out := make([]domain.ComplianceReport, 0)
	for rows.Next() {
		r, err := scanComplianceReport(rows.Scan)
		if err != nil {
			p.errLog("ComplianceReports scan", err)
			continue
		}
		out = append(out, r)
	}
	return out
}

func (p *Postgres) ComplianceReportByID(id string) (domain.ComplianceReport, bool) {
	r, err := scanComplianceReport(p.db.QueryRowContext(contextTODO(),
		`SELECT `+complianceReportColumns+` FROM compliance_reports WHERE id = $1`,
		id).Scan)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("ComplianceReportByID", err)
		}
		return domain.ComplianceReport{}, false
	}
	return r, true
}

func (p *Postgres) SaveComplianceReport(r domain.ComplianceReport) error {
	params, _ := json.Marshal(r.Parameters)
	columns, _ := json.Marshal(r.Columns)
	rows, _ := json.Marshal(r.Rows)
	summary, _ := json.Marshal(r.Summary)
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO compliance_reports (id, report_type, status, parameters,
		                                report_columns, data_rows, summary,
		                                generated_by, generated_at, error)
		VALUES ($1,$2,$3,$4::jsonb,$5::jsonb,$6::jsonb,$7::jsonb,$8,$9,$10)
		ON CONFLICT (id) DO UPDATE SET
			report_type = EXCLUDED.report_type, status = EXCLUDED.status,
			parameters = EXCLUDED.parameters,
			report_columns = EXCLUDED.report_columns,
			data_rows = EXCLUDED.data_rows,
			summary = EXCLUDED.summary, generated_by = EXCLUDED.generated_by,
			generated_at = EXCLUDED.generated_at, error = EXCLUDED.error`,
		r.ID, r.ReportType, r.Status, string(params), string(columns),
		string(rows), string(summary), r.GeneratedBy, r.GeneratedAt, r.Error)
	if err != nil {
		p.errLog("SaveComplianceReport", err)
		return err
	}
	return nil
}

// --- Records, report cards & transcripts (parity Phase 3) -----------------

func (p *Postgres) Transcripts() []domain.Transcript {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, student_id, student_name, class_id, year, status,
		       COALESCE(reason,''), snapshot::text, generated_by, generated_at::text,
		       COALESCE(revoked_by,''), COALESCE(revoked_at::text,'')
		FROM transcripts ORDER BY generated_at DESC, id`)
	if err != nil {
		p.errLog("Transcripts", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Transcript
	for rows.Next() {
		var t domain.Transcript
		var snapshot string
		if err := rows.Scan(&t.ID, &t.StudentID, &t.StudentName, &t.ClassID,
			&t.Year, &t.Status, &t.Reason, &snapshot, &t.GeneratedBy,
			&t.GeneratedAt, &t.RevokedBy, &t.RevokedAt); err != nil {
			p.errLog("Transcripts scan", err)
			continue
		}
		t.Snapshot = json.RawMessage(snapshot)
		out = append(out, t)
	}
	return out
}

func (p *Postgres) TranscriptByID(id string) (domain.Transcript, bool) {
	var t domain.Transcript
	var snapshot string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, student_id, student_name, class_id, year, status,
		       COALESCE(reason,''), snapshot::text, generated_by, generated_at::text,
		       COALESCE(revoked_by,''), COALESCE(revoked_at::text,'')
		FROM transcripts WHERE id = $1`, id).
		Scan(&t.ID, &t.StudentID, &t.StudentName, &t.ClassID, &t.Year, &t.Status,
			&t.Reason, &snapshot, &t.GeneratedBy, &t.GeneratedAt, &t.RevokedBy, &t.RevokedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("TranscriptByID", err)
		}
		return domain.Transcript{}, false
	}
	t.Snapshot = json.RawMessage(snapshot)
	return t, true
}

func (p *Postgres) SaveTranscript(t domain.Transcript) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO transcripts (id, student_id, student_name, class_id, year, status,
		                         reason, snapshot, generated_by, generated_at, revoked_by, revoked_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,
		        COALESCE(NULLIF($10,'')::timestamptz, now()),$11,$12)
		ON CONFLICT (id) DO UPDATE SET
			status = EXCLUDED.status, reason = EXCLUDED.reason,
			revoked_by = EXCLUDED.revoked_by, revoked_at = EXCLUDED.revoked_at`,
		t.ID, t.StudentID, t.StudentName, t.ClassID, t.Year, t.Status,
		nullStr(t.Reason), string(t.Snapshot), t.GeneratedBy, nullStr(t.GeneratedAt),
		nullStr(t.RevokedBy), nullStr(t.RevokedAt))
	if err != nil {
		p.errLog("SaveTranscript", err)
		return err
	}
	return nil
}

func (p *Postgres) TranscriptBatches() []domain.TranscriptBatch {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, class_id, term, transcript_ids::text, count, created_by, created_at::text
		FROM transcript_batches ORDER BY created_at DESC, id`)
	if err != nil {
		p.errLog("TranscriptBatches", err)
		return nil
	}
	defer rows.Close()
	var out []domain.TranscriptBatch
	for rows.Next() {
		var b domain.TranscriptBatch
		var ids string
		if err := rows.Scan(&b.ID, &b.ClassID, &b.Term, &ids, &b.Count,
			&b.CreatedBy, &b.CreatedAt); err != nil {
			p.errLog("TranscriptBatches scan", err)
			continue
		}
		_ = json.Unmarshal([]byte(ids), &b.TranscriptIDs)
		out = append(out, b)
	}
	return out
}

func (p *Postgres) TranscriptBatchByID(id string) (domain.TranscriptBatch, bool) {
	var b domain.TranscriptBatch
	var ids string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, class_id, term, transcript_ids::text, count, created_by, created_at::text
		FROM transcript_batches WHERE id = $1`, id).
		Scan(&b.ID, &b.ClassID, &b.Term, &ids, &b.Count, &b.CreatedBy, &b.CreatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("TranscriptBatchByID", err)
		}
		return domain.TranscriptBatch{}, false
	}
	_ = json.Unmarshal([]byte(ids), &b.TranscriptIDs)
	return b, true
}

func (p *Postgres) SaveTranscriptBatch(b domain.TranscriptBatch) error {
	ids, err := json.Marshal(b.TranscriptIDs)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(contextTODO(), `
		INSERT INTO transcript_batches (id, class_id, term, transcript_ids, count, created_by, created_at)
		VALUES ($1,$2,$3,$4::jsonb,$5,$6,
		        COALESCE(NULLIF($7,'')::timestamptz, now()))
		ON CONFLICT (id) DO UPDATE SET
			transcript_ids = EXCLUDED.transcript_ids, count = EXCLUDED.count`,
		b.ID, b.ClassID, b.Term, string(ids), b.Count, b.CreatedBy, nullStr(b.CreatedAt))
	if err != nil {
		p.errLog("SaveTranscriptBatch", err)
		return err
	}
	return nil
}

func (p *Postgres) PublishedReportCards() []domain.PublishedReportCard {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, student_id, student_name, class_id, term, year, version,
		       template_id, snapshot::text, published_by, published_at::text
		FROM published_report_cards ORDER BY published_at DESC, id`)
	if err != nil {
		p.errLog("PublishedReportCards", err)
		return nil
	}
	defer rows.Close()
	var out []domain.PublishedReportCard
	for rows.Next() {
		var r domain.PublishedReportCard
		var snapshot string
		if err := rows.Scan(&r.ID, &r.StudentID, &r.StudentName, &r.ClassID,
			&r.Term, &r.Year, &r.Version, &r.TemplateID, &snapshot,
			&r.PublishedBy, &r.PublishedAt); err != nil {
			p.errLog("PublishedReportCards scan", err)
			continue
		}
		r.Snapshot = json.RawMessage(snapshot)
		out = append(out, r)
	}
	return out
}

func (p *Postgres) PublishedReportCardByID(id string) (domain.PublishedReportCard, bool) {
	var r domain.PublishedReportCard
	var snapshot string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, student_id, student_name, class_id, term, year, version,
		       template_id, snapshot::text, published_by, published_at::text
		FROM published_report_cards WHERE id = $1`, id).
		Scan(&r.ID, &r.StudentID, &r.StudentName, &r.ClassID, &r.Term, &r.Year,
			&r.Version, &r.TemplateID, &snapshot, &r.PublishedBy, &r.PublishedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("PublishedReportCardByID", err)
		}
		return domain.PublishedReportCard{}, false
	}
	r.Snapshot = json.RawMessage(snapshot)
	return r, true
}

func (p *Postgres) SavePublishedReportCard(r domain.PublishedReportCard) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO published_report_cards (id, student_id, student_name, class_id, term,
		                                    year, version, template_id, snapshot,
		                                    published_by, published_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10,
		        COALESCE(NULLIF($11,'')::timestamptz, now()))
		ON CONFLICT (id) DO NOTHING`,
		r.ID, r.StudentID, r.StudentName, r.ClassID, r.Term, r.Year, r.Version,
		r.TemplateID, string(r.Snapshot), r.PublishedBy, nullStr(r.PublishedAt))
	if err != nil {
		p.errLog("SavePublishedReportCard", err)
		return err
	}
	return nil
}

func (p *Postgres) ReportCardTemplates() []domain.ReportCardTemplate {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, layout, config::text, active, created_at::text, updated_at::text
		FROM report_card_templates ORDER BY active DESC, name, id`)
	if err != nil {
		p.errLog("ReportCardTemplates", err)
		return nil
	}
	defer rows.Close()
	var out []domain.ReportCardTemplate
	for rows.Next() {
		var t domain.ReportCardTemplate
		var config string
		if err := rows.Scan(&t.ID, &t.Name, &t.Layout, &config, &t.Active,
			&t.CreatedAt, &t.UpdatedAt); err != nil {
			p.errLog("ReportCardTemplates scan", err)
			continue
		}
		t.Config = json.RawMessage(config)
		out = append(out, t)
	}
	return out
}

func (p *Postgres) ReportCardTemplateByID(id string) (domain.ReportCardTemplate, bool) {
	var t domain.ReportCardTemplate
	var config string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, layout, config::text, active, created_at::text, updated_at::text
		FROM report_card_templates WHERE id = $1`, id).
		Scan(&t.ID, &t.Name, &t.Layout, &config, &t.Active, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("ReportCardTemplateByID", err)
		}
		return domain.ReportCardTemplate{}, false
	}
	t.Config = json.RawMessage(config)
	return t, true
}

func (p *Postgres) SaveReportCardTemplate(t domain.ReportCardTemplate) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO report_card_templates (id, name, layout, config, active)
		VALUES ($1,$2,$3,$4::jsonb,$5)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, layout = EXCLUDED.layout,
			config = EXCLUDED.config, active = EXCLUDED.active, updated_at = now()`,
		t.ID, t.Name, t.Layout, string(t.Config), t.Active)
	if err != nil {
		p.errLog("SaveReportCardTemplate", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteReportCardTemplate(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM report_card_templates WHERE id = $1`, id); err != nil {
		p.errLog("DeleteReportCardTemplate", err)
		return err
	}
	return nil
}

func (p *Postgres) ReportCardRemarks() []domain.ReportCardRemark {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, text, subject_id, term, level, tags::text,
		       author_id, author_name, created_at::text, updated_at::text
		FROM report_card_remarks ORDER BY created_at DESC, id`)
	if err != nil {
		p.errLog("ReportCardRemarks", err)
		return nil
	}
	defer rows.Close()
	var out []domain.ReportCardRemark
	for rows.Next() {
		var r domain.ReportCardRemark
		var tags string
		if err := rows.Scan(&r.ID, &r.Text, &r.SubjectID, &r.Term, &r.Level,
			&tags, &r.AuthorID, &r.AuthorName, &r.CreatedAt, &r.UpdatedAt); err != nil {
			p.errLog("ReportCardRemarks scan", err)
			continue
		}
		_ = json.Unmarshal([]byte(tags), &r.Tags)
		out = append(out, r)
	}
	return out
}

func (p *Postgres) ReportCardRemarkByID(id string) (domain.ReportCardRemark, bool) {
	var r domain.ReportCardRemark
	var tags string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, text, subject_id, term, level, tags::text,
		       author_id, author_name, created_at::text, updated_at::text
		FROM report_card_remarks WHERE id = $1`, id).
		Scan(&r.ID, &r.Text, &r.SubjectID, &r.Term, &r.Level, &tags,
			&r.AuthorID, &r.AuthorName, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("ReportCardRemarkByID", err)
		}
		return domain.ReportCardRemark{}, false
	}
	_ = json.Unmarshal([]byte(tags), &r.Tags)
	return r, true
}

func (p *Postgres) SaveReportCardRemark(r domain.ReportCardRemark) error {
	tags, err := json.Marshal(r.Tags)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(contextTODO(), `
		INSERT INTO report_card_remarks (id, text, subject_id, term, level, tags,
		                                 author_id, author_name)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8)
		ON CONFLICT (id) DO UPDATE SET
			text = EXCLUDED.text, subject_id = EXCLUDED.subject_id,
			term = EXCLUDED.term, level = EXCLUDED.level, tags = EXCLUDED.tags,
			updated_at = now()`,
		r.ID, r.Text, r.SubjectID, r.Term, r.Level, string(tags), r.AuthorID, r.AuthorName)
	if err != nil {
		p.errLog("SaveReportCardRemark", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteReportCardRemark(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM report_card_remarks WHERE id = $1`, id); err != nil {
		p.errLog("DeleteReportCardRemark", err)
		return err
	}
	return nil
}

// --- Analytics (parity Phase 4) -------------------------------------------

func (p *Postgres) ScoringProfiles() []domain.ScoringProfile {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, description, class_names::text, components::text,
		       active, created_by, created_at::text, updated_at::text,
		       last_edited_by
		FROM scoring_profiles ORDER BY active DESC, name`)
	if err != nil {
		p.errLog("ScoringProfiles", err)
		return nil
	}
	defer rows.Close()
	var out []domain.ScoringProfile
	for rows.Next() {
		var sp domain.ScoringProfile
		var classes, components string
		if err := rows.Scan(&sp.ID, &sp.Name, &sp.Description, &classes,
			&components, &sp.Active, &sp.CreatedBy, &sp.CreatedAt,
			&sp.UpdatedAt, &sp.LastEditedBy); err != nil {
			p.errLog("ScoringProfiles scan", err)
			continue
		}
		_ = json.Unmarshal([]byte(classes), &sp.ClassNames)
		_ = json.Unmarshal([]byte(components), &sp.Components)
		out = append(out, sp)
	}
	return out
}

func (p *Postgres) ScoringProfileByID(id string) (domain.ScoringProfile, bool) {
	var sp domain.ScoringProfile
	var classes, components string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, description, class_names::text, components::text,
		       active, created_by, created_at::text, updated_at::text,
		       last_edited_by
		FROM scoring_profiles WHERE id = $1`, id).
		Scan(&sp.ID, &sp.Name, &sp.Description, &classes, &components,
			&sp.Active, &sp.CreatedBy, &sp.CreatedAt, &sp.UpdatedAt,
			&sp.LastEditedBy)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("ScoringProfileByID", err)
		}
		return domain.ScoringProfile{}, false
	}
	_ = json.Unmarshal([]byte(classes), &sp.ClassNames)
	_ = json.Unmarshal([]byte(components), &sp.Components)
	return sp, true
}

func (p *Postgres) SaveScoringProfile(sp domain.ScoringProfile) error {
	classes, err := json.Marshal(sp.ClassNames)
	if err != nil {
		return err
	}
	components, err := json.Marshal(sp.Components)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(contextTODO(), `
		INSERT INTO scoring_profiles (id, name, description, class_names,
		                              components, active, created_by,
		                              last_edited_by)
		VALUES ($1,$2,$3,$4::jsonb,$5::jsonb,$6,$7,$8)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, description = EXCLUDED.description,
			class_names = EXCLUDED.class_names, components = EXCLUDED.components,
			active = EXCLUDED.active, last_edited_by = EXCLUDED.last_edited_by,
			updated_at = now()`,
		sp.ID, sp.Name, sp.Description, string(classes), string(components),
		sp.Active, sp.CreatedBy, sp.LastEditedBy)
	if err != nil {
		p.errLog("SaveScoringProfile", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteScoringProfile(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM scoring_profiles WHERE id = $1`, id); err != nil {
		p.errLog("DeleteScoringProfile", err)
		return err
	}
	return nil
}

func (p *Postgres) ScoringProfileLinks() []domain.ScoringProfileLink {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, profile_id, department_id, academic_year_id, created_at::text
		FROM scoring_profile_links ORDER BY id`)
	if err != nil {
		p.errLog("ScoringProfileLinks", err)
		return nil
	}
	defer rows.Close()
	var out []domain.ScoringProfileLink
	for rows.Next() {
		var l domain.ScoringProfileLink
		if err := rows.Scan(&l.ID, &l.ProfileID, &l.DepartmentID,
			&l.AcademicYearID, &l.CreatedAt); err != nil {
			p.errLog("ScoringProfileLinks scan", err)
			continue
		}
		out = append(out, l)
	}
	return out
}

func (p *Postgres) ScoringProfileLinkByID(id string) (domain.ScoringProfileLink, bool) {
	var l domain.ScoringProfileLink
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, profile_id, department_id, academic_year_id, created_at::text
		FROM scoring_profile_links WHERE id = $1`, id).
		Scan(&l.ID, &l.ProfileID, &l.DepartmentID, &l.AcademicYearID, &l.CreatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("ScoringProfileLinkByID", err)
		}
		return domain.ScoringProfileLink{}, false
	}
	return l, true
}

func (p *Postgres) SaveScoringProfileLink(l domain.ScoringProfileLink) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO scoring_profile_links (id, profile_id, department_id,
		                                   academic_year_id)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (id) DO UPDATE SET
			profile_id = EXCLUDED.profile_id,
			department_id = EXCLUDED.department_id,
			academic_year_id = EXCLUDED.academic_year_id`,
		l.ID, l.ProfileID, l.DepartmentID, l.AcademicYearID)
	if err != nil {
		p.errLog("SaveScoringProfileLink", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteScoringProfileLink(id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM scoring_profile_links WHERE id = $1`, id); err != nil {
		p.errLog("DeleteScoringProfileLink", err)
		return err
	}
	return nil
}

// --- Notifications & platform (Phase 5) ---

func (p *Postgres) PushSubscriptions(ownerID string) []domain.PushSubscription {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, owner_id, endpoint, p256dh, auth, user_agent, platform,
		       created_at::text, updated_at::text
		FROM push_subscriptions WHERE owner_id = $1
		ORDER BY updated_at DESC, id`, ownerID)
	if err != nil {
		p.errLog("PushSubscriptions", err)
		return nil
	}
	defer rows.Close()
	var out []domain.PushSubscription
	for rows.Next() {
		var s domain.PushSubscription
		if err := rows.Scan(&s.ID, &s.OwnerID, &s.Endpoint, &s.P256DH, &s.Auth,
			&s.UserAgent, &s.Platform, &s.CreatedAt, &s.UpdatedAt); err != nil {
			p.errLog("PushSubscriptions scan", err)
			continue
		}
		out = append(out, s)
	}
	return out
}

func (p *Postgres) PushSubscriptionByID(ownerID, id string) (domain.PushSubscription, bool) {
	var s domain.PushSubscription
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, owner_id, endpoint, p256dh, auth, user_agent, platform,
		       created_at::text, updated_at::text
		FROM push_subscriptions WHERE owner_id = $1 AND id = $2`, ownerID, id).
		Scan(&s.ID, &s.OwnerID, &s.Endpoint, &s.P256DH, &s.Auth, &s.UserAgent,
			&s.Platform, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("PushSubscriptionByID", err)
		}
		return domain.PushSubscription{}, false
	}
	return s, true
}

func (p *Postgres) SavePushSubscription(s domain.PushSubscription) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO push_subscriptions (id, owner_id, endpoint, p256dh, auth,
		                                user_agent, platform)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (id) DO UPDATE SET
			owner_id = EXCLUDED.owner_id, endpoint = EXCLUDED.endpoint,
			p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth,
			user_agent = EXCLUDED.user_agent, platform = EXCLUDED.platform,
			updated_at = now()`,
		s.ID, s.OwnerID, s.Endpoint, s.P256DH, s.Auth, s.UserAgent,
		firstNonEmpty(s.Platform, "web"))
	if err != nil {
		p.errLog("SavePushSubscription", err)
		return err
	}
	return nil
}

func (p *Postgres) DeletePushSubscription(ownerID, id string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`DELETE FROM push_subscriptions WHERE owner_id = $1 AND id = $2`,
		ownerID, id); err != nil {
		p.errLog("DeletePushSubscription", err)
		return err
	}
	return nil
}

func (p *Postgres) NotificationPreferences(userID string) (domain.NotificationPreferences, bool) {
	var prefs domain.NotificationPreferences
	var kinds string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT user_id, in_app, push, email, sms, kinds::text, updated_at::text
		FROM notification_preferences WHERE user_id = $1`, userID).
		Scan(&prefs.UserID, &prefs.InApp, &prefs.Push, &prefs.Email, &prefs.SMS,
			&kinds, &prefs.UpdatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("NotificationPreferences", err)
		}
		return domain.NotificationPreferences{}, false
	}
	_ = json.Unmarshal([]byte(kinds), &prefs.Kinds)
	return prefs, true
}

func (p *Postgres) SaveNotificationPreferences(prefs domain.NotificationPreferences) error {
	kinds, err := json.Marshal(prefs.Kinds)
	if err != nil {
		return err
	}
	if len(prefs.Kinds) == 0 {
		kinds = []byte("{}")
	}
	_, err = p.db.ExecContext(contextTODO(), `
		INSERT INTO notification_preferences (user_id, in_app, push, email, sms, kinds)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb)
		ON CONFLICT (user_id) DO UPDATE SET
			in_app = EXCLUDED.in_app, push = EXCLUDED.push,
			email = EXCLUDED.email, sms = EXCLUDED.sms,
			kinds = EXCLUDED.kinds, updated_at = now()`,
		prefs.UserID, prefs.InApp, prefs.Push, prefs.Email, prefs.SMS, string(kinds))
	if err != nil {
		p.errLog("SaveNotificationPreferences", err)
		return err
	}
	return nil
}

func (p *Postgres) SMSCreditEntries() []domain.SMSCreditEntry {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, delta, reason, actor, ref, at
		FROM sms_credit_entries ORDER BY at, id`)
	if err != nil {
		p.errLog("SMSCreditEntries", err)
		return nil
	}
	defer rows.Close()
	var out []domain.SMSCreditEntry
	for rows.Next() {
		var e domain.SMSCreditEntry
		if err := rows.Scan(&e.ID, &e.Delta, &e.Reason, &e.Actor, &e.Ref, &e.At); err != nil {
			p.errLog("SMSCreditEntries scan", err)
			continue
		}
		out = append(out, e)
	}
	return out
}

func (p *Postgres) AddSMSCreditEntry(e domain.SMSCreditEntry) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO sms_credit_entries (id, delta, reason, actor, ref, at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO NOTHING`,
		e.ID, e.Delta, e.Reason, e.Actor, e.Ref, e.At)
	if err != nil {
		p.errLog("AddSMSCreditEntry", err)
		return err
	}
	return nil
}

const assignmentColumns = `id, user_id, class_id, subject_id, COALESCE(academic_year_id,''),
	COALESCE(term,''), COALESCE(is_main_teacher,FALSE)`

func scanAssignment(row interface{ Scan(...any) error }) (domain.StaffAssignment, error) {
	var a domain.StaffAssignment
	err := row.Scan(&a.ID, &a.UserID, &a.ClassID, &a.SubjectID, &a.AcademicYearID, &a.Term, &a.IsMainTeacher)
	return a, err
}

func (p *Postgres) StaffAssignments() []domain.StaffAssignment {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+assignmentColumns+` FROM staff_assignments ORDER BY class_id, subject_id, user_id`)
	if err != nil {
		p.errLog("StaffAssignments", err)
		return nil
	}
	defer rows.Close()
	var out []domain.StaffAssignment
	for rows.Next() {
		a, err := scanAssignment(rows)
		if err != nil {
			p.errLog("StaffAssignments scan", err)
			continue
		}
		out = append(out, a)
	}
	return out
}

func (p *Postgres) StaffAssignmentByID(id string) (domain.StaffAssignment, bool) {
	row := p.db.QueryRowContext(contextTODO(),
		`SELECT `+assignmentColumns+` FROM staff_assignments WHERE id = $1`, id)
	a, err := scanAssignment(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("StaffAssignmentByID", err)
		}
		return domain.StaffAssignment{}, false
	}
	return a, true
}

func (p *Postgres) StaffAssignmentsForUser(userID string) []domain.StaffAssignment {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+assignmentColumns+` FROM staff_assignments WHERE user_id = $1 ORDER BY class_id, subject_id`, userID)
	if err != nil {
		p.errLog("StaffAssignmentsForUser", err)
		return nil
	}
	defer rows.Close()
	var out []domain.StaffAssignment
	for rows.Next() {
		a, err := scanAssignment(rows)
		if err != nil {
			p.errLog("StaffAssignmentsForUser scan", err)
			continue
		}
		out = append(out, a)
	}
	return out
}

func (p *Postgres) SaveStaffAssignment(a domain.StaffAssignment) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO staff_assignments (id, user_id, class_id, subject_id, academic_year_id, term,
			is_main_teacher, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now(), now())
		ON CONFLICT (id) DO UPDATE SET
			user_id = EXCLUDED.user_id, class_id = EXCLUDED.class_id,
			subject_id = EXCLUDED.subject_id, academic_year_id = EXCLUDED.academic_year_id,
			term = EXCLUDED.term, is_main_teacher = EXCLUDED.is_main_teacher,
			updated_at = now()`,
		a.ID, a.UserID, a.ClassID, a.SubjectID, a.AcademicYearID, a.Term, a.IsMainTeacher)
	if err != nil {
		p.errLog("SaveStaffAssignment", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteStaffAssignment(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM staff_assignments WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteStaffAssignment", err)
		return err
	}
	return nil
}

const guardianLinkColumns = `id, parent_user_id, student_id, COALESCE(relation,''), COALESCE(note,''),
	status, COALESCE(student_found,FALSE), COALESCE(decided_by,''), COALESCE(decided_at,''),
	created_at::text`

func scanGuardianLink(row interface{ Scan(...any) error }) (domain.GuardianLinkRequest, error) {
	var r domain.GuardianLinkRequest
	err := row.Scan(&r.ID, &r.ParentUserID, &r.StudentID, &r.Relation, &r.Note,
		&r.Status, &r.StudentFound, &r.DecidedBy, &r.DecidedAt, &r.CreatedAt)
	return r, err
}

func (p *Postgres) GuardianLinkRequests() []domain.GuardianLinkRequest {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+guardianLinkColumns+` FROM guardian_link_requests ORDER BY created_at DESC, id`)
	if err != nil {
		p.errLog("GuardianLinkRequests", err)
		return nil
	}
	defer rows.Close()
	var out []domain.GuardianLinkRequest
	for rows.Next() {
		r, err := scanGuardianLink(rows)
		if err != nil {
			p.errLog("GuardianLinkRequests scan", err)
			continue
		}
		out = append(out, r)
	}
	return out
}

func (p *Postgres) GuardianLinkRequestByID(id string) (domain.GuardianLinkRequest, bool) {
	row := p.db.QueryRowContext(contextTODO(),
		`SELECT `+guardianLinkColumns+` FROM guardian_link_requests WHERE id = $1`, id)
	r, err := scanGuardianLink(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("GuardianLinkRequestByID", err)
		}
		return domain.GuardianLinkRequest{}, false
	}
	return r, true
}

func (p *Postgres) SaveGuardianLinkRequest(r domain.GuardianLinkRequest) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO guardian_link_requests (id, parent_user_id, student_id, relation, note, status,
			student_found, decided_by, decided_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO UPDATE SET
			status = EXCLUDED.status, student_found = EXCLUDED.student_found,
			decided_by = EXCLUDED.decided_by, decided_at = EXCLUDED.decided_at`,
		r.ID, r.ParentUserID, r.StudentID, nullStr(r.Relation), nullStr(r.Note), r.Status,
		r.StudentFound, nullStr(r.DecidedBy), nullStr(r.DecidedAt))
	if err != nil {
		p.errLog("SaveGuardianLinkRequest", err)
		return err
	}
	return nil
}

// --- Classes ---

func (p *Postgres) Classes() []domain.ClassRoom {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT id, name, COALESCE(stream,''), COALESCE(teacher_id,'') FROM class_rooms ORDER BY id`)
	if err != nil {
		p.errLog("Classes", err)
		return nil
	}
	defer rows.Close()
	var out []domain.ClassRoom
	for rows.Next() {
		var c domain.ClassRoom
		if err := rows.Scan(&c.ID, &c.Name, &c.Stream, &c.TeacherID); err != nil {
			p.errLog("Classes scan", err)
			continue
		}
		out = append(out, c)
	}
	return out
}

func (p *Postgres) ClassByID(id string) (domain.ClassRoom, bool) {
	var c domain.ClassRoom
	row := p.db.QueryRowContext(contextTODO(),
		`SELECT id, name, COALESCE(stream,''), COALESCE(teacher_id,'') FROM class_rooms WHERE id = $1`, id)
	err := row.Scan(&c.ID, &c.Name, &c.Stream, &c.TeacherID)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("ClassByID", err)
		}
		return domain.ClassRoom{}, false
	}
	return c, true
}

func (p *Postgres) SaveClass(c domain.ClassRoom) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO class_rooms (id, name, stream, teacher_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, stream = EXCLUDED.stream, teacher_id = EXCLUDED.teacher_id`,
		c.ID, c.Name, nullStr(c.Stream), nullStr(c.TeacherID))
	if err != nil {
		p.errLog("SaveClass", err)
		return err
	}

	return nil
}

// --- Students (doc §10) ---

const studentColumns = `id, first_name, last_name, COALESCE(gender,''), COALESCE(date_of_birth::text,''),
	COALESCE(admission_date::text,''), COALESCE(admission_no,''), COALESCE(class_id,''),
	COALESCE(school_id,''), COALESCE(status,''), COALESCE(parent_user_id,''), COALESCE(health::text,''),
	COALESCE(photo_url,'')`

func scanStudent(row interface{ Scan(...any) error }) (domain.Student, error) {
	var s domain.Student
	var health string
	err := row.Scan(&s.ID, &s.FirstName, &s.LastName, &s.Gender, &s.DateOfBirth,
		&s.AdmissionDate, &s.AdmissionNo, &s.ClassID, &s.SchoolID, &s.Status, &s.ParentUserID, &health,
		&s.PhotoURL)
	if err == nil && health != "" {
		var h domain.StudentHealth
		if json.Unmarshal([]byte(health), &h) == nil {
			s.Health = &h
		}
	}
	return s, err
}

type contactRow struct {
	Kind   string
	Person domain.Person
}

func (p *Postgres) contactsForStudents(ctx context.Context) map[string][]contactRow {
	rows, err := p.db.QueryContext(ctx,
		`SELECT student_id, kind, name, COALESCE(phone,''), COALESCE(relation,'') FROM student_contacts ORDER BY id`)
	if err != nil {
		p.errLog("contactsForStudents", err)
		return nil
	}
	defer rows.Close()
	out := map[string][]contactRow{}
	for rows.Next() {
		var sid, kind, name, phone, rel string
		if err := rows.Scan(&sid, &kind, &name, &phone, &rel); err != nil {
			p.errLog("contactsForStudents scan", err)
			continue
		}
		out[sid] = append(out[sid], contactRow{Kind: kind, Person: domain.Person{Name: name, Phone: phone, Relation: rel}})
	}
	return out
}

// contactsForStudent is the single-student form of contactsForStudents.
// StudentByID used to resolve ONE student's contacts by reading the entire
// contact table, so every gate check-in paid to ship every other student's
// guardians back across the pool.
func (p *Postgres) contactsForStudent(ctx context.Context, studentID string) []contactRow {
	rows, err := p.db.QueryContext(ctx,
		`SELECT kind, name, COALESCE(phone,''), COALESCE(relation,'')
		 FROM student_contacts WHERE student_id = $1 ORDER BY id`, studentID)
	if err != nil {
		p.errLog("contactsForStudent", err)
		return nil
	}
	defer rows.Close()
	var out []contactRow
	for rows.Next() {
		var kind, name, phone, rel string
		if err := rows.Scan(&kind, &name, &phone, &rel); err != nil {
			p.errLog("contactsForStudent scan", err)
			continue
		}
		out = append(out, contactRow{Kind: kind, Person: domain.Person{Name: name, Phone: phone, Relation: rel}})
	}
	return out
}

func (p *Postgres) attachContacts(s *domain.Student, contacts []contactRow) {
	for _, c := range contacts {
		switch c.Kind {
		case "guardian":
			s.Guardians = append(s.Guardians, c.Person)
		case "emergency":
			s.EmergencyContacts = append(s.EmergencyContacts, c.Person)
		case "authorizedPickup":
			s.AuthorizedPickup = append(s.AuthorizedPickup, c.Person)
		}
	}
}

func (p *Postgres) Students() []domain.Student {
	rows, err := p.db.QueryContext(contextTODO(), `SELECT `+studentColumns+` FROM students ORDER BY id`)
	if err != nil {
		p.errLog("Students", err)
		return nil
	}
	defer rows.Close()
	contacts := p.contactsForStudents(contextTODO())
	var out []domain.Student
	for rows.Next() {
		s, err := scanStudent(rows)
		if err != nil {
			p.errLog("Students scan", err)
			continue
		}
		p.attachContacts(&s, contacts[s.ID])
		out = append(out, s)
	}
	return out
}

func (p *Postgres) StudentByID(id string) (domain.Student, bool) {
	row := p.db.QueryRowContext(contextTODO(), `SELECT `+studentColumns+` FROM students WHERE id = $1`, id)
	s, err := scanStudent(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("StudentByID", err)
		}
		return domain.Student{}, false
	}
	p.attachContacts(&s, p.contactsForStudent(contextTODO(), id))
	return s, true
}

func (p *Postgres) StudentsByParentUser(id string) []domain.Student {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+studentColumns+` FROM students WHERE parent_user_id = $1 ORDER BY id`, id)
	if err != nil {
		p.errLog("StudentsByParentUser", err)
		return nil
	}
	defer rows.Close()
	contacts := p.contactsForStudents(contextTODO())
	var out []domain.Student
	for rows.Next() {
		s, err := scanStudent(rows)
		if err != nil {
			p.errLog("StudentsByParentUser scan", err)
			continue
		}
		p.attachContacts(&s, contacts[s.ID])
		out = append(out, s)
	}
	return out
}

func (p *Postgres) SaveStudent(s domain.Student) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("SaveStudent begin", err)
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO students (id, first_name, last_name, gender, date_of_birth, admission_date,
			admission_no, class_id, school_id, status, parent_user_id, health, photo_url)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13)
		ON CONFLICT (id) DO UPDATE SET
			first_name = EXCLUDED.first_name, last_name = EXCLUDED.last_name, gender = EXCLUDED.gender,
			date_of_birth = EXCLUDED.date_of_birth, admission_date = EXCLUDED.admission_date,
			admission_no = EXCLUDED.admission_no, class_id = EXCLUDED.class_id,
			school_id = EXCLUDED.school_id, status = EXCLUDED.status, parent_user_id = EXCLUDED.parent_user_id,
			health = EXCLUDED.health, photo_url = EXCLUDED.photo_url`,
		s.ID, s.FirstName, s.LastName, nullStr(s.Gender), nullStr(s.DateOfBirth),
		nullStr(s.AdmissionDate), nullStr(s.AdmissionNo), nullStr(s.ClassID),
		nullStr(s.SchoolID), firstNonEmpty(s.Status, "active"), nullStr(s.ParentUserID), healthJSON(s.Health),
		nullStr(s.PhotoURL)); err != nil {
		p.errLog("SaveStudent", err)
		return err
	}
	if _, err := tx.ExecContext(contextTODO(), `DELETE FROM student_contacts WHERE student_id = $1`, s.ID); err != nil {
		p.errLog("SaveStudent contacts delete", err)
		return err
	}
	writeContacts := func(kind string, people []domain.Person) error {
		if len(people) == 0 {
			return nil
		}
		// One statement per contact kind instead of one round trip per person:
		// every student carries guardians, emergency contacts and authorized
		// pickups, so a student's contacts alone used to cost several round
		// trips against a remote pooler.
		if _, err := tx.ExecContext(contextTODO(), `
			INSERT INTO student_contacts (student_id, kind, name, phone, relation)
			SELECT $1, $2, v->>'name', NULLIF(v->>'phone',''), NULLIF(v->>'relation','')
			FROM jsonb_array_elements($3::jsonb) AS v`,
			s.ID, kind, toJSON(people)); err != nil {
			p.errLog("SaveStudent contact", err)
			return err
		}
		return nil
	}
	// Contacts ride the same transaction as the student row, so one failing
	// kind rolls all of it back rather than committing a student whose
	// guardians were silently dropped.
	for _, c := range []struct {
		kind   string
		people []domain.Person
	}{
		{"guardian", s.Guardians},
		{"emergency", s.EmergencyContacts},
		{"authorizedPickup", s.AuthorizedPickup},
	} {
		if err := writeContacts(c.kind, c.people); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SaveStudent commit", err)
		return err
	}

	return nil
}

// --- Attendance (doc §12) ---

const attendanceColumns = `id, student_id, COALESCE(class_id,''), date::text, status,
	COALESCE(to_char(check_in, 'HH24:MI'),''), COALESCE(to_char(check_out, 'HH24:MI'),''),
	COALESCE(old_status,''), COALESCE(reason,'')`

func scanAttendance(row interface{ Scan(...any) error }) (domain.AttendanceRecord, error) {
	var r domain.AttendanceRecord
	err := row.Scan(&r.ID, &r.StudentID, &r.ClassID, &r.Date, &r.Status,
		&r.CheckIn, &r.CheckOut, &r.OldStatus, &r.Reason)
	return r, err
}

func (p *Postgres) Attendance() []domain.AttendanceRecord {
	rows, err := p.db.QueryContext(contextTODO(), `SELECT `+attendanceColumns+` FROM attendance ORDER BY date, student_id`)
	if err != nil {
		p.errLog("Attendance", err)
		return nil
	}
	defer rows.Close()
	var out []domain.AttendanceRecord
	for rows.Next() {
		r, err := scanAttendance(rows)
		if err != nil {
			p.errLog("Attendance scan", err)
			continue
		}
		out = append(out, r)
	}
	return out
}

func (p *Postgres) AttendanceForClassDate(classID, date string) []domain.AttendanceRecord {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+attendanceColumns+` FROM attendance WHERE class_id = $1 AND date = $2 ORDER BY student_id`,
		classID, date)
	if err != nil {
		p.errLog("AttendanceForClassDate", err)
		return nil
	}
	defer rows.Close()
	var out []domain.AttendanceRecord
	for rows.Next() {
		r, err := scanAttendance(rows)
		if err != nil {
			p.errLog("AttendanceForClassDate scan", err)
			continue
		}
		out = append(out, r)
	}
	return out
}

// upsertAttendanceBatch writes every record with a single statement. Both
// attendance writers used to issue one round trip per record inside their
// transaction, so seeding a term cost one round trip per student/day (~150ms
// each against a remote pooler). The conflict clause is passed in because
// SaveAttendance must never overwrite a record recorded at runtime (DO NOTHING)
// while SaveDay replaces that class/date bucket (DO UPDATE).
func (p *Postgres) upsertAttendanceBatch(tx *sql.Tx, conflict string, records []domain.AttendanceRecord) error {
	if len(records) == 0 {
		return nil
	}
	// Field names match domain.AttendanceRecord's json tags. JSON extraction
	// yields text, so the DATE/TIME columns need casts the bound-parameter form
	// used to get from inference; the omitempty ones are wrapped in NULLIF so an
	// absent/empty value stays NULL rather than blowing up `''::time`.
	_, err := tx.ExecContext(contextTODO(), `
		INSERT INTO attendance (id, student_id, class_id, date, status, check_in, check_out, old_status, reason)
		SELECT v->>'id', v->>'studentId', v->>'classId', (v->>'date')::date, v->>'status',
		       NULLIF(v->>'checkIn','')::time, NULLIF(v->>'checkOut','')::time,
		       NULLIF(v->>'oldStatus',''), NULLIF(v->>'reason','')
		FROM jsonb_array_elements($1::jsonb) AS v
		`+conflict, toJSON(records))
	return err
}

// SaveAttendance merges records into the attendance log. It is the bootstrap
// path (the seed), so it must be idempotent and non-destructive: a student/day
// that already has a record is left exactly as it is, and no other attendance
// is ever deleted. This previously deleted every row whose id was not in the
// supplied set — and deleted the whole table for an empty set — so restarting
// the server with seed=true silently destroyed attendance recorded at runtime.
func (p *Postgres) SaveAttendance(records []domain.AttendanceRecord) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("SaveAttendance begin", err)
		return err
	}
	defer tx.Rollback()
	// No conflict target on purpose: bare DO NOTHING guards every unique
	// constraint (student_id+date and id), so an existing real record always
	// wins over the seeded one.
	if err := p.upsertAttendanceBatch(tx, `ON CONFLICT DO NOTHING`, records); err != nil {
		p.errLog("SaveAttendance insert", err)
		return err
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SaveAttendance commit", err)
		return err
	}

	return nil
}

// SaveDay replaces one class/date bucket.
func (p *Postgres) SaveDay(classID, date string, records []domain.AttendanceRecord) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("SaveDay begin", err)
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(contextTODO(),
		`DELETE FROM attendance WHERE class_id = $1 AND date = $2`, classID, date); err != nil {
		p.errLog("SaveDay delete", err)
		return err
	}
	// Abort — rolling back the delete above — if the batch fails, rather than
	// committing a day that was only partly rewritten.
	if err := p.upsertAttendanceBatch(tx, `
		ON CONFLICT (student_id, date) DO UPDATE SET
			id = EXCLUDED.id, class_id = EXCLUDED.class_id, status = EXCLUDED.status,
			check_in = EXCLUDED.check_in, check_out = EXCLUDED.check_out,
			old_status = EXCLUDED.old_status, reason = EXCLUDED.reason`, records); err != nil {
		p.errLog("SaveDay upsert", err)
		return err
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SaveDay commit", err)
		return err
	}

	return nil
}

// --- Gate (doc §13) ---

func (p *Postgres) GateEvents() []domain.GateEvent {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT id, student_id, type, to_char(time, 'HH24:MI'), date::text,
		        COALESCE(reporter,''), COALESCE(person,''), COALESCE(detail,'')
		 FROM gate_events ORDER BY date DESC, time DESC`)
	if err != nil {
		p.errLog("GateEvents", err)
		return nil
	}
	defer rows.Close()
	var out []domain.GateEvent
	for rows.Next() {
		var e domain.GateEvent
		if err := rows.Scan(&e.ID, &e.StudentID, &e.Type, &e.Time, &e.Date, &e.Reporter, &e.Person, &e.Detail); err != nil {
			p.errLog("GateEvents scan", err)
			continue
		}
		out = append(out, e)
	}
	return out
}

func (p *Postgres) GateForStudent(id string) []domain.GateEvent {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT id, student_id, type, to_char(time, 'HH24:MI'), date::text,
		        COALESCE(reporter,''), COALESCE(person,''), COALESCE(detail,'')
		 FROM gate_events WHERE student_id = $1 ORDER BY date DESC, time DESC`, id)
	if err != nil {
		p.errLog("GateForStudent", err)
		return nil
	}
	defer rows.Close()
	var out []domain.GateEvent
	for rows.Next() {
		var e domain.GateEvent
		if err := rows.Scan(&e.ID, &e.StudentID, &e.Type, &e.Time, &e.Date, &e.Reporter, &e.Person, &e.Detail); err != nil {
			p.errLog("GateForStudent scan", err)
			continue
		}
		out = append(out, e)
	}
	return out
}

func (p *Postgres) AddGateEvent(e domain.GateEvent) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO gate_events (id, student_id, type, time, date, reporter, person, detail)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO NOTHING`,
		e.ID, e.StudentID, e.Type, e.Time, e.Date, nullStr(e.Reporter), nullStr(e.Person), nullStr(e.Detail))
	if err != nil {
		p.errLog("AddGateEvent", err)
		return err
	}

	return nil
}

// --- Questions (doc §17) ---

const questionColumns = `id, type, subject_id, COALESCE(class_id,''), topic, difficulty,
	COALESCE(cognitive_level,''), marks::float8, stem, COALESCE(options::text,'[]'),
	COALESCE(correct_answer,''), COALESCE(explanation,''), COALESCE(marking_scheme,'')`

// questionDests returns the Scan destinations for questionColumns, preceded by
// any extra columns the caller selected before them. Splitting the field list
// out lets the batched reader scan assessment_id alongside the question without
// duplicating the column list — and therefore drifting from it.
func questionDests(q *domain.Question, opts *string, extra ...any) []any {
	return append(extra,
		&q.ID, &q.Type, &q.SubjectID, &q.ClassID, &q.Topic, &q.Difficulty,
		&q.CognitiveLevel, &q.Marks, &q.Stem, opts,
		&q.CorrectAnswer, &q.Explanation, &q.MarkingScheme)
}

// finishQuestion decodes the options column, which is stored as JSON text and
// may come back NULL when a question has no options at all.
func finishQuestion(q *domain.Question, opts string) {
	_ = json.Unmarshal([]byte(opts), &q.Options)
	if q.Options == nil {
		q.Options = []string{}
	}
}

func scanQuestion(row interface{ Scan(...any) error }) (domain.Question, error) {
	var q domain.Question
	var opts string
	if err := row.Scan(questionDests(&q, &opts)...); err != nil {
		return q, err
	}
	finishQuestion(&q, opts)
	return q, nil
}

func (p *Postgres) Questions() []domain.Question {
	rows, err := p.db.QueryContext(contextTODO(), `SELECT `+questionColumns+` FROM questions ORDER BY id`)
	if err != nil {
		p.errLog("Questions", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Question
	for rows.Next() {
		q, err := scanQuestion(rows)
		if err != nil {
			p.errLog("Questions scan", err)
			continue
		}
		out = append(out, q)
	}
	return out
}

func (p *Postgres) QuestionByID(id string) (domain.Question, bool) {
	row := p.db.QueryRowContext(contextTODO(), `SELECT `+questionColumns+` FROM questions WHERE id = $1`, id)
	q, err := scanQuestion(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("QuestionByID", err)
		}
		return domain.Question{}, false
	}
	return q, true
}

func (p *Postgres) SaveQuestion(q domain.Question) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO questions (id, type, subject_id, class_id, topic, difficulty, cognitive_level,
			marks, stem, options, correct_answer, explanation, marking_scheme)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13)
		ON CONFLICT (id) DO UPDATE SET
			type = EXCLUDED.type, subject_id = EXCLUDED.subject_id, class_id = EXCLUDED.class_id,
			topic = EXCLUDED.topic, difficulty = EXCLUDED.difficulty, cognitive_level = EXCLUDED.cognitive_level,
			marks = EXCLUDED.marks, stem = EXCLUDED.stem, options = EXCLUDED.options,
			correct_answer = EXCLUDED.correct_answer, explanation = EXCLUDED.explanation,
			marking_scheme = EXCLUDED.marking_scheme`,
		q.ID, q.Type, q.SubjectID, nullStr(q.ClassID), q.Topic, q.Difficulty,
		nullStr(q.CognitiveLevel), q.Marks, q.Stem, toJSON(q.Options),
		nullStr(q.CorrectAnswer), nullStr(q.Explanation), nullStr(q.MarkingScheme))
	if err != nil {
		p.errLog("SaveQuestion", err)
		return err
	}

	return nil
}

func (p *Postgres) DeleteQuestion(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM questions WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteQuestion", err)
		return err
	}

	return nil
}

// DeleteClass removes a class. The handler refuses classes still in use, so
// no foreign key to class_rooms is left dangling.
func (p *Postgres) DeleteClass(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM class_rooms WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteClass", err)
		return err
	}

	return nil
}

func (p *Postgres) DeleteAnnouncement(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM announcements WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteAnnouncement", err)
		return err
	}

	return nil
}

// DeleteAssignment removes an assignment; its completions cascade.
func (p *Postgres) DeleteAssignment(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM assignments WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteAssignment", err)
		return err
	}

	return nil
}

// --- AI generation requests (doc §43) ---

func (p *Postgres) AIRequests() []domain.GenRequest {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT r.id, r.requester_id, COALESCE(u.name,''), r.subject_id, r.topic, r.type, r.count,
		       COALESCE(r.priority,''), COALESCE(r.class_id,''), COALESCE(r.created_at,''),
		       COALESCE(r.published_at,''), r.status, COALESCE(r.drafts::text,'[]'),
		       COALESCE(r.ocr_result::text,'')
		FROM question_gen_requests r LEFT JOIN users u ON u.id = r.requester_id
		ORDER BY r.id`)
	if err != nil {
		p.errLog("AIRequests", err)
		return nil
	}
	defer rows.Close()
	var out []domain.GenRequest
	for rows.Next() {
		g, err := scanGenRequest(rows)
		if err != nil {
			p.errLog("AIRequests scan", err)
			continue
		}
		out = append(out, g)
	}
	return out
}

func scanGenRequest(row interface{ Scan(...any) error }) (domain.GenRequest, error) {
	var g domain.GenRequest
	var drafts, ocrResult string
	err := row.Scan(&g.ID, &g.RequesterID, &g.RequesterName, &g.SubjectID, &g.Topic, &g.Type,
		&g.Count, &g.Priority, &g.ClassID, &g.CreatedAt, &g.PublishedAt, &g.Status, &drafts, &ocrResult)
	if err == nil {
		if ocrResult != "" {
			g.OCRResult = json.RawMessage(ocrResult)
		}
		_ = json.Unmarshal([]byte(drafts), &g.Drafts)
		if g.Drafts == nil {
			g.Drafts = []domain.Question{}
		}
	}
	return g, err
}

func (p *Postgres) AIRequestByID(id string) (domain.GenRequest, bool) {
	row := p.db.QueryRowContext(contextTODO(), `
		SELECT r.id, r.requester_id, COALESCE(u.name,''), r.subject_id, r.topic, r.type, r.count,
		       COALESCE(r.priority,''), COALESCE(r.class_id,''), COALESCE(r.created_at,''),
		       COALESCE(r.published_at,''), r.status, COALESCE(r.drafts::text,'[]'),
		       COALESCE(r.ocr_result::text,'')
		FROM question_gen_requests r LEFT JOIN users u ON u.id = r.requester_id
		WHERE r.id = $1`, id)
	g, err := scanGenRequest(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("AIRequestByID", err)
		}
		return domain.GenRequest{}, false
	}
	return g, true
}

func (p *Postgres) SaveAIRequest(r domain.GenRequest) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO question_gen_requests (id, requester_id, subject_id, topic, type, count,
			priority, class_id, created_at, published_at, status, drafts, ocr_result)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13::jsonb)
		ON CONFLICT (id) DO UPDATE SET
			requester_id = EXCLUDED.requester_id, subject_id = EXCLUDED.subject_id,
			topic = EXCLUDED.topic, type = EXCLUDED.type, count = EXCLUDED.count,
			priority = EXCLUDED.priority, class_id = EXCLUDED.class_id,
			created_at = EXCLUDED.created_at, published_at = EXCLUDED.published_at,
			status = EXCLUDED.status, drafts = EXCLUDED.drafts,
			ocr_result = COALESCE(EXCLUDED.ocr_result, question_gen_requests.ocr_result)`,
		r.ID, r.RequesterID, r.SubjectID, r.Topic, r.Type, r.Count,
		nullStr(r.Priority), nullStr(r.ClassID), nullStr(r.CreatedAt), nullStr(r.PublishedAt),
		r.Status, toJSON(r.Drafts), nullStr(string(r.OCRResult)))
	if err != nil {
		p.errLog("SaveAIRequest", err)
		return err
	}

	return nil
}

// --- Assessments (doc §16) ---

const assessmentColumns = `id, title, type, subject_id, class_id, date::text, COALESCE(created_by,''), COALESCE(created_by_id,''), max_score`

func scanAssessment(row interface{ Scan(...any) error }) (domain.Assessment, error) {
	var a domain.Assessment
	var maxScore sql.NullFloat64
	err := row.Scan(&a.ID, &a.Title, &a.Type, &a.SubjectID, &a.ClassID, &a.Date, &a.CreatedBy, &a.CreatedByID, &maxScore)
	if maxScore.Valid {
		v := maxScore.Float64
		a.MaxScore = &v
	}
	return a, err
}

// questionsForAssessments loads the questions of every given assessment in a
// single round trip, grouped by assessment id.
//
// This replaces one query per assessment. Against a remote pooler (~150ms per
// round trip) that difference is the whole story of GET /api/assessments: four
// assessments used to cost five round trips, and the cost scaled with the size
// of the school instead of staying constant.
func (p *Postgres) questionsForAssessments(ctx context.Context, ids []string) map[string][]domain.Question {
	out := make(map[string][]domain.Question, len(ids))
	if len(ids) == 0 {
		return out
	}
	rows, err := p.db.QueryContext(ctx, `
		SELECT aq.assessment_id, `+questionColumns+`
		FROM assessment_questions aq JOIN questions q ON q.id = aq.question_id
		WHERE aq.assessment_id IN (SELECT jsonb_array_elements_text($1::jsonb))
		ORDER BY aq.assessment_id, aq.position`, toJSON(ids))
	if err != nil {
		p.errLog("questionsForAssessments", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var aid string
		var q domain.Question
		var opts string
		if err := rows.Scan(questionDests(&q, &opts, &aid)...); err != nil {
			p.errLog("questionsForAssessments scan", err)
			continue
		}
		finishQuestion(&q, opts)
		out[aid] = append(out[aid], q)
	}
	return out
}

// questionsForAssessment is the single-assessment form. It is one round trip
// either way, so it reuses the batch instead of keeping a second query alive.
func (p *Postgres) questionsForAssessment(ctx context.Context, id string) []domain.Question {
	return p.questionsForAssessments(ctx, []string{id})[id]
}

func (p *Postgres) Assessments() []domain.Assessment {
	rows, err := p.db.QueryContext(contextTODO(), `SELECT `+assessmentColumns+` FROM assessments ORDER BY id`)
	if err != nil {
		p.errLog("Assessments", err)
		return nil
	}
	var out []domain.Assessment
	for rows.Next() {
		a, err := scanAssessment(rows)
		if err != nil {
			p.errLog("Assessments scan", err)
			continue
		}
		out = append(out, a)
	}
	// Release this reader before the follow-up query so the batch below does
	// not need a second pooled connection.
	rows.Close()

	ids := make([]string, 0, len(out))
	for i := range out {
		ids = append(ids, out[i].ID)
	}
	byAssessment := p.questionsForAssessments(contextTODO(), ids)
	for i := range out {
		out[i].Questions = byAssessment[out[i].ID]
	}
	return out
}

func (p *Postgres) AssessmentByID(id string) (domain.Assessment, bool) {
	row := p.db.QueryRowContext(contextTODO(), `SELECT `+assessmentColumns+` FROM assessments WHERE id = $1`, id)
	a, err := scanAssessment(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("AssessmentByID", err)
		}
		return domain.Assessment{}, false
	}
	a.Questions = p.questionsForAssessment(contextTODO(), a.ID)
	return a, true
}

func (p *Postgres) SaveAssessment(a domain.Assessment) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("SaveAssessment begin", err)
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO assessments (id, title, type, subject_id, class_id, date, created_by, created_by_id, max_score)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (id) DO UPDATE SET
			title = EXCLUDED.title, type = EXCLUDED.type, subject_id = EXCLUDED.subject_id,
			class_id = EXCLUDED.class_id, date = EXCLUDED.date, created_by = EXCLUDED.created_by,
			created_by_id = EXCLUDED.created_by_id, max_score = EXCLUDED.max_score`,
		a.ID, a.Title, a.Type, a.SubjectID, a.ClassID, a.Date, nullStr(a.CreatedBy),
		nullStr(a.CreatedByID), nullFloat(a.MaxScore)); err != nil {
		p.errLog("SaveAssessment", err)
		return err
	}
	if _, err := tx.ExecContext(contextTODO(),
		`DELETE FROM assessment_questions WHERE assessment_id = $1`, a.ID); err != nil {
		p.errLog("SaveAssessment questions delete", err)
		return err
	}
	for i, q := range a.Questions {
		if _, err := tx.ExecContext(contextTODO(),
			`INSERT INTO assessment_questions (assessment_id, question_id, position)
			 VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, a.ID, q.ID, i); err != nil {
			p.errLog("SaveAssessment question link", err)
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SaveAssessment commit", err)
		return err
	}

	return nil
}

// SaveAssessmentWithMarks writes a new assessment and its marks in one
// transaction. Bulk creation reports per row, and this is what makes "one
// transaction per row" true on Postgres: a failure writing any mark rolls the
// assessment back too, so a row is all-or-nothing.
func (p *Postgres) SaveAssessmentWithMarks(a domain.Assessment, subs []domain.Submission) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("SaveAssessmentWithMarks begin", err)
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO assessments (id, title, type, subject_id, class_id, date, created_by, created_by_id, max_score)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		a.ID, a.Title, a.Type, a.SubjectID, a.ClassID, a.Date, nullStr(a.CreatedBy),
		nullStr(a.CreatedByID), nullFloat(a.MaxScore)); err != nil {
		p.errLog("SaveAssessmentWithMarks assessment", err)
		return err
	}
	for i, q := range a.Questions {
		if _, err := tx.ExecContext(contextTODO(),
			`INSERT INTO assessment_questions (assessment_id, question_id, position)
			 VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, a.ID, q.ID, i); err != nil {
			p.errLog("SaveAssessmentWithMarks question link", err)
			return err
		}
	}
	for _, s := range subs {
		if _, err := tx.ExecContext(contextTODO(), `
			INSERT INTO submissions (id, assessment_id, student_id, class_id, date, answers, teacher_marks, earned, status,
				marking_scheme_id, marking_scheme_version, source, remark, absent)
			VALUES ($1,$2,$3,$4,$5,COALESCE($6::jsonb,'{}'::jsonb),COALESCE($7::jsonb,'{}'::jsonb),$8,'auto_marked',
				NULLIF($9,''), NULLIF($10,0), NULLIF($11,''), NULLIF($12,''), $13)`,
			s.ID, s.AssessmentID, s.StudentID, s.ClassID, s.Date,
			toJSON(s.Answers), toJSON(s.TeacherMarks), s.Earned,
			s.MarkingSchemeID, s.MarkingSchemeVersion, s.Source, s.Remark, s.Absent); err != nil {
			p.errLog("SaveAssessmentWithMarks submission", err)
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SaveAssessmentWithMarks commit", err)
		return err
	}
	return nil
}

// --- Submissions (doc §26) ---

const submissionColumns = `id, assessment_id, student_id, class_id, date::text,
	COALESCE(answers::text,'{}'), COALESCE(teacher_marks::text,'{}'), earned::float8,
	COALESCE(marking_scheme_id,''), COALESCE(marking_scheme_version,0),
	COALESCE(source,''), COALESCE(remark,''), COALESCE(absent,FALSE)`

func scanSubmission(row interface{ Scan(...any) error }) (domain.Submission, error) {
	var s domain.Submission
	var answers, marks string
	err := row.Scan(&s.ID, &s.AssessmentID, &s.StudentID, &s.ClassID, &s.Date, &answers, &marks, &s.Earned,
		&s.MarkingSchemeID, &s.MarkingSchemeVersion, &s.Source, &s.Remark, &s.Absent)
	if err == nil {
		_ = json.Unmarshal([]byte(answers), &s.Answers)
		_ = json.Unmarshal([]byte(marks), &s.TeacherMarks)
		if s.Answers == nil {
			s.Answers = map[string]string{}
		}
		if s.TeacherMarks == nil {
			s.TeacherMarks = map[string]float64{}
		}
	}
	return s, err
}

func (p *Postgres) Submissions() []domain.Submission {
	rows, err := p.db.QueryContext(contextTODO(), `SELECT `+submissionColumns+` FROM submissions ORDER BY id`)
	if err != nil {
		p.errLog("Submissions", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Submission
	for rows.Next() {
		s, err := scanSubmission(rows)
		if err != nil {
			p.errLog("Submissions scan", err)
			continue
		}
		out = append(out, s)
	}
	return out
}

func (p *Postgres) SubmissionFor(assessmentID, studentID string) (domain.Submission, bool) {
	row := p.db.QueryRowContext(contextTODO(),
		`SELECT `+submissionColumns+` FROM submissions WHERE assessment_id = $1 AND student_id = $2`,
		assessmentID, studentID)
	s, err := scanSubmission(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("SubmissionFor", err)
		}
		return domain.Submission{}, false
	}
	return s, true
}

// SaveSubmission upserts a submission. answers and teacher_marks are NOT NULL,
// but toJSON intentionally yields SQL NULL for an empty map - which is right for
// the nullable questions.options and requests.drafts columns, and wrong here: an
// unattempted or not-yet-marked submission was rejected with SQLSTATE 23502 and
// the row silently dropped. Coalesce so "empty" stores '{}' instead.
func (p *Postgres) SaveSubmission(s domain.Submission) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO submissions (id, assessment_id, student_id, class_id, date, answers, teacher_marks, earned, status,
			marking_scheme_id, marking_scheme_version, source, remark, absent)
		VALUES ($1,$2,$3,$4,$5,COALESCE($6::jsonb,'{}'::jsonb),COALESCE($7::jsonb,'{}'::jsonb),$8,'auto_marked',
			NULLIF($9,''), NULLIF($10,0), NULLIF($11,''), NULLIF($12,''), $13)
		ON CONFLICT (assessment_id, student_id) DO UPDATE SET
			id = EXCLUDED.id, class_id = EXCLUDED.class_id, date = EXCLUDED.date,
			answers = EXCLUDED.answers, teacher_marks = EXCLUDED.teacher_marks,
			earned = EXCLUDED.earned, status = EXCLUDED.status,
			source = EXCLUDED.source, remark = EXCLUDED.remark, absent = EXCLUDED.absent,
			-- A save that names no scheme (every pre-marking path) keeps the
			-- link it had: dropping it would hide marked work from the
			-- versioning rule and let a scheme edit re-grade it in place.
			marking_scheme_id = COALESCE(EXCLUDED.marking_scheme_id, submissions.marking_scheme_id),
			marking_scheme_version = COALESCE(EXCLUDED.marking_scheme_version, submissions.marking_scheme_version)`,
		s.ID, s.AssessmentID, s.StudentID, s.ClassID, s.Date,
		toJSON(s.Answers), toJSON(s.TeacherMarks), s.Earned,
		s.MarkingSchemeID, s.MarkingSchemeVersion, s.Source, s.Remark, s.Absent)
	if err != nil {
		p.errLog("SaveSubmission", err)
		return err
	}

	return nil
}

// --- Interventions (doc §31) ---

const interventionColumns = `id, student_id, topic, action, COALESCE(assigned_by,''),
	COALESCE(created_date::text,''), status, COALESCE(reassessment_assessment_id,'')`

func scanIntervention(row interface{ Scan(...any) error }) (domain.Intervention, error) {
	var i domain.Intervention
	err := row.Scan(&i.ID, &i.StudentID, &i.Topic, &i.Action, &i.AssignedBy,
		&i.CreatedDate, &i.Status, &i.ReassessmentAssessmentID)
	return i, err
}

func (p *Postgres) Interventions() []domain.Intervention {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+interventionColumns+` FROM interventions ORDER BY created_date, id`)
	if err != nil {
		p.errLog("Interventions", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Intervention
	for rows.Next() {
		i, err := scanIntervention(rows)
		if err != nil {
			p.errLog("Interventions scan", err)
			continue
		}
		out = append(out, i)
	}
	return out
}

func (p *Postgres) InterventionByID(id string) (domain.Intervention, bool) {
	row := p.db.QueryRowContext(contextTODO(),
		`SELECT `+interventionColumns+` FROM interventions WHERE id = $1`, id)
	i, err := scanIntervention(row)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("InterventionByID", err)
		}
		return domain.Intervention{}, false
	}
	return i, true
}

func (p *Postgres) InterventionsForStudent(id string) []domain.Intervention {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+interventionColumns+` FROM interventions WHERE student_id = $1 ORDER BY created_date DESC, id DESC`, id)
	if err != nil {
		p.errLog("InterventionsForStudent", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Intervention
	for rows.Next() {
		i, err := scanIntervention(rows)
		if err != nil {
			p.errLog("InterventionsForStudent scan", err)
			continue
		}
		out = append(out, i)
	}
	return out
}

func (p *Postgres) SaveIntervention(i domain.Intervention) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO interventions (id, student_id, topic, action, assigned_by, created_date, status, reassessment_assessment_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO UPDATE SET
			student_id = EXCLUDED.student_id, topic = EXCLUDED.topic, action = EXCLUDED.action,
			assigned_by = EXCLUDED.assigned_by, created_date = EXCLUDED.created_date,
			status = EXCLUDED.status, reassessment_assessment_id = EXCLUDED.reassessment_assessment_id`,
		i.ID, i.StudentID, i.Topic, i.Action, nullStr(i.AssignedBy),
		i.CreatedDate, i.Status, nullStr(i.ReassessmentAssessmentID))
	if err != nil {
		p.errLog("SaveIntervention", err)
		return err
	}

	return nil
}

// --- Communication (doc §40) ---

func (p *Postgres) Messages() []domain.Message {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, from_id, to_id, COALESCE(related_student_id,''), COALESCE(subject,''),
		       body, timestamp, COALESCE(read, FALSE),
		       COALESCE(delivered_at,''), COALESCE(read_at,'')
		FROM messages ORDER BY id`)
	if err != nil {
		p.errLog("Messages", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Message
	for rows.Next() {
		var m domain.Message
		if err := rows.Scan(&m.ID, &m.FromID, &m.ToID, &m.RelatedStudentID, &m.Subject,
			&m.Body, &m.Timestamp, &m.Read, &m.DeliveredAt, &m.ReadAt); err != nil {
			p.errLog("Messages scan", err)
			continue
		}
		out = append(out, m)
	}
	return out
}

func (p *Postgres) SaveMessage(m domain.Message) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO messages (id, from_id, to_id, related_student_id, subject, body, timestamp, read)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO NOTHING`,
		m.ID, m.FromID, m.ToID, nullStr(m.RelatedStudentID), nullStr(m.Subject),
		m.Body, m.Timestamp, m.Read)
	if err != nil {
		p.errLog("SaveMessage", err)
		return err
	}

	return nil
}

func (p *Postgres) Announcements() []domain.Announcement {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT a.id, a.title, a.body, a.audience, COALESCE(a.target_class_id,''),
		       a.author_id, COALESCE(u.name,''), a.timestamp
		FROM announcements a LEFT JOIN users u ON u.id = a.author_id
		ORDER BY a.timestamp DESC, a.id DESC`)
	if err != nil {
		p.errLog("Announcements", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Announcement
	for rows.Next() {
		var a domain.Announcement
		if err := rows.Scan(&a.ID, &a.Title, &a.Body, &a.Audience, &a.TargetClassID,
			&a.AuthorID, &a.AuthorName, &a.Timestamp); err != nil {
			p.errLog("Announcements scan", err)
			continue
		}
		out = append(out, a)
	}
	return out
}

func (p *Postgres) AddAnnouncement(a domain.Announcement) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO announcements (id, title, body, audience, target_class_id, author_id, timestamp)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (id) DO NOTHING`,
		a.ID, a.Title, a.Body, a.Audience, nullStr(a.TargetClassID), a.AuthorID, a.Timestamp)
	if err != nil {
		p.errLog("AddAnnouncement", err)
		return err
	}

	return nil
}

func (p *Postgres) Notifications() []domain.Notification {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, kind, title, COALESCE(body,''), timestamp,
		       COALESCE(student_id,''), COALESCE(user_id,''), COALESCE(read, FALSE)
		FROM notifications ORDER BY timestamp DESC, id DESC`)
	if err != nil {
		p.errLog("Notifications", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Notification
	for rows.Next() {
		var n domain.Notification
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Timestamp,
			&n.StudentID, &n.UserID, &n.Read); err != nil {
			p.errLog("Notifications scan", err)
			continue
		}
		out = append(out, n)
	}
	return out
}

func (p *Postgres) AddNotification(n domain.Notification) {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO notifications (id, kind, title, body, timestamp, student_id, user_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (id) DO NOTHING`,
		n.ID, n.Kind, n.Title, nullStr(n.Body), n.Timestamp, nullStr(n.StudentID), nullStr(n.UserID))
	if err != nil {
		p.errLog("AddNotification", err)
	}
}

func (p *Postgres) SetNotificationRead(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `UPDATE notifications SET read = TRUE WHERE id = $1`, id)
	if err != nil {
		p.errLog("SetNotificationRead", err)
		return err
	}

	return nil
}

func (p *Postgres) MarkNotificationReadBy(id, userID string) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO notification_reads (notification_id, user_id) VALUES ($1,$2)
		ON CONFLICT DO NOTHING`, id, userID)
	if err != nil {
		p.errLog("MarkNotificationReadBy", err)
		return err
	}

	return nil
}

func (p *Postgres) NotificationReadsBy(userID string) map[string]bool {
	out := map[string]bool{}
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT notification_id FROM notification_reads WHERE user_id = $1`, userID)
	if err != nil {
		p.errLog("NotificationReadsBy", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			p.errLog("NotificationReadsBy scan", err)
			continue
		}
		out[id] = true
	}
	return out
}

// SetMessageReceipt stamps the first delivery/read time; later reports never
// move a stamp.
func (p *Postgres) SetMessageReceipt(id, deliveredAt, readAt string) error {
	_, err := p.db.ExecContext(contextTODO(), `
		UPDATE messages SET
			delivered_at = COALESCE(delivered_at, NULLIF($2,'')),
			read_at      = COALESCE(read_at, NULLIF($3,'')),
			read         = read OR $3 <> ''
		WHERE id = $1`, id, deliveredAt, readAt)
	if err != nil {
		p.errLog("SetMessageReceipt", err)
		return err
	}

	return nil
}

// --- Assignments (doc §41) ---

// completedForAssignments loads every assignment's completion list in one
// round trip instead of one query per assignment (see questionsForAssessments
// for why the difference matters against a remote pooler).
func (p *Postgres) completedForAssignments(ctx context.Context, ids []string) map[string][]string {
	out := make(map[string][]string, len(ids))
	if len(ids) == 0 {
		return out
	}
	rows, err := p.db.QueryContext(ctx, `
		SELECT assignment_id, student_id FROM assignment_completions
		WHERE assignment_id IN (SELECT jsonb_array_elements_text($1::jsonb))
		ORDER BY assignment_id, student_id`, toJSON(ids))
	if err != nil {
		p.errLog("completedForAssignments", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var aid, sid string
		if err := rows.Scan(&aid, &sid); err != nil {
			p.errLog("completedForAssignments scan", err)
			continue
		}
		out[aid] = append(out[aid], sid)
	}
	return out
}

// completedForAssignment is the single-assignment form of the batch above.
func (p *Postgres) completedForAssignment(ctx context.Context, id string) []string {
	return p.completedForAssignments(ctx, []string{id})[id]
}

func (p *Postgres) Assignments() []domain.Assignment {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, class_id, subject_id, title, COALESCE(instructions,''),
		       deadline::text, COALESCE(created_by,''), COALESCE(created_at,'')
		FROM assignments ORDER BY id`)
	if err != nil {
		p.errLog("Assignments", err)
		return nil
	}
	var out []domain.Assignment
	for rows.Next() {
		var a domain.Assignment
		if err := rows.Scan(&a.ID, &a.ClassID, &a.SubjectID, &a.Title, &a.Instructions,
			&a.Deadline, &a.CreatedBy, &a.CreatedAt); err != nil {
			p.errLog("Assignments scan", err)
			continue
		}
		out = append(out, a)
	}
	// Release this reader before the follow-up query (see Assessments).
	rows.Close()

	ids := make([]string, 0, len(out))
	for i := range out {
		ids = append(ids, out[i].ID)
	}
	completed := p.completedForAssignments(contextTODO(), ids)
	for i := range out {
		out[i].CompletedBy = completed[out[i].ID]
	}
	return out
}

func (p *Postgres) AssignmentByID(id string) (domain.Assignment, bool) {
	row := p.db.QueryRowContext(contextTODO(), `
		SELECT id, class_id, subject_id, title, COALESCE(instructions,''),
		       deadline::text, COALESCE(created_by,''), COALESCE(created_at,'')
		FROM assignments WHERE id = $1`, id)
	var a domain.Assignment
	err := row.Scan(&a.ID, &a.ClassID, &a.SubjectID, &a.Title, &a.Instructions,
		&a.Deadline, &a.CreatedBy, &a.CreatedAt)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("AssignmentByID", err)
		}
		return domain.Assignment{}, false
	}
	a.CompletedBy = p.completedForAssignment(contextTODO(), a.ID)
	return a, true
}

func (p *Postgres) SaveAssignment(a domain.Assignment) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("SaveAssignment begin", err)
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO assignments (id, class_id, subject_id, title, instructions, deadline, created_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO UPDATE SET
			class_id = EXCLUDED.class_id, subject_id = EXCLUDED.subject_id, title = EXCLUDED.title,
			instructions = EXCLUDED.instructions, deadline = EXCLUDED.deadline,
			created_by = EXCLUDED.created_by, created_at = EXCLUDED.created_at`,
		a.ID, a.ClassID, a.SubjectID, a.Title, nullStr(a.Instructions),
		a.Deadline, nullStr(a.CreatedBy), nullStr(a.CreatedAt)); err != nil {
		p.errLog("SaveAssignment", err)
		return err
	}
	if _, err := tx.ExecContext(contextTODO(),
		`DELETE FROM assignment_completions WHERE assignment_id = $1`, a.ID); err != nil {
		p.errLog("SaveAssignment completions delete", err)
		return err
	}
	// Single statement for every completer (see the same pattern in SaveUser).
	if len(a.CompletedBy) > 0 {
		if _, err := tx.ExecContext(contextTODO(), `
			INSERT INTO assignment_completions (assignment_id, student_id)
			SELECT $1, sid FROM jsonb_array_elements_text($2::jsonb) AS sid
			ON CONFLICT DO NOTHING`,
			a.ID, toJSON(a.CompletedBy)); err != nil {
			p.errLog("SaveAssignment completion", err)
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SaveAssignment commit", err)
		return err
	}

	return nil
}

// --- Fees & payments (client's fees module) ---

// Invoices returns every invoice with AmountPaid summed from the payments
// table in the same round trip, and Status resolved in Go from those two
// numbers and the due date. Neither is a column: a payment recorded on a
// second device would leave a stored copy wrong, and the whole point of this
// table is that two devices see one bill. Dates come back as ::text because
// the client writes 'yyyy-MM-dd' strings and reads them back the same way.
func (p *Postgres) Invoices() []domain.Invoice {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT i.id, i.student_id, i.issue_date::text, i.due_date::text,
		       i.term, COALESCE(i.line_items, '[]'::jsonb), COALESCE(p.paid, 0),
		       COALESCE(i.voided, FALSE), COALESCE(i.voided_at,''), COALESCE(i.void_reason,'')
		FROM invoices i
		LEFT JOIN (SELECT invoice_id, SUM(amount) AS paid
		           FROM payments GROUP BY invoice_id) p
		  ON p.invoice_id = i.id
		ORDER BY i.issue_date, i.id`)
	if err != nil {
		p.errLog("Invoices", err)
		return nil
	}
	defer rows.Close()
	today := todayString()
	var out []domain.Invoice
	for rows.Next() {
		var inv domain.Invoice
		var items string
		if err := rows.Scan(&inv.ID, &inv.StudentID, &inv.IssueDate, &inv.DueDate,
			&inv.Term, &items, &inv.AmountPaid, &inv.Voided, &inv.VoidedAt,
			&inv.VoidReason); err != nil {
			p.errLog("Invoices scan", err)
			continue
		}
		// An empty line_items is written as '{}'/'[]' — tolerate a NULL from
		// a hand-edited row rather than dropping the whole invoice.
		if items != "" {
			_ = json.Unmarshal([]byte(items), &inv.LineItems)
		}
		inv.Status = inv.ResolveStatus(today)
		out = append(out, inv)
	}
	return out
}

func (p *Postgres) InvoiceByID(id string) (domain.Invoice, bool) {
	for _, inv := range p.Invoices() {
		if inv.ID == id {
			return inv, true
		}
	}
	return domain.Invoice{}, false
}

// SaveInvoice upserts on the client-chosen id: invoice terms are corrected
// rather than re-minted, so a replayed POST of an unchanged invoice is a
// no-op and a genuinely edited one replaces the previous terms. The derived
// amountPaid/status the client may also send are ignored — they are recomputed
// on read, from payments this server has seen.
func (p *Postgres) SaveInvoice(inv domain.Invoice) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO invoices (id, student_id, issue_date, due_date, term, line_items,
		                      voided, voided_at, void_reason)
		VALUES ($1,$2,$3,$4,$5,COALESCE($6::jsonb,'[]'::jsonb),$7,$8,$9)
		ON CONFLICT (id) DO UPDATE SET
			student_id = EXCLUDED.student_id, issue_date = EXCLUDED.issue_date,
			due_date = EXCLUDED.due_date, term = EXCLUDED.term,
			line_items = EXCLUDED.line_items, voided = EXCLUDED.voided,
			voided_at = EXCLUDED.voided_at, void_reason = EXCLUDED.void_reason`,
		inv.ID, inv.StudentID, inv.IssueDate, inv.DueDate,
		nullStr(inv.Term), toJSON(inv.LineItems), inv.Voided,
		nullStr(inv.VoidedAt), nullStr(inv.VoidReason))
	if err != nil {
		p.errLog("SaveInvoice", err)
		return err
	}

	return nil
}

// SavePayment records one money movement. ON CONFLICT (id) DO NOTHING rather
// than DO UPDATE: the device firm-commits a payment locally and replays it
// through the outbox, so the same id arriving twice is one collection seen
// twice, not a correction of the first. Nothing is overwritten, and a replay
// that races the original writes nothing the second time.
func (p *Postgres) SavePayment(pay domain.Payment) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO payments (id, invoice_id, student_id, amount, method, reference, paid_at, recorded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (id) DO NOTHING`,
		pay.ID, pay.InvoiceID, nullStr(pay.StudentID), pay.Amount, pay.Method,
		nullStr(pay.Reference), pay.PaidAt, pay.RecordedBy)
	if err != nil {
		p.errLog("SavePayment", err)
		return err
	}

	return nil
}

func (p *Postgres) Payments() []domain.Payment {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, invoice_id, COALESCE(student_id,''), amount, method,
		       reference, paid_at, recorded_by
		FROM payments ORDER BY paid_at, id`)
	if err != nil {
		p.errLog("Payments", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Payment
	for rows.Next() {
		var pay domain.Payment
		if err := rows.Scan(&pay.ID, &pay.InvoiceID, &pay.StudentID, &pay.Amount,
			&pay.Method, &pay.Reference, &pay.PaidAt, &pay.RecordedBy); err != nil {
			p.errLog("Payments scan", err)
			continue
		}
		out = append(out, pay)
	}
	return out
}

// --- Audit (doc §49) ---

func (p *Postgres) AuditLogs() []domain.AuditEntry {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id::text, action, actor, COALESCE(target,''), COALESCE(detail,''),
		       COALESCE(reason,''), timestamp, COALESCE(hash,'')
		FROM audit_logs ORDER BY id`)
	if err != nil {
		p.errLog("AuditLogs", err)
		return nil
	}
	defer rows.Close()
	var out []domain.AuditEntry
	for rows.Next() {
		var e domain.AuditEntry
		if err := rows.Scan(&e.ID, &e.Action, &e.Actor, &e.Target, &e.Detail, &e.Reason, &e.Timestamp, &e.Hash); err != nil {
			p.errLog("AuditLogs scan", err)
			continue
		}
		out = append(out, e)
	}
	return out
}

func (p *Postgres) AddAudit(e domain.AuditEntry) {
	// Chain the entry to the previous one inside a transaction so concurrent
	// writers cannot interleave and break the hash chain.
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("AddAudit begin", err)
		return
	}
	defer tx.Rollback()
	var prev string
	if err := tx.QueryRowContext(contextTODO(),
		`SELECT COALESCE(hash,'') FROM audit_logs ORDER BY id DESC LIMIT 1`).Scan(&prev); err != nil && err != sql.ErrNoRows {
		p.errLog("AddAudit prev", err)
		return
	}
	e.Hash = domain.AuditChainHash(prev, e)
	if _, err := tx.ExecContext(contextTODO(), `
		INSERT INTO audit_logs (action, actor, target, detail, reason, timestamp, hash)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		e.Action, e.Actor, nullStr(e.Target), nullStr(e.Detail), nullStr(e.Reason), e.Timestamp, e.Hash); err != nil {
		p.errLog("AddAudit", err)
		return
	}
	if err := tx.Commit(); err != nil {
		p.errLog("AddAudit commit", err)
	}
}

// --- Refresh-token sessions ---

func (p *Postgres) SaveRefreshToken(hash, userID string, expiresAt int64) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO refresh_tokens (hash, user_id, expires_at) VALUES ($1,$2,$3)
		ON CONFLICT (hash) DO UPDATE SET user_id = EXCLUDED.user_id, expires_at = EXCLUDED.expires_at`,
		hash, userID, expiresAt)
	if err != nil {
		p.errLog("SaveRefreshToken", err)
		return err
	}

	return nil
}

func (p *Postgres) RefreshTokenLookup(hash string) (string, int64, bool) {
	var userID string
	var expiresAt int64
	row := p.db.QueryRowContext(contextTODO(),
		`SELECT user_id, expires_at FROM refresh_tokens WHERE hash = $1`, hash)
	err := row.Scan(&userID, &expiresAt)
	if err != nil {
		if err != sql.ErrNoRows {
			p.errLog("RefreshTokenLookup", err)
		}
		return "", 0, false
	}
	return userID, expiresAt, true
}

func (p *Postgres) DeleteRefreshToken(hash string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM refresh_tokens WHERE hash = $1`, hash)
	if err != nil {
		p.errLog("DeleteRefreshToken", err)
		return err
	}

	return nil
}

func (p *Postgres) DeleteRefreshTokensForUser(userID string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM refresh_tokens WHERE user_id = $1`, userID)
	if err != nil {
		p.errLog("DeleteRefreshTokensForUser", err)
		return err
	}

	return nil
}

// --- Client records (see domain.Record) ---

func (p *Postgres) Records(kind string) []domain.Record {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, COALESCE(student_id,''), COALESCE(class_id,''), COALESCE(owner_id,''),
		       updated_at, data::text
		FROM client_records WHERE kind = $1 ORDER BY id`, kind)
	if err != nil {
		p.errLog("Records", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Record
	for rows.Next() {
		r := domain.Record{Kind: kind}
		var data string
		if err := rows.Scan(&r.ID, &r.StudentID, &r.ClassID, &r.OwnerID, &r.UpdatedAt, &data); err != nil {
			p.errLog("Records scan", err)
			continue
		}
		r.Data = json.RawMessage(data)
		out = append(out, r)
	}
	return out
}

func (p *Postgres) RecordByID(kind, id string) (domain.Record, bool) {
	r := domain.Record{Kind: kind, ID: id}
	var data string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT COALESCE(student_id,''), COALESCE(class_id,''), COALESCE(owner_id,''),
		       updated_at, data::text
		FROM client_records WHERE kind = $1 AND id = $2`, kind, id).
		Scan(&r.StudentID, &r.ClassID, &r.OwnerID, &r.UpdatedAt, &data)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("RecordByID", err)
		}
		return domain.Record{}, false
	}
	r.Data = json.RawMessage(data)
	return r, true
}

func (p *Postgres) SaveRecord(r domain.Record) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO client_records (kind, id, student_id, class_id, owner_id, updated_at, data)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)
		ON CONFLICT (kind, id) DO UPDATE SET
			student_id = EXCLUDED.student_id, class_id = EXCLUDED.class_id,
			owner_id = EXCLUDED.owner_id, updated_at = EXCLUDED.updated_at, data = EXCLUDED.data`,
		r.Kind, r.ID, nullStr(r.StudentID), nullStr(r.ClassID), nullStr(r.OwnerID),
		r.UpdatedAt, string(r.Data))
	if err != nil {
		p.errLog("SaveRecord", err)
		return err
	}

	return nil
}

func (p *Postgres) DeleteRecord(kind, id string) error {
	tx, err := p.db.BeginTx(contextTODO(), nil)
	if err != nil {
		p.errLog("DeleteRecord begin", err)
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(contextTODO(),
		`DELETE FROM client_records WHERE kind = $1 AND id = $2`, kind, id); err != nil {
		p.errLog("DeleteRecord", err)
		return err
	}
	if kind == domain.RecordScans {
		if _, err := tx.ExecContext(contextTODO(), `DELETE FROM scan_images WHERE id = $1`, id); err != nil {
			p.errLog("DeleteRecord image", err)
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		p.errLog("DeleteRecord commit", err)
		return err
	}

	return nil
}

func (p *Postgres) SaveScanImage(id, contentType string, data []byte) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO scan_images (id, content_type, data) VALUES ($1,$2,$3)
		ON CONFLICT (id) DO UPDATE SET content_type = EXCLUDED.content_type, data = EXCLUDED.data`,
		id, contentType, data)
	if err != nil {
		p.errLog("SaveScanImage", err)
		return err
	}

	return nil
}

func (p *Postgres) ScanImage(id string) (string, []byte, bool) {
	var ct string
	var data []byte
	err := p.db.QueryRowContext(contextTODO(),
		`SELECT content_type, data FROM scan_images WHERE id = $1`, id).Scan(&ct, &data)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("ScanImage", err)
		}
		return "", nil, false
	}
	return ct, data, true
}

// =============================================================================
// Marking Schemes (Postgres implementation)
// =============================================================================

func (p *Postgres) MarkingSchemes() []domain.MarkingScheme {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, COALESCE(assessment_id,''), COALESCE(assignment_id,''),
		       version, COALESCE(parent_scheme_id,''), created_by, created_at
		FROM marking_schemes ORDER BY created_at DESC`)
	if err != nil {
		p.errLog("MarkingSchemes", err)
		return nil
	}
	defer rows.Close()
	var out []domain.MarkingScheme
	for rows.Next() {
		var ms domain.MarkingScheme
		if err := rows.Scan(&ms.ID, &ms.AssessmentID, &ms.AssignmentID, &ms.Version,
			&ms.ParentSchemeID, &ms.CreatedBy, &ms.CreatedAt); err != nil {
			p.errLog("MarkingSchemes scan", err)
			continue
		}
		out = append(out, ms)
	}
	return out
}

func (p *Postgres) MarkingSchemeByID(id string) (domain.MarkingScheme, bool) {
	var ms domain.MarkingScheme
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, COALESCE(assessment_id,''), COALESCE(assignment_id,''),
		       version, COALESCE(parent_scheme_id,''), created_by, created_at
		FROM marking_schemes WHERE id = $1`, id).
		Scan(&ms.ID, &ms.AssessmentID, &ms.AssignmentID, &ms.Version,
			&ms.ParentSchemeID, &ms.CreatedBy, &ms.CreatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("MarkingSchemeByID", err)
		}
		return domain.MarkingScheme{}, false
	}
	return ms, true
}

func (p *Postgres) MarkingSchemesByAssessment(assessmentID string) []domain.MarkingScheme {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, COALESCE(assessment_id,''), COALESCE(assignment_id,''),
		       version, COALESCE(parent_scheme_id,''), created_by, created_at
		FROM marking_schemes WHERE assessment_id = $1 ORDER BY version DESC`, assessmentID)
	if err != nil {
		p.errLog("MarkingSchemesByAssessment", err)
		return nil
	}
	defer rows.Close()
	var out []domain.MarkingScheme
	for rows.Next() {
		var ms domain.MarkingScheme
		if err := rows.Scan(&ms.ID, &ms.AssessmentID, &ms.AssignmentID, &ms.Version,
			&ms.ParentSchemeID, &ms.CreatedBy, &ms.CreatedAt); err != nil {
			p.errLog("MarkingSchemesByAssessment scan", err)
			continue
		}
		out = append(out, ms)
	}
	return out
}

func (p *Postgres) MarkingSchemesByAssignment(assignmentID string) []domain.MarkingScheme {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, COALESCE(assessment_id,''), COALESCE(assignment_id,''),
		       version, COALESCE(parent_scheme_id,''), created_by, created_at
		FROM marking_schemes WHERE assignment_id = $1 ORDER BY version DESC`, assignmentID)
	if err != nil {
		p.errLog("MarkingSchemesByAssignment", err)
		return nil
	}
	defer rows.Close()
	var out []domain.MarkingScheme
	for rows.Next() {
		var ms domain.MarkingScheme
		if err := rows.Scan(&ms.ID, &ms.AssessmentID, &ms.AssignmentID, &ms.Version,
			&ms.ParentSchemeID, &ms.CreatedBy, &ms.CreatedAt); err != nil {
			p.errLog("MarkingSchemesByAssignment scan", err)
			continue
		}
		out = append(out, ms)
	}
	return out
}

func (p *Postgres) SaveMarkingScheme(ms domain.MarkingScheme) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO marking_schemes (id, assessment_id, assignment_id, version,
		                           parent_scheme_id, created_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (id) DO UPDATE SET
			assessment_id = EXCLUDED.assessment_id,
			assignment_id = EXCLUDED.assignment_id,
			version = EXCLUDED.version,
			parent_scheme_id = EXCLUDED.parent_scheme_id,
			created_by = EXCLUDED.created_by,
			created_at = EXCLUDED.created_at`,
		ms.ID, nullStr(ms.AssessmentID), nullStr(ms.AssignmentID),
		ms.Version, nullStr(ms.ParentSchemeID), ms.CreatedBy, ms.CreatedAt)
	if err != nil {
		p.errLog("SaveMarkingScheme", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteMarkingScheme(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM marking_schemes WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteMarkingScheme", err)
		return err
	}
	return nil
}

func (p *Postgres) LatestSchemeVersion(assessmentID, assignmentID string) int {
	var version int
	var row *sql.Row
	if assessmentID != "" {
		row = p.db.QueryRowContext(contextTODO(),
			`SELECT COALESCE(MAX(version),0) FROM marking_schemes WHERE assessment_id = $1`, assessmentID)
	} else {
		row = p.db.QueryRowContext(contextTODO(),
			`SELECT COALESCE(MAX(version),0) FROM marking_schemes WHERE assignment_id = $1`, assignmentID)
	}
	err := row.Scan(&version)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("LatestSchemeVersion", err)
		}
		return 0
	}
	return version
}

func (p *Postgres) SubmissionsByScheme(schemeID string) []domain.Submission {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+submissionColumns+` FROM submissions WHERE marking_scheme_id = $1 ORDER BY id`, schemeID)
	if err != nil {
		p.errLog("SubmissionsByScheme", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Submission
	for rows.Next() {
		sub, err := scanSubmission(rows)
		if err != nil {
			p.errLog("SubmissionsByScheme scan", err)
			continue
		}
		out = append(out, sub)
	}
	return out
}

// =============================================================================
// Scheme Questions (Postgres implementation)
// =============================================================================

func (p *Postgres) SchemeQuestions(schemeID string) []domain.SchemeQuestion {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, scheme_id, question_number, total_marks,
		       mark_breakdown::text, created_at
		FROM scheme_questions WHERE scheme_id = $1 ORDER BY question_number`, schemeID)
	if err != nil {
		p.errLog("SchemeQuestions", err)
		return nil
	}
	defer rows.Close()
	var out []domain.SchemeQuestion
	for rows.Next() {
		var sq domain.SchemeQuestion
		var mb string
		if err := rows.Scan(&sq.ID, &sq.SchemeID, &sq.QuestionNumber, &sq.TotalMarks,
			&mb, &sq.CreatedAt); err != nil {
			p.errLog("SchemeQuestions scan", err)
			continue
		}
		// mark_breakdown is JSONB, unmarshal it
		if mb != "" {
			_ = json.Unmarshal([]byte(mb), &sq.MarkBreakdown)
		}
		out = append(out, sq)
	}
	// Release this connection before the child queries take their own:
	// querying inside the loop held one connection per question load while
	// asking for a second, so enough concurrent loads exhausted the pool and
	// waited on each other forever.
	_ = rows.Close()
	for i := range out {
		out[i].AcceptedAnswers = p.AcceptedAnswers(out[i].ID)
		out[i].Misconceptions = p.Misconceptions(out[i].ID)
	}
	return out
}

func (p *Postgres) SchemeQuestionByID(id string) (domain.SchemeQuestion, bool) {
	var sq domain.SchemeQuestion
	var mb string
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, scheme_id, question_number, total_marks,
		       mark_breakdown::text, created_at
		FROM scheme_questions WHERE id = $1`, id).
		Scan(&sq.ID, &sq.SchemeID, &sq.QuestionNumber, &sq.TotalMarks,
			&mb, &sq.CreatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("SchemeQuestionByID", err)
		}
		return domain.SchemeQuestion{}, false
	}
	if mb != "" {
		_ = json.Unmarshal([]byte(mb), &sq.MarkBreakdown)
	}
	sq.AcceptedAnswers = p.AcceptedAnswers(sq.ID)
	sq.Misconceptions = p.Misconceptions(sq.ID)
	return sq, true
}

func (p *Postgres) SaveSchemeQuestion(sq domain.SchemeQuestion) error {
	mb, _ := json.Marshal(sq.MarkBreakdown)
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO scheme_questions (id, scheme_id, question_number, total_marks,
		                            mark_breakdown, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO UPDATE SET
			scheme_id = EXCLUDED.scheme_id,
			question_number = EXCLUDED.question_number,
			total_marks = EXCLUDED.total_marks,
			mark_breakdown = EXCLUDED.mark_breakdown,
			created_at = EXCLUDED.created_at`,
		sq.ID, sq.SchemeID, sq.QuestionNumber, sq.TotalMarks,
		string(mb), sq.CreatedAt)
	if err != nil {
		p.errLog("SaveSchemeQuestion", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteSchemeQuestion(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM scheme_questions WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteSchemeQuestion", err)
		return err
	}
	return nil
}

// =============================================================================
// Accepted Answers (Postgres implementation)
// =============================================================================

func (p *Postgres) AcceptedAnswers(schemeQuestionID string) []domain.AcceptedAnswer {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, scheme_question_id, answer_text, normalized_form,
		       marks_awarded, is_primary, created_at
		FROM scheme_accepted_answers WHERE scheme_question_id = $1
		ORDER BY is_primary DESC, id`, schemeQuestionID)
	if err != nil {
		p.errLog("AcceptedAnswers", err)
		return nil
	}
	defer rows.Close()
	var out []domain.AcceptedAnswer
	for rows.Next() {
		var aa domain.AcceptedAnswer
		if err := rows.Scan(&aa.ID, &aa.SchemeQuestionID, &aa.AnswerText,
			&aa.NormalizedForm, &aa.MarksAwarded, &aa.IsPrimary, &aa.CreatedAt); err != nil {
			p.errLog("AcceptedAnswers scan", err)
			continue
		}
		out = append(out, aa)
	}
	return out
}

func (p *Postgres) SaveAcceptedAnswer(aa domain.AcceptedAnswer) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO scheme_accepted_answers (id, scheme_question_id, answer_text,
		                                     normalized_form, marks_awarded, is_primary, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (id) DO UPDATE SET
			scheme_question_id = EXCLUDED.scheme_question_id,
			answer_text = EXCLUDED.answer_text,
			normalized_form = EXCLUDED.normalized_form,
			marks_awarded = EXCLUDED.marks_awarded,
			is_primary = EXCLUDED.is_primary,
			created_at = EXCLUDED.created_at`,
		aa.ID, aa.SchemeQuestionID, aa.AnswerText, aa.NormalizedForm,
		aa.MarksAwarded, aa.IsPrimary, aa.CreatedAt)
	if err != nil {
		p.errLog("SaveAcceptedAnswer", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteAcceptedAnswer(id int64) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM scheme_accepted_answers WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteAcceptedAnswer", err)
		return err
	}
	return nil
}

// =============================================================================
// Misconceptions (Postgres implementation)
// =============================================================================

func (p *Postgres) Misconceptions(schemeQuestionID string) []domain.Misconception {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, scheme_question_id, wrong_answer_pattern,
		       likely_cause, marks_awarded, created_at
		FROM scheme_misconceptions WHERE scheme_question_id = $1 ORDER BY id`, schemeQuestionID)
	if err != nil {
		p.errLog("Misconceptions", err)
		return nil
	}
	defer rows.Close()
	var out []domain.Misconception
	for rows.Next() {
		var msc domain.Misconception
		if err := rows.Scan(&msc.ID, &msc.SchemeQuestionID, &msc.WrongAnswerPattern,
			&msc.LikelyCause, &msc.MarksAwarded, &msc.CreatedAt); err != nil {
			p.errLog("Misconceptions scan", err)
			continue
		}
		out = append(out, msc)
	}
	return out
}

func (p *Postgres) SaveMisconception(msc domain.Misconception) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO scheme_misconceptions (id, scheme_question_id, wrong_answer_pattern,
		                                   likely_cause, marks_awarded, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO UPDATE SET
			scheme_question_id = EXCLUDED.scheme_question_id,
			wrong_answer_pattern = EXCLUDED.wrong_answer_pattern,
			likely_cause = EXCLUDED.likely_cause,
			marks_awarded = EXCLUDED.marks_awarded,
			created_at = EXCLUDED.created_at`,
		msc.ID, msc.SchemeQuestionID, msc.WrongAnswerPattern,
		msc.LikelyCause, msc.MarksAwarded, msc.CreatedAt)
	if err != nil {
		p.errLog("SaveMisconception", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteMisconception(id int64) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM scheme_misconceptions WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteMisconception", err)
		return err
	}
	return nil
}

// =============================================================================
// Scan Pages (Postgres implementation)
// =============================================================================

func (p *Postgres) ScanPages(submissionID string) []domain.ScanPage {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, submission_id, COALESCE(scheme_id,''), page_number,
		       COALESCE(image_id,''), COALESCE(ocr_text,''), COALESCE(ocr_confidence,0),
		       ocr_status, COALESCE(ocr_metadata::text,'{}'), created_at
		FROM scan_pages WHERE submission_id = $1 ORDER BY page_number`, submissionID)
	if err != nil {
		p.errLog("ScanPages", err)
		return nil
	}
	defer rows.Close()
	var out []domain.ScanPage
	for rows.Next() {
		var sp domain.ScanPage
		if err := rows.Scan(&sp.ID, &sp.SubmissionID, &sp.SchemeID, &sp.PageNumber,
			&sp.ImageID, &sp.OCRText, &sp.OCRConfidence, &sp.OCRStatus,
			&sp.OCRMetadata, &sp.CreatedAt); err != nil {
			p.errLog("ScanPages scan", err)
			continue
		}
		out = append(out, sp)
	}
	return out
}

func (p *Postgres) ScanPageByID(id string) (domain.ScanPage, bool) {
	var sp domain.ScanPage
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT id, submission_id, COALESCE(scheme_id,''), page_number,
		       COALESCE(image_id,''), COALESCE(ocr_text,''), COALESCE(ocr_confidence,0),
		       ocr_status, COALESCE(ocr_metadata::text,'{}'), created_at
		FROM scan_pages WHERE id = $1`, id).
		Scan(&sp.ID, &sp.SubmissionID, &sp.SchemeID, &sp.PageNumber,
			&sp.ImageID, &sp.OCRText, &sp.OCRConfidence, &sp.OCRStatus,
			&sp.OCRMetadata, &sp.CreatedAt)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("ScanPageByID", err)
		}
		return domain.ScanPage{}, false
	}
	return sp, true
}

func (p *Postgres) SaveScanPage(sp domain.ScanPage) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO scan_pages (id, submission_id, scheme_id, page_number,
		                        image_id, ocr_text, ocr_confidence, ocr_status,
		                        ocr_metadata, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (id) DO UPDATE SET
			submission_id = EXCLUDED.submission_id,
			scheme_id = EXCLUDED.scheme_id,
			page_number = EXCLUDED.page_number,
			image_id = EXCLUDED.image_id,
			ocr_text = EXCLUDED.ocr_text,
			ocr_confidence = EXCLUDED.ocr_confidence,
			ocr_status = EXCLUDED.ocr_status,
			ocr_metadata = EXCLUDED.ocr_metadata,
			created_at = EXCLUDED.created_at`,
		sp.ID, sp.SubmissionID, nullStr(sp.SchemeID), sp.PageNumber,
		nullStr(sp.ImageID), sp.OCRText, sp.OCRConfidence, sp.OCRStatus,
		nullStr(sp.OCRMetadata), sp.CreatedAt)
	if err != nil {
		p.errLog("SaveScanPage", err)
		return err
	}
	return nil
}

func (p *Postgres) DeleteScanPage(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM scan_pages WHERE id = $1`, id)
	if err != nil {
		p.errLog("DeleteScanPage", err)
		return err
	}
	return nil
}

// =============================================================================
// Marking drafts (Phase 5)
// =============================================================================

const draftColumns = `id, scheme_id, scheme_version, target_kind, submission_id, student_id,
	class_id, source_text, ocr_job_ids::text, unassigned::text, status,
	draft_total::float8, max_total::float8, needs_review, created_by,
	to_char(created_at, 'YYYY-MM-DD HH24:MI'), COALESCE(finalized_by,''),
	COALESCE(to_char(finalized_at, 'YYYY-MM-DD HH24:MI'),''),
	COALESCE(evaluator,'matching'), COALESCE(ai_model,''),
	COALESCE(ai_cost_pesewas,0), COALESCE(ai_confidence,0)::float8,
	COALESCE(ai_warnings,'[]'::jsonb)::text, COALESCE(reopened_by,''),
	COALESCE(to_char(reopened_at, 'YYYY-MM-DD HH24:MI'),'')`

func scanDraft(row interface{ Scan(...any) error }) (domain.MarkingDraft, error) {
	var d domain.MarkingDraft
	var jobs, unassigned, warnings string
	err := row.Scan(&d.ID, &d.SchemeID, &d.SchemeVersion, &d.TargetKind, &d.SubmissionID,
		&d.StudentID, &d.ClassID, &d.SourceText, &jobs, &unassigned, &d.Status,
		&d.DraftTotal, &d.MaxTotal, &d.NeedsReview, &d.CreatedBy, &d.CreatedAt,
		&d.FinalizedBy, &d.FinalizedAt, &d.Evaluator, &d.AIModel,
		&d.AICostPesewas, &d.AIConfidence, &warnings, &d.ReopenedBy, &d.ReopenedAt)
	if err == nil {
		_ = json.Unmarshal([]byte(jobs), &d.OcrJobIDs)
		_ = json.Unmarshal([]byte(unassigned), &d.Unassigned)
		_ = json.Unmarshal([]byte(warnings), &d.Warnings)
	}
	if d.OcrJobIDs == nil {
		d.OcrJobIDs = []string{}
	}
	if d.Unassigned == nil {
		d.Unassigned = []string{}
	}
	if d.Warnings == nil {
		d.Warnings = []string{}
	}
	if d.Evaluator == "" {
		d.Evaluator = domain.DraftEvaluatorMatching
	}
	return d, err
}

// SaveMarkingDraft writes the draft and replaces its answers in one
// transaction, so a draft is never stored with only some of its questions.
func (p *Postgres) SaveMarkingDraft(d domain.MarkingDraft) error {
	ctx := contextTODO()
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		p.errLog("SaveMarkingDraft begin", err)
		return err
	}
	defer tx.Rollback()

	jobs, _ := json.Marshal(nonNilStrings(d.OcrJobIDs))
	unassigned, _ := json.Marshal(nonNilStrings(d.Unassigned))
	warnings, _ := json.Marshal(nonNilStrings(d.Warnings))
	evaluator := d.Evaluator
	if evaluator == "" {
		evaluator = domain.DraftEvaluatorMatching
	}
	// reopened_by is NOT NULL DEFAULT '' (migration 031): the empty marker
	// means "never reopened", but nullStr turns it into NULL — so coalesce
	// it back to '' here or every fresh draft insert fails.
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO marking_drafts (id, scheme_id, scheme_version, target_kind, submission_id,
			student_id, class_id, source_text, ocr_job_ids, unassigned, status,
			draft_total, max_total, needs_review, created_by, created_at, finalized_by, finalized_at,
			evaluator, ai_model, ai_cost_pesewas, ai_confidence, ai_warnings,
			reopened_by, reopened_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11,$12,$13,$14,$15,
			COALESCE($16::timestamptz, now()), $17, $18::timestamptz,
			$19,$20,$21,$22,$23::jsonb,COALESCE($24,''),$25::timestamptz)
		ON CONFLICT (id) DO UPDATE SET
			status = EXCLUDED.status, draft_total = EXCLUDED.draft_total,
			max_total = EXCLUDED.max_total, needs_review = EXCLUDED.needs_review,
			unassigned = EXCLUDED.unassigned,
			finalized_by = EXCLUDED.finalized_by, finalized_at = EXCLUDED.finalized_at,
			evaluator = EXCLUDED.evaluator, ai_model = EXCLUDED.ai_model,
			ai_cost_pesewas = EXCLUDED.ai_cost_pesewas, ai_confidence = EXCLUDED.ai_confidence,
			ai_warnings = EXCLUDED.ai_warnings,
			reopened_by = EXCLUDED.reopened_by, reopened_at = EXCLUDED.reopened_at`,
		d.ID, d.SchemeID, d.SchemeVersion, d.TargetKind, d.SubmissionID, d.StudentID,
		d.ClassID, d.SourceText, string(jobs), string(unassigned), d.Status,
		d.DraftTotal, d.MaxTotal, d.NeedsReview, d.CreatedBy, nullStr(d.CreatedAt),
		nullStr(d.FinalizedBy), nullStr(d.FinalizedAt),
		evaluator, d.AIModel, d.AICostPesewas, d.AIConfidence, string(warnings),
		nullStr(d.ReopenedBy), nullStr(d.ReopenedAt)); err != nil {
		p.errLog("SaveMarkingDraft", err)
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM marking_draft_answers WHERE draft_id = $1`, d.ID); err != nil {
		p.errLog("SaveMarkingDraft answers delete", err)
		return err
	}
	if len(d.Answers) > 0 {
		answers, err := json.Marshal(d.Answers)
		if err != nil {
			return err
		}
		// One statement for every question rather than a round trip each.
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO marking_draft_answers (draft_id, scheme_question_id, question_number,
				student_answer, working, draft_marks, total_marks, method, matched_text,
				matched_answer_id, misconception_id, likely_cause, needs_review, reasons, steps,
				final_marks, teacher_note, confidence, explanation, expected_answer,
				corrected_answer)
			SELECT $1, a->>'schemeQuestionId', (a->>'questionNumber')::int,
				a->>'studentAnswer', COALESCE(a->'working','[]'::jsonb),
				(a->>'draftMarks')::numeric, (a->>'totalMarks')::numeric, a->>'method',
				COALESCE(a->>'matchedText',''),
				NULLIF((a->>'matchedAnswerId')::bigint, 0), NULLIF((a->>'misconceptionId')::bigint, 0),
				COALESCE(a->>'likelyCause',''), (a->>'needsReview')::boolean,
				COALESCE(a->'reasons','[]'::jsonb), COALESCE(a->'steps','[]'::jsonb),
				(a->>'finalMarks')::numeric, COALESCE(a->>'teacherNote',''),
				COALESCE((a->>'confidence')::numeric, 0), COALESCE(a->>'explanation',''),
				COALESCE(a->>'expectedAnswer',''), COALESCE(a->>'correctedAnswer','')
			FROM jsonb_array_elements($2::jsonb) AS a`, d.ID, string(answers)); err != nil {
			p.errLog("SaveMarkingDraft answers", err)
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		p.errLog("SaveMarkingDraft commit", err)
		return err
	}
	return nil
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (p *Postgres) draftAnswers(draftID string) []domain.MarkingDraftAnswer {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT scheme_question_id, question_number, student_answer, working::text,
		       draft_marks::float8, total_marks::float8, method, matched_text,
		       COALESCE(matched_answer_id,0), COALESCE(misconception_id,0), likely_cause,
		       needs_review, reasons::text, steps::text, final_marks::float8, teacher_note,
		       confidence::float8, explanation, expected_answer, corrected_answer
		FROM marking_draft_answers WHERE draft_id = $1 ORDER BY question_number`, draftID)
	if err != nil {
		p.errLog("draftAnswers", err)
		return nil
	}
	defer rows.Close()
	out := []domain.MarkingDraftAnswer{}
	for rows.Next() {
		var a domain.MarkingDraftAnswer
		var working, reasons, steps string
		var final sql.NullFloat64
		if err := rows.Scan(&a.SchemeQuestionID, &a.QuestionNumber, &a.StudentAnswer, &working,
			&a.DraftMarks, &a.TotalMarks, &a.Method, &a.MatchedText, &a.MatchedAnswerID,
			&a.MisconceptionID, &a.LikelyCause, &a.NeedsReview, &reasons, &steps,
			&final, &a.TeacherNote, &a.Confidence, &a.Explanation, &a.ExpectedAnswer,
			&a.CorrectedAnswer); err != nil {
			p.errLog("draftAnswers scan", err)
			continue
		}
		_ = json.Unmarshal([]byte(working), &a.Working)
		_ = json.Unmarshal([]byte(reasons), &a.Reasons)
		_ = json.Unmarshal([]byte(steps), &a.Steps)
		if final.Valid {
			v := final.Float64
			a.FinalMarks = &v
		}
		out = append(out, a)
	}
	return out
}

func (p *Postgres) MarkingDraftByID(id string) (domain.MarkingDraft, bool) {
	d, err := scanDraft(p.db.QueryRowContext(contextTODO(),
		`SELECT `+draftColumns+` FROM marking_drafts WHERE id = $1`, id))
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("MarkingDraftByID", err)
		}
		return domain.MarkingDraft{}, false
	}
	d.Answers = p.draftAnswers(d.ID)
	return d, true
}

// draftsWhere loads headers, closing the query before any answers are loaded
// so it never holds one pooled connection while waiting for another.
func (p *Postgres) draftsWhere(where, arg string, withAnswers bool) []domain.MarkingDraft {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+draftColumns+` FROM marking_drafts WHERE `+where+` ORDER BY created_at, id`, arg)
	if err != nil {
		p.errLog("MarkingDrafts", err)
		return nil
	}
	var out []domain.MarkingDraft
	for rows.Next() {
		d, err := scanDraft(rows)
		if err != nil {
			p.errLog("MarkingDrafts scan", err)
			continue
		}
		out = append(out, d)
	}
	_ = rows.Close()
	if withAnswers {
		for i := range out {
			out[i].Answers = p.draftAnswers(out[i].ID)
		}
	}
	return out
}

func (p *Postgres) MarkingDraftsForSubmission(submissionID string) []domain.MarkingDraft {
	return p.draftsWhere("submission_id = $1", submissionID, true)
}

func (p *Postgres) MarkingDraftsByScheme(schemeID string) []domain.MarkingDraft {
	return p.draftsWhere("scheme_id = $1", schemeID, false)
}

func (p *Postgres) MarkingDraftsWithStatus(status string) []domain.MarkingDraft {
	return p.draftsWhere("status = $1", status, false)
}

func (p *Postgres) SetMarkingDraftStatus(id, status string) error {
	if _, err := p.db.ExecContext(contextTODO(),
		`UPDATE marking_drafts SET status = $2 WHERE id = $1`, id, status); err != nil {
		p.errLog("SetMarkingDraftStatus", err)
		return err
	}
	return nil
}

func (p *Postgres) AIUsage() []domain.AIUsage {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, COALESCE(assessment_id,''), COALESCE(student_id,''), question_number,
		       provider, model, prompt_tokens, output_tokens, total_tokens, cost_pesewas,
		       duration_ms, retries, status, COALESCE(error,''), COALESCE(created_by,''),
		       to_char(created_at, 'YYYY-MM-DD HH24:MI')
		FROM ai_usage ORDER BY created_at, id`)
	if err != nil {
		p.errLog("AIUsage", err)
		return nil
	}
	defer rows.Close()
	var out []domain.AIUsage
	for rows.Next() {
		var u domain.AIUsage
		if err := rows.Scan(&u.ID, &u.AssessmentID, &u.StudentID, &u.QuestionNumber,
			&u.Provider, &u.Model, &u.PromptTokens, &u.OutputTokens, &u.TotalTokens,
			&u.CostPesewas, &u.DurationMS, &u.Retries, &u.Status, &u.Error,
			&u.CreatedBy, &u.CreatedAt); err != nil {
			p.errLog("AIUsage scan", err)
			continue
		}
		out = append(out, u)
	}
	return out
}

func (p *Postgres) SaveAIUsage(u domain.AIUsage) error {
	if u.CreatedAt == "" {
		u.CreatedAt = time.Now().Format("2006-01-02 15:04")
	}
	if _, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO ai_usage (id, assessment_id, student_id, question_number, provider, model,
			prompt_tokens, output_tokens, total_tokens, cost_pesewas, duration_ms, retries,
			status, error, created_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::timestamptz)
		ON CONFLICT (id) DO NOTHING`,
		u.ID, u.AssessmentID, u.StudentID, u.QuestionNumber, u.Provider, u.Model,
		u.PromptTokens, u.OutputTokens, u.TotalTokens, u.CostPesewas, u.DurationMS,
		u.Retries, u.Status, u.Error, u.CreatedBy, u.CreatedAt); err != nil {
		p.errLog("SaveAIUsage", err)
		return err
	}
	return nil
}

const aiJobColumns = `id, draft_id, status, attempts, COALESCE(last_error,''),
	to_char(created_at, 'YYYY-MM-DD HH24:MI'), COALESCE(to_char(started_at,'YYYY-MM-DD HH24:MI'),''),
	COALESCE(to_char(finished_at,'YYYY-MM-DD HH24:MI'),'')`

func scanAIJob(row interface{ Scan(...any) error }) (domain.AIJob, error) {
	var j domain.AIJob
	err := row.Scan(&j.ID, &j.DraftID, &j.Status, &j.Attempts, &j.LastError,
		&j.CreatedAt, &j.StartedAt, &j.FinishedAt)
	return j, err
}

func (p *Postgres) AIJobs() []domain.AIJob {
	rows, err := p.db.QueryContext(contextTODO(),
		`SELECT `+aiJobColumns+` FROM ai_jobs ORDER BY created_at, id`)
	if err != nil {
		p.errLog("AIJobs", err)
		return nil
	}
	defer rows.Close()
	var out []domain.AIJob
	for rows.Next() {
		j, err := scanAIJob(rows)
		if err != nil {
			p.errLog("AIJobs scan", err)
			continue
		}
		out = append(out, j)
	}
	return out
}

func (p *Postgres) SaveAIJob(j domain.AIJob) error {
	if j.CreatedAt == "" {
		j.CreatedAt = time.Now().Format("2006-01-02 15:04")
	}
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO ai_jobs (id, draft_id, status, attempts, last_error, created_at, started_at, finished_at)
		VALUES ($1,$2,$3,$4,$5,COALESCE($6::timestamptz, now()),$7::timestamptz,$8::timestamptz)
		ON CONFLICT (id) DO UPDATE SET
			status = EXCLUDED.status, attempts = EXCLUDED.attempts,
			last_error = EXCLUDED.last_error, started_at = EXCLUDED.started_at,
			finished_at = EXCLUDED.finished_at`,
		j.ID, j.DraftID, j.Status, j.Attempts, j.LastError,
		nullStr(j.CreatedAt), nullStr(j.StartedAt), nullStr(j.FinishedAt))
	if err != nil {
		p.errLog("SaveAIJob", err)
	}
	return err
}

func (p *Postgres) ClaimAIJob(staleBefore string) (domain.AIJob, bool) {
	row := p.db.QueryRowContext(contextTODO(), `
		UPDATE ai_jobs SET status = 'processing', attempts = attempts + 1, started_at = now()
		WHERE id = (
			SELECT id FROM ai_jobs
			WHERE status = 'queued'
			   OR (status = 'processing' AND started_at < $1::timestamptz)
			ORDER BY created_at
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING `+aiJobColumns, staleBefore)
	j, err := scanAIJob(row)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			p.errLog("ClaimAIJob", err)
		}
		return domain.AIJob{}, false
	}
	return j, true
}
