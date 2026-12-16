#!/usr/bin/env bash
# ============================================================
# OpenIter 离线部署包生成脚本（位于 deploy/，模板 = 本脚本所在目录）
#
# 产物：dist/openiter-<tag>-<日期>.tar.gz，同时含两种部署形态：
#   [Docker 形态] openiter-<tag>.tar / docker-compose.yml / start.sh / stop.sh
#                 （Jenkins 流程：解压后执行 start.sh，走容器，不接 systemd）
#   [Shell  形态] app/openiter-server + app/dist/ + start-shell.sh / stop-shell.sh
#                 install-systemd.sh（只给 Shell 形态接 systemd；Docker 形态不接）
#   两种形态共用：.env / Makefile / README.md / check-env.sh / backup.sh / restore.sh
#   bundle.sh（目标机归档打包）/ SHA256SUMS / VERSION.txt
#   包内为扁平结构（无顶层目录），解压即覆盖目标部署目录；
#   数据默认 /data/openiter（宿主机目录，与部署目录分离，升级覆盖不丢）
#
# 目标机（Jenkins 流程：下载 -> 解压到 /var/www/openiter -> 执行 start.sh）：
#   mkdir -p /var/www/openiter && tar -xzf openiter-*.tar.gz -C /var/www/openiter
#   cd /var/www/openiter && ./start.sh
#
# 用法：
#   ./deploy/package.sh [tag]                 # tag 默认 latest
#   ./deploy/package.sh v1.0.0
#   SKIP_BUILD=1 ./deploy/package.sh          # 跳过构建，复用本地已有镜像
#
# 镜像策略：
#   默认         -> 重新构建应用镜像（--pull=false，只用本地基础镜像，不联网）
#   SKIP_BUILD=1 -> 跳过构建，直接复用本地已有 openiter:<tag>
# ============================================================
set -euo pipefail

# ============================================================
# 模块一：日志
# ============================================================
if [ -t 1 ] && [ "${NO_COLOR:-0}" != "1" ]; then
  C_OFF=$'\033[0m'; C_CYAN=$'\033[36m'; C_GREEN=$'\033[32m'
  C_YELLOW=$'\033[33m'; C_RED=$'\033[31m'
else
  C_OFF=""; C_CYAN=""; C_GREEN=""; C_YELLOW=""; C_RED=""
fi

STEP_NO=0
TOTAL_STEPS=8

log_raw()  { printf '%b\n' "$*"; }
log_info() { printf '%b\n' "${C_CYAN}==>${C_OFF} $*"; }
log_step() { STEP_NO=$((STEP_NO + 1)); printf '%b\n' "${C_CYAN}==>${C_OFF} ${STEP_NO}/${TOTAL_STEPS} $*"; }
log_sub()  { printf '%b\n' "    $*"; }
log_ok()   { printf '%b\n' "    ${C_GREEN}OK${C_OFF} $*"; }
log_warn() { printf '%b\n' "    ${C_YELLOW}WARN${C_OFF} $*" >&2; }
die()      { printf '%b\n' "${C_RED}错误：${C_OFF}$*" >&2; exit 1; }

trap 'die "第 ${LINENO} 行执行失败，打包已中止"' ERR

# ============================================================
# 模块二：通用工具
# ============================================================
require_cmd()  { command -v "$1" >/dev/null 2>&1 || die "未找到命令：$1（$2）"; }
require_file() { [ -f "$1" ] || die "$2（缺少文件：$1）"; }
require_dir()  { [ -d "$1" ] || die "$2（缺少目录：$1）"; }

# env_get <file> <key>
env_get() { sed -n "s/^$2=//p" "$1" 2>/dev/null | head -1; }

# env_set <file> <key> <value>（存在替换、不存在追加）
env_set() {
  local file=$1 key=$2 value=$3
  if grep -qE "^${key}=" "$file"; then
    sed -i -E "s|^${key}=.*|${key}=${value}|" "$file"
  else
    printf '%s=%s\n' "$key" "$value" >> "$file"
  fi
}

# run <cmd...>：打印并执行，便于排错
run() { log_sub "$ $*"; "$@"; }

# render <file>：替换模板占位符
render() {
  local file=$1
  sed -i \
    -e "s/@@IMAGE_NAME@@/${IMAGE_NAME}/g" \
    -e "s/@@IMAGE_TAG@@/${IMAGE_TAG}/g" \
    -e "s/@@IMAGE_TAR@@/${IMAGE_TAR}/g" \
    -e "s/@@PKG_NAME@@/${PKG_NAME}/g" \
    -e "s/@@TARBALL@@/${TARBALL_NAME}/g" \
    "$file"
}

