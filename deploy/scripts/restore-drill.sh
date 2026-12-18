#!/usr/bin/env bash
# PPstory 恢复演练：把最新（或指定）备份导入临时库，逐表比对行数，验证通过后删除临时库。
# 用法：restore-drill.sh [备份文件路径]
set -euo pipefail

BACKUP_DIR="${PPSTORY_BACKUP_DIR:-/root/ppstory-deploy/backups}"
LOG_DIR="${PPSTORY_LOG_DIR:-/root/ppstory-deploy/logs}"
SOURCE_DB="${PPSTORY_DB_NAME:-ppstory}"
DUMP="${1:-$(ls -1t "$BACKUP_DIR"/ppstory_*.sql.gz | head -1)}"
TMPDB="ppstory_restore_$(date +%Y%m%d_%H%M%S)"
REPORT="$LOG_DIR/restore_drill_$(date +%F_%H%M%S).log"

mkdir -p "$LOG_DIR"
touch "$REPORT"
chmod 600 "$REPORT"

log() { printf '%s\n' "$*" | tee -a "$REPORT"; }

log "恢复演练开始 $(date '+%F %T')"
log "备份文件: $DUMP ($(stat -c %s "$DUMP") 字节)"
log "临时库: $TMPDB"

gzip -t "$DUMP"
mysql -uroot -e "DROP DATABASE IF EXISTS \`$TMPDB\`; CREATE DATABASE \`$TMPDB\` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
zcat "$DUMP" | mysql -uroot "$TMPDB"
log "导入完成"

# 逐表比对：源库、恢复库、期望值（备份时点快照）
declare -A expected=()
if [ -f "$DUMP.counts" ]; then
  while IFS=$'\t' read -r table count; do
    expected["$table"]="$count"
  done <"$DUMP.counts"
fi

mismatch=0
printf '%-24s %10s %10s %10s %s\n' TABLE SOURCE RESTORED EXPECTED RESULT | tee -a "$REPORT"
for table in $(mysql -uroot -N -e \
  "SELECT table_name FROM information_schema.tables WHERE table_schema='$SOURCE_DB' AND table_type='BASE TABLE' ORDER BY table_name"); do
  src=$(mysql -uroot -N -e "SELECT COUNT(*) FROM \`$SOURCE_DB\`.\`$table\`")
  dst=$(mysql -uroot -N -e "SELECT COUNT(*) FROM \`$TMPDB\`.\`$table\`")
  exp="${expected[$table]:-NA}"
  result=OK
  if [ "$dst" != "$exp" ] && [ "$exp" != "NA" ]; then
    result=MISMATCH
    mismatch=1
  fi
  if [ "$dst" != "$src" ] && [ "$exp" = "NA" ]; then
    result=DIFF
  fi
  printf '%-24s %10s %10s %10s %s\n' "$table" "$src" "$dst" "$exp" "$result" | tee -a "$REPORT"
done

if [ "$mismatch" -ne 0 ]; then
  log "结果: 失败（恢复行数与备份快照不一致，保留临时库 $TMPDB 供排查）"
  exit 1
fi

# 表结构数量与索引数量也核对一遍
src_tables=$(mysql -uroot -N -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='$SOURCE_DB'")
dst_tables=$(mysql -uroot -N -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='$TMPDB'")
src_idx=$(mysql -uroot -N -e "SELECT COUNT(DISTINCT table_name, index_name) FROM information_schema.statistics WHERE table_schema='$SOURCE_DB'")
dst_idx=$(mysql -uroot -N -e "SELECT COUNT(DISTINCT table_name, index_name) FROM information_schema.statistics WHERE table_schema='$TMPDB'")
log "表数量: 源 $src_tables / 恢复 $dst_tables；索引数量: 源 $src_idx / 恢复 $dst_idx"
if [ "$src_tables" != "$dst_tables" ] || [ "$src_idx" != "$dst_idx" ]; then
  log "结果: 失败（表或索引数量不一致，保留临时库 $TMPDB 供排查）"
  exit 1
fi

mysql -uroot -e "DROP DATABASE \`$TMPDB\`"
log "临时库已删除"
log "结果: 通过（行数快照一致，表/索引数量一致）"
log "报告: $REPORT"
