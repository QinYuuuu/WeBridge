# wmpf-mcp-bridge

本项目是一个本地 Streamable HTTP MCP Server，用于把 WMPFDebugger 暴露的裸 Chrome DevTools Protocol WebSocket 包装成 MCP 工具，辅助 Codex / Cursor / VS Code Agent 对已授权调试的微信小程序进行安全评估、证据采集和报告整理。

调试后端使用独立的 `WMPFDebugger`。运行时工具共用 bridge 的 CDP 连接，可按 AppID 选择小程序的页面和 AppService 会话，不需要启动 `WMPFDebugger-MCP` 的 GUI 或 MCP 服务。

## 使用边界

- 仅用于已获得授权的小程序、本机调试环境和当前 WMPFDebugger 会话。
- MCP HTTP 服务默认监听 `127.0.0.1:43827`，可通过 `MCP_HOST` 和 `MCP_PORT` 修改。
- 默认只连接 `ws://127.0.0.1:62000`，CDP URL 只允许 `127.0.0.1` 或 `localhost`。
- `/mcp` 必须携带 token。监听地址为 `127.0.0.1`、`localhost`、`::1` 以外的值时，必须设置非空且不同于默认值的 `MCP_TOKEN`。
- HTTP 请求修改/重放专用工具未实现；重放与 fuzz 工具只生成人工验证计划。路由导航、云函数调用和本地解包的行为见各工具说明。
- 云函数手动调用属于显式主动操作，默认 `dryRun=true`；实际调用必须同时设置 `dryRun=false`、`requireConfirm=true`。路由批量遍历采用相同预览机制。
- 点击类工具会拦截支付、提交订单、删除、注销、退款、提现、确认支付等危险文本，默认不执行，必须显式 `requireConfirm=true`。

## 安装与启动

```powershell
npm install
npm run dev
```

也可以指定固定 token：

```powershell
$env:MCP_TOKEN="your-local-token"
npm run dev
```

启动后访问根路径查看 MCP URL 示例。使用自定义 token 时，首页和启动日志只显示占位符 `<MCP_TOKEN>`，配置客户端时请替换为实际值。

```text
http://127.0.0.1:43827/
```

默认 MCP URL：

```text
http://127.0.0.1:43827/mcp?token=wmpf-local-token
```

## 在 Windows 上用 WSLC 运行

在仓库根目录打开 PowerShell 7，首次使用先执行 `npm ci`。每次修改源码后，先在 Windows 本地编译，再构建镜像。Dockerfile 直接复制 `dist/`，使用 Alpine 3.25 提供的 Node.js 26，安装生产依赖后移除 npm。

```powershell
npm run build && wslc build -t wmpf-mcp-bridge:local .
```

镜像内默认监听 `0.0.0.0:43827`，下面的端口映射只向宿主机回环地址发布服务。

```powershell
$env:MCP_TOKEN = [guid]::NewGuid().ToString("N")
wslc run --rm -d --name wmpf-bridge -p 127.0.0.1:43827:43827 -e "MCP_TOKEN=$env:MCP_TOKEN" wmpf-mcp-bridge:local
```

在同一 PowerShell 窗口中运行 `"http://127.0.0.1:43827/mcp?token=$env:MCP_TOKEN"` 可得到客户端 URL。停止容器用 `wslc stop wmpf-bridge`。如果修改了映射的宿主机端口，客户端 URL 也要同步修改。

**CDP 仍只允许本机连接。** 容器里的 `127.0.0.1:62000` 指向容器自身。单独运行此镜像可以接入 MCP，无法直接连接 Windows 宿主机上的 WMPFDebugger。

## Codex 配置

```toml
[mcp_servers.wmpf]
enabled = true
url = "http://127.0.0.1:43827/mcp?token=wmpf-local-token"
startup_timeout_sec = 20
tool_timeout_sec = 60
```

## 建议测试提示词

```text
使用 wmpf MCP，先调用 wmpf_start。它会连接 ws://127.0.0.1:62000、选择 appservice context，并安装 wx.request/fetch/XHR 被动 hook。
随后打开当前小程序页面并操作关键业务流程。
再调用 dump_runtime_snapshot、get_all_requests、get_api_inventory、analyze_auth_surface、find_idor_candidates、find_sensitive_data_exposure、find_upload_surfaces、find_payment_and_order_surfaces、find_sign_related_requests。
请基于证据生成 generate_security_notes，只输出发现线索和人工验证建议，不直接下漏洞结论。
```
<img width="1050" height="1208" alt="image" src="https://github.com/user-attachments/assets/12dbbb6b-28e2-4609-b1ae-278f3a838980" />

