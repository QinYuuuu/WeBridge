# 小程序调试与 MCP

新建的 Worker 容器默认同时运行 [WMPFDebugger](../third_party/WMPFDebugger) 和 [wmpf-mcp-bridge](../third_party/wmpf-mcp-bridge)。调试器通过 Frida 接入容器内的 `WeChatAppEx`，把小程序运行时暴露为 CDP；bridge 再把 CDP 包装成本机 MCP 服务，供 Codex / Claude 等 Agent 使用。

调试能力始终启用，无需额外开关。旧的容器没有额外的能力和端口，停止再启动也不会补上；需要删除实例后重新创建。

## 配置

在启动 Server 的终端设置环境变量，然后启动控制中心：

```powershell
$env:WEBRIDGE_API_KEY = [guid]::NewGuid().ToString("N")
$env:MCP_TOKEN = [guid]::NewGuid().ToString("N")
go run ./apps/server
```

平台使用 `runtime = "wslc"` 或 `runtime = "docker"`，`WEBRIDGE_API_KEY` 和 `MCP_TOKEN` 需要同时设置。Worker 直接读取容器环境变量，不读取配置文件。重新构建 Worker 镜像并新建实例。镜像需要 `webridge.worker.environment=1` 和 `webridge.wmpf.port` 标签；旧镜像会返回 `IMAGE_UNAVAILABLE` 或 `WMPF_IMAGE_UNAVAILABLE`。

## 构建时无法下载 Frida

