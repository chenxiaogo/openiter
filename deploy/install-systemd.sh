#!/usr/bin/env bash
# ============================================================
# 将 OpenIter 的 Shell 部署形态（二进制直跑，不依赖 Docker）接入 systemd
#   install   : 生成 /etc/systemd/system/openiter.service（ExecStart=start-shell.sh）、daemon-reload、enable
#   uninstall : stop + disable + 删除 unit + daemon-reload
#   start/stop/restart/status : 转发给 systemctl
#
# 说明：
#   - 本脚本只管 Shell 形态；Docker 形态仍用 start.sh（compose）手工管理，不接 systemd。
#   - unit 用 Type=simple，start-shell.sh 前台 exec 二进制，由 systemd 负责拉起/停止/重启。
#   - 需要 root 或 sudo 权限写 /etc/systemd/system。
#
# 用法：sudo ./install-systemd.sh install
# ============================================================
set -euo pipefail
cd "$(dirname "$0")"

info() { printf '==> %s\n' "$*"; }
die()  { printf '错误：%s\n' "$*" >&2; exit 1; }

ACTION="${1:-install}"
SERVICE=openiter
UNIT="/etc/systemd/system/${SERVICE}.service"
DIR="$(pwd)"

[ -f start-shell.sh ]          || die "缺少 start-shell.sh（请在含 Shell 形态产物的部署目录内执行）"
[ -f stop-shell.sh ]           || die "缺少 stop-shell.sh"
[ -x "${DIR}/app/openiter-server" ] || die "缺少二进制 app/openiter-server（Shell 形态产物未就位）"

case "$ACTION" in
  install)
    command -v systemctl >/dev/null 2>&1 || die "未找到 systemctl"
    info "生成 systemd unit：$UNIT"
    cat > "$UNIT" <<EOF
[Unit]
Description=OpenIter (shell)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${DIR}
ExecStart=${DIR}/start-shell.sh
ExecStop=${DIR}/stop-shell.sh
Restart=on-failure
RestartSec=5
TimeoutStopSec=30

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload
    systemctl enable "$SERVICE"
    info "已接入 systemctl：${SERVICE}（Shell 形态，开机自启已启用）"
    info "启动：systemctl start ${SERVICE}   状态：systemctl status ${SERVICE}"
    ;;
  uninstall)
    info "停止并移除 systemd 服务..."
    systemctl stop "$SERVICE" 2>/dev/null || true
    systemctl disable "$SERVICE" 2>/dev/null || true
    rm -f "$UNIT"
    systemctl daemon-reload
    info "已移除 ${SERVICE}（数据未删除）"
    ;;
  start|stop|restart|status)
    systemctl "$ACTION" "$SERVICE"
    ;;
  *)
    die "用法：$0 [install|uninstall|start|stop|restart|status]"
    ;;
esac