<img width="837" height="1086" alt="image" src="https://github.com/user-attachments/assets/8140f4fb-5ee7-4cf7-82c3-c7c721d88e3e" />


## Agent 工具发现

MCP 初始化响应包含 server-wide `instructions`。Codex 看到 `wmpf`、`wmpf-mcp`、`WMPFDebugger`、微信小程序调试/逆向/安全评估时，应直接调用 `wmpf_start`，不需要先手工枚举 CDP Target 或逐个查找底层工具。

`wmpf_start` 是稳定的单入口，会完成：

1. 连接本地 CDP WebSocket。
2. 启用 Runtime 和 Network。
3. 自动选择 appservice execution context。
4. 注入 `wx.request`、fetch 和 XHR 被动 hook。
5. 返回页面快照和推荐的下一步工具。

如果客户端把部分 MCP 工具延迟加载，Agent 应使用 tool search 查询 `wmpf <任务>`。核心工作流不再依赖 Agent 自己猜测入口。

## 工具列表

### 基础连接与 CDP

- `wmpf_start`：首选单入口。遇到 wmpf 相关任务时优先调用，自动连接、选择 appservice、安装 hook，并返回下一步建议。
- `status`：查看 MCP 和 CDP 连接状态。
- `connect_wmpf`：连接本机 WMPFDebugger CDP WebSocket，并启用 Runtime/Network。
- `list_miniapps` 返回已打开的小程序页面、AppID、标题、就绪状态和默认选择。
- `select_miniapp` 将指定 `app_id` 固定为所有客户端共享的默认目标。传 `{"app_id":null}` 恢复自动选择。并发调用时建议在支持的工具上直接传 `app_id`，例如 `miniapp_get_routes({"app_id":"wx1234567890abcdef"})`，这不会更改默认目标。
- `select_appservice_context` 探测小程序页面的各个执行上下文，优先选择提供 `wx.request` 的 AppService。支持用 `app_id` 单独查询。
- `cdp_call`：调用任意 CDP 方法，支持传入 flatten `sessionId`。
- `cdp_call_target`：对指定 `targetId` 自动 `Target.attachToTarget({ flatten: true })` 后在子 session 中调用 CDP。
- `runtime_eval`：在当前 Runtime 执行 JS。
- `runtime_eval_appservice`：在自动选择的 appservice Runtime context 中执行 JS。
- `network_enable`：启用 CDP Network。
- `get_recent_requests`：读取最近 CDP Network 请求，支持 `domain`、`pathPrefix`、`keyword`、`excludeStatic`、`compact` 过滤。
- `get_response_body`：在原 CDP session 中读取响应体，优先传入请求列表返回的唯一 `id`；也可使用原始 `requestId` 加 `sessionId`，空字符串表示根会话。
- `get_recent_console`：读取 console 和 exception 事件。

### 运行时与页面探索

- `dump_runtime_snapshot`：采集页面运行时快照、storage 摘要、可见文本、可交互元素、疑似框架对象。
- `get_basic_page_info`：兼容旧版页面信息工具。
- `get_document_html`：读取 document HTML 前缀。
- `query_selector_text`：读取指定元素文本和 HTML。
- `list_interactive_elements`：列出按钮、输入框、链接及高风险关键词元素。
- `safe_click_and_observe`：单次点击并观察 URL、文本、storage、请求和 console 变化。
- `input_text_and_observe`：输入文本并观察变化。
- `inspect_window_keys`：检索 window keys。
- `search_global_string`：搜索页面、脚本、window keys 中的单个关键词。

### 网络采集与接口资产

- `hook_wx_request`：自动选择 appservice context 后注入非破坏性 `wx.request` hook。
- `hook_fetch_and_xhr`：注入非破坏性 fetch/XHR hook，记录响应和调用栈。
- `get_hooked_requests`：读取 fetch/XHR hook 记录。
- `get_all_requests`：汇总 CDP、wx.request、fetch/XHR 请求，并统一格式。
- `get_request_detail`：通过唯一 `id` 查询请求详情，并在请求所属 CDP session 中读取响应体；使用原始 `requestId` 时可传入 `sessionId` 消除歧义。
- `get_api_inventory`：按 method + origin + path 生成接口资产清单，区分不同域名的同名接口。

