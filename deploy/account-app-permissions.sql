-- App permissions (Core 0.122.0): each connected app's switches on each space
-- (internal/service/app_abilities.go). NULL keeps the defaults of the row's
-- permission, so every app connected before keeps exactly what it had.
-- Additive: compatible with older executables and schema v25, and kept on
-- rollback. Does not rewrite rows or component markers. Run as schema
-- administrator, then deploy/account-grants.sql (its UPDATE (permission,
-- abilities) needs this column). Until both are done the switches stay at
-- their defaults and can't be changed. Fresh installations already have it
-- from deploy/account-schema.sql.
SET SESSION lock_wait_timeout = 30;
ALTER TABLE metatrash_oauth_grant_spaces
    ADD COLUMN IF NOT EXISTS abilities SMALLINT UNSIGNED NULL;
