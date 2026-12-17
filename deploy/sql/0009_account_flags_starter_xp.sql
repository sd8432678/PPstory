-- 账号标记位：starter_xp（新手启动经验 60）用 flag 位保证一次性发放。
ALTER TABLE accounts
    ADD COLUMN flags BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER quest_counters;

-- 存量账号补发一次启动经验并置位（0.4.4 及以前创建时没有该奖励）。
UPDATE accounts
SET flags = flags | 1,
    exp = exp + 60
WHERE flags & 1 = 0;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0009_account_flags_starter_xp', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
