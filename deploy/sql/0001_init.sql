-- PPstory MVP 初始化脚本（MySQL 8.0，InnoDB，utf8mb4）
-- 说明：
--   1. 所有时间字段为 Unix 毫秒（BIGINT），避免时区与驱动差异。
--   2. 作物/道具等静态配置放服务端配置文件，不入库。
--   3. 版本化迁移表用于后续变更追踪。
SET NAMES utf8mb4;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version     VARCHAR(64)  NOT NULL,
    applied_at  BIGINT       NOT NULL,
    PRIMARY KEY (version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 账号。device_id 用于游客登录去重；后续接入渠道账号时可加 channel/open_id 唯一索引。
CREATE TABLE IF NOT EXISTS accounts (
    id          VARCHAR(48)  NOT NULL,
    device_id   VARCHAR(128) NOT NULL,
    nickname    VARCHAR(32)  NOT NULL,
    level       INT          NOT NULL DEFAULT 1,
    coins       BIGINT       NOT NULL DEFAULT 0,
    exp         BIGINT       NOT NULL DEFAULT 0,
    plot_count  INT          NOT NULL DEFAULT 6,
    created_at  BIGINT       NOT NULL,
    updated_at  BIGINT       NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_accounts_device (device_id),
    KEY idx_accounts_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='账号';

-- 地块。账号创建时按最大地块数预置行，避免运行期插入造成索引抖动。
CREATE TABLE IF NOT EXISTS plots (
    account_id   VARCHAR(48) NOT NULL,
    plot_index   INT         NOT NULL,
    unlocked     TINYINT(1)  NOT NULL DEFAULT 0,
    state        VARCHAR(16) NOT NULL DEFAULT 'empty',
    crop_id      VARCHAR(32) NOT NULL DEFAULT '',
    planted_at   BIGINT      NOT NULL DEFAULT 0,
    ripe_at      BIGINT      NOT NULL DEFAULT 0,
    yield_total  INT         NOT NULL DEFAULT 0,
    stolen_qty   INT         NOT NULL DEFAULT 0,
    steal_count  INT         NOT NULL DEFAULT 0,
    PRIMARY KEY (account_id, plot_index),
    CONSTRAINT fk_plots_account FOREIGN KEY (account_id) REFERENCES accounts (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='地块';

-- 仓库。数量为 0 的行可保留，读取时忽略即可。
CREATE TABLE IF NOT EXISTS inventory_items (
    account_id  VARCHAR(48) NOT NULL,
    item_id     VARCHAR(32) NOT NULL,
    qty         BIGINT      NOT NULL DEFAULT 0,
    updated_at  BIGINT      NOT NULL,
    PRIMARY KEY (account_id, item_id),
    CONSTRAINT fk_inventory_account FOREIGN KEY (account_id) REFERENCES accounts (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='仓库';

-- 订单主表。列表查询走 (account_id, status, expires_at)。
CREATE TABLE IF NOT EXISTS orders (
    id            VARCHAR(48) NOT NULL,
    account_id    VARCHAR(48) NOT NULL,
    status        VARCHAR(16) NOT NULL DEFAULT 'open',
    reward_coins  BIGINT      NOT NULL DEFAULT 0,
    created_at    BIGINT      NOT NULL,
    expires_at    BIGINT      NOT NULL,
    completed_at  BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    KEY idx_orders_account_status (account_id, status, expires_at),
    CONSTRAINT fk_orders_account FOREIGN KEY (account_id) REFERENCES accounts (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='订单';

-- 订单条目：requirements 与 reward_items 拆表，便于按道具反查需求做活动统计。
CREATE TABLE IF NOT EXISTS order_items (
    order_id   VARCHAR(48) NOT NULL,
    direction  VARCHAR(16) NOT NULL COMMENT 'require | reward',
    item_id    VARCHAR(32) NOT NULL,
    qty        BIGINT      NOT NULL,
    PRIMARY KEY (order_id, direction, item_id),
    KEY idx_order_items_item (item_id),
    CONSTRAINT fk_order_items_order FOREIGN KEY (order_id) REFERENCES orders (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='订单条目';

-- 等级表。max_plots 为该等级累计可解锁的地块总数；数值需与 config 的 game.levels 保持一致。
CREATE TABLE IF NOT EXISTS levels (
    level         INT         NOT NULL,
    exp_required  BIGINT      NOT NULL,
    max_plots     INT         NOT NULL,
    updated_at    BIGINT      NOT NULL,
    PRIMARY KEY (level)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='等级与地块解锁上限';

INSERT INTO levels (level, exp_required, max_plots, updated_at) VALUES
    (1, 0, 6, UNIX_TIMESTAMP() * 1000),
    (2, 10, 6, UNIX_TIMESTAMP() * 1000),
    (3, 25, 8, UNIX_TIMESTAMP() * 1000),
    (4, 45, 8, UNIX_TIMESTAMP() * 1000),
    (5, 70, 10, UNIX_TIMESTAMP() * 1000),
    (6, 100, 10, UNIX_TIMESTAMP() * 1000),
    (7, 140, 12, UNIX_TIMESTAMP() * 1000),
    (8, 190, 12, UNIX_TIMESTAMP() * 1000),
    (9, 250, 14, UNIX_TIMESTAMP() * 1000),
    (10, 320, 14, UNIX_TIMESTAMP() * 1000),
    (11, 400, 16, UNIX_TIMESTAMP() * 1000),
    (12, 490, 18, UNIX_TIMESTAMP() * 1000),
    (13, 590, 20, UNIX_TIMESTAMP() * 1000),
    (14, 700, 22, UNIX_TIMESTAMP() * 1000),
    (15, 820, 24, UNIX_TIMESTAMP() * 1000),
    (16, 950, 24, UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE exp_required = VALUES(exp_required), max_plots = VALUES(max_plots), updated_at = VALUES(updated_at);

-- 偷菜流水。(thief_id, cycle_key) 唯一，是防重复结算的最后一道闸门：
-- 同一小偷对同一地块同一茬只能成功一次，并发下靠唯一索引兜底。
CREATE TABLE IF NOT EXISTS steal_records (
    id                 VARCHAR(48) NOT NULL,
    thief_id           VARCHAR(48) NOT NULL,
    thief_nickname     VARCHAR(32) NOT NULL,
    victim_id          VARCHAR(48) NOT NULL,
    victim_nickname    VARCHAR(32) NOT NULL,
    victim_plot_index  INT         NOT NULL,
    crop_id            VARCHAR(32) NOT NULL,
    qty                INT         NOT NULL,
    cycle_key          VARCHAR(96) NOT NULL,
    created_at         BIGINT      NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_steal_thief_cycle (thief_id, cycle_key),
    KEY idx_steal_victim (victim_id, created_at),
    KEY idx_steal_thief (thief_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='偷菜流水';

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0001_init', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
