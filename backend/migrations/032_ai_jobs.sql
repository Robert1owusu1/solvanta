-- =============================================================================
-- Durable AI evaluation queue
-- =============================================================================
--
-- One row per whole-paper evaluation. The row is the queue: workers claim a
-- queued row atomically (FOR UPDATE SKIP LOCKED), so multiple application
-- processes can work safely and a restart does not lose jobs. A processing row
-- left older than the worker's stale threshold is reclaimable.

CREATE TABLE IF NOT EXISTS ai_jobs (
    id          TEXT PRIMARY KEY,
    draft_id    TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'queued'
                CHECK (status IN ('queued','processing','done','failed')),
    attempts    INT NOT NULL DEFAULT 0,
    last_error  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at  TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_ai_jobs_status_created ON ai_jobs(status, created_at);
CREATE INDEX IF NOT EXISTS idx_ai_jobs_draft ON ai_jobs(draft_id);
