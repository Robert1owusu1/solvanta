-- =============================================================================
-- Parent result-release policy
-- =============================================================================
--
-- "immediate" is the historical behaviour and the default for existing
-- schools: a parent sees an approved result as soon as it is recorded.
-- "published" hides marks until the school publishes a report card for the
-- student's term. The API enforces the policy; the UI lets a school choose.

ALTER TABLE schools
    ADD COLUMN IF NOT EXISTS result_release TEXT NOT NULL DEFAULT 'immediate';

ALTER TABLE schools
    DROP CONSTRAINT IF EXISTS schools_result_release_check;

ALTER TABLE schools
    ADD CONSTRAINT schools_result_release_check
    CHECK (result_release IN ('immediate','published'));
