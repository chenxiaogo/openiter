# OpenIter 离线部署包

- 应用：`@@PKG_NAME@@`
- 镜像：`@@IMAGE_NAME@@:@@IMAGE_TAG@@`（随包文件 `@@IMAGE_TAR@@`）
- 生效配置：`.env`（OpenIter 没有配置文件，全部靠环境变量）
- 两种部署形态（同一份包，共用 `.env` 与数据）：
  - **Docker**：`./start.sh`，容器编排，不接 systemd
  - **Shell**：`./start-shell.sh`，直接跑 `app/openiter-server`，可用 systemd 托管

## 部署（Jenkins / 目标机）

```bash
mkdir -p /var/www/@@PKG_NAME@@
tar -xzf @@TARBALL@@ -C /var/www/@@PKG_NAME@@
cd /var/www/@@PKG_NAME@@
./start.sh              # Docker 形态
# 或 ./start-shell.sh   # Shell 形态（无需 Docker）
```

解压只覆盖部署文件；数据位于宿主机独立目录，升级不丢。
`start.sh` 会自动做：建数据目录 → 加载镜像 → 环境自检 → `up -d` → 等健康检查。
`start-shell.sh` 则逐行读 `.env` → 覆盖为宿主机路径 → 前台运行二进制（日志走 stdout，systemd 可直接采集）。

也可在有 Docker 的目标机快速安装离线包（已有 `.env` 会保留）：

```bash
bash quick-install.sh openiter-<tag>-<日期>.tar.gz
# 可指定安装目录
bash quick-install.sh openiter-<tag>-<日期>.tar.gz /var/www/openiter
```

## 目录说明

| 文件 | 说明 |
| --- | --- |
| `@@IMAGE_TAR@@` | 离线镜像（`docker save` 产物，start.sh 自动 load） |
| `docker-compose.yml` | 编排（端口映射 + 数据卷 + 健康检查） |
| `.env` | 镜像 tag / 端口 / 数据目录 / 账号 / 模型等全部配置 |
| `app/openiter-server` + `app/dist/` | Shell 形态产物（二进制 + 前端，从镜像提取，与镜像同源） |
| `start.sh` / `stop.sh` | Docker 形态启动 / 停止（compose，不接 systemd） |
| `start-shell.sh` / `stop-shell.sh` | Shell 形态启动 / 停止（直跑二进制） |
| `check-env.sh` | 环境自检（包完整性 / docker / 目录 / 配置项） |
| `backup.sh` / `restore.sh` | 数据（`state.db` / `state.json` + 插件目录）备份 / 恢复 |
| `bundle.sh` | 目标机归档打包（部署文件 + 数据），`make package` |
| `install-systemd.sh` | 仅 Shell 形态接入 systemctl（`make service-install`），生成 unit + 开机自启 |
| `SHA256SUMS` / `VERSION.txt` | 包完整性与版本清单 |

## 必须确认的配置（`.env`）

```ini
# 账号：不配置时后端只允许环回地址启动，容器里会直接退出
OPENITER_USERS={"admin":{"password":"改掉我","role":"superadmin","space":"默认空间","type":"platform_admin"}}

# 对外地址：审批回调、邀请链接用；容器外访问，不能写 127.0.0.1
OPENITER_PUBLIC_URL=http://<宿主机IP>:18086
OPENITER_CALLBACK_SECRET=<强随机串>

# 模型：留空则使用平台里已登记的模型池
OPENITER_MODEL_URL=
OPENITER_MODEL_KEY=
OPENITER_MODEL=
```

端口与数据目录（宿主机侧）：

```ini
OPENITER_HTTP_PORT=18086        # 宿主机端口 -> 容器 8086
HOST_DATA_DIR=/data/openiter    # state.json 与插件运行目录
```

改完 `.env` 执行 `make restart` 即可，无需重新构建镜像。

## 容器内固定项（不要改成 127.0.0.1）

| 变量 | 值 | 原因 |
| --- | --- | --- |
| `OPENITER_ADDR` | `0.0.0.0:8086` | 只监听环回地址时 compose 端口映射进不来 |
| `OPENITER_WEB` | `/app/web/dist` | 镜像内前端产物路径（后端托管静态页） |
| `OPENITER_STATE` | `/data/state.json` | 对应宿主机 `HOST_DATA_DIR` |
| `OPENITER_PLUGIN_WORKDIR` | `/data/plugin-runs` | 插件运行产物同样持久化 |

## 环境自检与完整性

```bash
sha256sum -c SHA256SUMS             # 现场改过 .env 时该项不匹配属正常
./check-env.sh                      # 默认只告警不阻断
OPENITER_STRICT_CHECK=1 ./start.sh  # 自检 FAIL 就中止启动
make check / make check-strict
```

