#!/usr/bin/env bash
# 一键执行 API 自动化测试。
#   ./tests/api/run_api_tests.sh              # 自动拉起本地契约桩服务后执行
#   API_BASE=http://host:port/api/v1 API_TEST_MODE=real ./tests/api/run_api_tests.sh
#                                             # 对真实服务端执行（不启动桩服务）
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
PY=${PYTHON:-$ROOT/.venv/bin/python}
if [ ! -x "$PY" ]; then
  PY=python3
fi

PORT=${PORT:-18099}
export API_BASE=${API_BASE:-http://127.0.0.1:${PORT}/api/v1}
export API_TEST_MODE=${API_TEST_MODE:-stub}

STUB_PID=""
if [ "$API_TEST_MODE" = "stub" ]; then
  STEAL_DAILY_LIMIT=${STEAL_DAILY_LIMIT:-5} \
  STEAL_COOLDOWN_SECONDS=${STEAL_COOLDOWN_SECONDS:-30} \
    "$PY" "$ROOT/tests/api/stub_server.py" --port "$PORT" &
  STUB_PID=$!
  trap 'kill ${STUB_PID} 2>/dev/null || true' EXIT
  for _ in $(seq 1 50); do
    if (echo > "/dev/tcp/127.0.0.1/${PORT}") 2>/dev/null; then
      break
    fi
    sleep 0.1
  done
fi

cd "$ROOT"
"$PY" -m pytest tests/api "$@"
