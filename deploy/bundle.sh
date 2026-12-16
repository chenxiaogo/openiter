#!/usr/bin/env bash
# ============================================================
# OpenIter 目标机完整打包（bundle）：部署文件（Docker + Shell 两形态）+ 配置 + 数据
#
# 产物：packages/openiter-bundle-<时间>[-备注].tar.gz
#   包内 deploy/ = 部署文件（*.sh / .env / docker-compose.yml / Makefile / 镜像 tar / app/ 两形态产物）
#        data/   = HOST_DATA_DIR 内容（state.db / state.json + 插件目录）
#   用于迁移、归档、回退。会短暂停容器保证数据一致，结束后自动拉起。
#
# 用法：./bundle.sh [备注]    或    make package NOTE=升级前
# ============================================================
set -euo pipefail
cd "$(dirname "$0")"

info() { printf '==> %s\n' "$*"; }
die()  { printf '错误：%s\n' "$*" >&2; exit 1; }
env_get() { sed -n "s/^$2=//p" "$1" 2>/dev/null | head -1; }

[ -f .env ] || die "缺少 .env（请在部署目录内执行）"

NOTE="$(printf '%s' "${1:-}" | tr -c 'A-Za-z0-9_-' '-' | sed 's/-\+$//')"
STAMP="$(date +%Y%m%d-%H%M%S)"
TAG="$(env_get .env OPENITER_IMAGE_TAG)"; TAG="${TAG:-latest}"
IMG="$(env_get .env IMAGE_NAME)"; IMG="${IMG:-openiter}"
DATA="$(env_get .env HOST_DATA_DIR)"; DATA="${DATA:-/data/openiter}"
PORT="$(env_get .env OPENITER_HTTP_PORT)"; PORT="${PORT:-18086}"

[ -d "$DATA" ] || die "数据目录不存在：$DATA"
{ [ -f "$DATA/state.db" ] || [ -f "$DATA/state.json" ]; } \
  || die "数据目录内没有 state.db / state.json：$DATA（打包无意义，已中止）"

if docker compose version >/dev/null 2>&1; then COMPOSE="docker compose"; else COMPOSE="docker-compose"; fi

OUT_DIR="packages"
OUT="${OUT_DIR}/openiter-bundle-${STAMP}${NOTE:+-$NOTE}.tar.gz"
mkdir -p "$OUT_DIR"

TMP="$(mktemp -d)"
ROOT="${TMP}/openiter-bundle-${STAMP}"
mkdir -p "${ROOT}/deploy" "${ROOT}/data"

restore_up() { info "重新启动容器..."; ${COMPOSE} start >/dev/null 2>&1 || ${COMPOSE} up -d >/dev/null 2>&1 || true; }
cleanup() { rm -rf "$TMP"; restore_up; }
trap cleanup EXIT

info "停止容器以保证数据一致性..."
${COMPOSE} stop >/dev/null 2>&1 || true

info "收集部署文件（Docker + Shell 两形态）-> deploy/"
for f in .env docker-compose.yml Makefile install-systemd.sh \
         start.sh stop.sh start-shell.sh stop-shell.sh \
         check-env.sh backup.sh restore.sh bundle.sh \
         README.md SHA256SUMS VERSION.txt; do
  [ -e "$f" ] && cp -a "$f" "${ROOT}/deploy/"
done
# Shell 形态产物：二进制 + 前端 dist
if [ -d app ]; then cp -a app "${ROOT}/deploy/"; fi
# 随包镜像 tar：文件名含打包时的 tag，用通配适配 .env 现场改 tag 的情况
for f in ./*.tar; do
  [ -f "$f" ] && cp -a "$f" "${ROOT}/deploy/"
done

info "收集数据 $DATA -> data/"
cp -a "${DATA}/." "${ROOT}/data/"

cat > "${ROOT}/MANIFEST.txt" <<EOF
OpenIter 完整打包（部署 shell 部分 + 数据）
打包时间  : $(date '+%Y-%m-%d %H:%M:%S')
镜像      : ${IMG}:${TAG}
原数据目录: ${DATA}（迁移时把本包 data/ 内容放到目标机 HOST_DATA_DIR）
访问端口  : ${PORT}
主机      : $(hostname 2>/dev/null || echo unknown)

目录结构:
  deploy/  部署文件（*.sh / .env / docker-compose.yml / Makefile / 镜像 tar / app/ 两形态产物）
  data/    数据（state.db 或 state.json + 插件运行目录）

迁移到新机:
  1) tar -xzf $(basename "$OUT") -C <临时目录>
  2) 把 deploy/ 全部内容放到目标部署目录（如 /var/www/openiter），保留可执行权限
  3) 把 data/ 内容放到目标 HOST_DATA_DIR（默认 /data/openiter）
  4) 按目标机情况修改 deploy/.env；Docker 用 ./start.sh，Shell 用 ./start-shell.sh
     （Shell 形态开机自启：sudo ./install-systemd.sh install；Docker 形态不接 systemd）
回退:
  解压后取 data/ 覆盖当前 HOST_DATA_DIR（先停服务/容器再覆盖，再启动）
校验: sha256sum -c $(basename "$OUT").sha256
EOF

info "压缩 -> $OUT"
tar -czf "$OUT" -C "$TMP" "$(basename "$ROOT")"
sha256sum "$OUT" > "${OUT}.sha256"
info "打包完成：$(du -h "$OUT" | cut -f1)  $OUT"
printf '        校验：sha256sum -c %s.sha256\n' "$OUT"
