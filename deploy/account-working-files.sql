-- Working files (Core 0.119.0): what people are editing on the website, kept between
-- their keystrokes and Git (autosave and private drafts; internal/service/working_files.go).
-- Additive: a new table, compatible with older executables and schema v25, and kept on
-- rollback. Does not rewrite rows or component markers. Run as schema administrator,
-- then deploy/account-grants.sql. Until both are done the service keeps autosave off
-- (the website's Save works as before). Fresh installations already have it from
-- deploy/account-schema.sql.
SET SESSION lock_wait_timeout = 30;
CREATE TABLE IF NOT EXISTS metatrash_working_files (
    user_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    space VARCHAR(96) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    path VARCHAR(240) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    mode VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    base_state VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    base_text MEDIUMTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    text MEDIUMTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    pending TINYINT UNSIGNED NOT NULL,
    conflict TINYINT UNSIGNED NOT NULL DEFAULT 0,
    note VARCHAR(300) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
    dirty_since BIGINT NOT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    PRIMARY KEY (user_id, space, path),
    KEY metatrash_working_files_due (pending, mode),
    CONSTRAINT metatrash_working_files_user FOREIGN KEY (user_id)
        REFERENCES metatrash_users (user_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CONSTRAINT metatrash_working_files_mode CHECK (mode IN ('autosave', 'draft'))
) ENGINE=InnoDB;
