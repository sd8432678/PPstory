-- 新手链进度：已完成步数与 harvest_count 类步骤的计数器。
ALTER TABLE accounts
    ADD COLUMN quest_step INT NOT NULL DEFAULT 0 AFTER plot_count,
    ADD COLUMN quest_counters JSON NULL AFTER quest_step;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0008_newbie_chain', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
