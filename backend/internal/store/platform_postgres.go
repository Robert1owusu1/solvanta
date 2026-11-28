package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"solvanta/backend/internal/domain"
)

// PostgresPlatform persists the platform-wide billing data in `public`, so the
// super admin's mode switch, plans, plan assignments and usage counters survive
// a server restart. The in-memory implementation is still used by tests and by
// the development server when POSTGRES_DSN is unset.
type PostgresPlatform struct {
	db *sql.DB
}

// NewPostgresPlatform opens a small pool for the platform tables and makes sure
// they exist. It is safe to call before or after the tenant registry has
// applied its migrations: every statement here is idempotent.
func NewPostgresPlatform(dsn string) (*PostgresPlatform, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	// The platform is a handful of small queries; two connections are plenty
	// and leave the server's connection budget to the per-school pools.
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	p := &PostgresPlatform{db: db}
	if err := p.ensureSchema(); err != nil {
		db.Close()
		return nil, err
	}
	if err := p.seedPlansIfEmpty(); err != nil {
		db.Close()
		return nil, err
	}
	return p, nil
}

// Close releases the platform pool.
func (p *PostgresPlatform) Close() error { return p.db.Close() }

func (p *PostgresPlatform) ensureSchema() error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS public.billing_settings (
			id                                  BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
			billing_mode                        TEXT NOT NULL DEFAULT 'testing',
			enforcement_enabled                 BOOLEAN NOT NULL DEFAULT FALSE,
			live_start_date                     TEXT NOT NULL DEFAULT '',
			grace_days                          INTEGER NOT NULL DEFAULT 7,
			currency                            TEXT NOT NULL DEFAULT 'GHS',
			default_billing_cycle               TEXT NOT NULL DEFAULT 'month',
			ai_credit_price_pesewas             INTEGER NOT NULL DEFAULT 0,
			expert_review_credit_price_pesewas  INTEGER NOT NULL DEFAULT 0,
			expert_review_sla_hours             INTEGER NOT NULL DEFAULT 72,
			low_credit_threshold                INTEGER NOT NULL DEFAULT 5,
			renewal_reminder_days               INTEGER NOT NULL DEFAULT 7,
			dunning_days                        TEXT NOT NULL DEFAULT '1,3,5',
			proration_mode                      TEXT NOT NULL DEFAULT 'next_cycle',
			school_topup_enabled                BOOLEAN NOT NULL DEFAULT TRUE,
			sales_phone                         TEXT NOT NULL DEFAULT '',
			sales_whatsapp                      TEXT NOT NULL DEFAULT '',
			sales_email                         TEXT NOT NULL DEFAULT '',
			paystack_callback_url               TEXT NOT NULL DEFAULT '',
			updated_at                          TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_by                          TEXT NOT NULL DEFAULT ''
		)`,
		`INSERT INTO public.billing_settings (id)
		 VALUES (TRUE) ON CONFLICT (id) DO NOTHING`,
		`CREATE TABLE IF NOT EXISTS public.plans (
			id                       TEXT PRIMARY KEY,
			name                     TEXT NOT NULL,
			description              TEXT NOT NULL DEFAULT '',
			kind                     TEXT NOT NULL DEFAULT 'independent',
			is_free_tier             BOOLEAN NOT NULL DEFAULT false,
			price_per_student_month  INTEGER NOT NULL DEFAULT 0,
			price_per_student_term   INTEGER NOT NULL DEFAULT 0,
			currency                 TEXT NOT NULL DEFAULT 'GHS',
			active                   BOOLEAN NOT NULL DEFAULT true,
			billing_period           TEXT NOT NULL DEFAULT 'month',
			sort_order               INTEGER NOT NULL DEFAULT 0,
			ai_credits_included      INTEGER NOT NULL DEFAULT 0,
			expert_review_credits_included INTEGER NOT NULL DEFAULT 0,
			paystack_plan_code_test  TEXT NOT NULL DEFAULT '',
			paystack_plan_code_live  TEXT NOT NULL DEFAULT '',
			features                 JSONB NOT NULL DEFAULT '{}'::jsonb,
			limits                   JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at               TEXT NOT NULL DEFAULT '',
			updated_at               TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS public.plan_price_history (
			plan_id           TEXT NOT NULL,
			cycle             TEXT NOT NULL,
			price_per_student INTEGER NOT NULL DEFAULT 0,
			effective_from    TEXT NOT NULL,
			changed_at        TEXT NOT NULL DEFAULT '',
			changed_by        TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS plan_price_history_plan_cycle
		 ON public.plan_price_history (plan_id, cycle, effective_from)`,
		`CREATE TABLE IF NOT EXISTS public.subscriptions (
			tenant_id     TEXT PRIMARY KEY,
			plan_id       TEXT NOT NULL,
			billing_cycle TEXT NOT NULL DEFAULT 'month',
			period_start  TEXT NOT NULL DEFAULT '',
			period_end    TEXT NOT NULL DEFAULT '',
			status        TEXT NOT NULL DEFAULT 'testing',
			user_id       TEXT NOT NULL DEFAULT '',
			source        TEXT NOT NULL DEFAULT 'manual',
			notes         TEXT NOT NULL DEFAULT '',
			paystack_customer_code TEXT NOT NULL DEFAULT '',
			paystack_authorization_code TEXT NOT NULL DEFAULT '',
			paystack_email_token TEXT NOT NULL DEFAULT '',
			payer_email   TEXT NOT NULL DEFAULT '',
			paystack_plan_code TEXT NOT NULL DEFAULT '',
			next_payment_date TEXT NOT NULL DEFAULT '',
			cancel_at_period_end BOOLEAN NOT NULL DEFAULT FALSE,
			grace_until   TEXT NOT NULL DEFAULT '',
			last_payment_at TEXT NOT NULL DEFAULT '',
			last_payment_reference TEXT NOT NULL DEFAULT '',
			created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS public.tenant_usage (
			tenant_id        TEXT NOT NULL,
			month            TEXT NOT NULL,
			peak_students    INTEGER NOT NULL DEFAULT 0,
			classes          INTEGER NOT NULL DEFAULT 0,
			ai_pages         INTEGER NOT NULL DEFAULT 0,
			exports          INTEGER NOT NULL DEFAULT 0,
			ocr_cost_pesewas INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (tenant_id, month)
		)`,
	} {
		if _, err := p.db.ExecContext(contextTODO(), q); err != nil {
			return fmt.Errorf("platform schema: %w", err)
		}
	}
	return nil
}

// seedPlansIfEmpty installs the default catalogue once. An empty table means a
// fresh platform; a non-empty one is the super admin's catalogue and is never
// overwritten.
func (p *PostgresPlatform) seedPlansIfEmpty() error {
	var n int
	if err := p.db.QueryRowContext(contextTODO(),
		`SELECT COUNT(*) FROM public.plans`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	for _, plan := range domain.DefaultPlans(nowPlatform()) {
		if err := p.SavePlan(plan); err != nil {
			return err
		}
	}
	return nil
}

func nowPlatform() string {
	// Same display form the rest of the store uses; the platform never
	// compares this string, it is only shown in the admin screen.
	return time.Now().Format("2006-01-02 15:04")
}

func (p *PostgresPlatform) Settings() domain.PlatformSettings {
	var s domain.PlatformSettings
	err := p.db.QueryRowContext(contextTODO(),
		`SELECT billing_mode, enforcement_enabled, live_start_date, grace_days,
		        currency, default_billing_cycle, ai_credit_price_pesewas,
		        expert_review_credit_price_pesewas, expert_review_sla_hours,
		        low_credit_threshold, renewal_reminder_days, dunning_days,
		        proration_mode, school_topup_enabled, sales_phone, sales_whatsapp,
		        sales_email, paystack_callback_url, updated_by
		 FROM public.billing_settings WHERE id = TRUE`).
		Scan(&s.BillingMode, &s.EnforcementEnabled, &s.LiveStartDate, &s.GraceDays,
			&s.Currency, &s.DefaultBillingCycle, &s.AICreditPricePesewas,
			&s.ExpertReviewCreditPricePesewas, &s.ExpertReviewSLAHours,
			&s.LowCreditThreshold, &s.RenewalReminderDays, &s.DunningDays,
			&s.ProrationMode, &s.SchoolTopupEnabled, &s.SalesPhone, &s.SalesWhatsApp,
			&s.SalesEmail, &s.PaystackCallbackURL, &s.UpdatedBy)
	if err != nil {
		return domain.DefaultPlatformSettings()
	}
	return s
}

func (p *PostgresPlatform) SaveSettings(s domain.PlatformSettings) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO public.billing_settings
			(id, billing_mode, enforcement_enabled, live_start_date, grace_days,
			 currency, default_billing_cycle, ai_credit_price_pesewas,
			 expert_review_credit_price_pesewas, expert_review_sla_hours,
			 low_credit_threshold, renewal_reminder_days, dunning_days,
			 proration_mode, school_topup_enabled, sales_phone, sales_whatsapp,
			 sales_email, paystack_callback_url, updated_at, updated_by)
		VALUES (TRUE,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,now(),$19)
		ON CONFLICT (id) DO UPDATE SET
			billing_mode = EXCLUDED.billing_mode,
			enforcement_enabled = EXCLUDED.enforcement_enabled,
			live_start_date = EXCLUDED.live_start_date,
			grace_days = EXCLUDED.grace_days,
			currency = EXCLUDED.currency,
			default_billing_cycle = EXCLUDED.default_billing_cycle,
			ai_credit_price_pesewas = EXCLUDED.ai_credit_price_pesewas,
			expert_review_credit_price_pesewas = EXCLUDED.expert_review_credit_price_pesewas,
			expert_review_sla_hours = EXCLUDED.expert_review_sla_hours,
			low_credit_threshold = EXCLUDED.low_credit_threshold,
			renewal_reminder_days = EXCLUDED.renewal_reminder_days,
			dunning_days = EXCLUDED.dunning_days,
			proration_mode = EXCLUDED.proration_mode,
			school_topup_enabled = EXCLUDED.school_topup_enabled,
			sales_phone = EXCLUDED.sales_phone,
			sales_whatsapp = EXCLUDED.sales_whatsapp,
			sales_email = EXCLUDED.sales_email,
			paystack_callback_url = EXCLUDED.paystack_callback_url,
			updated_at = now(),
			updated_by = EXCLUDED.updated_by`,
		s.BillingMode, s.EnforcementEnabled, s.LiveStartDate, s.GraceDays,
		s.Currency, s.DefaultBillingCycle, s.AICreditPricePesewas,
		s.ExpertReviewCreditPricePesewas, s.ExpertReviewSLAHours,
		s.LowCreditThreshold, s.RenewalReminderDays, s.DunningDays,
		s.ProrationMode, s.SchoolTopupEnabled, s.SalesPhone, s.SalesWhatsApp,
		s.SalesEmail, s.PaystackCallbackURL, s.UpdatedBy)
	return err
}

func (p *PostgresPlatform) Plans() []domain.Plan {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT id, name, description, kind, is_free_tier, price_per_student_month,
		       price_per_student_term, currency, active, billing_period, sort_order,
		       ai_credits_included, expert_review_credits_included,
		       paystack_plan_code_test, paystack_plan_code_live, features, limits,
		       created_at, updated_at
		FROM public.plans`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []domain.Plan{}
	for rows.Next() {
		plan, err := scanPlan(rows)
		if err == nil {
			out = append(out, plan)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (p *PostgresPlatform) PlanByID(id string) (domain.Plan, bool) {
	row := p.db.QueryRowContext(contextTODO(), `
		SELECT id, name, description, kind, is_free_tier, price_per_student_month,
		       price_per_student_term, currency, active, billing_period, sort_order,
		       ai_credits_included, expert_review_credits_included,
		       paystack_plan_code_test, paystack_plan_code_live, features, limits,
		       created_at, updated_at
		FROM public.plans WHERE id = $1`, id)
	plan, err := scanPlan(row)
	return plan, err == nil
}

type rowScanner interface{ Scan(...any) error }

func scanPlan(row rowScanner) (domain.Plan, error) {
	var plan domain.Plan
	var features, limits []byte
	if err := row.Scan(&plan.ID, &plan.Name, &plan.Description, &plan.Kind,
		&plan.IsFreeTier, &plan.PricePerStudentMonth, &plan.PricePerStudentTerm,
		&plan.Currency, &plan.Active, &plan.BillingPeriod, &plan.SortOrder,
		&plan.AICreditsIncluded, &plan.ExpertReviewCreditsIncluded,
		&plan.PaystackPlanCodeTest, &plan.PaystackPlanCodeLive,
		&features, &limits, &plan.CreatedAt, &plan.UpdatedAt); err != nil {
		return domain.Plan{}, err
	}
	_ = json.Unmarshal(features, &plan.Features)
	_ = json.Unmarshal(limits, &plan.Limits)
	if plan.Features == nil {
		plan.Features = map[string]bool{}
	}
	if plan.Limits == nil {
		plan.Limits = map[string]*int{}
	}
	return plan, nil
}

func (p *PostgresPlatform) SavePlan(plan domain.Plan) error {
	features, _ := json.Marshal(plan.Features)
	limits, _ := json.Marshal(plan.Limits)
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO public.plans (id, name, description, kind, is_free_tier,
			price_per_student_month, price_per_student_term, currency, active,
			billing_period, sort_order, ai_credits_included,
			expert_review_credits_included, paystack_plan_code_test,
			paystack_plan_code_live, features, limits, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb,$17::jsonb,$18,$19)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name, description = EXCLUDED.description,
			kind = EXCLUDED.kind, is_free_tier = EXCLUDED.is_free_tier,
			price_per_student_month = EXCLUDED.price_per_student_month,
			price_per_student_term = EXCLUDED.price_per_student_term,
			currency = EXCLUDED.currency, active = EXCLUDED.active,
			billing_period = EXCLUDED.billing_period, sort_order = EXCLUDED.sort_order,
			ai_credits_included = EXCLUDED.ai_credits_included,
			expert_review_credits_included = EXCLUDED.expert_review_credits_included,
			paystack_plan_code_test = EXCLUDED.paystack_plan_code_test,
			paystack_plan_code_live = EXCLUDED.paystack_plan_code_live,
			features = EXCLUDED.features, limits = EXCLUDED.limits,
			updated_at = EXCLUDED.updated_at`,
		plan.ID, plan.Name, plan.Description, plan.Kind, plan.IsFreeTier,
		plan.PricePerStudentMonth, plan.PricePerStudentTerm, plan.Currency,
		plan.Active, plan.BillingPeriod, plan.SortOrder, plan.AICreditsIncluded,
		plan.ExpertReviewCreditsIncluded, plan.PaystackPlanCodeTest,
		plan.PaystackPlanCodeLive, string(features), string(limits),
		plan.CreatedAt, plan.UpdatedAt)
	return err
}

