-- 0014：部落订单交付记录增加按物品累计列。
-- 0.2.1 定稿退款必须遍历 items[] 逐项原路退回；delivered_qty 保留为总量用于份额与结算，
-- items 存 {"item_id": qty}，记录该成员在该订单上每种物品的累计交付量。
-- 可重复执行：列先查 information_schema。
SET NAMES utf8mb4;

SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'tribe_order_delivery' AND column_name = 'items'
);
SET @ddl := IF(@col_exists = 0,
    'ALTER TABLE tribe_order_delivery ADD COLUMN items TEXT NULL AFTER delivered_qty',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