# ============================================================
# 模块三：变量解析
# ============================================================
resolve_vars() {
  # 本脚本位于 deploy/，仓库根为上一级
  SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
  ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
  cd "$ROOT"

  IMAGE_NAME="${IMAGE_NAME:-openiter}"

  IMAGE_TAG="${1:-${IMAGE_TAG:-}}"
  [ -n "$IMAGE_TAG" ] || IMAGE_TAG="$(env_get "${SCRIPT_DIR}/.env" OPENITER_IMAGE_TAG)"
  IMAGE_TAG="${IMAGE_TAG:-latest}"

  DATE="$(date +%Y%m%d)"
  OUT_ROOT="${OUT_ROOT:-dist}"
  PKG_NAME="openiter"                                   # 目标机解压目录名（/var/www/openiter）
  BUILD_DIR_NAME="openiter-${IMAGE_TAG}-${DATE}"        # dist 下构建目录
  PKG_DIR="${OUT_ROOT}/${BUILD_DIR_NAME}"
  TARBALL_NAME="openiter-${IMAGE_TAG}-${DATE}.tar.gz"
  IMAGE_TAR="${IMAGE_NAME}-${IMAGE_TAG}.tar"

  GIT_COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
}

precheck() {
  require_cmd docker "打包需要 Docker"
  require_file "${ROOT}/Dockerfile" "镜像构建文件"
  require_file "${ROOT}/server/go.mod" "后端模块文件"
  require_file "${ROOT}/web/package.json" "前端工程文件"
  require_file "${SCRIPT_DIR}/.env" "部署环境变量模板"
  require_file "${SCRIPT_DIR}/docker-compose.yml" "容器编排模板"
  local f
  for f in check-env.sh backup.sh restore.sh \
           start-shell.sh stop-shell.sh install-systemd.sh bundle.sh; do
    require_file "${SCRIPT_DIR}/${f}" "部署脚本模板"
  done
}

# ============================================================
# 模块四：镜像
# ============================================================
image_exists() { docker image inspect "$1" >/dev/null 2>&1; }

build_image() {
  log_sub "重新构建镜像（--pull=false，不拉取远程基础镜像）"
  # 构建代理可通过环境变量覆盖，适配内网私有源：
  #   NPM_REGISTRY=<私有源> GO_PROXY=<私有源> ./deploy/package.sh
  local -a args=(--pull=false -f Dockerfile)
  if [ -n "${NPM_REGISTRY:-}" ]; then args+=(--build-arg "NPM_REGISTRY=${NPM_REGISTRY}"); fi
  if [ -n "${GO_PROXY:-}" ]; then args+=(--build-arg "GOPROXY=${GO_PROXY}"); fi
  run docker build "${args[@]}" \
    -t "${IMAGE_NAME}:${IMAGE_TAG}" \
    -t "${IMAGE_NAME}:latest" .
  log_ok "镜像已重建：${IMAGE_NAME}:${IMAGE_TAG}"
}

reuse_local_image() {
  if image_exists "${IMAGE_NAME}:${IMAGE_TAG}"; then
    log_ok "复用本地镜像 ${IMAGE_NAME}:${IMAGE_TAG}（跳过构建）"
  else
    die "本地无 ${IMAGE_NAME}:${IMAGE_TAG}，且指定了 SKIP_BUILD=1
     请先离线导入镜像，或去掉 SKIP_BUILD=1 重新构建"
  fi
}

prepare_image() {
  log_step "准备镜像 ${IMAGE_NAME}:${IMAGE_TAG}"
  if [ "${SKIP_BUILD:-0}" = "1" ]; then
    reuse_local_image
  else
    build_image
  fi
}

export_image() {
  log_step "导出镜像 -> ${IMAGE_TAR}"
  rm -rf "$PKG_DIR"
  mkdir -p "$PKG_DIR"
  run docker save -o "${PKG_DIR}/${IMAGE_TAR}" "${IMAGE_NAME}:${IMAGE_TAG}"
}

