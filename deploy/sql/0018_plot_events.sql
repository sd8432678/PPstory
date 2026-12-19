-- 阶段 3 生长事件（浇水 water / 虫害 pest）。
-- 每茬最多一条（uk_cycle），每地块每游戏日最多一条（uk_day）；未处理不枯萎，只在收获时减产。
CREATE TABLE IF NOT EXISTS plot_events (
    id                 VARCHAR(40) NOT NULL,
    account_id         VARCHAR(48) NOT NULL,
    plot_index         INT         NOT NULL,
    cycle_key          VARCHAR(96) NOT NULL,
    kind               VARCHAR(16) NOT NULL,
    spawn_at           BIGINT      NOT NULL,
    deadline_at        BIGINT      NOT NULL,
    spawn_day_start_at BIGINT      NOT NULL,
    resolved           TINYINT     NOT NULL DEFAULT 0,
    resolved_by        VARCHAR(48) NOT NULL DEFAULT '',
    resolved_at        BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    UNIQUE KEY uk_cycle (account_id, plot_index, cycle_key),
    UNIQUE KEY uk_day (account_id, plot_index, spawn_day_start_at),
    KEY idx_account_day (account_id, spawn_day_start_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='地块生长事件';
