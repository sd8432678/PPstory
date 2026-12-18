-- 订单经验在生成时封盘，需要独立列持久化。
ALTER TABLE orders
    ADD COLUMN reward_exp BIGINT NOT NULL DEFAULT 0 AFTER reward_coins;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0006_order_reward_exp', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