func (p *PostgresPlatform) DeletePlan(id string) error {
	_, err := p.db.ExecContext(contextTODO(), `DELETE FROM public.plans WHERE id = $1`, id)
	return err
}

func (p *PostgresPlatform) PriceHistory() []domain.PlanPriceHistory {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT plan_id, cycle, price_per_student, effective_from, changed_at, changed_by
		FROM public.plan_price_history ORDER BY effective_from`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []domain.PlanPriceHistory{}
	for rows.Next() {
		var h domain.PlanPriceHistory
		if rows.Scan(&h.PlanID, &h.Cycle, &h.PricePerStudent, &h.EffectiveFrom,
			&h.ChangedAt, &h.ChangedBy) == nil {
			out = append(out, h)
		}
	}
	return out
}

func (p *PostgresPlatform) AddPriceHistory(h domain.PlanPriceHistory) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO public.plan_price_history
			(plan_id, cycle, price_per_student, effective_from, changed_at, changed_by)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		h.PlanID, h.Cycle, h.PricePerStudent, h.EffectiveFrom, h.ChangedAt, h.ChangedBy)
	return err
}

func (p *PostgresPlatform) Subscription(tenantID string) (domain.Subscription, bool) {
	row := p.db.QueryRowContext(contextTODO(), `
		SELECT tenant_id, plan_id, billing_cycle, period_start, period_end, status,
		       user_id, source, notes, paystack_customer_code,
		       paystack_authorization_code, paystack_email_token, payer_email,
		       paystack_plan_code, next_payment_date, cancel_at_period_end,
		       grace_until, last_payment_at, last_payment_reference,
		       created_at, updated_at
		FROM public.subscriptions WHERE tenant_id = $1`, tenantID)
	sub, err := scanSubscription(row)
	return sub, err == nil
}

type subscriptionRow interface{ Scan(...any) error }

func scanSubscription(row subscriptionRow) (domain.Subscription, error) {
	var s domain.Subscription
	var created, updated time.Time
	err := row.Scan(&s.TenantID, &s.PlanID, &s.BillingCycle, &s.PeriodStart,
		&s.PeriodEnd, &s.Status, &s.UserID, &s.Source, &s.Notes,
		&s.PaystackCustomerCode, &s.PaystackAuthorizationCode,
		&s.PaystackEmailToken, &s.PayerEmail, &s.PaystackPlanCode,
		&s.NextPaymentDate, &s.CancelAtPeriodEnd, &s.GraceUntil,
		&s.LastPaymentAt, &s.LastPaymentReference, &created, &updated)
	if err != nil {
		return domain.Subscription{}, err
	}
	s.CreatedAt = created.Format("2006-01-02 15:04")
	s.UpdatedAt = updated.Format("2006-01-02 15:04")
	return s, nil
}

func (p *PostgresPlatform) SaveSubscription(s domain.Subscription) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO public.subscriptions
			(tenant_id, plan_id, billing_cycle, period_start, period_end, status,
			 user_id, source, notes, paystack_customer_code,
			 paystack_authorization_code, paystack_email_token, payer_email,
			 paystack_plan_code, next_payment_date, cancel_at_period_end,
			 grace_until, last_payment_at, last_payment_reference, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,now())
		ON CONFLICT (tenant_id) DO UPDATE SET
			plan_id = EXCLUDED.plan_id, billing_cycle = EXCLUDED.billing_cycle,
			period_start = EXCLUDED.period_start, period_end = EXCLUDED.period_end,
			status = EXCLUDED.status, user_id = EXCLUDED.user_id,
			source = EXCLUDED.source, notes = EXCLUDED.notes,
			paystack_customer_code = EXCLUDED.paystack_customer_code,
			paystack_authorization_code = EXCLUDED.paystack_authorization_code,
			paystack_email_token = EXCLUDED.paystack_email_token,
			payer_email = EXCLUDED.payer_email,
			paystack_plan_code = EXCLUDED.paystack_plan_code,
			next_payment_date = EXCLUDED.next_payment_date,
			cancel_at_period_end = EXCLUDED.cancel_at_period_end,
			grace_until = EXCLUDED.grace_until,
			last_payment_at = EXCLUDED.last_payment_at,
			last_payment_reference = EXCLUDED.last_payment_reference,
			updated_at = now()`,
		s.TenantID, s.PlanID, s.BillingCycle, s.PeriodStart, s.PeriodEnd,
		s.Status, s.UserID, s.Source, s.Notes, s.PaystackCustomerCode,
		s.PaystackAuthorizationCode, s.PaystackEmailToken, s.PayerEmail,
		s.PaystackPlanCode, s.NextPaymentDate, s.CancelAtPeriodEnd,
		s.GraceUntil, s.LastPaymentAt, s.LastPaymentReference)
	return err
}

