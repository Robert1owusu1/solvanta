-- Phase 1 — Structure & people.
--
-- School configuration tables that the client never mirrors: academic years,
-- the explicit class↔subject and staff-allocation registers, departments, and
-- the guardian-link request workflow. Additive and idempotent.

-- Account banning (leaders only). An expired ban no longer applies but the
-- record is kept until a leader lifts it or a new ban overwrites it.
ALTER TABLE users ADD COLUMN IF NOT EXISTS banned BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS ban_reason TEXT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS ban_expires DATE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS banned_at TEXT;

-- contentEditor writes curriculum content (question bank, resources) and
-- nothing else; accountant is the finance-only seat added in Phase 2.
-- Recreate the check so existing databases (which may already hold rows with
-- either role) accept them.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN
    ('superAdmin','schoolAdmin','headteacher','teacher','parent','student','staff',
     'educationAuthority','contentEditor','accountant'));

-- Academic years. `terms` is the year's SchoolTerm list, kept in one column
-- because a term is only meaningful inside its year. Only one row is current.
CREATE TABLE IF NOT EXISTS academic_years (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    start_date DATE,
    end_date   DATE,
    is_current BOOLEAN NOT NULL DEFAULT FALSE,
    terms      JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Departments group curriculum subjects; the head is a staff account.
CREATE TABLE IF NOT EXISTS departments (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    head_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    subject_ids  JSONB NOT NULL DEFAULT '[]'::jsonb,
    notes        TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Which subjects a class studies in a year. Sparse: a missing row means the
-- class does not study that subject. academic_year_id is '' for "not tied to
-- a year" rather than NULL so the primary key can cover it.
CREATE TABLE IF NOT EXISTS class_subjects (
    class_id         TEXT NOT NULL REFERENCES class_rooms(id) ON DELETE CASCADE,
    subject_id       TEXT NOT NULL,
    academic_year_id TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (class_id, subject_id, academic_year_id)
);

-- Explicit "who teaches what": one row per teacher × class × subject × year
-- (optionally term). is_main_teacher marks the class teacher.
CREATE TABLE IF NOT EXISTS staff_assignments (
    id               TEXT PRIMARY KEY,
    user_id          TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    class_id         TEXT NOT NULL REFERENCES class_rooms(id) ON DELETE CASCADE,
    subject_id       TEXT NOT NULL,
    academic_year_id TEXT NOT NULL DEFAULT '',
    term             TEXT NOT NULL DEFAULT '',
    is_main_teacher  BOOLEAN NOT NULL DEFAULT FALSE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS staff_assignments_user_idx ON staff_assignments (user_id);
CREATE INDEX IF NOT EXISTS staff_assignments_class_idx ON staff_assignments (class_id);

-- A parent asking to be linked to a child. student_id is not a foreign key:
-- an unknown id is accepted, flagged, and cannot be approved.
CREATE TABLE IF NOT EXISTS guardian_link_requests (
    id             TEXT PRIMARY KEY,
    parent_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    student_id     TEXT NOT NULL,
    relation       TEXT,
    note           TEXT,
    status         TEXT NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending','approved','rejected')),
    student_found  BOOLEAN NOT NULL DEFAULT FALSE,
    decided_by     TEXT,
    decided_at     TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS guardian_link_requests_status_idx
    ON guardian_link_requests (status);
CREATE INDEX IF NOT EXISTS guardian_link_requests_parent_idx
    ON guardian_link_requests (parent_user_id);
