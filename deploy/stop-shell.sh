#!/usr/bin/env bash
# ============================================================
# 停止 Shell 形态的 OpenIter（二进制直跑）
#   由 systemd 的 ExecStop 调用；手工执行时也能按 pid 文件停止。
#   systemd 管理时通常直接用 systemctl stop openiter 即可。
# ============================================================
set -uo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
PID_FILE="${DIR}/app/openiter.pid"

if [ -f "$PID_FILE" ]; then
  pid="$(cat "$PID_FILE")"
  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
    kill "$pid" 2>/dev/null || true
    for _ in 1 2 3 4 5 6 7 8 9 10; do
      kill -0 "$pid" 2>/dev/null || break
      sleep 1
    done
    kill -9 "$pid" 2>/dev/null || true
    printf '==> 已停止 openiter（pid %s）\n' "$pid"
  else
    printf '==> pid %s 已不在运行\n' "${pid:-?}"
  fi
  rm -f "$PID_FILE"
else
  printf '==> 未找到 pid 文件（若由 systemd 管理，请用 systemctl stop openiter）\n'
fi
