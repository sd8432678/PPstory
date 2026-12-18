-- 等级只以累计 XP 为准：按当前等级表重算存量账号等级（允许下调）。
UPDATE accounts a
JOIN (
    SELECT a2.id AS id, MAX(l.level) AS lv
    FROM accounts a2
    JOIN levels l ON a2.exp >= l.cumulative_xp
    GROUP BY a2.id
) t ON t.id = a.id
SET a.level = t.lv
WHERE a.level <> t.lv;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0007_recalc_account_level', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
