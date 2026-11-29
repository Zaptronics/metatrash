-- Solo spaces (Core 0.108.0): a space only ever its owner's (Collumii's Private
-- space). 1 marks one; 0, the default, every other space.
-- Additive: compatible with older executables and schema v25, and kept on rollback.
-- Does not rewrite rows or component markers. Needs no new grant: the service
-- account already has SELECT and INSERT on metatrash_spaces. Run as schema
-- administrator. Fresh installations already have it from deploy/account-schema.sql.
SET SESSION lock_wait_timeout = 30;
ALTER TABLE metatrash_spaces
    ADD COLUMN IF NOT EXISTS solo TINYINT UNSIGNED NOT NULL DEFAULT 0;
