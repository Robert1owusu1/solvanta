-- =============================================================================
-- Session invalidation version
-- =============================================================================
-- Access tokens carry the user's token version. Changing/resetting a password
-- (or banning a staff account) increments it, so every token issued before the
-- change is refused even after a restart and on every API process. The JTI
-- denylist is still used for ordinary logout, but it is deliberately in-memory.
ALTER TABLE users ADD COLUMN IF NOT EXISTS token_version INT NOT NULL DEFAULT 0;