# 从刚构建的镜像里提取二进制与前端产物，保证 Shell 形态与 Docker 形态同源。
# 镜像内路径见 Dockerfile：WORKDIR /app/server，二进制 /app/server/openiter-server，前端 /app/web/dist。
extract_shell_artifacts() {
  log_step "提取 Shell 形态产物（二进制 + 前端 dist，与镜像同源）"
  local cid
  mkdir -p "${PKG_DIR}/app/dist"
  cid="$(docker create "${IMAGE_NAME}:${IMAGE_TAG}")" \
    || die "创建临时容器以提取 Shell 产物失败"
  docker cp "${cid}:/app/server/openiter-server" "${PKG_DIR}/app/openiter-server" \
    || { docker rm "$cid" >/dev/null 2>&1 || true; die "从镜像提取二进制失败"; }
  docker cp "${cid}:/app/web/dist/." "${PKG_DIR}/app/dist/" \
    || { docker rm "$cid" >/dev/null 2>&1 || true; die "从镜像提取前端 dist 失败"; }
  docker rm "$cid" >/dev/null 2>&1 || true
  chmod +x "${PKG_DIR}/app/openiter-server"
  log_ok "Shell 产物就位：app/openiter-server + app/dist/"
}

# ============================================================
# 模块五：产物组装
# ============================================================
stage_files() {
  cp -a "${SCRIPT_DIR}/." "${PKG_DIR}/"
  rm -f "${PKG_DIR}/package.sh"          # 打包脚本不进部署包
  rm -f "${PKG_DIR}/start.sh" "${PKG_DIR}/stop.sh"
  log_ok "部署文件就绪（模板：${SCRIPT_DIR}）"
}

stage_env() {
  cp "${SCRIPT_DIR}/.env" "${PKG_DIR}/.env"
  env_set "${PKG_DIR}/.env" OPENITER_IMAGE_TAG "$IMAGE_TAG"
  env_set "${PKG_DIR}/.env" IMAGE_NAME "$IMAGE_NAME"
  log_sub "环境已固定：镜像 ${IMAGE_NAME}:${IMAGE_TAG}"
}

assemble_package() {
  log_step "组装部署文件"
  stage_files
  stage_env
}

