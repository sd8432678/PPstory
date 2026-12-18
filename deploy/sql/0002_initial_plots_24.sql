-- 账号初始地块调整为 4×6=24 块（全部初始解锁）。
-- 新建账号由服务端按配置预置 24 行地块；此脚本把存量账号补齐并更新默认值。
ALTER TABLE accounts MODIFY COLUMN plot_count INT NOT NULL DEFAULT 24;

-- 为存量账号补齐缺失地块（0..23），避免运行期缺行。
INSERT INTO plots (account_id, plot_index, unlocked, state, crop_id, planted_at, ripe_at, yield_total, stolen_qty, steal_count)
SELECT a.id, n.idx, 1, 'empty', '', 0, 0, 0, 0, 0
FROM accounts a
JOIN (
    SELECT 0 AS idx UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3
    UNION ALL SELECT 4 UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7
    UNION ALL SELECT 8 UNION ALL SELECT 9 UNION ALL SELECT 10 UNION ALL SELECT 11
    UNION ALL SELECT 12 UNION ALL SELECT 13 UNION ALL SELECT 14 UNION ALL SELECT 15
    UNION ALL SELECT 16 UNION ALL SELECT 17 UNION ALL SELECT 18 UNION ALL SELECT 19
    UNION ALL SELECT 20 UNION ALL SELECT 21 UNION ALL SELECT 22 UNION ALL SELECT 23
) n
LEFT JOIN plots p ON p.account_id = a.id AND p.plot_index = n.idx
WHERE p.account_id IS NULL;

UPDATE plots SET unlocked = 1 WHERE plot_index < 24;
UPDATE accounts SET plot_count = 24 WHERE plot_count < 24;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0002_initial_plots_24', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
