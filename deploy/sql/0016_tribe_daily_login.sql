-- 阶段 2（部落互助）每日首登 TP 幂等记录。
-- 主键 (account_id, day_start_at) 保证同一账号每个游戏日只发一次；退出/加入部落不重复发。
CREATE TABLE IF NOT EXISTS tribe_daily_login (
    account_id   VARCHAR(48) NOT NULL,
    tribe_id     BIGINT      NOT NULL,
    day_start_at BIGINT      NOT NULL,
    created_at   BIGINT      NOT NULL,
    PRIMARY KEY (account_id, day_start_at),
    KEY idx_tribe_daily_login_tribe (tribe_id, day_start_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落成员每日首登 TP 发放记录';