CDP 请求按 `(sessionId, requestId)` 区分，根会话与各子会话独立。标准化请求保留原始 `cdpRequestId` 和可选 `sessionId`；`id` 是编码后的唯一标识（例如 `cdp:["app-session","123.1"]`），请把它作为不透明字符串原样传给详情、响应体、重放计划和请求对比等工具。

兼容裸 `requestId` 和缓存中可唯一识别的旧 `cdp:<requestId>`。同一个原始 ID 对应多个 session 时会报歧义错误，不自动选择其中一条；可改用唯一 `id`，或为详情/响应体工具显式指定 `sessionId`。未缓存的裸 ID 保留原 CDP 直调行为：省略 `sessionId` 时访问根会话，指定后访问该会话。子会话读取失败时不会回退到根会话。

```json
{"requestId":"123.1","sessionId":"app-session"}
```

### 漏洞线索识别

- `analyze_auth_surface`：分析认证字段、token 位置、query token、缺失认证和重放线索。
- `find_idor_candidates`：查找越权候选接口，只给人工验证建议。
- `find_sensitive_data_exposure`：查找敏感字段并默认脱敏。
- `find_upload_surfaces`：识别上传、文件、图片、头像、媒体接口。
- `find_payment_and_order_surfaces`：识别支付、订单、优惠券、钱包、积分接口。
- `find_debug_admin_surfaces`：识别 debug/test/admin/internal/dev/staging/mock 线索。
- `find_sign_related_requests`：识别 sign/signature/timestamp/nonce 请求。

### 主动验证辅助但默认安全

- `build_replay_plan`：根据请求生成 Burp Repeater 人工重放计划，不发送请求。
- `compare_two_requests`：对比两个请求的 URL、header、body、auth 和 response 差异。
- `passive_param_fuzz_suggestions`：生成参数 fuzz 建议，不发送请求，并标注需要授权环境人工验证。

### 源码与签名逻辑分析

- `inspect_wx_config`：读取 `__wxConfig`、`__wxAppCode__`、`__wxRoute`、`__wxAppData__` 摘要和关键词命中。
- `search_runtime_keywords`：搜索 window keys、document HTML、script 文本、storage 和已抓请求。
- `trace_request_callstack`：从 hook 记录中提取发起请求的 JS 调用栈。

### 状态篡改/复原辅助

- `inspect_vuex_store`：在 appservice context 中查找 Vuex-like store，保存原始 state 快照，并返回 state/mutations/actions 摘要。
- `patch_vuex_state`：按 path 修改 state 或调用 mutation。默认 `dryRun=true`，只有 `dryRun=false` 且 `requireConfirm=true` 才会修改本地 Runtime 状态。
- `restore_vuex_state`：从 `inspect_vuex_store` 保存的快照恢复 state。默认 `dryRun=true`，只有 `dryRun=false` 且 `requireConfirm=true` 才会恢复。

### 报告与证据

- `export_session`：导出当前会话 JSON 到 `reports/session-*.json`，请求、页面和云调用证据按已采集字段原样输出，不做脱敏。
- `generate_security_notes`：生成 Markdown 安全评估笔记，证据字段不做脱敏，只写发现线索和验证建议；仍受 `maxLength` 限制。
- `generate_api_table_markdown`：生成接口清单 Markdown 表格。

### 小程序路由导航（新增）

