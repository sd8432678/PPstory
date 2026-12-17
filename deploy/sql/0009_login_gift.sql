-- 登录礼包：一次性领取标记，防止重复发放。
ALTER TABLE accounts
    ADD COLUMN login_gift_claimed TINYINT NOT NULL DEFAULT 0 AFTER quest_counters;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0009_login_gift', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
