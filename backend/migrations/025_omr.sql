-- OMR bubble sheets (EduMetrics parity, Phase 6d).
--
-- A job is one scanned page. The detector's reading is stored as JSONB beside
-- the job; a reviewer's corrections live in their own column so the original
-- reading is never overwritten. A recorded score is derived from the answer
-- key and the assessment's max score — there is no stored "computed" mark that
-- a later key edit could silently change, and the audit chain keeps every
-- replacement.
--
-- Additive and idempotent, like every migration after 001.

CREATE TABLE IF NOT EXISTS omr_templates (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    grid        JSONB NOT NULL,
    id_box      JSONB NOT NULL,
    active      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- Retiring a template frees its name for a replacement, while the archived row
-- keeps reading the sheets it printed.
CREATE UNIQUE INDEX IF NOT EXISTS omr_templates_name_uq
    ON omr_templates (lower(name)) WHERE active;

CREATE TABLE IF NOT EXISTS omr_assessments (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    subject_id       TEXT NOT NULL DEFAULT '',
    class_id         TEXT NOT NULL DEFAULT '',
    year_id          TEXT NOT NULL DEFAULT '',
    term_id          TEXT NOT NULL DEFAULT '',
    type             TEXT NOT NULL DEFAULT 'EXAM',
    max_score        INTEGER NOT NULL CHECK (max_score > 0),
    assessment_date  TEXT NOT NULL DEFAULT '',
    draft_id         TEXT NOT NULL DEFAULT '',
    created_by       TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS omr_assessments_class_idx
    ON omr_assessments (class_id, created_at DESC);

-- One key per assessment: re-keying replaces the row rather than leaving two
-- contradictory keys for the same paper.
CREATE TABLE IF NOT EXISTS omr_answer_keys (
    id            TEXT PRIMARY KEY,
    assessment_id TEXT NOT NULL UNIQUE
                  REFERENCES omr_assessments(id) ON DELETE CASCADE,
    template_id   TEXT NOT NULL,
    answers       JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by    TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS omr_jobs (
    id            TEXT PRIMARY KEY,
    assessment_id TEXT NOT NULL
                  REFERENCES omr_assessments(id) ON DELETE CASCADE,
    answer_key_id TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'QUEUED'
                  CHECK (status IN ('QUEUED','PROCESSING','COMPLETED',
                                    'REVIEW_REQUIRED','FAILED')),
    error         TEXT NOT NULL DEFAULT '',
    reading       JSONB NOT NULL DEFAULT '{}'::jsonb,
    corrections   JSONB NOT NULL DEFAULT '{}'::jsonb,
    grade         JSONB NOT NULL DEFAULT '{}'::jsonb,
    student_id    TEXT NOT NULL DEFAULT '',
    student_index TEXT NOT NULL DEFAULT '',
    attempts      INTEGER NOT NULL DEFAULT 0,
    reviewed_by   TEXT NOT NULL DEFAULT '',
    reviewed_at   TEXT NOT NULL DEFAULT '',
    created_by    TEXT NOT NULL DEFAULT '',
    at            TEXT NOT NULL,
    updated_at    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS omr_jobs_assessment_idx
    ON omr_jobs (assessment_id, status, at DESC);

-- One current score per pupil per assessment. A re-mark replaces it; the audit
-- entry records what the previous mark was.
CREATE TABLE IF NOT EXISTS omr_scores (
    id            TEXT PRIMARY KEY,
    assessment_id TEXT NOT NULL
                  REFERENCES omr_assessments(id) ON DELETE CASCADE,
    student_id    TEXT NOT NULL,
    score         INTEGER NOT NULL CHECK (score >= 0),
    source        TEXT NOT NULL CHECK (source IN ('omr','review','manual')),
    job_id        TEXT NOT NULL DEFAULT '',
    recorded_by   TEXT NOT NULL DEFAULT '',
    at            TEXT NOT NULL,
    UNIQUE (assessment_id, student_id)
);
CREATE INDEX IF NOT EXISTS omr_scores_assessment_idx
    ON omr_scores (assessment_id);
