#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

# 后端通常只监听环回地址，虚机访问由前端 Vite 代理：
#   cd web && npm run dev    # 0.0.0.0:5173，/api 代理到 127.0.0.1:8086
# 如确需直接暴露后端，也可以覆盖监听配置：
#   OPENITER_ADDR=0.0.0.0:18086 \
#   OPENITER_PUBLIC_URL=http://<虚机IP>:18086 \
#   ./scripts/start-local.sh
override_addr="${OPENITER_ADDR-}"
override_public="${OPENITER_PUBLIC_URL-}"

set -a
# shellcheck disable=SC1091
. "$ROOT/.vscode/.env"
set +a

if [[ -n "$override_addr" ]]; then export OPENITER_ADDR="$override_addr"; fi
if [[ -n "$override_public" ]]; then export OPENITER_PUBLIC_URL="$override_public"; fi

cd "$ROOT/server"

if [[ "$OPENITER_ADDR" == 0.0.0.0:* ]]; then
  port="${OPENITER_ADDR##*:}"
  echo "OpenIter 监听 ${OPENITER_ADDR}，虚机请转发端口 ${port} 后访问 http://<虚机IP>:${port}"
  if [[ "$OPENITER_PUBLIC_URL" == *"127.0.0.1"* ]]; then
    echo "提示：OPENITER_PUBLIC_URL 仍指向 127.0.0.1，外部回调请显式改成 http://<虚机IP>:${port}"
  fi
fi

pids=()
cleanup() { for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done; }
trap cleanup EXIT INT TERM

mock_addr="${OPENITER_MOCK_ADDR:-127.0.0.1:18091}"
if (exec 3<>"/dev/tcp/${mock_addr%:*}/${mock_addr##*:}") 2>/dev/null; then
  echo "复用已运行的 mock adapter ${mock_addr}"
else
  go run ./cmd/mock-adapter &
  pids+=("$!")
  sleep 1
fi

echo "后端启动中；开发前端请另开终端执行：cd web && npm run dev（Vite 监听 0.0.0.0:5173）"
go run ./cmd "$@" &
pids+=("$!")
wait
