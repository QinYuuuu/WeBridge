# 微信 Worker 启动与验收

[Go 控制中心](../README.zh-CN.md)准备源码构建上下文，通过 WSLC 或 Docker 在[多阶段 Dockerfile](../apps/worker/Dockerfile) 中编译 Worker、调试器和 MCP bridge，再打包本地镜像。容器通过 `xvfb-run` 和 `dbus-run-session` 启动 Worker，由 Worker 启动微信。微信主进程退出后 Worker 也会退出。

## 准备本地运行环境

安装 WSLC 或本机 Docker Engine / Docker Desktop（Linux 容器模式，需安装 Docker CLI 和 Buildx）。如果使用 `go run` 启动或自行编译 Server，还需要安装 [go.work](../go.work) 指定的 Go 工具链；已有编译好的 Server 程序时，构建 Worker 镜像不依赖宿主机 Go。两种方式都需从仓库根目录启动，并保留 `apps/worker/`、`third_party/` 中的构建源码。

Worker 在 `golang:1.26.12-bookworm` 阶段下载模块并编译，最终镜像只复制 Worker 可执行文件，不包含 Go 工具链。宿主机 Go 模块缓存和 `go env -w` 设置不会自动传入构建阶段，需保证容器构建环境能访问 Go 模块代理、npm/Yarn 包源、Debian 软件源和微信下载地址。无需提前构建或导入微信镜像。

WSLC 和 Docker 共用一份 [Dockerfile](../apps/worker/Dockerfile)。`base` 阶段组装 Debian 运行依赖、微信、WMPFDebugger 和 MCP bridge。`runtime` 继承 `base`，加入启动脚本、Go Worker 和健康检查。控制中心只为最终镜像设置 `webridge/wechat:local` 标签，基础层由构建器缓存。

