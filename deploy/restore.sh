#!/usr/bin/env bash
# ============================================================
# 从 backup.sh 产物恢复 OpenIter 数据（会覆盖当前 state.db / state.json 与插件目录）
# 用法：./restore.sh backups/openiter-data-20261206-120000.tar.gz
# 恢复前自动把现有数据另存为 backups/pre-restore-<时间>.tar.gz，可回滚。
# ============================================================
set -euo pipefail
cd "$(dirname "$0")"

info() { printf '==> %s\n' "$*"; }
die()  { printf '错误：%s\n' "$*" >&2; exit 1; }
env_get() { sed -n "s/^$2=//p" "$1" 2>/dev/null | head -1; }

FILE="${1:-}"
[ -n "$FILE" ] || die "用法：./restore.sh <backup.sh 产物的 .tar.gz>"
[ -f "$FILE" ] || die "备份文件不存在：$FILE"

DATA="$(env_get .env HOST_DATA_DIR)"; DATA="${DATA:-/data/openiter}"
[ -d "$DATA" ] || die "数据目录不存在：$DATA"

if [ -f "${FILE}.sha256" ]; then
  ( cd "$(dirname "$FILE")" && sha256sum -c "$(basename "${FILE}.sha256")" ) \
    || die "备份校验和不匹配，已中止（可删掉 .sha256 后强制恢复）"
fi
# 确认归档里确实是数据目录而非误传的其它 tar
tar -tzf "$FILE" | grep -Eq 'state\.(json|db)' || die "归档内未找到 state.db / state.json，已中止"

if docker compose version >/dev/null 2>&1; then COMPOSE="docker compose"; else COMPOSE="docker-compose"; fi
info "停止容器..."
${COMPOSE} stop 2>/dev/null || true
restore_up() { info "重新启动容器..."; ${COMPOSE} start 2>/dev/null || ${COMPOSE} up -d 2>/dev/null || true; }
trap restore_up EXIT

mkdir -p backups
info "先备份当前数据以便回滚"
tar -czf "backups/pre-restore-$(date +%Y%m%d-%H%M%S).tar.gz" -C "$(dirname "$DATA")" "$(basename "$DATA")" 2>/dev/null || true

info "恢复 $FILE -> $DATA"
tar -xzf "$FILE" -C "$(dirname "$DATA")"
info "恢复完成，容器即将拉起；建议登录后核对平台设置与用户数据"
