#!/usr/bin/env bash
# PPstory 基础监控：服务存活 / 磁盘水位 / 5xx 比例。
# 每分钟由 /etc/cron.d/ppstory-monitor 以 root 执行；指标写 JSONL，异常写告警并留证据文件。
set -uo pipefail

METRICS_DIR="${PPSTORY_METRICS_DIR:-/root/ppstory-deploy/metrics}"
LOG_DIR="${PPSTORY_LOG_DIR:-/root/ppstory-deploy/logs}"
INCIDENT_DIR="$LOG_DIR/incidents"
METRICS_FILE="$METRICS_DIR/monitor.jsonl"
ALERT_FILE="$LOG_DIR/alerts.log"
STATE_FILE="$METRICS_DIR/alert_state.tsv"
TARGETS="${PPSTORY_TARGETS:-8080:ppstory-server}"
WINDOW_MIN="${PPSTORY_5XX_WINDOW_MIN:-5}"
MIN_REQUESTS="${PPSTORY_5XX_MIN_REQUESTS:-20}"
WARN_RATIO="${PPSTORY_5XX_WARN_RATIO:-0.01}"
CRIT_RATIO="${PPSTORY_5XX_CRIT_RATIO:-0.05}"
DISK_WARN="${PPSTORY_DISK_WARN:-80}"
DISK_CRIT="${PPSTORY_DISK_CRIT:-90}"
ALERT_COOLDOWN="${PPSTORY_ALERT_COOLDOWN:-1800}"
METRICS_MAX_BYTES=$((5 * 1024 * 1024))

mkdir -p "$METRICS_DIR" "$LOG_DIR" "$INCIDENT_DIR"
touch "$ALERT_FILE" "$STATE_FILE"
chmod 600 "$ALERT_FILE" "$STATE_FILE"
[ -f "$METRICS_FILE" ] && chmod 600 "$METRICS_FILE"

# 指标文件超过 5MB 轮转一份
if [ -f "$METRICS_FILE" ] && [ "$(stat -c %s "$METRICS_FILE")" -gt "$METRICS_MAX_BYTES" ]; then
  mv -f "$METRICS_FILE" "$METRICS_FILE.1"
fi

now_ms=$(date +%s%3N)
now_epoch=$(date +%s)
disk_pct=$(df -P / | awk 'NR==2 {gsub("%","",$5); print $5}')
disk_pct=${disk_pct:-0}

alerted_keys=""

# should_alert KEY：同一实例同一类异常 30 分钟内只留一次证据，避免刷屏
should_alert() {
  local key="$1" last
  last=$(awk -F'\t' -v k="$key" '$1==k {print $2}' "$STATE_FILE" | tail -1)
  last=${last:-0}
  if [ $((now_epoch - last)) -lt "$ALERT_COOLDOWN" ]; then
    return 1
  fi
  alerted_keys="$alerted_keys$key"$'\t'"$now_epoch"$'\n'
  return 0
}

raise_alert() {
  local port="$1" kind="$2" level="$3" detail="$4" unit="$5"
  local stamp file
  stamp=$(date '+%F %T')
  file="$INCIDENT_DIR/$(date +%Y%m%d_%H%M%S)_${port}_${kind}.log"
  {
    echo "[$stamp] [$level] port=$port kind=$kind $detail"
    echo "--- systemctl is-active $unit ---"
    systemctl is-active "$unit" 2>&1
    echo "--- healthz ---"
    curl -sS -m 3 "http://127.0.0.1:$port/healthz" 2>&1
    echo
    echo "--- df -h / ---"
    df -h /
    echo "--- journalctl -u $unit -n 60 ---"
    journalctl -u "$unit" -n 60 --no-pager 2>&1
  } >"$file" 2>&1
  chmod 600 "$file"
  printf '[%s] [%s] port=%s kind=%s %s evidence=%s\n' "$stamp" "$level" "$port" "$kind" "$detail" "$file" >>"$ALERT_FILE"
  printf '[%s] [%s] port=%s kind=%s %s evidence=%s\n' "$stamp" "$level" "$port" "$kind" "$detail" "$file" >&2
}

