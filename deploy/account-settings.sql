-- Account settings (Core 0.139.0): small website choices kept with the account, so every
-- browser a person signs in from has them; the first is where their tools sit
-- (internal/service/account_settings.go). Additive: a new table, compatible with older
-- executables and schema v25, and kept on rollback. Does not rewrite rows or component
-- markers. Run as schema administrator, then deploy/account-grants.sql. Until both are
-- done the website keeps these settings in each browser, as before. Fresh installations
-- already have it from deploy/account-schema.sql.
SET SESSION lock_wait_timeout = 30;
CREATE TABLE IF NOT EXISTS metatrash_account_settings (
    user_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    data TEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    updated_at BIGINT NOT NULL,
    PRIMARY KEY (user_id, name),
    CONSTRAINT metatrash_account_settings_user FOREIGN KEY (user_id)
        REFERENCES metatrash_users (user_id) ON DELETE RESTRICT ON UPDATE RESTRICT
) ENGINE=InnoDB;