# ============================================================
# 模块六：生成目标机脚本
# ============================================================
write_start_script() {
  cat > "${PKG_DIR}/start.sh" <<'EOF'
#!/usr/bin/env bash
# 离线启动：校验环境 -> 准备目录 -> 加载镜像 -> 环境自检 -> 启动容器
set -euo pipefail
cd "$(dirname "$0")"

IMAGE_NAME="@@IMAGE_NAME@@"
IMAGE_TAG="@@IMAGE_TAG@@"
IMAGE_TAR="@@IMAGE_TAR@@"

SERVICE="openiter"
HEALTH_PATH="/healthz"

info()    { printf '==> %s\n' "$*"; }
sub()     { printf '    %s\n' "$*"; }
die()     { printf '错误：%s\n' "$*" >&2; exit 1; }
env_get() { sed -n "s/^$2=//p" "$1" 2>/dev/null | head -1; }

detect_compose() {
  if docker compose version >/dev/null 2>&1; then
    COMPOSE="docker compose"
  else
    COMPOSE="docker-compose"
  fi
  COMPOSE="${COMPOSE} -f docker-compose.yml"
}

ensure_dirs() {
  HOST_DATA_DIR="$(env_get .env HOST_DATA_DIR)"; HOST_DATA_DIR="${HOST_DATA_DIR:-/data/openiter}"
  mkdir -p "${HOST_DATA_DIR}" \
    || die "无法创建数据目录 ${HOST_DATA_DIR}，请用 root 或具备写权限的用户执行"
  sub "数据：${HOST_DATA_DIR}"
}

ensure_env() {
  [ -f .env ] || die "缺少 .env（可从包内重新解压恢复）"
  local users model
  users="$(env_get .env OPENITER_USERS)"
  [ -n "$users" ] \
    || die ".env 未配置 OPENITER_USERS：后端无账号时只允许环回地址启动，容器内无法对外服务"
  model="$(env_get .env OPENITER_MODEL_URL)"
  [ -n "$model" ] || sub "提示：OPENITER_MODEL_URL 为空，将使用数据里已登记的模型池或内置演示模型"
  sub "配置：./.env"
}

ensure_image() {
  # 每次都加载随包镜像：同名标签（如 latest）覆盖时，仅当本地已存在就跳过会导致升级不生效
  if [ -f "${IMAGE_TAR}" ]; then
    info "加载随包镜像 ${IMAGE_TAR}（覆盖同名标签，确保升级生效）..."
    docker load -i "${IMAGE_TAR}"
  elif docker image inspect "${IMAGE_NAME}:${IMAGE_TAG}" >/dev/null 2>&1; then
    sub "未附带镜像 tar，使用本地已有镜像：${IMAGE_NAME}:${IMAGE_TAG}"
  else
    die "镜像 tar 不存在（${IMAGE_TAR}）且本地无 ${IMAGE_NAME}:${IMAGE_TAG}"
  fi
}

run_env_check() {
  [ -f ./check-env.sh ] || return 0
  info "环境自检（包完整性 / docker / 目录权限 / 配置项）"
  local strict
  strict="${OPENITER_STRICT_CHECK:-$(env_get .env OPENITER_STRICT_CHECK)}"
  if [ "$strict" = "1" ]; then
    bash ./check-env.sh --strict || die "环境自检未通过（OPENITER_STRICT_CHECK=1），已中止启动"
  else
    bash ./check-env.sh || true
  fi
}

# 等待新容器健康检查通过（平滑升级的完成判据）
wait_healthy() {
  local cid max=60 i
  info "等待服务就绪（最多约 $((max * 2))s）..."
  for i in $(seq 1 $max); do
    cid="$(${COMPOSE} ps -q ${SERVICE} 2>/dev/null || true)"
    if [ -n "$cid" ] && [ "$(docker inspect -f '{{.State.Health.Status}}' "$cid" 2>/dev/null)" = "healthy" ]; then
      sub "容器健康：已就绪"
      return 0
    fi
    sleep 2
  done
  info "等待超时，请查看日志：${COMPOSE} logs --tail=100 ${SERVICE}"
  return 1
}

compose_up() {
  info "启动 / 升级服务..."
  # 镜像变化时会自动停旧容器、起新容器（单实例有秒级切换中断）
  ${COMPOSE} up -d
  ${COMPOSE} ps
  wait_healthy || true
}

print_summary() {
  PORT="$(env_get .env OPENITER_HTTP_PORT)"
  info "部署完成，访问 http://localhost:${PORT:-18086}"
  sub "配置 ./.env   数据 ${HOST_DATA_DIR}"
  sub "账号见 .env 的 OPENITER_USERS（默认 admin / admin123，请尽快修改密码）"
  sub "健康检查 http://localhost:${PORT:-18086}${HEALTH_PATH}"
  sub "环境自检 ./check-env.sh   备份 ./backup.sh   停止 ./stop.sh"
}

main() {
  detect_compose
  # 适配旧版 docker daemon：读取 daemon 支持的最高 API 版本并导出，
  # 避免 client 协商版本高于 daemon 上限时报错。若该值缺失则交给 docker 默认协商。
  if DAV="$(docker version -f '{{.Server.APIVersion}}' 2>/dev/null)" && [ -n "$DAV" ]; then
    export DOCKER_API_VERSION="$DAV"
  fi
  ensure_dirs
  ensure_env
  ensure_image
  run_env_check
  compose_up
  print_summary
}

main "$@"
EOF
}

write_stop_script() {
  cat > "${PKG_DIR}/stop.sh" <<'EOF'
#!/usr/bin/env bash
# 停止并移除容器（数据保留）
set -euo pipefail
cd "$(dirname "$0")"

info() { printf '==> %s\n' "$*"; }

detect_compose() {
  if docker compose version >/dev/null 2>&1; then
    COMPOSE="docker compose"
  else
    COMPOSE="docker-compose"
  fi
  COMPOSE="${COMPOSE} -f docker-compose.yml"
}

main() {
  detect_compose
  # 同 start.sh：适配旧版 docker daemon 的 API 版本上限
  if DAV="$(docker version -f '{{.Server.APIVersion}}' 2>/dev/null)" && [ -n "$DAV" ]; then
    export DOCKER_API_VERSION="$DAV"
  fi
  ${COMPOSE} down
  info "已停止；数据保留在宿主机 HOST_DATA_DIR，彻底清理需手工删除该目录"
}

main "$@"
EOF
}

generate_scripts() {
  log_step "生成启动 / 停止脚本"
  write_start_script
  write_stop_script
  render "${PKG_DIR}/start.sh"
  render "${PKG_DIR}/README.md"
  chmod +x "${PKG_DIR}/start.sh" "${PKG_DIR}/stop.sh" "${PKG_DIR}/quick-install.sh" \
            "${PKG_DIR}/start-shell.sh" "${PKG_DIR}/stop-shell.sh" \
            "${PKG_DIR}/check-env.sh" "${PKG_DIR}/backup.sh" "${PKG_DIR}/restore.sh" \
            "${PKG_DIR}/bundle.sh" "${PKG_DIR}/install-systemd.sh"
  log_ok "Docker/Shell 启停脚本 + README.md 已就绪，随包脚本已赋可执行权限"
}

