# OpenIter Makefile
# 前后端分离：server/ 为 Go 后端，web/ 为 Vite 前端（产物由后端托管）
# 许可：非商业用途可免费使用；商业使用须事先取得作者书面授权（见 README.md）。
APP_NAME := openiter-server
SERVER_DIR := server
WEB_DIR := web
GO := go

.PHONY: help
help:
	@echo "Available targets:"
	@echo "  make build         构建后端二进制（输出到仓库根目录）"
	@echo "  make host-agent    编译 host-agent 二进制（输出 server/bin/host-agent）"
	@echo "  make run           启动后端（CWD 为 server/）"
	@echo "  make dev           本地开发：mock-adapter + 后端（读 .vscode/.env）"
	@echo "  make web-install   安装前端依赖"
	@echo "  make web-build     构建前端产物（web/dist）"
	@echo "  make font-subset   重新生成内置中文字体子集（新增中文文案后重跑，需联网）"
	@echo "  make all           构建后端 + 前端"
	@echo "  make vet           静态检查"
	@echo "  make test          运行根模块和后端单测"
	@echo "  make clean         清理产物"
	@echo "  make package       离线部署包（镜像 + 部署文件，产物在 dist/）"

.PHONY: build
# CGO_ENABLED=0 生成纯静态二进制，便于放进最小镜像
build:
	cd $(SERVER_DIR) && CGO_ENABLED=0 $(GO) build -buildvcs=false -o ../$(APP_NAME) ./cmd

.PHONY: host-agent
host-agent:
	cd $(SERVER_DIR) && CGO_ENABLED=0 $(GO) build -o bin/host-agent ./cmd/host-agent

.PHONY: run
run:
	cd $(SERVER_DIR) && ../$(APP_NAME)

.PHONY: dev
dev:
	bash ./scripts/start-local.sh

.PHONY: web-install
web-install:
	cd $(WEB_DIR) && npm install

.PHONY: web-build
web-build:
	cd $(WEB_DIR) && npm run build

# 重新生成内置中文字体子集（新增中文文案后重跑；需联网访问 Google Fonts）
#   make font-subset            # 联网拉取并合并
#   make font-subset OFFLINE=1  # 复用 /tmp 已缓存的批次，离线重新合并
OFFLINE ?=
.PHONY: font-subset
font-subset:
	python3 scripts/build_font_subset.py $(if $(OFFLINE),--offline,)

.PHONY: all
all: build web-build

.PHONY: vet
vet:
	cd $(SERVER_DIR) && $(GO) vet ./...

.PHONY: test
test:
	$(GO) test .
	cd $(SERVER_DIR) && $(GO) test ./...

.PHONY: clean
clean:
	rm -f $(APP_NAME)
	rm -f $(SERVER_DIR)/bin/host-agent
	rm -rf $(WEB_DIR)/dist

# 离线部署包：构建镜像 + 组装 tar.gz（产物在 dist/，模板见 deploy/）
#   make package                  # tag=latest
#   make package TAG=v1.0.0
#   SKIP_BUILD=1 make package     # 复用本地已有镜像
TAG ?= latest
.PHONY: package
package:
	bash ./deploy/package.sh $(TAG)