- `miniapp_get_routes`：读取主包、分包、tabBar 路由和小程序信息。
- `miniapp_get_current_route`：读取当前路由及页面栈。
- `miniapp_navigate`：通过 appservice 中的 wx API 跳转单个路由，自动识别 tabBar；`dryRun=true` 可只预览。只有收到导航成功回调才返回成功，超时不会自动重试。
- `miniapp_navigate_back`：返回前一页，`delta` 默认 1；会校验页面栈长度，支持 `dryRun`。
- `miniapp_refresh`：使用 `reLaunch` 刷新当前页面，保留并 URL 编码页面参数，支持 `dryRun`。
- `miniapp_redirect_guard`：`action` 为 `enable`、`disable`、`status` 或 `clear`，阻止应用自身调用 `redirectTo` / `reLaunch` 并记录被阻止的跳转。回调方式触发 `fail` / `complete`；无回调方式返回 rejected Promise，供 `.catch` 或 `try/catch` 处理。记录按 `limit` 返回，默认 100 条、最多 300 条，直接返回已采集字段，不做脱敏。bridge 的主动导航会绕过自己的保护。`status` 校验包装函数是否仍安装，`methods` 为实际生效的方法，`missingMethods` 列出失效的方法；方法或 `wx` 对象被替换后，再次 `enable` 会修复拦截。停用时仅恢复仍由 bridge 管理的方法，避免覆盖其他脚本的修改；appservice 重建后需重新启用。
- `miniapp_auto_visit`：预览或遍历路由。默认最多 10 个页面、间隔 1000ms，默认 `dryRun=true`。实际遍历需 `dryRun=false` 和 `requireConfirm=true`，约 25 秒后停止开始新的导航并返回已处理结果。遍历绑定启动时的 session/context，不会自动切换到其他小程序；上下文丢失、导航结果未知或 Runtime 错误会结束当前任务。
- `miniapp_visit_status`：读取当前或最近一次遍历的任务 ID、进度、逐页结果和停止原因。
- `miniapp_stop_visit` 请求停止指定小程序的遍历并立即结束等待间隔。已经发出的导航等待结果后停止。每个小程序会话同时只运行一个遍历任务。

示例调用参数：

```json
{"route":"pages/detail/index?id=123","dryRun":false}
```

### 云函数审计（新增）

- `cloud_start_hook`：Hook `wx.cloud.callFunction`，记录参数、结果、错误和调用栈，保留原始参数对象、回调 receiver 和 Promise 返回对象。
- `cloud_get_calls`：读取最近的云函数调用，默认 100 条，最多 300 条，直接返回已采集字段，不做脱敏。记录保存在 appservice 中，可跨多次工具调用读取；运行时重建后需重新安装 Hook。
- `cloud_stop_hook`：恢复原始函数并保留已采集记录。
- `cloud_clear_calls`：清空记录。
- `cloud_static_scan`：对选中 appservice 的已加载脚本做语法树分析，查找云函数、数据库集合和文件操作引用，忽略注释及普通字符串。`references` 返回引用位置、嵌套参数字段和数据库操作链；`summaries` 按类型及名称汇总引用次数、参数、操作与位置。默认最多 50 个脚本，单脚本上限 5 MiB；读取失败或达到限制会明确报告。动态拼接的函数名和非字面量参数无法完整解析。
- `cloud_manual_call`：默认只预览，显式确认后调用一次云函数。超时表示远端结果未知，不自动重试。

预览调用参数：

```json
{"name":"getExample","data":{"id":123},"dryRun":true}
```

### 本地解包和敏感信息扫描（新增）

以下解包、扫描、规则管理和扫描结果导出工具**不依赖 CDP 连接**，可直接调用，不必先运行 `wmpf_start`。

- `wxapkg_list_packages`：搜索标准 Windows/macOS 缓存路径，或传入 `baseDir`。Linux 和自定义微信数据目录请指定 `baseDir`。
- `wxapkg_decrypt`：读取明文包或解密 V1MMWX 包，校验文件索引并解包。拒绝路径穿越、重复路径、文件/目录冲突、重叠数据区和超限输出。参数为 `path`、`outputDir` 和可选 `appId`。加密包必须提供 `wx` 开头的 16 位十六进制 AppID。输出目录必须尚不存在，不覆盖已有文件。
- `scan_directory`：扫描指定 `path` 下的源码文件，包含 `.env`；不跟随目录符号链接，跳过 `.git` 和 `node_modules`。
- `scan_wxapkg`：使用 `wxapkgPath` 和可选 `appId` 解密后直接在内存扫描，不创建临时解包目录。

扫描工具支持 `rulesPath`、`maxFindings`（默认 1000）、`maxFiles`（默认 5000）、`maxFileSize`（默认 5 MiB）、`fileTimeoutMs`（默认 2000ms）。正则匹配在独立 Worker 执行，超时会终止 Worker 并返回部分结果及错误，不会卡住 MCP 主线程。扫描总预算约 25 秒；二进制及超大文件计入文件上限。`truncated`、`truncationReason`、`errors` 明确标记不完整结果。

命中结果返回脱敏预览、文件路径、行号和严重程度汇总，不返回原始密钥或命中行全文；结果属于待验证线索。每次扫描返回 `scanId`，bridge 在内存保留最近五次扫描供导出，重启后清空。

