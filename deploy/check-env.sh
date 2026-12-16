#!/usr/bin/env bash
# ============================================================
# 部署环境自检（start.sh 自动调用，也可单独执行 ./check-env.sh）
#
# 检查项：包完整性（SHA256SUMS）、docker / compose、镜像、目录权限、
#         以及 .env 的关键配置（账号 / 对外地址 / 默认密码 / 模型）。
#
# 严格模式：OPENITER_STRICT_CHECK=1 或 ./check-env.sh --strict 时，失败返回非 0，
#           start.sh 会据此中止启动；默认只告警不阻断。
# ============================================================
set -uo pipefail
cd "$(dirname "$0")"

FAIL=0
WARN=0
STRICT=0
[ "${OPENITER_STRICT_CHECK:-0}" = "1" ] && STRICT=1
[ "${1:-}" = "--strict" ] && STRICT=1

info() { printf '==> %s\n' "$*"; }
ok()   { printf '    OK   %s\n' "$*"; }
warn() { printf '    WARN %s\n' "$*"; WARN=$((WARN + 1)); }
fail() { printf '    FAIL %s\n' "$*"; FAIL=$((FAIL + 1)); }
env_get() { sed -n "s/^$2=//p" "$1" 2>/dev/null | head -1; }

PORT="$(env_get .env OPENITER_HTTP_PORT)";  PORT="${PORT:-18086}"
DATA="$(env_get .env HOST_DATA_DIR)";       DATA="${DATA:-/data/openiter}"
TAG="$(env_get .env OPENITER_IMAGE_TAG)";   TAG="${TAG:-latest}"
IMG_NAME="$(env_get .env IMAGE_NAME)";      IMG_NAME="${IMG_NAME:-openiter}"
IMAGE="${IMG_NAME}:${TAG}"

info "环境自检（严格：${STRICT}）"

# ---------- 1. 包完整性 ----------
if [ -f SHA256SUMS ]; then
  bad=0
  while read -r sum file; do
    [ -n "$file" ] || continue
    if [ ! -f "$file" ]; then
      warn "SHA256SUMS 中的文件缺失：$file"; continue
    fi
    actual="$(sha256sum "$file" | cut -d' ' -f1)"
    if [ "$actual" != "$sum" ]; then
      # .env 允许现场修改（密码/端口/模型），只告警；其余文件视为损坏
      if [ "$file" = "./.env" ]; then
        warn ".env 已被现场修改（校验和不匹配，属正常）"
      else
        fail "校验和不匹配：$file"
      fi
      bad=1
    fi
  done < SHA256SUMS
  [ "$bad" = "0" ] && ok "SHA256SUMS 校验通过"
else
  warn "包内无 SHA256SUMS（旧包或手工组装），跳过完整性校验"
fi

# ---------- 2. 基础文件与命令 ----------
[ -f .env ] && ok ".env" || fail "缺少 .env"
[ -f docker-compose.yml ] && ok "docker-compose.yml" || fail "缺少 docker-compose.yml"
command -v docker >/dev/null 2>&1 && ok "docker CLI" || fail "未找到 docker"
if docker info >/dev/null 2>&1; then ok "docker daemon 可达"; else fail "docker daemon 不可达（检查服务与当前用户权限）"; fi
if docker compose version >/dev/null 2>&1 || command -v docker-compose >/dev/null 2>&1; then
  ok "docker compose"
else
  fail "未找到 docker compose / docker-compose"
fi

# ---------- 3. 目录权限 ----------
if mkdir -p "$DATA" 2>/dev/null && [ -w "$DATA" ]; then ok "数据目录可写 $DATA"; else fail "数据目录不可写 $DATA"; fi

# ---------- 4. 镜像 ----------
if docker image inspect "$IMAGE" >/dev/null 2>&1; then
  ok "镜像 $IMAGE"
else
  warn "本地无 $IMAGE（start.sh 会从随包 tar 加载）"
fi

# ---------- 5. 关键配置 ----------
USERS="$(env_get .env OPENITER_USERS)"
if [ -n "$USERS" ]; then
  ok "OPENITER_USERS 已配置"
  case "$USERS" in
    *'"password":"admin123"'*|*'"password":"123456"'*)
      warn "检测到默认密码（admin123 / 123456），请尽快在 .env 中修改" ;;
  esac
else
  fail "未配置 OPENITER_USERS：无账号时后端只允许环回地址启动，容器内无法对外服务"
fi

PUBLIC="$(env_get .env OPENITER_PUBLIC_URL)"
if [ -n "$PUBLIC" ]; then
  case "$PUBLIC" in
    *127.0.0.1*|*localhost*)
      warn "OPENITER_PUBLIC_URL=${PUBLIC} 指向本机：审批回调 / 邀请链接在别的机器上打不开，请改成 http://<宿主机IP>:${PORT}" ;;
    *) ok "OPENITER_PUBLIC_URL=${PUBLIC}" ;;
  esac
else
  warn "未配置 OPENITER_PUBLIC_URL（回调与邀请链接会不可用）"
fi

SECRET="$(env_get .env OPENITER_CALLBACK_SECRET)"
if [ -z "$SECRET" ] || [ "$SECRET" = "change-me-callback-secret" ]; then
  warn "OPENITER_CALLBACK_SECRET 仍是占位值，建议换成强随机串"
else
  ok "OPENITER_CALLBACK_SECRET 已自定义"
fi

if [ -n "$(env_get .env OPENITER_MODEL_URL)" ]; then
  ok "OPENITER_MODEL_URL 已配置（模型池为空时走环境变量兜底）"
else
  warn "未配置 OPENITER_MODEL_URL：仅在平台里已登记可用模型时才能对话"
fi

ADDR="$(env_get .env OPENITER_ADDR)"
case "$ADDR" in
  0.0.0.0:*|:*)
    ok "OPENITER_ADDR=${ADDR}" ;;
  "")
    fail "未配置 OPENITER_ADDR（容器内必须监听 0.0.0.0:8086）" ;;
  *)
    warn "OPENITER_ADDR=${ADDR} 未监听所有网卡，容器端口映射可能进不来（建议 0.0.0.0:8086）" ;;
esac

# ---------- 汇总 ----------
info "结果：FAIL=${FAIL} WARN=${WARN}  访问端口 ${PORT}"
if [ "$FAIL" != "0" ] && [ "$STRICT" = "1" ]; then
  printf '错误：严格模式下自检未通过，已中止。\n' >&2
  exit 1
fi
if [ "$FAIL" != "0" ]; then
  printf '        存在 FAIL 项，请按上面提示修复（当前未阻断启动）。\n'
fi
exit 0
