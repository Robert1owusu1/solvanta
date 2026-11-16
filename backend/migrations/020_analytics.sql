-- Phase 4 — Analytics.
--
-- The analytic endpoints are projections of data the school already holds;
-- the only new persisted configuration is the scoring-profile catalogue: a
-- named composition of report weights, plus the departments that use it.
-- Additive and idempotent.

CREATE TABLE IF NOT EXISTS scoring_profiles (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    class_names    JSONB NOT NULL DEFAULT '[]'::jsonb,
    components     JSONB NOT NULL DEFAULT '[]'::jsonb,
    active         BOOLEAN NOT NULL DEFAULT TRUE,
    created_by     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_edited_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS scoring_profiles_active_idx
    ON scoring_profiles (active, name);

-- A profile × department (optionally × academic year) link. The same profile
-- may serve more than one department; the weights stay in one place.
CREATE TABLE IF NOT EXISTS scoring_profile_links (
    id               TEXT PRIMARY KEY,
    profile_id       TEXT NOT NULL REFERENCES scoring_profiles (id) ON DELETE CASCADE,
    department_id    TEXT NOT NULL,
    academic_year_id TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS scoring_profile_links_profile_idx
    ON scoring_profile_links (profile_id);
CREATE INDEX IF NOT EXISTS scoring_profile_links_department_idx
    ON scoring_profile_links (department_id);