for target in $TARGETS; do
  port="${target%%:*}"
  unit="${target#*:}"

  # 1) 存活：HTTP 健康检查 + systemd 状态
  health=0
  version=""
  http_ms=-1
  body=$(mktemp)
  code=""
  seconds=""
  read -r code seconds < <(curl -sS -m 3 -o "$body" -w '%{http_code} %{time_total}' "http://127.0.0.1:$port/healthz" 2>/dev/null)
  code=${code:-000}
  if [ -n "$seconds" ]; then
    http_ms=$(awk -v s="$seconds" 'BEGIN {printf "%d", s*1000}')
  fi
  if [ "$code" = "200" ] && grep -q '"status":"ok"' "$body"; then
    health=1
    version=$(grep -o '"version":"[^"]*"' "$body" | head -1 | cut -d'"' -f4)
  fi
  rm -f "$body"
  active=$(systemctl is-active "$unit" 2>/dev/null)
  if [ "$health" -ne 1 ] || [ "$active" != "active" ]; then
    if should_alert "$port:liveness"; then
      raise_alert "$port" liveness CRIT "health=$health http=$code active=$active" "$unit"
    fi
  fi

  # 2) 5xx 比例：近 N 分钟访问日志中 status 5xx 占比
  req_total=$(journalctl -u "$unit" --since "-$WINDOW_MIN min" -o cat 2>/dev/null | grep -c '"msg":"http"')
  req_5xx=$(journalctl -u "$unit" --since "-$WINDOW_MIN min" -o cat 2>/dev/null | grep '"msg":"http"' | grep -c '"status":5')
  ratio=0
  if [ "$req_total" -gt 0 ]; then
    ratio=$(awk -v a="$req_5xx" -v b="$req_total" 'BEGIN {printf "%.4f", a/b}')
  fi
  if [ "$req_total" -ge "$MIN_REQUESTS" ] && awk -v r="$ratio" -v w="$WARN_RATIO" 'BEGIN {exit !(r>=w)}'; then
    level=WARN
    awk -v r="$ratio" -v c="$CRIT_RATIO" 'BEGIN {exit !(r>=c)}' && level=CRIT
    if should_alert "$port:5xx"; then
      raise_alert "$port" 5xx "$level" "ratio=$ratio 5xx=$req_5xx total=$req_total window=${WINDOW_MIN}m" "$unit"
    fi
  fi

  # 3) 磁盘水位（整机，同一份数据在每个实例行里都带）
  if [ "$disk_pct" -ge "$DISK_CRIT" ]; then
    if should_alert "$port:disk"; then
      raise_alert "$port" disk CRIT "disk_used=${disk_pct}%" "$unit"
    fi
  elif [ "$disk_pct" -ge "$DISK_WARN" ]; then
    if should_alert "$port:disk"; then
      raise_alert "$port" disk WARN "disk_used=${disk_pct}%" "$unit"
    fi
  fi

  printf '{"ts":%s,"port":%s,"unit":"%s","health":%s,"http_ms":%s,"active":"%s","version":"%s","disk_pct":%s,"req_total":%s,"req_5xx":%s,"ratio":%s}\n' \
    "$now_ms" "$port" "$unit" "$health" "$http_ms" "$active" "$version" "$disk_pct" "$req_total" "$req_5xx" "$ratio" >>"$METRICS_FILE"
done

# 重写告警状态（保留未过期的键）
if [ -n "$alerted_keys" ]; then
  cutoff=$((now_epoch - ALERT_COOLDOWN * 2))
  { awk -F'\t' -v c="$cutoff" '$2>=c' "$STATE_FILE"; printf '%s' "$alerted_keys"; } | sort -u >"$STATE_FILE.tmp"
  mv -f "$STATE_FILE.tmp" "$STATE_FILE"
fi

exit 0