func (p *PostgresPlatform) Subscriptions() []domain.Subscription {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT tenant_id, plan_id, billing_cycle, period_start, period_end, status,
		       user_id, source, notes, paystack_customer_code,
		       paystack_authorization_code, paystack_email_token, payer_email,
		       paystack_plan_code, next_payment_date, cancel_at_period_end,
		       grace_until, last_payment_at, last_payment_reference,
		       created_at, updated_at
		FROM public.subscriptions ORDER BY tenant_id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []domain.Subscription{}
	for rows.Next() {
		if s, err := scanSubscription(rows); err == nil {
			out = append(out, s)
		}
	}
	return out
}

func (p *PostgresPlatform) Usage(tenantID, month string) (domain.Usage, bool) {
	var u domain.Usage
	err := p.db.QueryRowContext(contextTODO(), `
		SELECT tenant_id, month, peak_students, classes, ai_pages, exports, ocr_cost_pesewas
		FROM public.tenant_usage WHERE tenant_id = $1 AND month = $2`, tenantID, month).
		Scan(&u.TenantID, &u.Month, &u.PeakStudents, &u.Classes, &u.AIPages,
			&u.Exports, &u.OCRCostPesewas)
	return u, err == nil
}

func (p *PostgresPlatform) SaveUsage(u domain.Usage) error {
	_, err := p.db.ExecContext(contextTODO(), `
		INSERT INTO public.tenant_usage
			(tenant_id, month, peak_students, classes, ai_pages, exports, ocr_cost_pesewas)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id, month) DO UPDATE SET
			peak_students = EXCLUDED.peak_students, classes = EXCLUDED.classes,
			ai_pages = EXCLUDED.ai_pages, exports = EXCLUDED.exports,
			ocr_cost_pesewas = EXCLUDED.ocr_cost_pesewas`,
		u.TenantID, u.Month, u.PeakStudents, u.Classes, u.AIPages, u.Exports,
		u.OCRCostPesewas)
	return err
}

func (p *PostgresPlatform) AllUsage() []domain.Usage {
	rows, err := p.db.QueryContext(contextTODO(), `
		SELECT tenant_id, month, peak_students, classes, ai_pages, exports, ocr_cost_pesewas
		FROM public.tenant_usage ORDER BY tenant_id, month`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []domain.Usage{}
	for rows.Next() {
		var u domain.Usage
		if rows.Scan(&u.TenantID, &u.Month, &u.PeakStudents, &u.Classes, &u.AIPages,
			&u.Exports, &u.OCRCostPesewas) == nil {
			out = append(out, u)
		}
	}
	return out
}