自检会检查 `SHA256SUMS`、docker daemon、compose、数据目录权限、镜像是否存在，
并核对 `OPENITER_USERS` / `OPENITER_PUBLIC_URL` / `OPENITER_CALLBACK_SECRET` /
`OPENITER_ADDR` / `OPENITER_MODEL_URL`，默认密码会提示尽快修改。

## 常用运维

```bash
./start.sh                # 加载镜像并启动/升级
./stop.sh                 # 停止并移除容器（数据保留）
make logs                 # 跟踪日志
make ps                   # 查看容器状态
make restart              # 只重启容器（改 .env 后用这个）
make backup NOTE=升级前    # 备份到 backups/
make restore FILE=backups/openiter-data-xxx.tar.gz
make package NOTE=迁移前   # 打包部署脚本+配置+镜像+数据到 packages/（短暂停机）
sudo make service-install  # 接入 systemctl：生成 unit + 开机自启
sudo make service-uninstall # 从 systemctl 移除
```

## Shell 形态与 systemd（Docker 形态不接 systemd）

```bash
./start-shell.sh                # 前台直跑（手工）；Ctrl+C 停止
sudo make service-install       # Shell 形态接入：生成 /etc/systemd/system/openiter.service 并 enable
systemctl status openiter       # 查看状态
sudo make service-uninstall     # 移除 unit（不删数据）
```

`install-systemd.sh` 生成 `Type=simple` 的 unit：`ExecStart=start-shell.sh`（前台 `exec` 二进制）、
`ExecStop=stop-shell.sh`（按 `app/openiter.pid` 停止），`Restart=on-failure`。
日志直接走 journald（`journalctl -u openiter -f`）。**仅 Shell 形态接入 systemd**；
Docker 形态仍用 `./start.sh` / `./stop.sh` 管理，不生成 unit。需要 root 或 sudo 写 `/etc/systemd/system`。

## 目标机归档打包（make package）

```bash
make package NOTE=迁移前        # -> packages/openiter-bundle-<时间>.tar.gz
```

把部署目录（两种形态的全部脚本 / `.env` / 编排 / 镜像 tar / `app/` 产物）与数据目录
（`HOST_DATA_DIR`）一起打成 `packages/openiter-bundle-*.tar.gz`，包内 `deploy/` 与 `data/` 分开，
解压后分别放回目标部署目录和 `HOST_DATA_DIR` 即可迁移或回退。打包时会短暂停容器保证数据一致，
结束后自动拉起，并生成 `.sha256` 校验文件。

`backup.sh` / `restore.sh` 会短暂停容器以保证 `state.json` 一致性；恢复前会自动把现有数据
另存为 `backups/pre-restore-*.tar.gz` 以便回滚。

## 数据与日志

| 宿主机目录 | 容器内 | 内容 |
| --- | --- | --- |
| `${HOST_DATA_DIR}`（默认 `/data/openiter`） | `/data` | `state.json` 全量业务数据、插件运行目录 |
| docker 日志 | — | 后端日志走 stdout/stderr，用 `docker logs` / `make logs` 查看 |

## 打包（仓库侧）

首次从仓库打包时，复制 `deploy/.env.example` 为 `deploy/.env`，填写管理员密码、对外访问地址和回调签名密钥。已有 `deploy/.env` 时可直接编辑。打包会将 `deploy/.env` 写入离线包，请按部署配置文件保管离线包。

```bash
cp -n deploy/.env.example deploy/.env
```

```bash
./deploy/package.sh                 # tag=latest
./deploy/package.sh v1.0.0          # 指定 tag
SKIP_BUILD=1 ./deploy/package.sh    # 复用本地已有镜像
make package TAG=v1.0.0             # 等价的根目录入口
```

产物在 `dist/openiter-<tag>-<日期>.tar.gz`，包内为扁平部署文件，含 Docker 与 Shell 两种形态。
镜像构建为多阶段（Node 构建前端 → Go 构建后端 → Alpine 运行时）。

构建时的依赖下载源（默认已配国内源，内网可覆盖）：

```bash
NPM_REGISTRY=https://registry.npmmirror.com \
GO_PROXY=https://goproxy.cn,direct \
./deploy/package.sh
# GO_PROXY 传给镜像构建阶段的 GOPROXY；完全离线时可设为 off，但需预先准备模块缓存
```

## 本地开发（不用部署包）

```bash
npm --prefix web install
./scripts/start-local.sh    # 读 .vscode/.env，起 mock-adapter + 后端（127.0.0.1:8086）
cd web && npm run dev       # 前端 0.0.0.0:5173，/api 代理到 127.0.0.1:8086
make dev                    # 等价于 ./scripts/start-local.sh
```
