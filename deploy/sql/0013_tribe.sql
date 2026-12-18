-- 阶段 2（部落互助）A 批：8 张新表 + accounts 冷却列。
-- 全部为新建/加列，可在低峰执行；脚本可重复执行（表用 IF NOT EXISTS，列先查 information_schema）。
-- 说明：accounts.tribe_id 已在 0011 加过（BIGINT NULL），这里只补索引留给阶段 2 上线。
SET NAMES utf8mb4;

-- 1. 部落主体。name 全局唯一；TP 只增不减。
CREATE TABLE IF NOT EXISTS tribe (
    id                  BIGINT       NOT NULL AUTO_INCREMENT,
    name                VARCHAR(32)  NOT NULL,
    tag                 VARCHAR(32)  NOT NULL DEFAULT '',
    level               INT          NOT NULL DEFAULT 1,
    contribution_points BIGINT       NOT NULL DEFAULT 0,
    member_count        INT          NOT NULL DEFAULT 0,
    leader_id           VARCHAR(48)  NOT NULL DEFAULT '',
    created_at          BIGINT       NOT NULL,
    updated_at          BIGINT       NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_tribe_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落';

-- 2. 部落成员。account_id 唯一由服务端保证（阶段 2 单部落）。
CREATE TABLE IF NOT EXISTS tribe_member (
    tribe_id    BIGINT      NOT NULL,
    account_id  VARCHAR(48) NOT NULL,
    name        VARCHAR(32) NOT NULL DEFAULT '',
    level       INT         NOT NULL DEFAULT 1,
    role        VARCHAR(16) NOT NULL DEFAULT 'member',
    joined_at   BIGINT      NOT NULL,
    PRIMARY KEY (tribe_id, account_id),
    KEY idx_tribe_member_account (account_id),
    CONSTRAINT fk_tm_tribe FOREIGN KEY (tribe_id) REFERENCES tribe (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落成员';

-- 3. 每日互助余额（按 04:00 游戏日一行）。校验→扣减→结算在同一事务内完成。
CREATE TABLE IF NOT EXISTS tribe_aid_daily (
    tribe_id     BIGINT      NOT NULL,
    account_id   VARCHAR(48) NOT NULL,
    day_start_at BIGINT      NOT NULL,
    harvest_used INT         NOT NULL DEFAULT 0,
    water_used   INT         NOT NULL DEFAULT 0,
    guard_used   INT         NOT NULL DEFAULT 0,
    xp_used      INT         NOT NULL DEFAULT 0,
    updated_at   BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (tribe_id, account_id, day_start_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落互助每日余额';

-- 4. 互助流水。B 批帮收/帮浇的“每地块每日 1 次”以唯一键为权威。
CREATE TABLE IF NOT EXISTS tribe_aid_log (
    id           VARCHAR(48) NOT NULL,
    tribe_id     BIGINT      NOT NULL,
    helper_id    VARCHAR(48) NOT NULL,
    target_id    VARCHAR(48) NOT NULL,
    action       VARCHAR(16) NOT NULL,
    plot_index   INT         NOT NULL DEFAULT -1,
    day_start_at BIGINT      NOT NULL,
    payload      TEXT        NULL,
    created_at   BIGINT      NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_aid_once (helper_id, target_id, action, plot_index, day_start_at),
    KEY idx_aid_tribe_day (tribe_id, day_start_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落互助流水';

-- 5. 部落周订单。幂等键 (tribe_id, week_start_at, slot_index)。
CREATE TABLE IF NOT EXISTS tribe_order (
    id            VARCHAR(64) NOT NULL,
    tribe_id      BIGINT      NOT NULL,
    week_start_at BIGINT      NOT NULL,
    slot_index    INT         NOT NULL,
    status        VARCHAR(16) NOT NULL DEFAULT 'open',
    requirements  TEXT        NULL,
    reward_coins  BIGINT      NOT NULL DEFAULT 0,
    reward_xp     BIGINT      NOT NULL DEFAULT 0,
    created_at    BIGINT      NOT NULL,
    settled_at    BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    UNIQUE KEY uk_tribe_order_week (tribe_id, week_start_at, slot_index),
    KEY idx_tribe_order_status (tribe_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落周订单';

-- 6. 部落订单交付累计。
CREATE TABLE IF NOT EXISTS tribe_order_delivery (
    order_id      VARCHAR(64) NOT NULL,
    account_id    VARCHAR(48) NOT NULL,
    delivered_qty BIGINT      NOT NULL DEFAULT 0,
    updated_at    BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (order_id, account_id),
    CONSTRAINT fk_tod_order FOREIGN KEY (order_id) REFERENCES tribe_order (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落订单交付';

-- 7. 部落仓库。qty=0 的行可保留，读取时忽略。
CREATE TABLE IF NOT EXISTS tribe_warehouse (
    tribe_id   BIGINT      NOT NULL,
    item_id    VARCHAR(32) NOT NULL,
    qty        BIGINT      NOT NULL DEFAULT 0,
    updated_at BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (tribe_id, item_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落仓库';

-- 8. 仓库存取日志，保留 7 天（由服务端按 logRetentionSeconds 过滤）。
CREATE TABLE IF NOT EXISTS tribe_warehouse_log (
    id            VARCHAR(48) NOT NULL,
    tribe_id      BIGINT      NOT NULL,
    account_id    VARCHAR(48) NOT NULL,
    member_name   VARCHAR(32) NOT NULL DEFAULT '',
    action        VARCHAR(16) NOT NULL,
    item_id       VARCHAR(32) NOT NULL,
    qty           BIGINT      NOT NULL,
    balance_after BIGINT      NOT NULL,
    created_at    BIGINT      NOT NULL,
    PRIMARY KEY (id),
    KEY idx_twlog_tribe_time (tribe_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='部落仓库存取日志';

-- 9. accounts 冷却列（退出/解散后创建与加入共用一条）。
SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'tribe_cooldown_until'
);
SET @ddl := IF(@col_exists = 0,
    'ALTER TABLE accounts ADD COLUMN tribe_cooldown_until BIGINT NOT NULL DEFAULT 0 AFTER tribe_id',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'tribe_cooldown_scope'
);
SET @ddl := IF(@col_exists = 0,
    "ALTER TABLE accounts ADD COLUMN tribe_cooldown_scope VARCHAR(16) NOT NULL DEFAULT '' AFTER tribe_cooldown_until",
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
