#!/usr/bin/env bash
# ============================================================
# 备份 OpenIter 数据（SQLite 的 state.db / 历史 state.json + 插件运行目录）到部署目录下 backups/
# 会短暂停止容器以保证状态文件一致，完成后自动拉起。
# 用法：./backup.sh [备注]   -> backups/openiter-data-<时间>[-备注].tar.gz
# ============================================================
set -euo pipefail
cd "$(dirname "$0")"

info() { printf '==> %s\n' "$*"; }
die()  { printf '错误：%s\n' "$*" >&2; exit 1; }
env_get() { sed -n "s/^$2=//p" "$1" 2>/dev/null | head -1; }

DATA="$(env_get .env HOST_DATA_DIR)"; DATA="${DATA:-/data/openiter}"
[ -d "$DATA" ] || die "数据目录不存在：$DATA"
{ [ -f "$DATA/state.db" ] || [ -f "$DATA/state.json" ]; } || die "数据目录内没有 state.db / state.json：$DATA（备份无意义，已中止）"

if docker compose version >/dev/null 2>&1; then COMPOSE="docker compose"; else COMPOSE="docker-compose"; fi
NOTE="$(printf '%s' "${1:-}" | tr -c 'A-Za-z0-9_-' '-' | sed 's/-\+$//')"
STAMP="$(date +%Y%m%d-%H%M%S)"
OUT="backups/openiter-data-${STAMP}${NOTE:+-$NOTE}.tar.gz"
mkdir -p backups

info "停止容器以保证状态文件一致性..."
${COMPOSE} stop 2>/dev/null || true
restore_up() { info "重新启动容器..."; ${COMPOSE} start 2>/dev/null || ${COMPOSE} up -d 2>/dev/null || true; }
trap restore_up EXIT

info "打包 $DATA -> $OUT"
tar -czf "$OUT" -C "$(dirname "$DATA")" "$(basename "$DATA")"
sha256sum "$OUT" > "${OUT}.sha256"
info "备份完成：$(du -h "$OUT" | cut -f1)  $OUT"
printf '        恢复：./restore.sh %s\n' "$OUT"
