#!/usr/bin/env bash
# 补充 UI 回归入口（在官方 tools/ui_smoke.sh 之外，覆盖 24 格/6-18、经验条、解锁门槛、
# 订单三分组、背包选中部分出售、断线自动重连与恢复 Toast）。
#
# 用法：
#   tests/ui/run_ui_extra.sh /path/to/PPstory-client [输出目录]
# 环境变量：
#   PPSTORY_API_BASE_URL  服务端地址（直连不通时先本地转隧道再指过来）
#   PPSTORY_GODOT_BIN     Godot 4.5.1 二进制路径
set -uo pipefail

CLIENT="${1:?用法: tests/ui/run_ui_extra.sh <客户端仓库根目录> [输出目录]}"
OUT="${2:-$PWD/tests/ui/reports/ui-extra-$(date +%Y%m%d-%H%M%S)}"
API="${PPSTORY_API_BASE_URL:-http://150.158.110.58:8080}"
GODOT="${PPSTORY_GODOT_BIN:-$HOME/.cache/ppstory-godot/Godot_v4.5.1-stable_linux.x86_64}"

[ -x "$GODOT" ] || { echo "找不到 Godot：$GODOT（设置 PPSTORY_GODOT_BIN）" >&2; exit 2; }
[ -f "$CLIENT/project.godot" ] || { echo "不是客户端仓库：$CLIENT" >&2; exit 2; }

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cp "$HERE/ui_extra.gd" "$CLIENT/ui_extra.gd"

# 首次或美术资源更新后必须有资源缓存
"$GODOT" --headless --path "$CLIENT" --import >/tmp/ui_extra_import.log 2>&1

DISPLAY="${DISPLAY:-:99}" PPSTORY_API_BASE_URL="$API" LIBGL_ALWAYS_SOFTWARE=1 \
	timeout 300 "$GODOT" --path "$CLIENT" --resolution 1280x720 -s res://ui_extra.gd
STATUS=$?

mkdir -p "$OUT"
cp "$CLIENT"/ui_extra_out/* "$OUT"/ 2>/dev/null
echo "结果：$([ "$STATUS" -eq 0 ] && echo 全部通过 || echo 有失败项，退出码 $STATUS)，证据在 $OUT"
exit "$STATUS"
