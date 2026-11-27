-- =============================================================================
-- AI marking: provider-backed draft evaluations and their usage ledger
-- =============================================================================
--
-- The deterministic matching draft remains the default. These columns record
-- when a draft was produced by an AI provider, which model, what it cost and
-- how confident the provider was. An AI draft is still only a proposal: the
-- existing finalize path is unchanged and requires a teacher.
--
-- The usage ledger is append-only. A retry writes a second row; nothing is
-- silently overwritten, so spend can always be audited.

ALTER TABLE marking_drafts
    ADD COLUMN IF NOT EXISTS evaluator       TEXT NOT NULL DEFAULT 'matching',
    ADD COLUMN IF NOT EXISTS ai_model        TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS ai_cost_pesewas INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS ai_confidence   NUMERIC(4,3) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS ai_warnings     JSONB NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE marking_draft_answers
    ADD COLUMN IF NOT EXISTS confidence      NUMERIC(4,3) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS explanation     TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS expected_answer TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS corrected_answer TEXT NOT NULL DEFAULT '';

-- Statuses are widened for the asynchronous AI evaluation. Drop any existing
-- check constraint that mentions status (its generated name is not part of the
-- contract) and install one current constraint.
DO $$
DECLARE c record;
BEGIN
    FOR c IN
        SELECT conname FROM pg_constraint
        WHERE conrelid = 'marking_drafts'::regclass
          AND contype = 'c'
          AND pg_get_constraintdef(oid) ILIKE '%status%'
    LOOP
        EXECUTE 'ALTER TABLE marking_drafts DROP CONSTRAINT ' || quote_ident(c.conname);
    END LOOP;
END $$;

ALTER TABLE marking_drafts
    ADD CONSTRAINT marking_drafts_status_check
    CHECK (status IN ('draft','finalized','discarded','processing','failed'));

CREATE TABLE IF NOT EXISTS ai_usage (
    id               TEXT PRIMARY KEY,
    assessment_id    TEXT NOT NULL DEFAULT '',
    student_id       TEXT NOT NULL DEFAULT '',
    question_number  INT NOT NULL DEFAULT 0,
    provider         TEXT NOT NULL,
    model            TEXT NOT NULL,
    prompt_tokens    INT NOT NULL DEFAULT 0,
    output_tokens    INT NOT NULL DEFAULT 0,
    total_tokens     INT NOT NULL DEFAULT 0,
    cost_pesewas     INT NOT NULL DEFAULT 0,
    duration_ms      BIGINT NOT NULL DEFAULT 0,
    retries          INT NOT NULL DEFAULT 0,
    status           TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok','invalid','error')),
    error            TEXT NOT NULL DEFAULT '',
    created_by       TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_ai_usage_assessment ON ai_usage(assessment_id);
CREATE INDEX IF NOT EXISTS idx_ai_usage_student ON ai_usage(student_id);
CREATE INDEX IF NOT EXISTS idx_ai_usage_created ON ai_usage(created_at);
