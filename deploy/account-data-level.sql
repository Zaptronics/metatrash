-- Members who change data only (Core 0.148.0): metatrash_memberships and
-- metatrash_invitations accept agent_permission 'read_data' beside
-- 'read_only' and 'read_write'. Such a member changes notes' properties
-- (bases, Kanban, calendars, task lists) without Editing, and nothing else;
-- their connected apps only read.
-- Additive: compatible with older executables and schema v25 (an older
-- executable treats read_data as read_only), and kept on rollback. Does not
-- rewrite rows or component markers. Run as schema administrator. Fresh
-- installations already have it from deploy/account-schema.sql.
SET SESSION lock_wait_timeout = 30;
ALTER TABLE metatrash_memberships
    DROP CONSTRAINT IF EXISTS metatrash_memberships_agent_permission;
ALTER TABLE metatrash_memberships
    ADD CONSTRAINT metatrash_memberships_agent_permission
        CHECK (agent_permission IN ('read_only', 'read_data', 'read_write'));
ALTER TABLE metatrash_invitations
    DROP CONSTRAINT IF EXISTS metatrash_invitations_agent_permission;
ALTER TABLE metatrash_invitations
    ADD CONSTRAINT metatrash_invitations_agent_permission
        CHECK (agent_permission IN ('read_only', 'read_data', 'read_write'));
