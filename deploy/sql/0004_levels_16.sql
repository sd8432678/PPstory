-- 按策划定稿对齐等级门槛：上限 16 级，解锁门槛 3/5/7/9/11/12/13/14/15 级。
-- exp_required 在 XP 曲线定稿前为占位值，仅用于联调；曲线到位后替换本表数值。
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

DELETE FROM levels WHERE level > 16;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0004_levels_16', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
