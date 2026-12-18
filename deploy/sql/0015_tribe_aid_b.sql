-- 阶段 2（部落互助）B 批：守夜 buff 表 + 互助流水唯一键修正 + 邻居过滤索引。
-- 可在有数据库上执行；索引/唯一键变更前先查 information_schema，可重复执行。
SET NAMES utf8mb4;

-- 1. 守夜 buff。同一目标只保留一条，重复守夜只刷新 expires_at（不叠加）。
CREATE TABLE IF NOT EXISTS tribe_guard (
    target_id  VARCHAR(48) NOT NULL,
    tribe_id   BIGINT      NOT NULL,
    helper_id  VARCHAR(48) NOT NULL DEFAULT '',
    expires_at BIGINT      NOT NULL,
    updated_at BIGINT      NOT NULL,
    PRIMARY KEY (target_id),
    KEY idx_tribe_guard_tribe (tribe_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落守夜 buff';

-- 2. 互助流水的“每地块每日 1 次”必须对全部落生效，不能按帮助者各算一次。
--    旧唯一键 (helper_id, target_id, action, plot_index, day_start_at) 会把两个成员分别帮收同一地块放行。
SET @idx_exists := (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'tribe_aid_log' AND index_name = 'uk_aid_once'
);
SET @ddl := IF(@idx_exists > 0, 'ALTER TABLE tribe_aid_log DROP INDEX uk_aid_once', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @idx_exists := (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'tribe_aid_log' AND index_name = 'uk_aid_plot_day'
);
SET @ddl := IF(@idx_exists = 0,
    'ALTER TABLE tribe_aid_log ADD UNIQUE KEY uk_aid_plot_day (target_id, action, plot_index, day_start_at)',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- 3. 邻居候选同部落过滤：accounts(tribe_id)。tribe_member 的 PRIMARY KEY (tribe_id, account_id)
--    已经是 (tribe_id, player_id) 口径的覆盖索引，无需重复创建。
SET @idx_exists := (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND index_name = 'idx_accounts_tribe'
);
SET @ddl := IF(@idx_exists = 0, 'ALTER TABLE accounts ADD INDEX idx_accounts_tribe (tribe_id)', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
