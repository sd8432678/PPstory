-- 订单刷新点：过期不立即补单，到达刷新点才统一补满槽位。
-- last_refill_at 记录最近一次刷新点的毫秒时间戳，0 表示从未补过单。
-- 用 information_schema 判断后再改，脚本可重复执行（staging 重置时会重跑）。
SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'last_refill_at'
);
SET @ddl := IF(@col_exists = 0,
    'ALTER TABLE accounts ADD COLUMN last_refill_at BIGINT NOT NULL DEFAULT 0 AFTER flags',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0010_order_refill', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
