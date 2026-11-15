-- Phase 3 — Records, report cards & transcripts.
--
-- Official documents and their shared configuration. Snapshots are JSONB and
-- never edited after creation: a transcript can be revoked but not rewritten,
-- and a report card is versioned per student/term. Additive and idempotent.

-- A transcript is generated from marks already in the ledger, then frozen.
-- The id doubles as the public verification token, so it must be unguessable:
-- the server mints it from crypto/rand rather than the readable sequence ids
-- used for internal records.
CREATE TABLE IF NOT EXISTS transcripts (
    id           TEXT PRIMARY KEY,
    student_id   TEXT NOT NULL,
    student_name TEXT NOT NULL DEFAULT '',
    class_id     TEXT NOT NULL DEFAULT '',
    year         TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active','revoked')),
    reason       TEXT,
    snapshot     JSONB NOT NULL,
    generated_by TEXT NOT NULL DEFAULT '',
    generated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_by   TEXT,
    revoked_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS transcripts_student_idx ON transcripts (student_id, generated_at DESC);
CREATE INDEX IF NOT EXISTS transcripts_status_idx ON transcripts (status);

-- One bulk run: a whole class's transcripts, zipped for download.
CREATE TABLE IF NOT EXISTS transcript_batches (
    id             TEXT PRIMARY KEY,
    class_id       TEXT NOT NULL,
    term           TEXT NOT NULL DEFAULT '',
    transcript_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    count          INTEGER NOT NULL DEFAULT 0,
    created_by     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS transcript_batches_created_idx ON transcript_batches (created_at DESC);

-- Published report cards. Version increments per student + term; every
-- version is kept, so an already-handed-out PDF can be reproduced exactly.
CREATE TABLE IF NOT EXISTS published_report_cards (
    id            TEXT PRIMARY KEY,
    student_id    TEXT NOT NULL,
    student_name  TEXT NOT NULL DEFAULT '',
    class_id      TEXT NOT NULL DEFAULT '',
    term          TEXT NOT NULL DEFAULT '',
    year          TEXT NOT NULL DEFAULT '',
    version       INTEGER NOT NULL DEFAULT 1,
    template_id   TEXT NOT NULL DEFAULT '',
    snapshot      JSONB NOT NULL,
    published_by  TEXT NOT NULL DEFAULT '',
    published_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (student_id, term, version)
);
CREATE INDEX IF NOT EXISTS published_report_cards_student_idx
    ON published_report_cards (student_id, term, version DESC);
CREATE INDEX IF NOT EXISTS published_report_cards_class_idx
    ON published_report_cards (class_id, published_at DESC);

-- Server-managed report-card layouts. Config holds the layout's own JSON.
CREATE TABLE IF NOT EXISTS report_card_templates (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    layout     TEXT NOT NULL DEFAULT 'terminal'
               CHECK (layout IN ('terminal','modern','transcript')),
    config     JSONB NOT NULL DEFAULT '{}'::jsonb,
    active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS report_card_templates_active_idx
    ON report_card_templates (active, name);

-- Reusable remarks bank, filterable by subject/term/level.
CREATE TABLE IF NOT EXISTS report_card_remarks (
    id          TEXT PRIMARY KEY,
    text        TEXT NOT NULL,
    subject_id  TEXT NOT NULL DEFAULT '',
    term        TEXT NOT NULL DEFAULT '',
    level       TEXT NOT NULL DEFAULT '',
    tags        JSONB NOT NULL DEFAULT '[]'::jsonb,
    author_id   TEXT NOT NULL DEFAULT '',
    author_name TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS report_card_remarks_filters_idx
    ON report_card_remarks (subject_id, term, level);
