-- 24 格为总容量，开局 6 格解锁，其余 18 格按等级 + 金币解锁。
-- 注意：本迁移会把存量账号统一重置为 6 格解锁（功能上线前的账号没有付费解锁记录）。
ALTER TABLE accounts MODIFY COLUMN plot_count INT NOT NULL DEFAULT 6;

CREATE TABLE IF NOT EXISTS levels (
    level         INT         NOT NULL,
    exp_required  BIGINT      NOT NULL,
    max_plots     INT         NOT NULL,
    updated_at    BIGINT      NOT NULL,
    PRIMARY KEY (level)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='等级与地块解锁上限';

INSERT INTO levels (level, exp_required, max_plots, updated_at) VALUES
    (1, 0, 6, UNIX_TIMESTAMP() * 1000),
    (2, 10, 8, UNIX_TIMESTAMP() * 1000),
    (3, 25, 10, UNIX_TIMESTAMP() * 1000),
    (4, 45, 12, UNIX_TIMESTAMP() * 1000),
    (5, 70, 14, UNIX_TIMESTAMP() * 1000),
    (6, 100, 16, UNIX_TIMESTAMP() * 1000),
    (7, 140, 18, UNIX_TIMESTAMP() * 1000),
    (8, 190, 20, UNIX_TIMESTAMP() * 1000),
    (9, 250, 22, UNIX_TIMESTAMP() * 1000),
    (10, 320, 24, UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE exp_required = VALUES(exp_required), max_plots = VALUES(max_plots), updated_at = VALUES(updated_at);

UPDATE plots SET unlocked = IF(plot_index < 6, 1, 0);
UPDATE accounts SET plot_count = 6;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0003_plot_unlock_levels', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
