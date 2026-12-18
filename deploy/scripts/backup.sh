#!/usr/bin/env bash
# PPstory 每日 MySQL 备份：压缩、完整性与完成标记校验、精确行数快照、保留策略、失败留痕。
# 由 /etc/cron.d/ppstory-backup 每日 03:30 以 root 执行；也可手工运行。
set -euo pipefail

BACKUP_DIR="${PPSTORY_BACKUP_DIR:-/root/ppstory-deploy/backups}"
LOG="${PPSTORY_BACKUP_LOG:-/root/ppstory-deploy/logs/backup.log}"
RETENTION_DAYS="${PPSTORY_BACKUP_RETENTION_DAYS:-7}"
DB="${PPSTORY_DB_NAME:-ppstory}"
STAMP="$(date +%F_%H%M%S)"
OUT="$BACKUP_DIR/ppstory_${STAMP}.sql.gz"
LOG_MAX_BYTES=$((2 * 1024 * 1024))

mkdir -p "$BACKUP_DIR" "$(dirname "$LOG")"
touch "$LOG"
chmod 600 "$LOG"

log() { printf '[%s] %s\n' "$(date '+%F %T')" "$*" >>"$LOG"; }

# 日志超过 2MB 轮转一份，避免无限增长
if [ "$(stat -c %s "$LOG")" -gt "$LOG_MAX_BYTES" ]; then
  mv -f "$LOG" "$LOG.1"
fi

log "开始备份 db=$DB -> $OUT"

# 单事务一致性快照，不锁表；失败立刻留痕退出。
if ! mysqldump -uroot --single-transaction --quick --routines --triggers --events \
  --set-gtid-purged=OFF --default-character-set=utf8mb4 "$DB" | gzip -9 >"$OUT.tmp"; then
  log "备份失败：mysqldump 或 gzip 返回非 0"
  rm -f "$OUT.tmp"
  exit 1
fi
mv "$OUT.tmp" "$OUT"
chmod 600 "$OUT"

if ! gzip -t "$OUT"; then
  log "备份失败：gzip 完整性校验未通过 $OUT"
  exit 1
fi
if ! zgrep -q -- '-- Dump completed' "$OUT"; then
  log "备份失败：dump 未写完（缺少 Dump completed 标记）$OUT"
  exit 1
fi

# 备份时点的精确行数，恢复演练逐表比对用。
: >"$OUT.counts"
chmod 600 "$OUT.counts"
for table in $(mysql -uroot -N -e \
  "SELECT table_name FROM information_schema.tables WHERE table_schema='$DB' AND table_type='BASE TABLE' ORDER BY table_name"); do
  count=$(mysql -uroot -N -e "SELECT COUNT(*) FROM \`$DB\`.\`$table\`")
  printf '%s\t%s\n' "$table" "$count" >>"$OUT.counts"
done

log "备份成功 size=$(stat -c %s "$OUT") 文件=$OUT"

# 保留策略：只清理本脚本产出的备份，按修改时间删除超过 RETENTION_DAYS 天的文件。
find "$BACKUP_DIR" -maxdepth 1 -type f \
  \( -name 'ppstory_*.sql.gz' -o -name 'ppstory_*.sql.gz.counts' \) \
  -mtime +"$RETENTION_DAYS" -print -delete >>"$LOG" 2>&1

log "保留策略：>${RETENTION_DAYS} 天的已清理，现存 $(find "$BACKUP_DIR" -maxdepth 1 -name 'ppstory_*.sql.gz' | wc -l) 份"
