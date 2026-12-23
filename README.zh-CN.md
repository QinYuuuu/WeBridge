# WeBridge：面向 Web 应用和 AI Agent 的微信进程桥接服务

[English](README.md) | **简体中文**

当前实现覆盖[设计文档第 21 节的阶段 A](docs/architecture.md#phase-a-application-service-and-mock-adapter)，等级为 **L0 Mock**。可以在浏览器演练登录、账号确认、小程序目标绑定、任务检查和撤销。二维码只含随机模拟文本，请直接用页面按钮模拟扫码。

## 本地启动

使用 Node.js 22.13 或更高版本，项目在 Windows 和 Node.js 22.23.2 上验证过。Node 22 会输出内置 SQLite 的实验性提示。

```powershell
npm ci
npm start
```

打开 [本机会话控制台](http://127.0.0.1:3780)。在项目目录另开一个 PowerShell 窗口，将密钥复制到剪贴板并粘贴到页面中。

```powershell
Get-Content -LiteralPath .webridge/key-3780 -Raw | Set-Clipboard
```

每次启动都会生成新的密钥，有效期 8 小时。可在启动前设置 `$env:PORT` 改用其他端口，密钥与数据库文件名中的端口也会改变。仅监听 127.0.0.1，请勿对外转发。密钥只供本机测试，不要上传或写进 URL。

### 在 Windows 上启动微信

首次启动真实微信前，在项目根目录将 [config.example.toml](config.example.toml) 复制为 `config.toml`。Git 会忽略本机配置。仅使用模拟会话时可以跳过这一步。

```powershell
if (-not (Test-Path -LiteralPath config.toml)) {
    Copy-Item -LiteralPath config.example.toml -Destination config.toml
}
```

编辑 `config.toml`，将 `[wechat.windows]` 下的 `path` 设为本机 `Weixin.exe` 或 `WeChat.exe` 的绝对路径。旧版配置请把 `[wechat]` 改为 `[wechat.windows]`，保留原路径。

粘贴密钥并点击“连接本机”，再点击顶部的“启动微信”。这会在运行 WeBridge 的 Windows 桌面上打开真实客户端，无需创建模拟会话。微信已运行时，控制台会提示你查看任务栏或系统托盘。请在客户端内登录，网页不会读取登录状态，关闭模拟会话也不会关闭微信。

Linux 目前仅支持读取配置，启动客户端和 Xvfb 尚未实现。`display` 可选 `auto`（默认）、`desktop` 或 `xvfb`，详见[启动设计](docs/wechat-launch.zh-CN.md)。只需填写当前系统的配置段。

保存后再次点击“启动微信”即可生效。配置缺失、格式错误或文件不存在时，控制台会显示提示，模拟会话仍可使用。PowerShell 仅用于检查当前桌面会话中是否已有微信进程。

控制台通过 `POST /local/wechat/launch` 提交空对象 `{}`，需本机用户 Cookie、CSRF 令牌和幂等键。网页不能传入路径或命令行参数。返回值 `started` 表示 Windows 已创建进程，`already_running` 表示已检测到微信。

### 体验模拟会话

1. 连接本机并创建会话。可试用刷新、模拟过期、重新发起登录。
2. 点击“模拟扫码”和“模拟手机确认”，核对模拟账号并点击“确认账号”。
3. 选择明确的小程序实例，点击“绑定目标”“恢复控制”“只读检查”。结果来自本次操作的脱敏模拟证据。
4. 模拟目标重连或账号切换，观察自动化暂停和旧绑定失效。撤销后只能关闭会话，再创建新会话。关闭不会向微信发送退出请求。

## 目录结构

请在仓库根目录运行 npm 命令。6 个 npm 工作区共用一份锁文件。开发时可用 `npm run dev` 监听 TypeScript 文件变化并自动重启服务。每次重启都会更新本机密钥并关闭旧的模拟会话。

| 位置 | 用途 |
| --- | --- |
| [apps/server](apps/server/) | HTTP API、会话服务、SQLite 存储和[进程内 Worker](apps/server/src/worker/) |
| [apps/web](apps/web/) | 由后端直接提供的静态控制台 |
| [packages](packages/) | 共享包 `@webridge/core`、`@webridge/contracts`、`@webridge/policy` 和 `@webridge/adapter-mock` |
| [configs/profiles](configs/profiles/)、[scripts](scripts/)、[reports](reports/) | 兼容性档案、校验脚本和报告 |
| [tests/integration](tests/integration/)、[tests/e2e](tests/e2e/) | API 集成测试和浏览器端到端测试 |
| [third_party](third_party/) | 预留给第三方上游源码，不参与 npm 工作区管理 |

后续 MCP 服务和 WMPF 适配器的目录规划见[设计文档第 20 节](docs/architecture.md#20-project-layout)。

## 验证

| 命令 | 范围 |
| --- | --- |
| `npm run check` | 严格 TypeScript 类型检查 |
| `npm run validate` | 编译 OpenAPI Schema，核对 JSON 示例、能力列表和未验证档案，生成 [静态报告](reports/validation_report.json) |
| `npm test` | 启动临时 HTTP 服务，校验鉴权、幂等、状态、过期、并发、SSE、重启和会话隔离 |
| `npm run test:web` | 用本机 Edge 无头测试桌面和窄屏流程。可通过 `CHROME_PATH` 指定已安装的 Chromium 可执行文件 |

## 接口与测试身份

[OpenAPI](packages/contracts/openapi.yaml) 提供 20 条业务路由和运行时校验规则。[TypeScript 契约](packages/contracts/src/index.ts) 定义内部适配器与授权边界。原设计包的说明保存在 [docs/design-package.md](docs/design-package.md)。原始文件名与内容错位，本项目已按内容归位，静态报告由当前的校验脚本生成。

本地仅有一个测试用户和一个独占 Profile。脚本可用密钥作为 Bearer 令牌。登录页面使用密钥换取 HttpOnly、Secure、SameSite=Strict Cookie，写入时再校验 CSRF。业务写请求都需要 16 到 200 字符的 `Idempotency-Key`，重试同一次操作要沿用原键。摘要按对象键递归排序，保留数组顺序，经 JSON 编码后计算 SHA-256。

```powershell
$base = 'http://127.0.0.1:3780'
$token = (Get-Content -LiteralPath .webridge/key-3780 -Raw).Trim()
$headers = @{ Authorization = "Bearer $token"; 'Idempotency-Key' = [guid]::NewGuid().ToString() }
$body = @{
    deployment_mode = 'local_worker'
    worker_ref = 'worker_example'
    profile_ref = 'profile_example'
    requested_level = 'L0'
    consent_ref = 'consent_example'
} | ConvertTo-Json
Invoke-RestMethod -Uri "$base/v1/sessions" -Method Post -Headers $headers -Body $body -ContentType 'application/json'
```

同一 Profile 已有会话时上述示例会收到 `409 PROFILE_BUSY`。可在页面中接管当前模拟会话。收到 202 后通过 `GET /v1/operations/{operation_id}` 查询最终结果。

以下辅助端点仅用于本机演示，业务调用者无法自行指定身份、授权范围或签发凭据。

| 端点 | 用途 |
| --- | --- |
| `POST /mock/connect` | 以本机 Bearer 密钥建立浏览器会话 |
| `GET /mock/context` | 以浏览器 Cookie 获取 CSRF 令牌和当前模拟会话 ID |
| `POST /mock/sessions/{session_id}/events` | 提交 `event` 与 `session_generation`。扫码、手机确认、过期分别用 `scan`、`login`、`expire` 并附当前 `revision`。换号和重连使用 `switch`、`reconnect` |
| `GET /mock/sessions/{session_id}/state` | 读取本用户的预设模拟任务授权引用和公开绑定信息 |

账号确认后，模拟任务授权限定两个测试 AppID、30 分钟有效期、100 次绑定或执行。只接受版本 `1` 和空对象输入。模板 `miniapp.inspect_basic` 返回固定模拟字段，`mock.unknown_effect` 模拟写操作断线并阻止继续执行，后者需要关闭并重建模拟会话。模拟授权不向 Agent 开放。

## 状态与限制

- `apps/server/src/service.ts` 和 `apps/server/src/store.ts` 串行处理本机命令。SQLite 在同一事务中记录操作、幂等摘要、快照和最近 128 条会话事件。游标失效时重新读取快照，再用 `event_cursor` 订阅。进程重启关闭旧会话，排队操作标为取消，执行中的操作保留为 `UNKNOWN_EFFECT`。
- `apps/server/src/challenge.ts` 只在内存中保留 PNG，展示窗口为 120 秒。二维码 GET 只读缓存。模拟证据保存在本机数据库，访问期限受任务授权和 24 小时上限约束。数据库尚未实现定期清理。
- `apps/server/src/worker/worker.ts` 在执行前复核授权、代次、目标、租约和截止时间。当前使用进程内模拟器，未实现独立 Worker、生产身份服务、分布式租约、离线撤销同步或多租户部署。
- [兼容性档案](configs/profiles/compatibility.example.json) 保持未验证，生产执行关闭。真实微信仅支持在 Windows 上检测和启动客户端。登录状态读取、WMPF、网络采集、MCP、容器集成和实机验收尚未实现。小程序自动启动和微信注销返回 `422 CAPABILITY_UNAVAILABLE`。Mock 测试不能证明实机兼容性。
