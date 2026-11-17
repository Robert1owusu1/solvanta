-- Compliance reports (EduMetrics parity, Phase 6e).
--
-- One row per generated snapshot. A report is never edited after it is filed:
-- re-generating writes a new row, so a return sent to the district keeps the
-- enrolment it was built from even after a pupil transfers. The columns, rows
-- and summary are the snapshot itself; the CSV a school downloads is formatted
-- from them, with no second formatter and no separate EMIS table.
--
-- Additive and idempotent, like every migration after 001.

CREATE TABLE IF NOT EXISTS compliance_reports (
    id           TEXT PRIMARY KEY,
    report_type  TEXT NOT NULL
                 CHECK (report_type IN ('ENROLLMENT','ATTENDANCE',
                          'ASSESSMENT_OUTCOMES','FINANCIAL_SUMMARY','GES_EMIS')),
    status       TEXT NOT NULL DEFAULT 'READY'
                 CHECK (status IN ('READY','FAILED')),
    parameters   JSONB NOT NULL DEFAULT '{}'::jsonb,
    report_columns JSONB NOT NULL DEFAULT '[]'::jsonb,
    data_rows    JSONB NOT NULL DEFAULT '[]'::jsonb,
    summary      JSONB NOT NULL DEFAULT '{}'::jsonb,
    generated_by TEXT NOT NULL DEFAULT '',
    generated_at TEXT NOT NULL,
    error        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS compliance_reports_recent_idx
    ON compliance_reports (report_type, generated_at DESC);
