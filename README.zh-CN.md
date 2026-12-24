# WeBridge · Go 控制中心

[English](README.md) | **简体中文**

WeBridge 自有代码采用 [MIT 许可证](LICENSE)。第三方代码和随附资源继续遵循各自的许可证，包括 [third_party/](third_party/README.md) 中的项目、bridge 内附的 [GPL-2.0-only 规则](third_party/wmpf-mcp-bridge/third_party/WMPFDebugger-MCP/NOTICE.md)及 [noVNC](apps/server/web/vendor/novnc-LICENSE.txt)。MIT 许可证不授予对 Worker 镜像构建时安装的微信客户端的任何权利。

用浏览器管理实例，用手机微信扫码登录，按需接管实例的虚拟桌面。[Worker 镜像](apps/worker/Dockerfile)包含 Linux 微信和运行依赖。每个容器以普通用户在私有 Xvfb 显示中运行微信。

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

## 启动

使用 [go.work](go.work) 指定的 Go 工具链和 [WSL 自带的 `wslc.exe`](https://learn.microsoft.com/zh-cn/windows/wsl/wsl-container)。也可使用本机 Docker Engine / Docker Desktop（Linux 容器模式，需安装 Docker CLI 和 Buildx），在 `config.toml` 顶层设置 `runtime = "docker"`。Windows 默认使用 WSLC，其他平台默认使用 Docker。首次配置时，将 [config.example.toml](config.example.toml) 复制为 `config.toml`，在文件顶层为 `WEBRIDGE_API_KEY` 和 `MCP_TOKEN` 分别填写独立的随机值。两项均为必填项，非空的同名环境变量优先。若只想在当前 PowerShell 会话中设置凭据，可在仓库根目录运行以下命令。

```powershell
$env:WEBRIDGE_API_KEY = [guid]::NewGuid().ToString("N")
$env:MCP_TOKEN = [guid]::NewGuid().ToString("N")
go run ./apps/server
```

打开[实例管理页](http://127.0.0.1:3780)，点击 **构建 Worker 镜像**，再点击 **开始构建**。可以关闭弹窗，稍后点击 **查看构建进度** 查看日志。已有带端口标签的 `webridge/wechat:local` 镜像时可直接启动实例。

每次构建都需要联网，无需预先制作微信镜像。Server 准备源码构建上下文，调用选定的容器后端；Dockerfile 在 Go 1.26.12 构建阶段下载模块并编译 Linux amd64 Worker，在 Node 构建阶段编译调试器和 MCP bridge。最终镜像基于 Debian Bookworm slim，安装系统依赖和微信，再复制构建产物，生成 `webridge/wechat:local`。构建禁用缓存，最终镜像不包含 Go 工具链。构建 Worker 镜像不需要本机 Go；使用上面的 `go run` 启动 Server 仍需要本机 Go。使用已编译的 Server 程序时，也需从保留构建源码的仓库根目录启动。详见[构建环境要求](docs/wechat-launch.zh-CN.md#准备本地运行环境)。

**一个 Agent 操作多个实例**。本机客户端直接连接 `http://127.0.0.1:3780/mcp`，无需配置平台密钥。用 `list_instances` 获取实例 ID，在 bridge 工具的原参数中增加 `instance_id` 即可调用。平台动态发现全部 Worker 工具，保留原名、参数定义和返回内容，并自动建立和释放 MCP 会话。详见[平台 MCP](docs/wmpf-debugger.zh-CN.md#平台-mcp)。

支持 `mcpServers` 格式的客户端，可将以下内容添加到 MCP 配置文件（如 `.mcp.json`）：

```json
{
  "mcpServers": {
    "wmpf-mcp": {
      "type": "http",
      "url": "http://127.0.0.1:3780/mcp"
    }
  }
}
```

控制中心仅监听本机回环地址，**管理页面、REST 接口和平台 MCP 均无用户鉴权**。能访问控制中心端口的程序都可以管理全部实例和重新构建本地镜像，请勿对外转发。

服务启动时读取当前工作目录的 `config.toml`，文件不存在时，凭据须通过环境变量提供，其他设置使用默认值。可参考 [config.example.toml](config.example.toml) 在文件开头设置 `port`（默认 `3780`）、`runtime` 和 `db_path`。修改后重启服务。原有的 `PORT` 环境变量及 `-runtime`、`-db` 参数已停用。

- 新实例默认停止。Worker HTTP 健康检查确认私有显示可用且微信主进程运行后，实例进入 `RUNNING`。打开「详情与登录」后，页面约每 5 秒查询一次登录状态，无需开启预览。Worker 识别到微信主窗口时显示「已登录」，识别到登录窗口时显示「未登录」，无法判断时显示「未确认」。
- **停止实例**会关闭预览和接管，执行 `wslc stop` 或 `docker stop`，保留容器和微信数据。再次启动使用对应后端的 `start`，沿用容器创建时的镜像、环境变量和端口映射。微信是否要求重新登录由客户端决定。退出控制中心不会停止容器。
- **删除实例**会关闭预览和接管，清理容器及其中的微信数据，并从列表中移除实例。原 ID 无法再次启动。清理失败时实例仍可见，可排除故障后重试。SQLite 保留标记为已删除的实例记录和操作历史。
- `db_path` 留空时，WSLC 使用 `.webridge/instances-wslc.db`，Docker 使用 `.webridge/instances-docker.db`。每套数据使用一个控制中心进程。启动时会核对实例记录和容器身份，恢复未完成的启动、停止和删除请求。

Docker 使用启动 Server 的终端中选定的 context / daemon，必须能从本机访问其发布到 `127.0.0.1` 的端口，不支持远程 Docker 主机。镜像构建固定使用 `linux/amd64` 并加载到当前 daemon。切换 WSLC 和 Docker 后需要分别构建镜像，两者不共享镜像和实例。Server 仍在宿主机运行。

## 从浏览器扫码

1. 创建并启动实例，选择「详情与登录」。检查微信进程及窗口状态。
2. 点击「开启预览」。用手机微信扫描窗口中的登录码，在手机上核对设备并确认。登录后画面可能显示聊天内容。
3. 等待微信主窗口出现，手动核对账号。预览按实际位置和前后顺序显示微信弹窗，以及能核实归属的小程序和内置浏览器窗口。勾选仅在本次预览中有效，不会更改服务端登录状态或授权。
4. 如需点击弹窗、刷新二维码或操作小程序，点击「接管操作」。画面会切换到实例的完整虚拟桌面，鼠标和键盘操作直接生效。支持全屏，同一实例同时只允许一个页面接管。
5. 点击「退出接管」恢复只读预览。关闭预览或详情也会释放接管，微信继续运行。单次预览含接管总计最长 10 分钟，未接管时连续 90 秒无请求会失效。

**点击小程序或网页链接没有反应时**，旧容器可能无法启动微信的网页运行时。更新并重启控制中心后，新建实例再登录验证。已有当前版本的 Worker 镜像时无需重新构建。停止再启动旧实例会保留原容器参数，也会保留微信数据。

**Worker 默认包含小程序调试能力**。在 `config.toml` 或 Server 环境变量中设置 `WEBRIDGE_API_KEY` 和独立的随机 `MCP_TOKEN`，重启控制中心、重新构建 Worker 镜像并新建实例。容器会同时运行 WMPFDebugger 和回环 MCP bridge，详情接口返回带 token 的 `wmpf.mcp_url`，供 Codex / Claude 连接。平台传给容器的环境变量随实例保存，后续启动沿用。旧实例需要重新创建才能补上端口、能力和 token。详见[小程序调试与 MCP](docs/wmpf-debugger.zh-CN.md)。

识别到登录码只说明画面中存在对应二维码。扫码、过期、手机确认及账号身份以微信为准。旧镜像缺少 TigerVNC 时接管会失败，仍可使用原来的只读预览。更新控制中心和镜像后，请创建新实例使用新镜像。重新启动旧容器会保留原镜像。

## Worker HTTP

控制中心从 `config.toml` 或环境变量读取 `WEBRIDGE_API_KEY` 和 `MCP_TOKEN`，创建实例时将它们保存到数据库，再传入容器。Worker 不再读取或挂载配置文件。容器内的 `23100` 端口映射到 `127.0.0.1` 的随机端口。修改 Server 的凭据并重启，只影响之后创建的实例；已有实例继续沿用保存的凭据，Server 查询状态、预览和接管操作也使用该实例保存的 API key。

[Server 客户端](apps/server/builder/worker/client.go)通过选定的容器后端自动查找当前容器的回环端口。查询运行中实例的详情时，控制中心使用 `Authorization: Bearer <API_KEY>` 获取实时微信状态。成功时响应包含 `wechat`，失败时包含 `worker_error`，不改变实例启停结果。未配置密钥时跳过查询并禁用预览。实例列表不逐个请求 Worker。详见[调用示例和返回码](docs/wechat-launch.zh-CN.md#worker-http)。

## 接口

| 请求 | 行为 |
| --- | --- |
| `POST /v1/worker-image/build` | 支持 WSLC 和 Docker。提交 `{}` 启动构建，已有构建进行时复用该任务。返回 202 和构建状态、日志 |
| `GET /v1/worker-image/build` | 返回最近一次构建状态和最后 16 KiB 日志。启动下一次构建或重启服务时清空 |
| `POST /v1/instances` | 提交 `{"name":"测试实例","wmpf_debug_main":false}` 或 `{}`，返回 201 和实例信息。名称最长 64 个字符，调试日志默认关闭，可在创建弹窗勾选开启，后续启动沿用 |
| `GET /v1/instances` | 返回 `runtime` 和 `items` |
| `GET /v1/instances/{id}` | 返回期望状态、实际状态、运行代次、最近错误和可用的微信状态 |
| `POST /v1/instances/{id}/start`、`POST /v1/instances/{id}/stop` | 提交 `{}`，返回 202、操作记录和查询地址 `Location` |
| `DELETE /v1/instances/{id}` | 携带 16–200 字节的 `Idempotency-Key`，无需请求体。返回 202 和操作查询地址 `Location`。成功后查询实例返回 404，使用相同键重复删除仍返回原操作 |
| `GET /v1/operations/{id}` | 查询 `QUEUED`、`RUNNING`、`SUCCEEDED`、`FAILED` 或 `UNKNOWN_EFFECT` |
| `POST /v1/instances/{id}/previews` | 提交 `{}`，返回 201、`preview_id`、`session_generation` 和 `expires_at` |
| `GET /v1/instances/{id}/previews/{preview_id}/frame` | 返回不可缓存的 PNG，识别到登录码时附带 `X-WeBridge-Login-QR: visible` |
| `GET /v1/instances/{id}/previews/{preview_id}/control` | 同源 WebSocket。首条文本消息发送该页面的预览令牌，随后以二进制转发 RFB |
| `DELETE /v1/instances/{id}/previews/{preview_id}` | 释放接管并关闭该预览，返回 204 |

创建、取帧和关闭预览必须带同一页面随机生成的 UUID 请求头 `X-Preview-Token`，只接受本机访问。该令牌仅隔离预览会话，能访问控制中心的程序仍可以自行创建预览并接管微信。请勿转发控制中心端口。

POST 需要 `Content-Type: application/json` 和 16–200 字节的 `Idempotency-Key`。同一实例同一动作使用同一个键可查询原操作。创建时重复使用同一键但更改名称或调试日志选项，或在已有操作执行时提交新操作，返回 409。结果不确定时先查看实例状态。

## 开发

根目录的 [Go 工作区](go.work) 包含 [Server](apps/server/go.mod) 和 [Worker](apps/worker/go.mod) 两个独立模块。可在仓库根目录运行下方命令，也可进入任一模块运行 `go test ./...`。修改 Worker 后，重新构建镜像，再启动新实例。运行中的容器继续使用原镜像。

[路由](apps/server/api/router/) → [HTTP 处理](apps/server/api/handler/) → [业务组件](apps/server/component/) → [数据库](apps/server/builder/store/database/) 和 [容器接口](apps/server/builder/container/)。[Web](apps/server/web/) 和 noVNC 资源编译进 Go 程序。升级 noVNC 后，在仓库根目录运行 `npm ci` 和 `npm run build:novnc` 重新生成 `apps/server/web/vendor/` 中的脚本和许可文件。新增后端需实现 `container.Runtime` 的 `Inspect`、`Start`、`Stop` 和 `Remove`。

```sh
go test ./apps/server/... ./apps/worker/...
go vet ./apps/server/... ./apps/worker/...
# 修改 .mockery.yaml 中列出的接口后，在仓库根目录重新生成测试替身
go run github.com/vektra/mockery/v2@v2.53.8
```

测试替身生成在 [apps/server/_mocks](apps/server/_mocks/)。Handler 单测使用 Component 替身，Component 单测只使用 Builder 层的容器、Store 和 Worker Client 替身。涉及真实 SQLite 和 WSLC 的跨层验证放在 [apps/server/tests/integration](apps/server/tests/integration/)，WSLC 需要[显式开启](docs/wechat-launch.zh-CN.md#从控制中心查询)。

Node.js 22.13+ 仅用于开发工具。运行 `npm ci` 后，`npm run check` 检查类型和 Go 代码，`npm test` 运行 Go 测试和历史会话回归，`npm run test:web` 使用 Edge 或 `CHROME_PATH` 指定的浏览器验证控制台，`npm run validate` 校验[早期会话契约](packages/contracts/openapi.yaml)。这些会话路由只存在于测试中。后续计划见[架构设计](docs/architecture.md)。
