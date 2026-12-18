-- 0015 回滚：退回旧版按帮助者的唯一键，并移除守夜表与索引。
-- 注意：回滚前需清理同一地块被多人互助的数据，否则旧唯一键可以正常建立（它是更宽的键，不会冲突）。
SET NAMES utf8mb4;

SET @idx_exists := (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'tribe_aid_log' AND index_name = 'uk_aid_plot_day'
);
SET @ddl := IF(@idx_exists > 0, 'ALTER TABLE tribe_aid_log DROP INDEX uk_aid_plot_day', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @idx_exists := (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'tribe_aid_log' AND index_name = 'uk_aid_once'
);
SET @ddl := IF(@idx_exists = 0,
    'ALTER TABLE tribe_aid_log ADD UNIQUE KEY uk_aid_once (helper_id, target_id, action, plot_index, day_start_at)',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @idx_exists := (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND index_name = 'idx_accounts_tribe'
);
SET @ddl := IF(@idx_exists > 0, 'ALTER TABLE accounts DROP INDEX idx_accounts_tribe', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

DROP TABLE IF EXISTS tribe_guard;