# ============================================================
# 模块七：校验清单、版本信息与打包
# ============================================================
write_manifest() {
  log_step "生成校验和与版本清单"
  # SHA256SUMS 覆盖包内所有文件（排除两个清单自身），目标机 check-env.sh 会逐项校验。
  # 目标机现场修改 .env（密码/端口/模型）属正常，check-env.sh 对该项降级为 WARN。
  ( cd "$PKG_DIR" && find . -type f ! -name SHA256SUMS ! -name VERSION.txt -print0 \
      | sort -z | xargs -0 sha256sum > SHA256SUMS ) \
    || die "生成 SHA256SUMS 失败"
  cat > "${PKG_DIR}/VERSION.txt" <<EOF
应用        : openiter
镜像        : ${IMAGE_NAME}:${IMAGE_TAG}
镜像文件    : ${IMAGE_TAR}（Docker 形态）
Shell 形态  : app/openiter-server + app/dist/（与镜像同源，可直跑并接入 systemd）
打包时间    : $(date '+%Y-%m-%d %H:%M:%S')
Git 提交    : ${GIT_COMMIT}
数据目录    : \${HOST_DATA_DIR}（默认 /data/openiter，与部署目录分离）
校验        : sha256sum -c SHA256SUMS（.env 现场修改后该项会不匹配，属正常）
EOF
  log_ok "SHA256SUMS / VERSION.txt 已生成"
}

verify_artifacts() {
  log_step "校验产物完整性"
  local missing=0 f
  for f in "${IMAGE_TAR}" Makefile docker-compose.yml .env \
           start.sh stop.sh quick-install.sh README.md \
           start-shell.sh stop-shell.sh app/openiter-server app/dist/index.html \
           check-env.sh backup.sh restore.sh bundle.sh install-systemd.sh \
           SHA256SUMS VERSION.txt; do
    if [ ! -e "${PKG_DIR}/${f}" ]; then
      log_warn "缺失：${f}"
      missing=1
    fi
  done
  [ "$missing" = "0" ] || die "产物不完整，已中止打包"
  grep -q '^OPENITER_STATE=/data/state.json' "${PKG_DIR}/.env" \
    || die "配置未指向容器数据目录（应 OPENITER_STATE=/data/state.json）"
  grep -q '^OPENITER_ADDR=0.0.0.0:8086' "${PKG_DIR}/.env" \
    || die "配置未监听容器内地址（应 OPENITER_ADDR=0.0.0.0:8086）"
  log_ok "产物完整"
}

make_tarball() {
  log_step "打包（包内扁平，解压即覆盖目标部署目录）"
  TARBALL="${OUT_ROOT}/${TARBALL_NAME}"
  run tar -czf "$TARBALL" -C "$PKG_DIR" .
  log_ok "$(du -h "$TARBALL" | cut -f1)"
}

summary() {
  log_info "打包完成"
  log_raw ""
  log_raw "  构建目录：$(pwd)/${PKG_DIR}"
  log_raw "  离线包  ：$(pwd)/${TARBALL}"
  log_raw "  镜像    ：${IMAGE_NAME}:${IMAGE_TAG}"
  log_raw "  数据目录：$(env_get "${PKG_DIR}/.env" HOST_DATA_DIR)"
  log_raw "  访问端口：$(env_get "${PKG_DIR}/.env" OPENITER_HTTP_PORT)"
  log_raw ""
  log_raw "  Docker 形态：cd /var/www/${PKG_NAME} && ./start.sh（容器，不接 systemd）"
  log_raw "  Shell  形态：cd /var/www/${PKG_NAME} && ./start-shell.sh；开机自启用 sudo ./install-systemd.sh install"
  log_raw "  目标机落位：mkdir -p /var/www/${PKG_NAME} && tar -xzf ${TARBALL_NAME} -C /var/www/${PKG_NAME}"
}

# ============================================================
# 主流程
# ============================================================
main() {
  resolve_vars "$@"
  precheck
  prepare_image
  export_image
  extract_shell_artifacts
  assemble_package
  generate_scripts
  write_manifest
  verify_artifacts
  make_tarball
  summary
}

main "$@"
