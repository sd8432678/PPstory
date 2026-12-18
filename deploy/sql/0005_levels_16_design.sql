-- 对齐策划定稿的 16 级表：累计 XP 判级，xp_to_next 仅给客户端画进度条。
-- 同时把等级表列名调整为 cumulative_xp / xp_to_next / plot_cap。
ALTER TABLE levels
    CHANGE COLUMN exp_required cumulative_xp BIGINT NOT NULL,
    CHANGE COLUMN max_plots plot_cap INT NOT NULL,
    ADD COLUMN xp_to_next BIGINT NULL AFTER cumulative_xp;

INSERT INTO levels (level, cumulative_xp, xp_to_next, plot_cap, updated_at) VALUES
    (1, 0, 200, 6, UNIX_TIMESTAMP() * 1000),
    (2, 200, 250, 6, UNIX_TIMESTAMP() * 1000),
    (3, 450, 310, 8, UNIX_TIMESTAMP() * 1000),
    (4, 760, 390, 8, UNIX_TIMESTAMP() * 1000),
    (5, 1150, 490, 10, UNIX_TIMESTAMP() * 1000),
    (6, 1640, 610, 10, UNIX_TIMESTAMP() * 1000),
    (7, 2250, 765, 12, UNIX_TIMESTAMP() * 1000),
    (8, 3015, 955, 12, UNIX_TIMESTAMP() * 1000),
    (9, 3970, 1190, 14, UNIX_TIMESTAMP() * 1000),
    (10, 5160, 1490, 14, UNIX_TIMESTAMP() * 1000),
    (11, 6650, 1865, 16, UNIX_TIMESTAMP() * 1000),
    (12, 8515, 2330, 18, UNIX_TIMESTAMP() * 1000),
    (13, 10845, 2910, 20, UNIX_TIMESTAMP() * 1000),
    (14, 13755, 3640, 22, UNIX_TIMESTAMP() * 1000),
    (15, 17395, 4545, 24, UNIX_TIMESTAMP() * 1000),
    (16, 21940, NULL, 24, UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE
    cumulative_xp = VALUES(cumulative_xp),
    xp_to_next = VALUES(xp_to_next),
    plot_cap = VALUES(plot_cap),
    updated_at = VALUES(updated_at);

DELETE FROM levels WHERE level > 16;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0005_levels_16_design', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
