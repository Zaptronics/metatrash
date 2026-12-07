-- Live editing (Core 0.123.0): files edited together on the website, kept between the
-- editors' changes and Git (internal/service/live_documents.go). Every change is stored
-- here before the editor hears it was taken; the text every 100 changes and at each
-- commit. Additive: two new tables, compatible with older executables and schema v25,
-- and kept on rollback. Run as schema administrator, then deploy/account-grants.sql.
-- Until both are done the service keeps live editing off (the website autosaves as in
-- 0.119.0). Fresh installations already have them from deploy/account-schema.sql.
SET SESSION lock_wait_timeout = 30;
CREATE TABLE IF NOT EXISTS metatrash_live_documents (
    space VARCHAR(96) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    path VARCHAR(240) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    space_ref VARCHAR(96) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    file_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    base_state VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    base_text MEDIUMTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    text MEDIUMTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    text_version BIGINT NOT NULL,
    version BIGINT NOT NULL,
    crlf TINYINT UNSIGNED NOT NULL DEFAULT 0,
    pending TINYINT UNSIGNED NOT NULL DEFAULT 0,
    conflict TINYINT UNSIGNED NOT NULL DEFAULT 0,
    note VARCHAR(300) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
    authors VARCHAR(1700) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
    dirty_since BIGINT NOT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    PRIMARY KEY (space, path),
    KEY metatrash_live_documents_due (pending, conflict)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS metatrash_live_updates (
    space VARCHAR(96) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    path VARCHAR(240) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    version BIGINT NOT NULL,
    client_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    user_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    changes MEDIUMTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    created_at BIGINT NOT NULL,
    PRIMARY KEY (space, path, version)
) ENGINE=InnoDB;
