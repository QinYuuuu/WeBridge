# WeBridge

WeBridge 用于在浏览器中管理多个隔离的 Linux 微信实例：扫码登录、实时预览微信和小程序窗口，并通过鼠标键盘接管操作。它还提供统一的 MCP 入口，让 AI Agent 调用各实例内的小程序调试工具。

[English](README.md) | **简体中文**

[功能](#功能) · [部署](#部署) · [接入 AI Agent](#接入-ai-agent) · [功能截图](#功能截图)

## 功能

| 功能 | 可以做什么 |
| --- | --- |
| 实例管理 | 创建、启动、停止和删除独立容器，查看实例状态、运行时间和错误 |
| 登录与预览 | 扫码登录，查看微信主窗口、弹窗，以及受支持的小程序和内置浏览器窗口 |
| 桌面接管 | 独占接管实例虚拟桌面的鼠标和键盘，支持全屏，退出接管后恢复只读预览 |
| 小程序调试 | 每个 Worker 内运行 WMPFDebugger 和 MCP bridge，创建实例时可按需开启协议调试日志 |
| 多实例 MCP | Agent 连接一个入口，发现可用的 Worker 工具，通过 `instance_id` 选择目标实例 |
| 镜像构建 | 在网页中构建本地 Worker 镜像，查看构建进度和日志 |

微信登录和手机确认仍由用户完成。登录状态来自窗口识别，当前账号需在微信中核对。小程序调试依赖与微信/WMPF 版本匹配的调试器配置。

## 部署

默认使用 **host 模式**，Go 控制中心运行在宿主机上，通过 `http://127.0.0.1:3780` 提供网页、REST API 和 MCP 入口；控制中心调用本机的 **WSLC 或 Docker**，为每个实例创建一个 Linux Worker 容器。每个 Worker 包含微信、私有 Xvfb 显示、调试器和 MCP bridge。实例记录保存在宿主机的 SQLite 数据库中。

管理网页、REST API 和平台 MCP **没有用户登录鉴权**，仅供本机使用，请勿将端口发布到共享网络或公网。

### Docker Compose 部署（internal 模式）

使用 [compose.yaml](compose.yaml) 时，宿主机只发布控制中心端口。需要本机 Linux 容器环境、支持 `gw_priority` 的 Docker Compose 和 Buildx。以下示例在仓库根目录用 OpenSSL 生成凭据，宿主机无需安装 Go。

Compose 默认只读挂载 `./config.toml`。**如果已有 host 模式的配置**，请先在当前终端执行 `export WEBRIDGE_CONFIG=./config.internal.toml`。首次启动后可将 `WEBRIDGE_CONFIG=./config.internal.toml` 写入 `.env`，让后续 Compose 命令继续使用独立配置。下列命令只创建缺失的文件。已有配置时，请确认 `runtime = "docker"`、`network.mode = "internal"`，容器内端口保持 `3780`。

```sh
config=${WEBRIDGE_CONFIG:-./config.toml}
if [ ! -e "$config" ]; then
  (umask 077
   sed -e 's/^runtime = "wslc"/runtime = "docker"/' \
       -e 's/^mode = "host"/mode = "internal"/' config.example.toml > "$config")
  if [ ! -e .env ]; then
    (umask 077
     printf 'WEBRIDGE_API_KEY=%s\nMCP_TOKEN=%s\n' "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" > .env)
  fi
fi
mkdir -p -m 700 ./data
docker compose up -d --build
```

打开 [http://127.0.0.1:3780](http://127.0.0.1:3780)，从第 4 步构建 Worker 镜像。MCP 客户端统一连接 `http://127.0.0.1:3780/mcp`。如端口已占用，在 `.env` 中设置 `WEBRIDGE_PORT=13780` 后重新运行 `docker compose up -d`，并相应更改访问地址。

控制中心的 [Dockerfile](apps/server/Dockerfile) 优先从 `https://goproxy.cn` 下载 Go 依赖，超时或出错时改用 `https://proxy.golang.org`。Worker 镜像的 Go 代理由 `config.toml` 中的 `build.go_proxy` 单独配置。

- 两种模式共用 [config.example.toml](config.example.toml)。上面的命令会在生成配置时切换到 Docker 和 `internal` 模式。可直接在挂载的 TOML 文件中填写 `WEBRIDGE_API_KEY` 和 `MCP_TOKEN`，也可在 `.env` 中设置。非空环境变量优先。修改配置或 `.env` 后执行 `docker compose up -d --force-recreate`，无需重新构建镜像。
- `./data` 挂载到 `/app/.webridge`，默认数据库为 `./data/instances-docker.db`。目录中包含实例凭据。升级旧版时，先停掉控制中心，将原 `<项目名>_data` 卷中的内容复制到空的 `./data` 再启动，旧卷不会自动迁移。
- 只有控制中心接入入口网络。控制中心通过共享的 Docker bridge 网络访问各 Worker，Worker 不向宿主机映射端口，可正常出网。同一网络的 Worker 之间可互通。
- Worker 网络默认名为 `<Compose 项目名>_workers`，通常是 `webridge_workers`。要自定义名称，首次部署前在 `.env` 中设置 `WEBRIDGE_WORKER_NETWORK=my-webridge-net`。Compose 和 Worker 会使用同一名称。已有实例绑定原网络，更名后无法直接复用，请保留原名。
- **只有控制中心挂载 Docker 套接字** `/var/run/docker.sock`，可管理宿主机容器。请仅在可信机器上使用，并保持回环地址绑定。
- `docker compose stop` 和 `docker compose start` 只管理控制中心。要停止微信，请先在网页中停止实例。保留 `./data` 目录和原 Compose 项目名，避免丢失实例记录。

### 1. 准备宿主机环境（host 模式）

安装 Git 和 [go.work](go.work) 指定的 Go 工具链，当前为 **Go 1.26.12**。如果使用 [mise 或 asdf](#开发)，可以在第 2 步克隆仓库后再安装 Go。

容器运行时任选一种。

| 运行方式 | 环境要求 | `config.toml` 设置 |
| --- | --- | --- |
| Windows + WSLC | WSL 2.9.3 或更高版本，PowerShell 中可调用 `wslc.exe`；安装说明见 [WSL container 官方文档](https://learn.microsoft.com/zh-cn/windows/wsl/wsl-container) | `runtime = "wslc"` |
| 本机 Docker | [Docker Engine](https://docs.docker.com/engine/install/) 或 Linux 容器模式的 Docker Desktop，需有 Docker CLI 和 [Buildx](https://docs.docker.com/build/buildx/) | `runtime = "docker"` |

在准备启动 WeBridge 的同一个终端中，检查所选运行时：

```powershell
# Windows / WSLC
wsl --version
wslc --help
```

```sh
# Docker
docker info
docker buildx version
```

Worker 固定使用 **linux/amd64**。ARM 主机需要 amd64 模拟支持，微信和调试器在模拟环境中的兼容性尚未验证。Docker 必须位于本机：控制中心需要连接其发布在 `127.0.0.1` 上的端口，不支持远程 Docker daemon。

日常运行无需在宿主机安装 Node.js，也无需单独构建前端。Worker 镜像会在容器构建阶段编译 Go 和 Node 组件；构建环境需要能访问基础镜像、Go 模块、npm/Yarn 包源、Debian 软件源和微信官方下载地址。

### 2. 获取源码并配置

```sh
git clone https://github.com/QinYuuuu/WeBridge.git
cd WeBridge
```

首次部署时，将 [config.example.toml](config.example.toml) 复制为 `config.toml`。升级已有部署时保留原配置。

PowerShell：

```powershell
Copy-Item config.example.toml config.toml
```

Linux Shell：

```sh
cp config.example.toml config.toml
```

编辑 `config.toml`。示例使用 WSLC；**使用 Docker 时，将 `runtime` 改为 `"docker"`**。

```toml
port = 3780
runtime = "wslc" # Docker Engine / Docker Desktop 使用 "docker"。
db_path = ""

WEBRIDGE_API_KEY = ""
MCP_TOKEN = ""

[network]
mode = "host"
proxy = ""
# proxy_ca = ".webridge/ca/yakit.cer"
```

| 配置项 | 含义 |
| --- | --- |
| `port` | 控制中心端口，默认 `3780`，host 模式监听 `127.0.0.1` |
| `runtime` | `wslc` 或 `docker`；省略时，Windows 默认 WSLC，其他平台默认 Docker |
| `db_path` | SQLite 路径；留空使用 `.webridge/instances-wslc.db` 或 `.webridge/instances-docker.db` |
| `WEBRIDGE_API_KEY` | 必填，控制中心访问 Worker HTTP API 的凭据 |
| `MCP_TOKEN` | 必填，直连 Worker MCP bridge 的另一项独立凭据 |
| `network.mode` | 默认 `host`，使用容器默认网络，Worker API 和 MCP 端口映射到宿主机回环地址。WSLC 仅支持此模式。Docker 的 `internal` 模式通过 Compose 部署 |
| `network.name` | 仅 `internal` 生效。手动部署时指定 Worker 网络名，默认 `webridge-workers`。Compose 设置的 `WEBRIDGE_WORKER_NETWORK` 优先 |
| `network.proxy` | 留空时直接出网。可填写容器能访问的 HTTP CONNECT 或 SOCKS5 代理，例如 `http://192.168.1.10:3128` 或 `socks5://192.168.1.10:1080` |
| `network.proxy_ca` | 可选的代理 CA 证书文件路径。启用代理并省略此项时，从 `.webridge/ca/` 自动查找。设为 `""` 可关闭自动查找。非空环境变量 `WEBRIDGE_PROXY_CA` 优先 |

在文件中填写两个独立的随机凭据，或按下一步通过环境变量设置。非空的同名环境变量优先于文件值。这两项凭据用于 Worker 连接，不会为管理网页增加登录鉴权。配置在启动时从工作目录读取，修改后需重启控制中心。

**可选的 Worker 出网代理**。非空的 `WEBRIDGE_PROXY_URL` 环境变量优先于 `network.proxy`。省略 `network.proxy` 时仍兼容旧版顶层 `WEBRIDGE_PROXY_URL`。地址必须包含端口，不支持用户名和密码。容器里的 `127.0.0.1` 指向容器自身。

**Windows + WSLC 示例**。如果 Windows 上的 MITM 代理支持 HTTP CONNECT，并监听 `0.0.0.0:8083`，请在 `config.toml` 已有的 `[network]` 段中设置 `proxy`。这里的 `0.0.0.0` 表示监听所有 IPv4 接口。Worker 可通过 [WSLC 默认提供的宿主机域名](https://learn.microsoft.com/zh-cn/windows/wsl/wsl-container-settings) `host.wslc.internal` 连接该代理，无需查找宿主机的局域网 IP。

```toml
proxy = "http://host.wslc.internal:8083"
```

**代理解密 HTTPS 时**，请将可信代理导出的单张 CA 公共证书放入 `.webridge/ca/`，支持 PEM 或 DER 格式，扩展名为 `.crt`、`.cer`、`.pem` 或 `.der`。不要放入私钥。目录为空或不存在时不额外信任证书。存在多个候选文件时，需用 `proxy_ca` 指定一个文件，路径相对于仓库根目录或使用绝对路径。

首次使用代理 CA 时请重建 Worker 镜像。控制中心启动时读取证书，创建实例时保存证书副本。新 Worker 会在容器内为系统、NSS 和 Node.js 添加信任，宿主机不受影响。只应信任你允许其解密流量的代理。使用独立证书库或证书固定的应用仍可能拒绝连接。

启用代理后，Worker 启动脚本使用 `NET_ADMIN` 配置转发，再降权启动微信。外部 IPv4 TCP 连接强制经过代理，代理不可用时不会回退到直连。外部 IPv6 TCP 连接会被阻止，UDP 和常规 DNS 查询不经过该代理。**代理和 CA 设置随实例保存**，更改后重启控制中心并创建新实例。

### 3. 启动控制中心

配置好两项凭据后，根据终端选择启动脚本。两个脚本都会切换到仓库根目录，默认执行 `go run ./apps/server`。按 `Ctrl+C` 停止服务。

Linux Shell（[start.sh](start.sh)）：

```sh
./start.sh
```

PowerShell（[start.ps1](start.ps1)）：

```powershell
.\start.ps1
```

如果已在仓库根目录编译控制中心，可用 `./start.sh --use-binary` 或 `.\start.ps1 -UseBinary` 直接启动。

如果 Windows PowerShell 默认禁止运行脚本，可用 `powershell.exe -NoProfile -ExecutionPolicy RemoteSigned -File .\start.ps1` 启动。该设置只对本次进程生效。

如果没有在 `config.toml` 中保存凭据，可以在**仓库根目录**运行以下命令，生成仅在当前终端会话中生效的凭据并启动控制中心。

PowerShell（WSLC 或 Docker）：

```powershell
$env:WEBRIDGE_API_KEY = [guid]::NewGuid().ToString("N")
$env:MCP_TOKEN = [guid]::NewGuid().ToString("N")
.\start.ps1
```

Linux Shell（Docker，使用 OpenSSL 生成凭据）：

```sh
export WEBRIDGE_API_KEY="$(openssl rand -hex 32)"
export MCP_TOKEN="$(openssl rand -hex 32)"
./start.sh
```

打开 [http://127.0.0.1:3780](http://127.0.0.1:3780)，自定义端口时替换为实际值。网页首次访问时根据浏览器偏好选择简体中文或英文，也可通过页头的语言选择框切换。

经常使用时，可以先编译控制中心，再运行生成的程序：

```powershell
# Windows
go build -o webridge-server.exe ./apps/server
.\webridge-server.exe
```

```sh
# Linux
go build -o webridge-server ./apps/server
./webridge-server
```

编译后的程序运行时不需要 Go，但仍需要所选容器 CLI、配置和仓库中的构建源码。保留 `apps/worker/`、`third_party/`，并保持工作目录为仓库根目录，网页中的“构建 Worker 镜像”才能找到构建输入。

### 4. 构建 Worker 镜像

在网页中点击 **构建 Worker 镜像 → 开始构建**，成功后再启动实例。构建会生成 `webridge/wechat:local`，包含微信、Worker、WMPFDebugger 和 MCP bridge，无需自行准备微信基础镜像。

WeBridge 默认使用 `debian:bookworm-slim` 等短镜像名。使用 Docker 时，构建器可沿用已有的 Docker Hub 镜像加速配置。

[WSLC 目前不支持全局配置 Docker Hub 镜像加速源](https://github.com/microsoft/WSL/issues/40951)，因此 WeBridge 提供了 `image_sources` 配置项。在中国大陆等访问 Docker Hub 较慢或容易超时的网络环境下，可在 `config.toml` 的 `[build]` 段指定基础镜像仓库及尝试顺序。拉取失败时，控制中心会依次尝试列表中的下一个仓库。

同一段还可设置 Debian 软件源 `debian_mirrors`、Go 模块代理 `go_proxy` 和 npm、Yarn 共用的镜像源 `npm_registry`。npm 镜像不可用时，构建器会用原始源重试一次。修改后重启控制中心，详见[配置示例](config.example.toml)和[构建源配置](docs/wechat-launch.zh-CN.md#基础镜像源)。

首次构建时，构建器需要访问 `codeload.github.com`，从固定版本的 WMPFDebugger 源码包中提取[调试协议模块](third_party/README.md)。实例启动时无需再次下载。Worker 始终[从源码编译 Frida](docs/wmpf-debugger.zh-CN.md#从源码编译-frida)，可在 `[build]` 中设置 `frida_source` 更换源码镜像。

日常构建会复用基础镜像的缓存。只改 Worker 代码时，缓存命中就能跳过微信、WMPFDebugger 和 MCP bridge 的安装。需要获取新版微信时，点击 **更新基础镜像**，系统会拉取上游镜像并禁用缓存，重新构建整个 Worker 镜像。已有容器继续使用原镜像。

关闭弹窗后构建仍会继续，点击“查看构建进度”可重新查看日志。退出控制中心会中止正在进行的构建。WSLC 与 Docker 的镜像存储独立，切换运行时后需要分别构建镜像。

## 从浏览器扫码

1. 点击 **创建实例**，填写名称，按需开启调试日志。新实例默认为停止状态。
2. 点击 **启动**，等待状态变为“运行中”，打开 **详情与登录**。
3. 点击 **开启预览**，用手机微信扫码并确认登录。如果显示已保存账号页面，可通过“接管操作”继续微信的登录流程。
4. 在微信主窗口核对当前账号。点击 **接管操作** 后可操作微信、打开小程序和使用全屏；点击 **退出接管** 恢复只读预览。

窗口重叠时，接管后按住 **Alt**，用鼠标左键拖动窗口的任意位置。点击露出的部分可将窗口切到前台。松开 Alt 后可正常拖选文字。

同一实例同时只允许一个页面接管。关闭预览不会退出微信。调试日志可能包含业务数据，请按需启用。更多实现细节和验收方式见 [Worker 与预览说明](docs/wechat-launch.zh-CN.md)。

## 数据保留与升级

| 操作 | 结果 |
| --- | --- |
| 停止实例 | 关闭预览和接管，停止容器，保留容器内的微信数据 |
| 再次启动 | 复用原容器及其镜像、凭据和端口映射；微信仍可能要求重新登录 |
| 删除实例 | 移除容器和其中的微信数据，已删除的实例无法再次启动 |
| 退出控制中心 | 已运行的实例容器继续运行 |
| 重新构建 Worker 镜像 | 新容器可使用新镜像，已有容器继续使用原镜像 |

SQLite 保存实例信息、操作记录和创建时的容器凭据；微信数据位于各自容器的可写层中，没有挂载数据卷。**只复制 SQLite 并不能备份微信数据。** 每个数据库只运行一个控制中心进程，不同运行时或 Docker daemon 应使用独立数据库。

更新源码后，重启或重新编译控制中心。Worker 或随附调试器有更新时，重新构建 Worker 镜像并创建新实例。修改服务端凭据只影响之后创建的实例，已有实例继续使用保存的凭据。删除旧实例会丢失其中的数据，应先验证替代实例。

## 接入 AI Agent

使用平台的 Streamable HTTP MCP 地址 `http://127.0.0.1:3780/mcp`；自定义端口时替换为实际值。支持 `mcpServers` 的客户端可使用以下配置：

```json
{
  "mcpServers": {
    "webridge": {
      "type": "http",
      "url": "http://127.0.0.1:3780/mcp"
    }
  }
}
```

1. 启动实例，登录微信并打开目标小程序。
2. 让 Agent 调用 `list_instances`，选择要操作的实例 ID。
3. 实例启动后刷新客户端工具列表。登录微信并打开小程序后，Worker 会自动连接调试器并选择 AppService。调用 `wmpf_status` 并传入 `instance_id`，看到 `appservice_state=READY` 即可使用。需要请求 hook 时再调用 `wmpf_start`。

平台始终提供 `list_instances`、`get_instance` 和 `wmpf_status`，其他工具从可连接的运行中 Worker 动态发现。平台入口无需 token，控制中心转发请求时使用各实例保存的凭据；直连单个 Worker 的 MCP 则需要该实例的 token。直连方式和调试细节见 [MCP 指南](docs/wmpf-debugger.zh-CN.md#平台-mcp)。

## 常见问题

| 现象 | 检查方式 |
| --- | --- |
| 启动提示缺少凭据 | 在根目录 `config.toml` 或启动终端中同时设置 `WEBRIDGE_API_KEY` 和 `MCP_TOKEN` |
| 容器运行环境不可用 | 在同一终端执行 `wslc --help` 或 `docker info`；Docker 需使用本机 daemon 和 Linux 容器模式 |
| 镜像不可用或构建失败 | 在当前运行时构建 Worker 镜像并查看日志，确认构建依赖的网络访问正常 |
| 旧容器中无法打开小程序或网页链接 | 更新控制中心并创建新实例；重启会沿用旧容器参数 |
| 未发现小程序调试工具或 CDP 未连接 | 先打开小程序、刷新 MCP 工具列表，再检查[调试器状态和版本兼容性](docs/wmpf-debugger.zh-CN.md#故障排查) |

## 功能截图

以下截图来自本机实际运行的 WSLC 控制中心，展示实例管理、创建选项、镜像构建入口，以及 Linux 微信的实时预览和桌面接管。头像、姓名、实例名称、联系人和消息预览已替换为占位内容，小程序名称、图标和内容也已匿名化。

**实例管理** — 集中查看实例状态，按需启动、停止或进入详情。

![实例管理：两个实际运行中的 WSLC 实例](docs/screenshots/instances_zh-CN.PNG)

**创建实例** — 设置实例名称，并按需开启小程序调试日志。

![创建实例：实例名称输入框和调试日志选项](docs/screenshots/create-instance_zh-CN.PNG)

**构建 Worker 镜像** — 在浏览器中发起构建，构建期间可查看进度和日志；截图为尚未开始构建的状态。

![Worker 镜像构建：WSLC 环境中的构建入口](docs/screenshots/worker-image-build_zh-CN.PNG)

**详情与登录** — 查看微信进程、窗口与登录状态，实时预览实例中的微信登录窗口。

![实例详情：实际微信登录窗口的只读预览和运行状态](docs/screenshots/instance-details_zh-CN.PNG)

**桌面接管** — 在浏览器中接管实例的完整虚拟桌面，支持鼠标、键盘和全屏操作。

![桌面接管：实际微信虚拟桌面以及退出接管、全屏按钮](docs/screenshots/desktop-control_zh-CN.PNG)

**微信主面板** — 登录后预览微信主窗口，并核对实例的登录状态。

![微信主面板：已登录的微信主窗口，联系人和消息预览已匿名化](docs/screenshots/wechat-panel_zh-CN.PNG)

**小程序** — 实时预览已打开的小程序及其周围的微信窗口。

![小程序预览：应用名称、图标和内容均已替换为占位信息](docs/screenshots/mini-program_zh-CN.PNG)

## 接口

管理 API 使用控制中心地址，与需要凭据的 Worker HTTP API 分开；后者见 [Worker 接口说明](docs/wechat-launch.zh-CN.md#worker-http)。

| 请求 | 行为 |
| --- | --- |
| `GET /v1/instances` | 列出实例和当前容器运行时 |
| `POST /v1/instances` | 创建实例，例如 `{"name":"测试实例","wmpf_debug_main":false}`；名称最长 64 个字符 |
| `GET /v1/instances/{id}` | 查询实例和实时微信状态；查询 Worker 失败时附带 `worker_error` |
| `POST /v1/instances/{id}/start`、`POST /v1/instances/{id}/stop` | 提交 `{}`，返回操作记录及其 `Location` |
| `DELETE /v1/instances/{id}` | 提交容器和实例删除操作 |
| `GET /v1/operations/{id}` | 查询操作进度和结果 |
| `GET`、`POST /v1/worker-image/build` | 查询构建状态和日志，提交 `{}` 使用缓存构建，或提交 `{"refresh_base":true}` 更新基础镜像并完整重建 |
| `POST /v1/instances/{id}/previews` | 创建预览会话 |
| `GET /v1/instances/{id}/previews/{preview}/frame` | 获取 PNG 画面 |
| `GET /v1/instances/{id}/previews/{preview}/control` | 升级为 WebSocket，接管虚拟桌面 |
| `DELETE /v1/instances/{id}/previews/{preview}` | 关闭预览并释放接管 |

POST 请求使用 JSON，并携带 16–200 字节的 `Idempotency-Key`；删除实例也需要该键。创建、取帧和关闭预览使用同一个页面随机 UUID 作为 `X-Preview-Token`；接管 WebSocket 通过首条文本消息发送该令牌。详见[预览与接管协议](docs/wechat-launch.zh-CN.md#人工接管)。

## 开发

仓库通过 [`.tool-versions`](.tool-versions) 固定 Go 和 Node.js 版本。任选以下一种版本管理器，按链接中的说明完成安装和 Shell 配置后，在仓库根目录执行对应命令。

**[mise](https://mise.jdx.dev/getting-started.html)**

```sh
mise install
mise current
```

**[asdf](https://asdf-vm.com/guide/getting-started.html)**（已安装的插件可跳过对应的添加命令）

```sh
asdf plugin add golang https://github.com/asdf-community/asdf-golang.git
asdf plugin add nodejs https://github.com/asdf-vm/asdf-nodejs.git
asdf install
asdf current
```

`.tool-versions` 更新后，重新运行 `mise install` 或 `asdf install` 即可。

安装 GNU Make 后，在仓库根目录用 `make` 编译控制中心，`make run` 从源码启动，`make check` 运行静态检查，`make test` 运行测试。

运行 `make build-server-image` 可单独构建控制中心镜像。按上方 Docker Compose 部署说明准备好配置、凭据和数据目录后，运行 `make docker-up` 即可在后台启动控制中心。Compose 会复用已有镜像，镜像缺失时自动构建。

[Go 工作区](go.work) 包含 Server 和 Worker 两个模块，网页和 noVNC 资源嵌入 Server。开发工具需要 Node.js 22.13+：

```sh
npm ci
npm run check
npm test
npm run test:web
npm run validate
```

`test:web` 使用 Edge，或通过 `CHROME_PATH` 指定浏览器。升级 noVNC 后运行 `npm run build:novnc`。修改 `.mockery.yaml` 中列出的接口后，使用 `make mocks-gen` 或 `go run github.com/vektra/mockery/v2@v2.53.8` 重新生成测试替身。

[架构文档](docs/architecture.md)中包含后续规划；[早期会话契约](packages/contracts/openapi.yaml)与上方的实例 API 是两套接口。

## 许可证

WeBridge 自有代码采用 [MIT 许可证](LICENSE)。第三方代码和随附资源继续遵循各自的许可证，包括 [third_party/](third_party/README.md) 中的项目、bridge 内附的 [GPL-2.0-only 规则](third_party/wmpf-mcp-bridge/third_party/WMPFDebugger-MCP/NOTICE.md)及 [noVNC](apps/server/web/vendor/novnc-LICENSE.txt)。MIT 许可证不授予对 Worker 镜像构建时安装的微信客户端的任何权利。
