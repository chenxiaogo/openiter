#!/usr/bin/env bash
# Install an OpenIter offline deployment package and start the service.
set -euo pipefail

usage() {
  printf '用法：%s <部署包.tar.gz> [安装目录]\n' "$0" >&2
  printf '默认安装目录：/var/www/openiter\n' >&2
  exit 2
}

die() {
  printf '错误：%s\n' "$*" >&2
  exit 1
}

[ "$#" -ge 1 ] && [ "$#" -le 2 ] || usage

PACKAGE="$1"
INSTALL_DIR="${2:-/var/www/openiter}"

[ -f "$PACKAGE" ] || die "部署包不存在：$PACKAGE"
command -v tar >/dev/null 2>&1 || die '未找到 tar'

mkdir -p "$INSTALL_DIR" || die "无法创建安装目录：$INSTALL_DIR"

# Existing deployment settings belong to the operator; keep them across upgrades.
if [ -f "$INSTALL_DIR/.env" ]; then
  TMP_ENV="$(mktemp)"
  cp "$INSTALL_DIR/.env" "$TMP_ENV"
  trap 'rm -f "$TMP_ENV"' EXIT
  tar -xzf "$PACKAGE" -C "$INSTALL_DIR"
  cp "$TMP_ENV" "$INSTALL_DIR/.env"
else
  tar -xzf "$PACKAGE" -C "$INSTALL_DIR"
fi

[ -f "$INSTALL_DIR/start.sh" ] || die "部署包缺少 start.sh：$INSTALL_DIR"
chmod +x "$INSTALL_DIR/start.sh"
printf '==> 部署文件已安装到 %s\n' "$INSTALL_DIR"
exec bash "$INSTALL_DIR/start.sh"
