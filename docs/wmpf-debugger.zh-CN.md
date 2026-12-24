# 小程序调试与 MCP

调试模式让新建的 Worker 容器同时运行 [WMPFDebugger](../third_party/WMPFDebugger) 和 [wmpf-mcp-bridge](../third_party/wmpf-mcp-bridge)。调试器通过 Frida 接入容器内的 `WeChatAppEx`，把小程序运行时暴露为 CDP；bridge 再把 CDP 包装成本机 MCP 服务，供 Codex / Claude 等 Agent 使用。

这个能力默认关闭，且只对启用后新建的容器生效。旧的容器没有额外的能力和端口，停止再启动也不会补上；需要删除实例后重新创建。

## 启用

在仓库根目录的 `config.toml` 中指定 Worker 配置路径：

```toml
[worker_config]
path = "./worker-config.toml"
```

复制 [worker-config.example.toml](../worker-config.example.toml) 为 `worker-config.toml`，设置 `WEBRIDGE_API_KEY` 和独立的随机 `MCP_TOKEN`，并打开调试开关：

```toml
wmpf_enabled = true
MCP_TOKEN = "replace-with-a-private-random-token"
```

平台要求 `runtime = "wslc"`，Worker 配置中的 `WEBRIDGE_API_KEY` 非空。相对路径按平台 `config.toml` 所在目录解析，文件只读挂载到 `/etc/webridge/config.toml`，不进入镜像。重启控制中心，然后重新构建 Worker 镜像并新建实例。镜像需要 `webridge.worker.config` 和 `webridge.wmpf.port` 标签；旧镜像会返回 `IMAGE_UNAVAILABLE` 或 `WMPF_IMAGE_UNAVAILABLE`。

新建实例并启动后，用详情接口取得 MCP 地址：

```powershell
Invoke-RestMethod http://127.0.0.1:3780/v1/instances/<instance_id> | Select-Object -ExpandProperty wmpf
```

响应中的 `mcp_url` 形如：

```text
http://127.0.0.1:61234/mcp?token=<实例的MCP_TOKEN>
```

MCP 必须携带 token。平台根据容器端口映射和实例保存的 token 返回连接地址；容器停止后不可连接，重新创建实例后应重新获取地址。Worker HTTP API 仍使用配置文件里的 API key。

创建实例时，平台把传给容器的环境变量保存到数据库的 `instances.environment`，目前包括 `MCP_TOKEN`、`MCP_HOST`、`MCP_PORT`、`NODE_ENV`。后续启动或容器缺失时重新创建，都使用这份记录。修改配置文件中的 `MCP_TOKEN` 并重启平台，只影响新建实例；已有实例保留原 token。旧实例没有环境变量记录，需要重新创建以启用带鉴权的 MCP。环境变量不直接出现在实例列表或详情 JSON 中；详情里的 `mcp_url` 含 token。数据库和完整连接地址应按凭据保管。

## 使用流程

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

4. 让 Agent 先调用 `wmpf_start`。它会连接 `ws://127.0.0.1:62000`、选择 appservice context 并注入被动请求 hook。

一个 bridge 进程同一时刻只连一条 CDP，因此一个实例对应一个 MCP 地址；同一实例上的多个 MCP 客户端共享 bridge 的全局状态（选中的 context、请求缓冲、hook）。需要隔离时使用不同实例。

## 容器内的进程与权限

调试容器仍以非特权用户运行微信，额外的权限只给调试器：

- 容器以 root 启动 `webridge-wmpf-boot`，它把 `CAP_SYS_PTRACE` 放进调试器 supervisor 的 ambient 集合，然后立即 `setpriv` 降到 UID 10001；最终 pid 1 是 `tini`。
- 调试器以 UID 10001 运行，有效能力只有 `CAP_SYS_PTRACE`，仍带 `no_new_privs`。微信、Worker 和 `WeChatAppEx` 的能力集保持为空。
- 容器的 bounding set 增加 `SYS_PTRACE`、`SETUID`、`SETGID`；非 root 进程无法使用它们，`SETUID/SETGID` 只用于启动脚本降权。
- 调试器的 `9421`（私有调试协议）和 `62000`（CDP）只监听容器内部；只有 MCP 的 `43827` 通过 `wslc` 发布到宿主机的 `127.0.0.1` 随机端口。
- Worker 从只读挂载的 `/etc/webridge/config.toml` 读取 API key 和调试开关；MCP token 通过实例保存的容器环境变量传入，bridge 子进程继承这份环境。boot 脚本只负责启动调试器 supervisor 和降权，不再写入、`chown` 或删除凭据文件。微信与 Worker 使用相同 UID，因此该配置文件不构成它们之间的读取隔离。

修改 API key 后重启控制中心及使用该配置文件的实例。修改调试开关或挂载源路径时，需要重新创建容器；端口和能力不会随配置文件变化自动调整。配置文件由用户管理，删除实例不会删除宿主机配置。

WMPFDebugger 是 GPLv2，bridge 是 MIT。构建镜像会把对应许可证放到 `/usr/share/doc/wmpfdebugger/` 和 `/usr/share/doc/wmpf-mcp/`；分发镜像时按 GPLv2 提供源码获取方式，来源提交记录见 [third_party/README.md](../third_party/README.md)。

## 版本绑定

镜像内的微信包由 SHA-256 固定为 4.1.13.29，对应 WMPF `2.5.6.26281`。`Dockerfile` 在安装后校验这个版本号，`third_party/WMPFDebugger/frida/config/linux/addresses.26281.json` 提供对应的 hook 偏移。升级微信安装包时：

1. 更新 `WECHAT_SHA256`；
2. 用新的 `WeChatAppEx` 重新确认版本号和偏移；
3. 没有对应配置时，调试器会报 `version config not found`，但微信、预览和登录不受影响。

## 故障排查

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
| `cdp_ready=false` | 没有登录或还没有打开小程序页面；先打开页面再调 `wmpf_start` |
| `mcp_ready=false` | bridge 启动失败；检查容器日志里的 Node/MCP 报错 |
| 详情里没有 `wmpf` | 实例是启用前创建的旧容器；删除后重新创建 |

## 安全边界

- 调试实例的 MCP 入口等同于小程序内任意 JS 执行，并可通过 bridge 的本地文件工具读取容器内 UID 10001 可读的文件（包括微信数据目录）。只用于已授权的小程序和自己控制的实例。
- MCP 校验 token，缺少或错误 token 返回 401；端口仍只发布到宿主机回环地址，不要把端口转发到局域网。
- 同一时间只建议一个操作者接管一个实例；bridge 的 `patch_vuex_state`、路由遍历、云函数调用等主动操作默认 `dryRun=true`，确认后才执行。
