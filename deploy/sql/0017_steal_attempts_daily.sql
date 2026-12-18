-- 阶段 1 偷菜：攻方每日次数计数（04:00 游戏日重置）。
CREATE TABLE IF NOT EXISTS steal_attempts_daily (
    account_id   VARCHAR(48) NOT NULL,
    day_start_at BIGINT      NOT NULL,
    used         INT         NOT NULL DEFAULT 0,
    updated_at   BIGINT      NOT NULL,
    PRIMARY KEY (account_id, day_start_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='攻方每日偷菜次数';
