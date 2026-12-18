#!/usr/bin/env bash
# 邻居推荐滚屏测试数据：创建 e2e_scroll_* 账号并把 created_at 回填到 3 天前。
# 目的：线上真实账号都在 48h 新手保护期，只有 3 个 NPC 时 /players 不足 20 条，无法验证“滚到底并点击”。
#      1 个回填账号 + 3 个 NPC 只有 4 条，所以这里建 18 个：被测试账号自己登录时正好看到
#      17 个真实候选 + 3 个 NPC = 20 条（服务端上限 20，真实玩家永远排在 NPC 前）。
#
# 用法（在服务器上以 root 执行）：
#   ./backfill-neighbor-test-accounts.sh            # 建号（已存在则跳过）+ 回填
#   ./backfill-neighbor-test-accounts.sh --verify   # 只核对数量与样例
#   ./backfill-neighbor-test-accounts.sh --clean    # 清理 e2e_scroll_* 与其偷菜流水
# 只动 device_id LIKE 'e2e_scroll_%' 的测试账号，不碰 NPC（is_npc=1）和其他账号。
set -euo pipefail

BASE="${BASE:-http://127.0.0.1:8080}"
DB="${DB:-ppstory}"
PREFIX="${PREFIX:-e2e_scroll}"
COUNT="${COUNT:-18}"
MODE="${1:-apply}"

case "$MODE" in
  apply)
    for i in $(seq -w 1 "$COUNT"); do
      curl -s -m 5 -X POST "$BASE/api/v1/auth/guest" \
        -H 'Content-Type: application/json' \
        -d "{\"device_id\":\"${PREFIX}_$i\",\"nickname\":\"测试邻居$i\"}" >/dev/null
    done
    mysql -uroot "$DB" <<SQL
UPDATE accounts
   SET created_at = UNIX_TIMESTAMP() * 1000 - 3 * 86400 * 1000,
       last_login_at = UNIX_TIMESTAMP() - 3600,
       level = 1 + MOD(CAST(RIGHT(device_id, 2) AS UNSIGNED), 12),
       tribe_id = NULL
 WHERE device_id LIKE '${PREFIX}\\_%';
UPDATE plots p
  JOIN accounts a ON a.id = p.account_id
   SET p.unlocked = 1,
       p.state = 'growing',
       p.crop_id = 'wheat',
       p.planted_at = UNIX_TIMESTAMP() * 1000 - 120000,
       p.ripe_at = UNIX_TIMESTAMP() * 1000 - 60000,
       p.yield_total = 5 * CAST(RIGHT(a.device_id, 2) AS UNSIGNED),
       p.stolen_qty = 0,
       p.steal_count = 0
 WHERE p.plot_index = 0 AND a.device_id LIKE '${PREFIX}\\_%';
SQL
    echo "回填完成：$(mysql -uroot -N "$DB" -e "SELECT COUNT(*) FROM accounts WHERE device_id LIKE '${PREFIX}\\_%'") 个测试账号"
    ;;
  --verify|verify)
    mysql -uroot "$DB" -e "
      SELECT COUNT(*) AS test_accounts,
             MIN(FROM_UNIXTIME(created_at/1000)) AS oldest_created,
             MAX(FROM_UNIXTIME(last_login_at)) AS newest_login
        FROM accounts WHERE device_id LIKE '${PREFIX}\\_%';
      SELECT device_id, nickname, level, FROM_UNIXTIME(created_at/1000) AS created,
             FROM_UNIXTIME(last_login_at) AS last_login, tribe_id
        FROM accounts WHERE device_id LIKE '${PREFIX}\\_%' ORDER BY device_id LIMIT 3;
      SELECT COUNT(*) AS npc_farms FROM accounts WHERE is_npc = 1;"
    ;;
  --clean|clean)
    mysql -uroot "$DB" <<SQL
DELETE FROM steal_records
 WHERE thief_id IN (SELECT id FROM accounts WHERE device_id LIKE '${PREFIX}\\_%')
    OR victim_id IN (SELECT id FROM accounts WHERE device_id LIKE '${PREFIX}\\_%');
DELETE FROM accounts WHERE device_id LIKE '${PREFIX}\\_%';
SQL
    echo "已清理，剩余：$(mysql -uroot -N "$DB" -e "SELECT COUNT(*) FROM accounts WHERE device_id LIKE '${PREFIX}\\_%'")"
    ;;
  *)
    echo "未知参数: $MODE（可用 apply / --verify / --clean）" >&2
    exit 1
    ;;
esac