默认构建使用 `--target runtime`，只改 Worker 时可复用基础层。缓存被清理、相关输入或上游镜像发生变化时，构建器会重建受影响的层。微信官方下载地址不带版本号，缓存命中时不会检查新版。点击 **更新基础镜像** 会追加 `--pull --no-cache`，重新下载微信并完整构建 Worker 镜像。小程序调试仍需与新版微信匹配的配置，详见[版本绑定](wmpf-debugger.zh-CN.md#版本绑定)。

### 基础镜像源

默认使用 `debian:bookworm-slim`、`golang` 和 `node` 等短镜像名，由当前构建器按自己的 Docker Hub 配置拉取。控制中心默认不会切换到其他仓库。已有 Docker Hub 加速配置时，通常无需再指定镜像源。

如果在中国大陆访问上游服务较慢，可参考以下示例，在 `config.toml` 的 `[build]` 段只填写需要的选项，然后重启控制中心。

```toml
[build]
image_sources = ["docker.io/library", "docker.m.daocloud.io/library", "docker.1ms.run/library"]
debian_mirrors = ["mirrors.ustc.edu.cn", "mirrors.aliyun.com"]
go_proxy = "https://goproxy.cn|https://proxy.golang.org|direct"
npm_registry = "https://registry.npmmirror.com"
```

- `image_sources` 覆盖基础镜像源列表。只填写可信的仓库前缀，省略协议、凭据和末尾斜杠。`docker.io/library` 对应默认的短镜像名。只有基础镜像拉取失败时，控制中心才按顺序切换到下一个源。每次等待时间从 1 秒起逐次翻倍，最长 8 秒。每个源尝试一次，所有构建阶段一起切换。手动构建时可用 `--build-arg IMAGE_SOURCE=docker.m.daocloud.io/library` 指定单个源。
- `debian_mirrors` 指定在 Debian 官方源之前尝试的 HTTP 镜像，填写主机名或 `主机名:端口`。省略或设为 `[]` 时只使用 `deb.debian.org`。
- `go_proxy` 覆盖 Worker 和 Frida 源码编译阶段的 `GOPROXY`。省略时沿用构建镜像内 Go 工具链的默认设置。构建参数可能出现在日志中，请勿填写凭据。
- `npm_registry` 为 WMPFDebugger 的 Yarn 和 MCP bridge 的 npm 指定同一个 HTTP(S) 镜像地址。可带端口和路径，不能包含凭据、查询参数或片段。省略或留空时沿用原始源。构建时优先使用缓存，只在容器内临时替换锁文件中的 npm 和 Yarn 官方源地址，保留版本及完整性校验。镜像请求失败时会恢复原始源重试一次。此设置不影响 GitHub 下载或 Worker 运行时代理。
- Worker 始终[从源码编译 Frida](wmpf-debugger.zh-CN.md#从源码编译-frida)。`frida_source` 指定源码包镜像，留空或省略时使用 `https://codeload.github.com/frida`。

### 使用 Docker

采用默认的 `host` 模式时，在 `config.toml` 顶层设置 `runtime = "docker"`，确认 `docker info` 能连接本机 Linux 容器服务，然后从仓库根目录启动 Server。页面上的镜像构建、实例管理、预览、接管和 MCP 使用同一套入口。

Docker 默认使用 `docker build --progress plain --target runtime --platform linux/amd64 --load`，将结果加载到当前 daemon 的镜像存储。参数见 [Docker 构建文档](https://docs.docker.com/reference/cli/docker/buildx/build/)。Worker 构建和运行均固定为 `linux/amd64`。ARM 主机需要额外的 amd64 模拟支持，微信和调试器在模拟环境中的兼容性尚未验证。

`host` 模式下，Docker 使用启动 Server 的终端中选定的 context / daemon。Server 必须能访问 daemon 发布到 `127.0.0.1` 的端口，不支持远程 Docker 主机。Server 仍在宿主机运行。Docker 与 WSLC 的镜像存储独立；默认数据库分别为 `.webridge/instances-docker.db` 和 `.webridge/instances-wslc.db`，切换运行时后需要分别构建镜像。自定义 `db_path` 时也应为不同运行时和 daemon 使用不同数据库。

使用 [Docker Compose](../compose.yaml) 部署 `internal` 模式时，按 [README](../README.zh-CN.md) 设置凭据并启动控制中心。控制中心和 Worker 使用 Docker 内网通信。启动实例后，用 `docker port webridge-<实例 ID>` 检查 Worker，预期没有输出。用 `docker compose ps` 检查控制中心，预期只有宿主机回环地址上的控制中心端口。通过网页验证预览、接管和实例重启。

## Worker HTTP

在启动 Server 的终端设置两个独立的随机环境变量 `WEBRIDGE_API_KEY` 和 `MCP_TOKEN`。平台创建实例时保存这些变量，选定的容器后端启动容器时传入保存值；Worker 直接读取环境变量，不再挂载配置文件。

```powershell
$env:WEBRIDGE_API_KEY = [guid]::NewGuid().ToString("N")
$env:MCP_TOKEN = [guid]::NewGuid().ToString("N")
go run ./apps/server
```

打开控制台的 **构建 Worker 镜像**，点击 **开始构建**。Server 将 Worker 与第三方源码放入临时构建上下文，再由选定的容器后端完成编译并构建 `webridge/wechat:local`；Go 编译输出与其他阶段一起显示在构建日志中。Dockerfile 将 `WEBRIDGE_WORKER_PORT` 固定为 `23100`，供 Worker 和健康检查使用。在 `host` 模式下配置密钥后，Server 根据镜像标签 `webridge.worker.port` 将容器端口映射到本机随机端口。新容器要求 `webridge.worker.environment=1` 标签，以确认镜像支持从环境变量读取凭据；旧镜像需要重新构建。构建最长运行一小时，关闭页面不影响构建，退出控制中心会中止构建。

从控制台启动实例。日常使用直接打开浏览器预览即可。在 `host` 模式下单独测试 Worker 时，用 `wslc container ls` 或 `docker container ls` 查看端口映射，将示例端口换成本机端口，在 PowerShell 7 的提示中输入该实例创建时使用的 API key。

```powershell
$base = 'http://127.0.0.1:62151'
$token = Read-Host 'Worker API Key' -AsSecureString
Invoke-RestMethod "$base/health"
Invoke-RestMethod "$base/v1/wechat/status" -Authentication Bearer -Token $token -AllowUnencryptedAuthentication
$frame = Invoke-WebRequest "$base/v1/wechat/frame" -Authentication Bearer -Token $token -AllowUnencryptedAuthentication
$frame.RawContentLength
```

| 请求 | 行为 |
| --- | --- |
| `GET /health` | 免鉴权。X11 可连接且微信主进程存在时返回 200，否则返回 503 |
| `GET /v1/wechat/status` | 返回 `display_ready`、`process_running`、`window_ready`、`login_state`。有可预览窗口时附带合成画面尺寸 `window.width` 和 `window.height` |
| `GET /v1/wechat/frame` | 按需返回 `image/png`。没有可预览窗口、窗口切换或采集失败时返回 503，并发采集返回 429 |
| `GET /v1/wechat/control` | 仅供控制中心使用。通过 `Upgrade: webridge-rfb` 升级到 RFB 字节流。已被接管时返回 409 |

三个 `/v1/wechat/` 接口只接受 `Authorization: Bearer <API_KEY>`。密钥缺失、错误或容器未配置密钥时返回 401。普通 HTTP 响应设置 `Cache-Control: no-store`。Worker 通过 X-Resource 核对窗口归属，使用 XComposite 单独采集各窗口，按 X11 的位置和叠放顺序合成一张 PNG。预览范围是这些窗口的外接矩形，窗口之间的空隙透明。弹窗会遮挡下方内容。小程序和内置浏览器的独立窗口还需核实可执行文件路径和与当前微信主进程的父子关系。画面可能包含二维码和聊天内容，请勿记录或保存。此接口仅供本机控制中心和开发验收使用。

查询状态时，[Worker](../apps/worker/login.go) 仅读取微信主进程可见窗口的 X11 属性，无需截图。对当前镜像中的 Linux 微信 4.1.13.29，核对窗口类、标题和尺寸限制后，固定为 292 × 396 的登录窗口对应 `LOGGED_OUT`，最小尺寸为 438 × 425 的可调整主窗口对应 `LOGGED_IN`。窗口切换、多个窗口同时匹配或缺少可识别窗口时返回 `UNKNOWN`。升级微信或调整显示缩放后需重新验证这些属性。该判断只反映客户端界面，无法确认账号身份、手机扫码进度或会话是否仍然有效。

### 从控制中心查询

设置密钥后，使用 `GET /v1/instances/{id}` 查询运行中的实例。控制中心会先核对容器归属、启动标识和当前连接地址。下面是详情响应中新增字段的示例。

```json
{
  "wechat": {
    "display_ready": true,
    "process_running": true,
    "window_ready": true,
    "login_state": "LOGGED_OUT",
    "window": {"width": 292, "height": 396}
  }
}
```

查询失败时保留实例的生命周期状态，另用 `worker_error` 报告 `WORKER_UNAVAILABLE`（核对容器和端口）、`WORKER_UNAUTHORIZED`（核对密钥）、`WORKER_TIMEOUT` 或 `WORKER_INVALID_RESPONSE`。实例停止、正在启停或控制中心未设置密钥时不查询。控制中心不会把密钥或 Worker 端口返回给浏览器。

Windows 下，准备好本地镜像后，运行 `go test -tags wslc -run '^TestWSLCWorker$' -count=1 -v ./apps/server/tests/integration`。测试会重新打开临时 SQLite 文件，验证待执行操作的恢复、微信状态、PNG、停止、原容器重启和删除。测试不会记录画面。

### 人工接管

默认继续轮询窗口 PNG。只有点击「接管操作」的页面才停止轮询并加载内嵌的 noVNC。浏览器向同源控制中心的 `/v1/instances/{id}/previews/{preview_id}/control` 建立 WebSocket，首条文本消息提交预览令牌。控制中心核对来源、实例、运行代次、端口和预览有效期，独占接管后双向转发二进制 RFB 数据。令牌不进 URL。没有平台用户鉴权，任何能连接控制中心的本机程序都可以创建自己的预览和接管。

Worker 按需启动 `X0tigervnc` 共享已有 Xvfb。只监听私有目录内的 Unix 套接字，禁用 VNC TCP 端口和远端调整分辨率。人工接管会显示容器内整个虚拟桌面，可能包含弹窗和其他程序。只读预览不会自动升级。退出接管、关闭预览、停止实例或到期后，Worker 关闭连接并回收 TigerVNC。控制中心会检测失联的浏览器。

### 在浏览器中验证扫码入口

按[扫码步骤](../README.zh-CN.md#从浏览器扫码)打开预览。浏览器只连接控制中心，控制中心对小窗口的 PNG 在内存中识别微信登录码，丢弃解码文本。提示只表示检测到登录码。微信未报告扫码进度、二维码有效期或账号信息，需在手机及预览中确认。采集过程中窗口发生变化时，页面移除旧帧并重试。

`go test -tags "browser,wslc" -run '^TestWSLCPreview$' -count=1 -v ./apps/server/tests/e2e` 使用临时数据库和本机镜像测试桌面、移动端宽度下的详情、扫码画面、接管、返回只读和关闭预览，并在桌面宽度验证全屏和双页面互斥。真实容器测试禁用页面截图。该测试不执行手机确认，登录后的窗口切换和账号核对仍需人工验收。

### 小程序和内置浏览器

两者依赖微信启动的 `WeChatAppEx`。旧容器中，即使主窗口和 HTTP 健康检查正常，网页运行时也可能在创建沙箱时因 `Operation not permitted` 退出。更新并重启控制中心后，新建实例即可应用新的 WSLC 参数。现有容器的参数不会随重启改变。

创建容器时，控制中心先用 `--cap-drop ALL` 移除默认能力，再把 `SYS_ADMIN` 和 `SYS_CHROOT` 加入能力边界集，让本机 WSLC 允许沙箱创建命名空间和执行 chroot。这会放宽容器的系统调用限制。镜像原命令由 UID/GID 10001 经 `setpriv --no-new-privs` 启动，保留 Chromium 沙箱。集成测试检查微信和网页运行时的有效能力集及许可能力集均为空，并检查网页运行时子进程在接管前后仍存在。详见 [Linux no_new_privs 说明](https://docs.kernel.org/userspace-api/no_new_privs.html)。

登录后，在「接管操作」中分别打开一个小程序和一个微信内置浏览器链接，检查弹窗可见且可操作。保持弹窗打开并退出接管，检查只读预览中的位置和遮挡关系。

## Linux 容器的启动顺序

1. **取得实例使用权**。调度器核对 `instance_id`、期望状态和现有容器。已有运行中的容器时复用它。复用相同请求的操作记录，避免并发拉起微信。
2. **准备容器**。按固定镜像启动非特权用户，使用容器内独立的用户目录，不挂载数据卷。确认镜像内微信的真实路径、执行权限和版本。核对中文字体、D-Bus 会话及客户端依赖。浏览器无权指定程序路径、显示号或启动参数。
3. **建立私有显示**。Worker 独立托管 Xvfb，配置 Xauthority、禁用 X11 TCP 监听，并限制授权文件的访问权限。首轮可用 `1280x720x24` 验证渲染。仅为本实例的子进程设置 `DISPLAY` 和 `XAUTHORITY`。用与微信相同的用户限时运行 `xdpyinfo` 验证连接。禁止挂载宿主机桌面套接字或复用宿主机显示。
4. **启动微信**。先按 UID、真实可执行路径、进程创建时间和容器归属检查现有进程。只用受控参数直接启动程序，跟踪实际主进程及其窗口。启动脚本可能派生进程后退出，禁止按包装器的存活状态判断微信是否运行。独立托管显示可以避免包装器退出时误关 Xvfb，参见 [xvfb-run 生命周期说明](https://manpages.debian.org/bookworm/xvfb/xvfb-run.1.en.html)。
5. **报告就绪**。首轮可用 10 秒等待主进程出现，并观察其连续存活 2 秒。分别上报显示可用、进程存活、目标窗口可识别和登录状态。前三项通过后实例才就绪。用户开启预览后另行验证首帧。记录实际耗时，按镜像调整超时。
6. **停止与恢复**。停止发令和采集，回收当前运行代次的客户端、显示及临时授权。停止时保留容器及微信数据，重新启动时更新 Worker 绑定，拒绝旧命令、旧画面和旧目标。删除实例时移除容器及其中的微信数据。

控制中心从 `config.toml` 读取端口、容器后端和数据库路径，忽略旧版 `[wechat.windows]` 和 `[wechat.linux]` 设置。当前容器固定使用私有 Xvfb，禁用 X11 TCP 监听，不挂载宿主机显示。

## 故障与用户反馈

| 观察结果 | Worker 或平台的处理 |
| --- | --- |
| 显示不可访问 | 报告显示或授权失败，停止启动。检查 Xvfb 进程、运行用户和授权文件 |
| 微信启动超时 | 先核对已存在的进程和窗口，再决定能否重新启动。禁止按进程名批量结束程序 |
| 微信已启动但没有可核实归属的可见窗口 | 暂停画面，显示等待状态，禁止改为采集整个桌面 |
| 已保存账号页 | 用户核对账号并点击直接登录后，才允许调用已验证的登录动作。保留手机确认步骤 |
| 已出现主窗口 | 显示观察结果，账号身份仍待核对。禁止据此恢复账号相关任务 |
| Worker 失联 | 暂停操作并核对容器状态。对无法确认结果的写操作保留 `UNKNOWN_EFFECT` |
| 无法确认搜索控件 | 搜索输入保持禁用。只有 AT-SPI 能唯一定位、写入并回读时才验收该能力，不依赖全局快捷键、剪贴板或坐标 |

## 容器验证顺序

- **T29、T33**　在无桌面的宿主机上验证首帧、扫码、手机确认、主窗口切换和停止预览。记录客户端与镜像版本、状态转换时间和失败原因，避免保存二维码或聊天画面。
- **T30、T32**　并发启动同一实例，再停止并启动。验证同时只运行一个容器，重启后容器 ID 和测试文件保持不变，旧绑定失效。最后删除实例，确认容器已移除。
- **T31**　并行运行两个实例，交替打开预览并重启其中一个。验证画面、操作授权和本地数据隔离。
- **T34**　在缺失、只读或存在多个候选搜索控件时验证拒绝输入。容器登录不依赖这项能力。

## Windows 历史实现

以下记录只供适配器开发参考。旧版 Windows 接口和登录页已经从服务移除。

**已保存账号登录**　微信 4.2.1.57 的“进入微信”按钮和内部文字同名。程序只匹配 `mmui::XOutlineButton`，核对唯一性、可见性、可用性和焦点后，向该进程的 `mmui::LoginWindow` 定向发送一次回车按下与释放消息。其他受支持按钮使用 UI Automation Invoke。每次请求只走一条路径，用户决定是否重试。仅有通用 Qt 窗口类名时返回 `UNKNOWN`。

**持续预览**　用户通过 `GET /local/wechat/processes` 选择进程，用当前浏览器会话内的引用请求 `POST /local/wechat/preview/frame`。Windows 子进程核对程序路径、桌面会话、PID 和进程创建时间，再用 PrintWindow 渲染同一进程的唯一可见目标窗口。画面按需传输且禁止缓存。停止登录检测不会结束预览，登录后可能显示聊天内容。微信进程退出后需要重新选择。浏览器共享单个窗口的模式随所选窗口关闭而结束。
