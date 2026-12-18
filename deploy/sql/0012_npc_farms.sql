-- 0.5.2 NPC 农场：accounts.is_npc 标记。
-- NPC 农场是真实账号（真实地块/真实偷菜结算），只是不进 48h 新手保护、推荐排序在真实玩家之后。
SET NAMES utf8mb4;

SET @col_exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'is_npc'
);
SET @ddl := IF(@col_exists = 0,
    'ALTER TABLE accounts ADD COLUMN is_npc TINYINT(1) NOT NULL DEFAULT 0 AFTER flags',
    'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

INSERT INTO schema_migrations (version, applied_at)
VALUES ('0012_npc_farms', UNIX_TIMESTAMP() * 1000)
ON DUPLICATE KEY UPDATE version = version;
