-- 策划 0.5.2：邻居推荐（四因子）与订单绝对刷新点。
-- 全部为加列/建表，可低峰执行；脚本可重复执行（staging 重置时会重跑）。
SET NAMES utf8mb4;

-- 1. 最近登录时间（epoch 秒）。服务端权威，邻居活跃度只看它。
--    线上库没有 last_logout_at（0001 起就没有该列），回填口径为 created_at。
SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'last_login_at'
);
SET @ddl := IF(@col_exists = 0,
    'ALTER TABLE accounts ADD COLUMN last_login_at BIGINT NOT NULL DEFAULT 0 AFTER last_refill_at',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

UPDATE accounts SET last_login_at = FLOOR(created_at / 1000) WHERE last_login_at = 0;

SET @idx_exists := (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND index_name = 'idx_accounts_last_login'
);
SET @ddl := IF(@idx_exists = 0,
    'ALTER TABLE accounts ADD INDEX idx_accounts_last_login (last_login_at)',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- 2. 部落 ID：阶段 1 恒为 NULL，索引留到阶段 2 再加（当前没有部落表可 join）。
SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'tribe_id'
);
SET @ddl := IF(@col_exists = 0,
    'ALTER TABLE accounts ADD COLUMN tribe_id BIGINT NULL AFTER last_login_at',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- 3. 邻居新鲜度：我上次偷他的时间。无记录视为“7 天内没偷过”（1.0）。
CREATE TABLE IF NOT EXISTS neighbor_pair (
    player_id       VARCHAR(48) NOT NULL,
    target_id       VARCHAR(48) NOT NULL,
    last_stolen_at  BIGINT      NOT NULL,
    PRIMARY KEY (player_id, target_id),
    CONSTRAINT fk_neighbor_pair_player FOREIGN KEY (player_id) REFERENCES accounts (id) ON DELETE CASCADE,
    CONSTRAINT fk_neighbor_pair_target FOREIGN KEY (target_id) REFERENCES accounts (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='邻居新鲜度（小偷→目标最近一次偷菜时间）';

-- 4. 订单槽位刷新状态。last_refill_point 是刷新幂等的唯一依据（不累加时间）。
CREATE TABLE IF NOT EXISTS order_slot_state (
    player_id          VARCHAR(48) NOT NULL,
    last_refill_point  BIGINT      NOT NULL DEFAULT 0 COMMENT '最近一次已处理的刷新点（毫秒）',
    slots              JSON        NULL COMMENT '槽位快照：按槽位顺序的订单 ID',
    updated_at         BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (player_id),
    CONSTRAINT fk_order_slot_state_player FOREIGN KEY (player_id) REFERENCES accounts (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='订单槽位刷新状态';

-- 上线初始化：把 last_refill_point 对齐到当前最近的刷新点（上海 0/6/12/18），
-- 否则新二进制上线瞬间会因 0 值连补一次。这里用 UTC+8 的整数运算，避免 CONVERT_TZ 依赖时区表。
SET @now := UNIX_TIMESTAMP();
SET @sh := @now + 8 * 3600;
SET @sh_day := @sh - MOD(@sh, 86400);
SET @sh_hour := FLOOR((@sh - @sh_day) / 3600);
SET @slot_hour := CASE
    WHEN @sh_hour >= 18 THEN 18
    WHEN @sh_hour >= 12 THEN 12
    WHEN @sh_hour >= 6  THEN 6
    ELSE 0 END;
SET @latest := (@sh_day + @slot_hour * 3600) - 8 * 3600;

INSERT INTO order_slot_state (player_id, last_refill_point, slots, updated_at)
SELECT id, @latest * 1000, JSON_ARRAY(), UNIX_TIMESTAMP() * 1000 FROM accounts
ON DUPLICATE KEY UPDATE player_id = player_id;

-- 回滚 0.4.7 时旧二进制只读 accounts.last_refill_at，这里同步一份，避免回滚后立刻补单。
UPDATE accounts SET last_refill_at = @latest * 1000 WHERE last_refill_at < @latest * 1000;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0011_neighbors_order_slots', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
