# OpenIter

OpenIter 是可自托管的 AI 研发协作平台。团队可以把需求、缺陷和测试任务录入工作看板，派发给 Agent 执行，再结合运行日志、测试结果和代码差异完成评审与验收。验收后的交付经验可沉淀为 Playbook，供后续任务复用。

## 主要功能

- **工作看板**支持拆分任务、派发执行、评审、验收和重试，也支持在独立 Git 工作树中并行执行并比较方案。
- **工作流与自动化**支持在画布上编排和试运行流程，设置审批门禁并查看运行报告。定时规则和 Webhook 可触发自动化。
- **AI 与工具集成**支持配置模型和执行器、接入 MCP 工具和本机项目，并通过 `host-agent` 接入执行任务的宿主机。
- **组织与权限**支持组织及成员管理、角色权限和审计日志。

项目由 Go 后端和 Vite 前端组成，前端构建产物由后端统一托管，业务数据存储在 SQLite 中。可在本地[快速体验](#快速开始)，也可使用同一份离线包在目标机上选择 [Docker 或 Shell 部署](#离线部署)。

## 快速开始

在仓库根目录执行以下命令。构建需要 Go 1.24 或更高版本、Node.js 22.12 或更高版本、npm 10 或更高版本，以及 Make。

```bash
make web-install
make all
make run
```

打开 [http://127.0.0.1:8086](http://127.0.0.1:8086)。`make all` 将后端二进制 `openiter-server` 生成在仓库根目录，将前端构建到 `web/dist/`。`make run` 从 `server/` 启动后端，由后端托管前端文件。

未配置 `OPENITER_USERS` 时，服务以演示模式运行，仅允许监听环回地址。可用 `GET /healthz` 检查服务是否启动。

## 本地开发

`make dev` 会读取 `.vscode/.env`，启动 Go 后端和 `mock-adapter`。如果本地缺少该文件，创建后填入以下配置即可使用默认的开发端口。

```bash
OPENITER_ADDR=127.0.0.1:8086
OPENITER_PUBLIC_URL=http://127.0.0.1:8086
```

首次开发时先运行 `make web-install` 安装前端依赖。然后在两个终端分别运行以下命令。

```bash
make dev
```

```bash
npm --prefix web run dev
```

打开 [http://127.0.0.1:5173](http://127.0.0.1:5173)。Vite 将 `/api` 请求代理到 `http://127.0.0.1:8086`。后端地址有变动时，启动 Vite 前设置 `OPENITER_BACKEND`。

## 目录结构

| 路径 | 用途 |
| --- | --- |
| `server/cmd/` | 服务端、`host-agent` 和 `mock-adapter` 入口 |
| `server/internal/app/` | 服务装配与启动 |
| `server/internal/handler/` | HTTP 路由和请求处理 |
| `server/internal/service/` | 看板、工作流、执行器及外部集成等业务逻辑 |
| `server/internal/model/`、`server/internal/store/` | 数据模型、SQLite 持久化及启动迁移 |
| `web/` | Vite 与原生 JavaScript 前端 |
| `deploy/`、`scripts/` | 离线打包和部署模板、本地开发脚本 |

## 常用命令

| 命令 | 用途 |
| --- | --- |
| `make build` | 构建仓库根目录下的 `openiter-server` |
| `make host-agent` | 构建 `server/bin/host-agent` |
| `make web-install` | 安装前端依赖 |
| `make web-build` | 构建 `web/dist/` |
| `make all` | 同时构建后端和前端 |
| `make run` | 从 `server/` 运行已构建的后端 |
| `make dev` | 启动本地后端和模拟适配器 |
| `make vet` | 对 `server/` 模块执行 `go vet ./...` |
| `make test` | 运行根模块测试及 `server/` 下所有 Go 包的测试 |
| `make package` | 在 `dist/` 生成离线部署包 |

## 配置与数据

| 环境变量 | 用途 |
| --- | --- |
| `OPENITER_ADDR` | HTTP 监听地址，默认 `127.0.0.1:8086` |
| `OPENITER_USERS` | 以 JSON 对象配置登录账号，监听非环回地址时必填 |
| `OPENITER_WEB` | 前端静态文件目录，从 `server/` 启动时默认为 `../web/dist` |
| `OPENITER_STATE` | 状态文件路径，可沿用历史 `.json` 路径，服务会使用同名 `.db` 文件 |
| `OPENITER_PUBLIC_URL`、`OPENITER_CALLBACK_SECRET` | 对外访问地址与审批回调签名密钥 |
| `OPENITER_MODEL_URL`、`OPENITER_MODEL_KEY`、`OPENITER_MODEL` | 模型接入地址、调用密钥及模型名 |

从仓库启动时，演示模式默认使用 `server/data/demo.db`，正式账号模式默认使用 `server/data/state.db`。SQLite 初始化时可从对应的旧 JSON 文件导入数据。

## 离线部署

### 1. 构建并解包

在装有 Docker 和 Make 的打包机上，从仓库根目录生成离线包。首次构建需要准备基础镜像和构建依赖。已有相同标签的本地 OpenIter 镜像时，可用 `SKIP_BUILD=1 make package TAG=v1.0.0` 直接组包。

```bash
make package TAG=v1.0.0
```

产物为 `dist/openiter-<tag>-<YYYYMMDD>.tar.gz`，包含 Docker 镜像、Linux 服务端二进制、前端资源及启停脚本。将离线包复制到目标机，按实际文件名替换下面的示例文件名。包内文件会直接解压到指定目录。

```bash
mkdir -p "$HOME/openiter"
tar -xzf openiter-v1.0.0-YYYYMMDD.tar.gz -C "$HOME/openiter"
cd "$HOME/openiter"
```

### 2. 配置 `.env`

在解包目录中编辑 `.env`。以下是两种部署方式共用的配置，填写实际访问地址并替换示例密码和签名密钥。

```dotenv
OPENITER_USERS={"admin":{"password":"替换为实际密码","type":"platform_admin"}}
OPENITER_HTTP_PORT=18086
HOST_DATA_DIR=/data/openiter
OPENITER_PUBLIC_URL=http://openiter.example.com:18086
OPENITER_CALLBACK_SECRET=替换为强随机字符串
```

`OPENITER_USERS` 必须包含有效账号，两种方式均监听非环回地址。`OPENITER_PUBLIC_URL` 应是用户和回调服务可以访问的地址。启动用户需要对 `HOST_DATA_DIR` 有写权限，该目录保存 `state.db` 和 `plugin-runs/`。部署模板中的 `OPENITER_STATE` 保留 `.json` 路径，以便兼容历史数据导入。

### 3. 启动并检查

- **Docker**。目标机需安装 Docker 和 Compose（`docker compose` 或 `docker-compose`）。执行 `./start.sh` 加载随包镜像并在后台启动服务，用 `make ps` 和 `make logs` 查看运行状态及日志，用 `./stop.sh` 停止。
- **Shell**。目标机需运行与包内二进制架构匹配的 Linux。执行 `./start-shell.sh` 在前台启动，按 `Ctrl+C` 停止。需要 systemd 托管时，可执行 `sudo ./install-systemd.sh install` 注册并启用服务，再执行 `sudo systemctl start openiter` 启动。

在目标机上用以下命令检查 HTTP 服务，修改过端口时同步替换 `18086`。检查通过后，通过 `OPENITER_PUBLIC_URL` 打开页面，并用 `OPENITER_USERS` 中配置的账号登录。

```bash
curl --fail http://127.0.0.1:18086/healthz
```

环境自检、备份、恢复和迁移操作见随包 README 或仓库中的 [离线部署说明](deploy/README.md)。

## 许可与授权

OpenIter 供个人学习、研究与非商业用途免费使用；修改与分发时请保留本声明。

**商业使用需要授权。** 以下情形属于商业使用，须事先取得作者书面授权：

- 企业、组织将其用于内部生产或办公流程；
- 以任何形式对外提供基于 OpenIter 的产品、服务或 SaaS；
- 将其打包二次销售、集成进商业产品或用于收费培训与咨询。

未获授权的商业使用不被允许。授权咨询请联系项目维护者。
