# ============================================================
# OpenIter 镜像 — 多阶段构建
# 阶段 1: 构建前端（Vite 原生 JS 页面，产物由后端托管）
# 阶段 2: 构建后端（Go，纯静态二进制，无 CGO 依赖）
# 阶段 3: 运行时（Alpine，最小镜像）
#
# 构建：docker build -t openiter:latest .
# 离线打包：./deploy/package.sh [tag]（见 deploy/README.md）
# ============================================================

# ---------- 阶段 1: 前端构建 ----------
FROM node:22-alpine AS web-builder
# 内网/离线环境可传 --build-arg NPM_REGISTRY=<私有源>
ARG NPM_REGISTRY=https://registry.npmmirror.com
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm install --registry=${NPM_REGISTRY} --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ---------- 阶段 2: 后端构建 ----------
# 版本与 server/go.mod 的 go 指令一致（1.24）
FROM golang:1.24-alpine AS go-builder
# 默认走国内代理（proxy.golang.org 在国内常连接被拒）；
# 内网/离线环境可传 --build-arg GOPROXY=<私有源>，完全离线则传 off 并预先放入模块缓存。
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src/server
# 先单独拷 go.mod/go.sum 走依赖层缓存，改业务代码不会重复下载模块
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /openiter-server ./cmd

# ---------- 阶段 3: 运行时 ----------
FROM alpine:3.21
# ca-certificates: 调用外部模型/钉钉/飞书等 HTTPS 地址；
# tzdata: 容器内按宿主机时区显示时间（compose 会挂 /etc/localtime）。
# git: 服务端 worktree 派生/合并、插件补丁链路直接 exec git（见 worktree.go / plugins.go），
#      这类功能跑在平台所在机器（即容器内），故必须随镜像安装。
# tesseract + 语言包: 纯文本模型收到图片且视觉模型不可用时的本地 OCR 兜底（见 image.go），
#      无外部依赖、零成本，缺包时图片识别会直接失败。
RUN apk add --no-cache ca-certificates tzdata git \
    tesseract-ocr tesseract-ocr-data-eng tesseract-ocr-data-chi_sim

# 工作目录必须是 server/：状态文件与插件工作目录都按相对路径解析
WORKDIR /app/server

COPY --from=go-builder /openiter-server ./
COPY --from=web-builder /src/web/dist /app/web/dist

# 容器内必须监听 0.0.0.0，否则 compose 端口映射进不来；
# 状态与插件运行目录统一落到 /data（由宿主机 HOST_DATA_DIR 挂载持久化）。
ENV OPENITER_ADDR=0.0.0.0:8086 \
    OPENITER_WEB=/app/web/dist \
    OPENITER_STATE=/data/state.json \
    OPENITER_PLUGIN_WORKDIR=/data/plugin-runs

RUN mkdir -p /data /app/web/dist

EXPOSE 8086

HEALTHCHECK --interval=30s --timeout=3s --start-period=15s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8086/healthz || exit 1

ENTRYPOINT ["./openiter-server"]
