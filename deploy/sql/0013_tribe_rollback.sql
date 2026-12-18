-- 0013_tribe 回滚脚本：仅用于回退阶段 2 A 批结构。
-- 注意：回滚会丢弃部落数据；执行前先 mysqldump。
SET NAMES utf8mb4;

DROP TABLE IF EXISTS tribe_warehouse_log;
DROP TABLE IF EXISTS tribe_warehouse;
DROP TABLE IF EXISTS tribe_order_delivery;
DROP TABLE IF EXISTS tribe_order;
DROP TABLE IF EXISTS tribe_aid_log;
DROP TABLE IF EXISTS tribe_aid_daily;
DROP TABLE IF EXISTS tribe_member;
DROP TABLE IF EXISTS tribe;

SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'tribe_cooldown_until'
);
SET @ddl := IF(@col_exists > 0, 'ALTER TABLE accounts DROP COLUMN tribe_cooldown_until', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'tribe_cooldown_scope'
);
SET @ddl := IF(@col_exists > 0, 'ALTER TABLE accounts DROP COLUMN tribe_cooldown_scope', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
