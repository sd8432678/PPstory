-- 0014_tribe_delivery_items 回滚脚本：仅用于回退交付分项列。
-- 注意：回滚后无法再按物品逐项退款，执行前先备份 tribe_order_delivery。
SET NAMES utf8mb4;

SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'tribe_order_delivery' AND column_name = 'items'
);
SET @ddl := IF(@col_exists = 1,
    'ALTER TABLE tribe_order_delivery DROP COLUMN items',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
