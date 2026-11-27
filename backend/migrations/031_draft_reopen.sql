-- =============================================================================
-- Leader-authorized reopen of a finalized paper
-- =============================================================================
--
-- A school leader may reopen a paper they could not normally finalize (for
-- example a classroom exercise in a finished term). The finalize handler
-- checks this authorization flag, so the correction is explicit and auditable.

ALTER TABLE marking_drafts
    ADD COLUMN IF NOT EXISTS reopened_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS reopened_at TIMESTAMPTZ;
