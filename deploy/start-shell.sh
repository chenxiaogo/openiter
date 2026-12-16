#!/usr/bin/env bash
# ============================================================
# OpenIter Shell 形态启动（直接跑二进制，不依赖 Docker）
#   由 install-systemd.sh 生成的 unit 拉起（Type=simple，本脚本前台 exec）。
#   也可手工 ./start-shell.sh 启动，Ctrl+C 停止。
#   配置统一读同目录 .env（与 Docker 形态共用一份配置）。
# ============================================================
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$DIR"

env_get() { sed -n "s/^${1}=//p" .env 2>/dev/null | head -1; }

BIN="${DIR}/app/openiter-server"
WEB="${DIR}/app/dist"
PID_FILE="${DIR}/app/openiter.pid"
DATA="${HOST_DATA_DIR:-$(env_get HOST_DATA_DIR)}"; DATA="${DATA:-/data/openiter}"
PORT="$(env_get OPENITER_HTTP_PORT)"; PORT="${PORT:-18086}"

[ -x "$BIN" ] || { printf '错误：缺少二进制 %s\n' "$BIN" >&2; exit 1; }
[ -d "$WEB" ] || { printf '错误：缺少前端产物 %s\n' "$WEB" >&2; exit 1; }

# 逐行载入 .env（只取 KEY=VALUE，避免 JSON 账号配置被 shell 解析破坏）
while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in ''|\#*) continue;; *=*) ;; *) continue;; esac
  export "$line" 2>/dev/null || true
done < .env

# 覆盖为宿主机路径（.env 里的 /app/server、/app/web/dist 是容器路径）
export OPENITER_ADDR="0.0.0.0:${PORT}"
export OPENITER_WEB="${WEB}"
export OPENITER_STATE="${DATA}/state.json"
export OPENITER_PLUGIN_WORKDIR="${DATA}/plugin-runs"
mkdir -p "$DATA"

printf '==> Shell 形态启动：%s\n' "$BIN"
printf '    端口 %s  数据 %s  前端 %s\n' "$PORT" "$DATA" "$WEB"
# exec 不换 PID，记录当前 PID 供 stop-shell.sh 精确停止
printf '%s\n' "$$" > "$PID_FILE"
exec "$BIN"