如果 `prebuild-install` 报 `ECONNRESET`，而宿主机能访问 GitHub，可在仓库根目录用 PowerShell 下载 [Frida 官方发布包](https://github.com/frida/frida/releases/tag/17.18.0)。下面的版本对应当前 `third_party/WMPFDebugger/yarn.lock`，升级 Frida 时请同步核对文件名和官方 SHA-256。

```powershell
$name = 'frida-v17.18.0-napi-v8-linux-x64.tar.gz'
$file = "apps/worker/prebuilds/$name"
Invoke-WebRequest "https://github.com/frida/frida/releases/download/17.18.0/$name" -OutFile "$file.tmp" -ErrorAction Stop
if ((Get-FileHash "$file.tmp" -Algorithm SHA256).Hash -ne '18f95da27b7ab90ad68801b5eaeab8879a4452e0e6879f5ef3f4da79b1041aab') {
    throw 'Frida 文件校验失败'
}
Move-Item -LiteralPath "$file.tmp" -Destination $file -Force
```

重新构建 Worker 时，安装器会优先读取本地压缩包，无需解压。没有匹配的文件时，安装器会在线下载，失败后再尝试源码编译。源码编译仍需联网获取 Frida 工具链。

## 平台 MCP

一个 Agent 只需配置一个 Streamable HTTP 地址 `http://127.0.0.1:3780/mcp`。端口随 Server 的 `port` 配置变化。已有支持 MCP 的 Worker 可以直接使用，无需重建。

平台入口随 Server 自动启用，仅接受本机连接。Agent 无需配置密钥。Server 仍使用各实例保存的 `WEBRIDGE_API_KEY` 和 `MCP_TOKEN` 连接 Worker。在 Codex 中运行以下命令即可添加平台。

```powershell
codex mcp add webridge --url http://127.0.0.1:3780/mcp
```

平台保留以下管理工具，并从运行中的 Worker 动态获取全部 bridge 工具。bridge 工具保持原名、原参数定义和原返回内容，只增加必填的 `instance_id`。任何能访问本机平台入口的程序都能调用这些工具，请勿将控制中心转发到外部网络。

| 工具 | 参数 | 返回或行为 |
|---|---|---|
| `list_instances` | `{}` | 列出实例 ID、名称、运行状态和运行代次 |
| `get_instance` | `instance_id` | 查询实时登录状态和 bridge 端口是否已发布 |
| `wmpf_status` | `instance_id` | 调用对应 Worker 的 `status` 工具，返回实例 ID、运行代次、CDP 连接和 appservice 选择状态 |
| `list_miniapps` | `instance_id` | 列出当前实例打开的小程序页面，包含 `app_id`、标题、就绪状态和是否为默认目标 |
| `select_miniapp` | `instance_id`、`app_id` | 将已就绪的小程序固定为该实例默认目标，传 JSON `null` 恢复自动选择 |
| Worker 原有工具，如 `wmpf_start`、`runtime_eval_appservice`、`get_all_requests` | 原参数 + `instance_id` | 去掉用于路由的 `instance_id`，把其余参数转发给指定 Worker，原样返回工具结果 |

可以直接告诉 Agent “列出 WeBridge 实例，按实例名称汇总 A 和 B 的登录状态和 CDP 连接状态。”

调用 `tools/call` 时，将示例中的 `inst_123` 替换为 `list_instances` 返回的实例 ID。

```json
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wmpf_status","arguments":{"instance_id":"inst_123"}}}
```

打开小程序并等到 `appservice_state=READY` 后，可以直接使用 `expression` 参数。下面第一条调用仅在需要启用请求 hook 和快照时使用。

```json
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"wmpf_start","arguments":{"instance_id":"inst_123"}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"runtime_eval_appservice","arguments":{"instance_id":"inst_123","expression":"getCurrentPages().map(p => p.route)"}}}
```

平台用 `instance_id` 查找运行中实例的当前端口和凭据，与目标 bridge 建立独立的 MCP 会话，转发原工具调用后关闭会话。每次调用独立选址，可并行操作多个实例。实例重启后沿用原 ID 即可再次调用。原参数的默认值和校验仍由 bridge 处理；文本、图片、结构化结果和工具错误直接返回给 Agent。

`tools/list` 合并当前可连接的运行中 Worker 的完整工具列表，自动读取上游所有分页；同名工具只列一次，参数定义取实例 ID 排序后的首个可连接 Worker。没有运行中的 Worker 时只显示三个管理工具，启动实例或更新 bridge 后，让客户端刷新工具列表（必要时重连）。调用本身不依赖之前的工具发现结果。

Worker 启动 bridge 时设置 `WMPF_AUTO_CDP_URL=ws://127.0.0.1:62000`。即使没有 MCP 客户端，bridge 也会等待调试器和小程序，自动选择 AppService。自动选择不会启用网络抓取、注入请求 hook 或生成快照。独立运行 bridge 时，未设置该变量会保留手动连接方式。

`wmpf_status` 返回 `appservice_state`，直连工具 `status` 中对应 `appserviceState`。两者都保留原有连接和选择字段。

| 状态 | 含义 |
| --- | --- |
| `DISCONNECTED` | 调试器未启动或连接已断开，Worker 会自动重连 |
| `CONNECTING` | 正在连接调试器 |
| `WAITING_MINIAPP` | 已连接调试器，等待打开小程序或等待运行时就绪，此时 `cdp_connected=true`、`appservice_selected=false` 属于正常情况 |
| `SELECTING` | 正在各调试目标中查找可用的 AppService |
| `READY` | 已选中 AppService，停止自动探测 |

上下文销毁后，bridge 会清除失效的选择并重新查找。小程序关闭导致 CDP 断开时会重新连接，等待下一次打开。旧版 Worker 没有状态字段，需要在页面打开后手动调用 `wmpf_start`。更新时请重启新版控制中心，重新构建 Worker 镜像并创建新实例，已有容器会继续使用原镜像。

## 同一微信实例打开多个小程序

先调用 `list_miniapps`，从 `items` 里选取状态为 `READY` 的 `app_id`。多个小程序可能有相同的 `contextId`，bridge 会同时使用各自的 CDP 会话定位上下文。列表只包含能从 `servicewechat.com` 的 `page-frame.html` 地址识别 AppID 的页面。

并发操作时推荐每次直接传入 `app_id`。例如只查询指定小程序的路由，可以使用以下 MCP 调用，将示例 ID 替换为实际值。

```json
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"miniapp_get_routes","arguments":{"instance_id":"inst_123","app_id":"wx1234567890abcdef"}}}
```

单次指定不会改变默认目标。要让省略 `app_id` 的后续调用固定使用同一小程序，可调用 `select_miniapp`。这个选择由同一 Worker 的所有 MCP 客户端共享。关闭固定的小程序后，bridge 等待相同 AppID 重新打开，期间可显式指定其他 AppID。切换失败保留原选择。用 `wmpf_status` 查看当前选中的 `selected_app_id` 和固定的 `pinned_app_id`，没有相应值时字段可省略。

```json
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"select_miniapp","arguments":{"instance_id":"inst_123","app_id":"wx1234567890abcdef"}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"select_miniapp","arguments":{"instance_id":"inst_123","app_id":null}}}
```

`wmpf_start`、`runtime_eval_appservice`、`runtime_eval`、`miniapp_*`、请求和控制台查询等工具支持可选的 `app_id`，完整参数以 `tools/list` 为准。请求记录、控制台事件和路由遍历进度按会话区分。需要请求 hook 时，在目标小程序上分别启用。切换默认目标不会迁移 hook，运行时重建后需重新启用。原始 `cdp_call` 和 `cdp_call_target` 继续使用显式会话或目标 ID。

## 直连单个 Worker

新建实例并启动后，用详情接口取得 MCP 地址：

```powershell
Invoke-RestMethod http://127.0.0.1:3780/v1/instances/<instance_id> | Select-Object -ExpandProperty wmpf
```

响应中的 `mcp_url` 形如：

```text
http://127.0.0.1:61234/mcp?token=<实例的MCP_TOKEN>
```

MCP 必须携带 token。平台根据容器端口映射和实例保存的 token 返回连接地址；容器停止后不可连接，重新创建实例后应重新获取地址。Worker HTTP API 使用实例保存的 `WEBRIDGE_API_KEY`。

创建实例时，平台把传给容器的环境变量保存到数据库的 `instances.environment`，包括 `WEBRIDGE_API_KEY`、`MCP_TOKEN`、`MCP_HOST`、`MCP_PORT`、`NODE_ENV`。后续启动或容器缺失时重新创建，都使用这份记录。修改 Server 的环境变量并重启，只影响新建实例；已有实例保留原凭据。Server 的 Worker 请求和 MCP 地址都使用实例保存的值。旧实例缺少凭据记录时需要重新创建。环境变量不直接出现在实例列表或详情 JSON 中；详情里的 `mcp_url` 含 token。数据库和完整连接地址应按凭据保管。

### 单实例使用流程

1. 启动实例，在「详情与登录」里扫码登录。
2. 登录后打开一个小程序或微信内置浏览器页面。调试器需要页面加载后才能建立 CDP 会话。
3. 把 `mcp_url` 配入 Agent：

```toml
[mcp_servers.wmpf]
enabled = true
url = "http://127.0.0.1:61234/mcp?token=<实例的MCP_TOKEN>"
startup_timeout_sec = 20
tool_timeout_sec = 60
```

4. 登录微信并打开小程序，调用 `status` 查看 `appserviceState`。状态为 `READY` 即可使用。若需要被动请求 hook，调用 `wmpf_start`。

一个实例对应一个 MCP 地址。bridge 通过一条 CDP 连接管理多个小程序会话。多个 MCP 客户端可访问同一实例的所有小程序，`app_id` 只用于选择目标。需要账号或权限隔离时请使用不同实例。

## 容器内的进程与权限

调试容器仍以非特权用户运行微信，额外的权限只给调试器：

- 容器以 root 启动 `webridge-wmpf-boot`，它把 `CAP_SYS_PTRACE` 放进调试器 supervisor 的 ambient 集合，然后立即 `setpriv` 降到 UID 10001；最终 pid 1 是 `tini`。
- 调试器以 UID 10001 运行，有效能力只有 `CAP_SYS_PTRACE`，仍带 `no_new_privs`。微信、Worker 和 `WeChatAppEx` 的能力集保持为空。
- 容器的 bounding set 增加 `SYS_PTRACE`、`SETUID`、`SETGID`；非 root 进程无法使用它们，`SETUID/SETGID` 只用于启动脚本降权。
- 调试器的 `9421`（私有调试协议）和 `62000`（CDP）只监听容器内部；只有 MCP 的 `43827` 通过 `wslc` 或 `docker` 发布到宿主机的 `127.0.0.1` 随机端口。
- Worker 读取 `WEBRIDGE_API_KEY` 环境变量；bridge 继承 `MCP_TOKEN`。启动环境由平台随实例保存。boot 脚本只负责启动调试器 supervisor 和降权，不读取或写入凭据文件。

修改 Server 的环境变量不会更改已有实例的凭据。需要轮换某个实例的凭据时，应使用新凭据创建新实例。

WMPFDebugger 是 GPLv2，bridge 是 MIT。构建镜像会把对应许可证放到 `/usr/share/doc/wmpfdebugger/` 和 `/usr/share/doc/wmpf-mcp/`。分发镜像时按 GPLv2 提供源码获取方式，来源提交记录见 [third_party/README.md](../third_party/README.md)。

仓库不再随附 `WMPFDebugger/src/third-party/`。构建器从 `codeload.github.com` 下载上游 [evi0s/WMPFDebugger](https://github.com/evi0s/WMPFDebugger) 的固定提交源码包，校验 SHA-256 后仅解压该目录。[上游声明](../third_party/WMPFDebugger/README.zh.md#免责声明)这四个文件的版权归腾讯所有。调试器可执行文件仍包含这些模块，发布镜像前请单独确认其分发授权。

## 版本绑定

`Dockerfile` 从官方地址安装当前的 Linux x86_64 微信安装包，不再固定或校验安装包哈希、微信版本、架构字段和 WMPF 版本。已有的 `third_party/WMPFDebugger/frida/config/linux/addresses.26281.json` 对应 WMPF `2.5.6.26281`（WeChat 4.1.13.29）；上游更新后，小程序调试仍依赖与新版本匹配的调试器配置。

重新构建安装新版后，应验证登录状态识别、预览、接管和小程序调试。没有对应调试器配置时，小程序调试不可用。

## 故障排查

需要查看 CDP 命令收发时，在前端「创建实例」弹窗中勾选「开启调试日志」。默认不勾选，每个实例单独设置，后续启动沿用；列表会标记「调试日志已开启」。创建接口支持布尔字段 `wmpf_debug_main`，例如 `{"name":"调试实例","wmpf_debug_main":true}`，省略时关闭。

平台将选择保存到实例环境变量 `WMPF_DEBUG_MAIN`，Worker 在启用时为调试器追加 `--debug-main`，日志包含发出的协议消息和收到的解码内容。该选项由创建请求决定，不从 Server 配置或环境变量读取。首次使用需构建支持此开关的 Worker 镜像，之后创建不同设置的实例无需重建镜像。调试日志可能包含业务数据和凭据，仅在排查时勾选。

调试器日志在容器日志里，看到 `[frida] script loaded, WMPF version: 26281` 才算 attach 成功。也可以用 Worker 的状态接口：

```powershell
$base = 'http://127.0.0.1:<Worker 端口>'
Invoke-RestMethod "$base/v1/wmpf/status" -Authentication Bearer -Token (Read-Host 'Worker API Key' -AsSecureString) -AllowUnencryptedAuthentication
```

返回 `appex_pid`、`debugger_pid`、`attached`、`cdp_ready`、`mcp_ready`。常见原因：

| 现象 | 处理 |
| --- | --- |
| `attached=false`、`debugger_pid=0` | 镜像没有调试器或启动脚本；重新构建镜像，确认 `webridge.wmpf` 标签 |
| `attached=false`、日志有 `version config not found` | WMPF 版本与 `addresses.<version>.json` 不匹配 |
| `cdp_ready=false` | CDP 端口还未监听，检查微信登录状态、WeChatAppEx 进程及调试器日志 |
| `mcp_ready=false` | bridge 启动失败；检查容器日志里的 Node/MCP 报错 |
| `cdp_connected=true`，但一直找不到 AppService | `page-frame.html` 的默认上下文可能只有外层文档。bridge 会优先检查该页面的所有执行上下文，未找到时会刷新该会话的 Runtime 订阅（每 15 秒最多一次），再尝试其他目标。可用 `wmpf_status` 和 `miniapp_get_routes` 验证恢复情况 |
| 详情里没有 `wmpf` | 实例是未包含调试能力的旧容器；删除后重新创建 |

## 安全边界

- 调试实例的 MCP 入口等同于小程序内任意 JS 执行，并可通过 bridge 的本地文件工具读取容器内 UID 10001 可读的文件（包括微信数据目录）。只用于已授权的小程序和自己控制的实例。
- 直连 Worker 的 MCP 接口需要实例 token，缺少或错误时返回 401。平台 `/mcp` 无需密钥。两种入口都只供本机使用。
- 同一时间只建议一个操作者接管一个实例；bridge 的 `patch_vuex_state`、路由遍历、云函数调用等主动操作默认 `dryRun=true`，确认后才执行。