项目自带 `rules/secret_rules.json` 的 **91 条规则**，单独部署时保留该目录即可，无需其他项目。加载顺序为调用参数 `rulesPath` → 环境变量 `WMPF_RULES_PATH` → 自带规则，再合并自定义规则和启停设置。文件缺失、非法正则、重复 ID 或配置格式错误会报错；`rulesSource`、`ruleCount`、`disabledRuleCount` 显示实际配置。

- `scan_rules_list`：列出规则、启停状态和配置路径，可传入 `rulesPath`。
- `scan_rules_add`：添加自定义规则，参数为 `id`、`name`、`pattern` 及可选的 `category`、`severity`、`flags`。ID 自动加 `custom:` 前缀，不覆盖已有规则。
- `scan_rules_remove`：删除自定义规则；默认规则请使用停用操作。
- `scan_rules_toggle`：通过 `id`、`enabled` 持久化启停状态，不修改默认规则文件。
- `scan_export`：通过可选 `scanId`（默认最近一次）、`format`（`json` 或 `html`）和可选 `outputPath` 导出脱敏结果。默认写入 `reports/`，HTML 为独立文件；拒绝覆盖已有文件。

自定义规则及启停状态默认保存于用户主目录的 `.wmpf-mcp-bridge/custom_rules.json`，可通过 `WMPF_CUSTOM_RULES_PATH` 指定其他位置。配置按规则 ID 生效，默认规则文件可以独立更新。

```json
{"path":"D:\\pentest\\unpacked\\example","rulesPath":"D:\\pentest\\tools\\WMPFDebugger-MCP\\gui\\rules\\secret_rules.json"}
```

### 调试暂停控制（新增）

- `antidebug_toggle`：在选中的 appservice session 上设置 `Debugger.setSkipAllPauses`。`enable=true` 跳过暂停，并在新 context 创建后重新选择 appservice、恢复设置；`enable=false` 关闭自动应用并恢复所有已影响且仍连接的 session。不会调用 `Debugger.disable` 干扰其他调试功能。
- `antidebug_status`：查询期望启停状态、已应用 session 和最近一次自动恢复错误。断线会清理旧 session，重连并发现 context 后可继续应用启用偏好。

## 推荐工作流

1. 启动 WMPFDebugger 并确认 DevTools 可连接 `ws=127.0.0.1:62000`。
2. 启动本项目，把 MCP URL 配入 Codex，使用自定义 token 时替换 URL 中的占位符。
3. 调用 `connect_wmpf`。
4. 调用 `select_appservice_context`，确认选中的 context 包含 `wx.request` / `require`。
5. 调用 `hook_wx_request` 和 `hook_fetch_and_xhr`。
6. 在小程序中人工操作登录、搜索、下单前流程、个人中心、地址、优惠券、上传等页面。
7. 使用 `get_recent_requests` 的 `excludeStatic=true`、`domain`、`pathPrefix` 过滤图片、字体、data URI 等噪声。
8. 调用 `get_api_inventory` 和各类 `find_*` 工具生成线索。
9. 对候选接口使用 `build_replay_plan`、`compare_two_requests`、`passive_param_fuzz_suggestions` 制定人工验证步骤。
10. 如需验证前端状态授权绕过，先调用 `inspect_vuex_store` 保存快照，再用 `patch_vuex_state` dry-run 预览；确认后才设置 `dryRun=false` 和 `requireConfirm=true`。结束后用 `restore_vuex_state` 复原。
11. 调用 `export_session` 和 `generate_security_notes` 保存证据与笔记。

需要专项能力时，可在连接后使用 `miniapp_get_routes` 探索页面、使用 `cloud_start_hook` / `cloud_get_calls` 采集云函数调用，或直接用本地文件工具处理缓存包。`export_session` 的 `miniapp` 字段和 `generate_security_notes` 会包含当前路由信息与已采集云调用证据；本地扫描结果由扫描工具直接返回。

## 测试

```powershell
npm test
```

测试会构建项目，并使用临时文件、本地模拟 CDP 服务和真实 HTTP MCP 客户端验证工具发现、上下文传递、调用记录、解包边界与脱敏。不会连接实际微信或调用真实云函数。

## 构建

```powershell
npm run build
npm start
```

## License

bridge 源码使用 MIT 许可证。自带扫描规则来自 WMPFDebugger-MCP，保留其 GPL-2.0-only 许可证及来源说明，见 [third_party/WMPFDebugger-MCP/NOTICE.md](third_party/WMPFDebugger-MCP/NOTICE.md)。
