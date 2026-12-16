# ============================================================
# OpenIter 目标机运维 Makefile（离线部署包内）
# 常用：make up / make down / make logs / make ps / make restart
# ============================================================

COMPOSE := $(shell if docker compose version >/dev/null 2>&1; then echo "docker compose"; else echo "docker-compose"; fi)

# 适配旧版 docker daemon 的 API 版本上限
DOCKER_API_VER := $(shell docker version -f '{{.Server.APIVersion}}' 2>/dev/null)
ifneq ($(DOCKER_API_VER),)
export DOCKER_API_VERSION := $(DOCKER_API_VER)
endif

COMPOSE_FILE := docker-compose.yml
export COMPOSE_FILE

.PHONY: help
help:
	@echo "OpenIter 运维命令"
	@echo "  make up            启动 / 升级（后台）"
	@echo "  make down          停止并移除容器（数据保留）"
	@echo "  make restart       重启（改了 .env 后用这个）"
	@echo "  make ps            查看容器状态"
	@echo "  make logs          跟踪日志"
	@echo "  make reload        重新加载随包镜像并启动"
	@echo "  make check         环境自检"
	@echo "  make check-strict  严格自检（不通过即返回非 0）"
	@echo "  make backup NOTE=<备注>   备份数据到 backups/"
	@echo "  make restore FILE=<备份>  从备份恢复"
	@echo "  make package NOTE=<备注>  归档部署文件+数据到 packages/（短暂停机）"
	@echo "  ./start-shell.sh           以 Shell 形态直跑二进制（不经 Docker）"
	@echo "  make service-install       Shell 形态接入 systemctl（开机自启，需 root）"
	@echo "  make service-uninstall     移除 systemctl 服务"
	@echo "  make service-status        查看 systemctl 服务状态"

.PHONY: up
up:
	$(COMPOSE) up -d
	$(COMPOSE) ps

.PHONY: down
down:
	$(COMPOSE) down

.PHONY: restart
restart:
	$(COMPOSE) restart

.PHONY: ps
ps:
	$(COMPOSE) ps

.PHONY: logs
logs:
	$(COMPOSE) logs -f --tail=200

.PHONY: reload
reload:
	@bash ./start.sh

.PHONY: check
check:
	@bash ./check-env.sh

.PHONY: check-strict
check-strict:
	@OPENITER_STRICT_CHECK=1 bash ./check-env.sh --strict

.PHONY: backup
backup:
	@bash ./backup.sh $(NOTE)

.PHONY: restore
restore:
	@bash ./restore.sh $(FILE)

.PHONY: package
package:
	@bash ./bundle.sh $(NOTE)

.PHONY: service-install
service-install:
	@bash ./install-systemd.sh install

.PHONY: service-uninstall
service-uninstall:
	@bash ./install-systemd.sh uninstall

.PHONY: service-status
service-status:
	@bash ./install-systemd.sh status
