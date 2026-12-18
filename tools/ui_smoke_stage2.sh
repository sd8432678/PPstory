#!/usr/bin/env bash
# PPstory 阶段 2 部落面板 UI 冒烟回归入口
# 用法：PPSTORY_API_BASE_URL=http://<staging>:8082 tools/ui_smoke_stage2.sh
# 依赖与 tools/ui_smoke.sh 相同：见 tools/README.md（Godot 4.5.1 / Xvfb / curl / unzip / Mesa / Noto CJK）
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GODOT_VERSION="4.5.1-stable"
GODOT_ZIP="Godot_v${GODOT_VERSION}_linux.x86_64.zip"
GODOT_URL="https://github.com/godotengine/godot/releases/download/${GODOT_VERSION}/${GODOT_ZIP}"

CACHE="${PPSTORY_GODOT_CACHE:-$HOME/.cache/ppstory-godot}"
GODOT_BIN="${PPSTORY_GODOT_BIN:-$CACHE/Godot_v${GODOT_VERSION}_linux.x86_64}"
OUT="${PPSTORY_SMOKE_OUT:-$ROOT/tools/out-stage2}"
API="${PPSTORY_API_BASE_URL:-http://150.158.110.58:8082}"
SHOTS="${PPSTORY_SMOKE_SHOTS:-1}"
TIMEOUT="${PPSTORY_SMOKE_TIMEOUT:-420}"
XVFB_DISPLAY="${PPSTORY_XVFB_DISPLAY:-99}"

fail() { echo "[ui_smoke_stage2] 错误：$*" >&2; exit 2; }
note() { echo "[ui_smoke_stage2] $*"; }

command -v curl >/dev/null || fail "缺少 curl"
command -v unzip >/dev/null || fail "缺少 unzip"

# 1) Godot 4.5.1（缺失时下载到缓存目录，不入仓库）
if [ ! -x "$GODOT_BIN" ]; then
	note "未找到 Godot，下载 $GODOT_ZIP 到 $CACHE"
	mkdir -p "$CACHE" || fail "无法创建 $CACHE"
	curl -fL --retry 3 -o "$CACHE/$GODOT_ZIP" "$GODOT_URL" || fail "下载失败：$GODOT_URL"
	unzip -oq "$CACHE/$GODOT_ZIP" -d "$CACHE" || fail "解压失败"
	chmod +x "$CACHE/Godot_v${GODOT_VERSION}_linux.x86_64" || fail "无法赋可执行权限"
fi
note "Godot: $($GODOT_BIN --version 2>/dev/null | tail -1)"

# 2) 导入资源
mkdir -p "$OUT" || fail "无法创建输出目录 $OUT"
note "导入资源…"
"$GODOT_BIN" --headless --path "$ROOT" --import >"$OUT/import.log" 2>&1 || fail "资源导入失败，见 $OUT/import.log"

# 3) 显示环境
RUNNER=()
if [ -z "${DISPLAY:-}" ]; then
	command -v xvfb-run >/dev/null || fail "缺少 xvfb-run（apt install xvfb）"
	RUNNER=(xvfb-run -a -s "-screen 0 1280x720x24")
	note "使用 xvfb-run 虚拟显示 1280×720"
else
	note "使用已有 DISPLAY=$DISPLAY"
fi

# 4) 跑阶段 2 冒烟：真实服务端未加入态 + Mock 已加入五页签 + 红点
note "服务端：$API（需 0.6.0-stage2b+）"
note "输出目录：$OUT"
set -o pipefail
env PPSTORY_API_BASE_URL="$API" PPSTORY_SMOKE_OUT="$OUT" PPSTORY_SMOKE_SHOTS="$SHOTS" \
	"${RUNNER[@]}" timeout "$TIMEOUT" "$GODOT_BIN" --path "$ROOT" --resolution 1280x720 \
	-s res://tools/ui_smoke_stage2.gd 2>&1 | tee "$OUT/run.log"
STATUS=${PIPESTATUS[0]}

# 5) 汇总
echo
if [ -f "$OUT/report.txt" ]; then
	cat "$OUT/report.txt"
else
	echo "[ui_smoke_stage2] 未生成 report.txt（退出码 $STATUS），看 $OUT/run.log"
fi
echo
if [ "$STATUS" -eq 0 ]; then
	note "结果：通过。截图在 $OUT/*.png，报告 $OUT/report.txt"
else
	note "结果：失败（退出码 $STATUS）。检查 $OUT/report.txt 与 $OUT/run.log"
fi
exit "$STATUS"
