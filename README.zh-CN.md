# WeBridge · 本机微信登录

[English](README.md) | **简体中文**

在 Windows 电脑上从浏览器使用微信已保存的账号直接登录，也可预览微信登录窗口并用手机扫码。登录和手机确认由微信处理。WeBridge 不会上传、保存或解析二维码。

## 本地启动

需要 Node.js 22.13 或更高版本、Windows 微信和支持窗口共享的桌面浏览器（Edge 或 Chrome）。请在项目根目录运行以下命令。

```powershell
npm ci
if (-not (Test-Path -LiteralPath config.toml)) {
    Copy-Item -LiteralPath config.example.toml -Destination config.toml
}
```

在 [config.toml](config.example.toml) 的 `[wechat.windows]` 下将 `path` 设为本机 `Weixin.exe` 或 `WeChat.exe` 的绝对路径。旧版配置请将 `[wechat]` 改为 `[wechat.windows]`。Git 会忽略本机配置。Linux 目前仅支持读取配置，详见[启动设计](docs/wechat-launch.zh-CN.md)。

```powershell
npm start
```

打开[本机登录页](http://127.0.0.1:3780)。在项目根目录另开一个 PowerShell 窗口，将连接密钥复制到剪贴板。

```powershell
Get-Content -LiteralPath .webridge/key-3780 -Raw | Set-Clipboard
```

服务只监听 127.0.0.1。请勿转发端口、上传密钥或把密钥放入 URL。每次启动都会生成新密钥，有效期 8 小时。可在启动前设置 `$env:PORT` 更改端口，密钥文件名中的端口也会改变。开发时可用 `npm run dev` 监听 TypeScript 变化并自动重启服务。

## 在网页上登录

1. 粘贴密钥，点“连接本机”，再点“打开微信”。网页会启动或定位本机微信。如果窗口未出现，请检查任务栏或系统托盘。
2. **使用已保存的账号**时，在微信窗口核对账号，回到网页点“直接登录”，按微信提示完成手机确认。无需共享窗口。若数秒后微信仍停在账号页，可点“重试直接登录”或在客户端手动点“进入微信”。如需换号，在微信中点“切换账号”后继续扫码。
3. **扫码登录**时，可直接扫描微信窗口中的二维码，也可以按下方说明在网页预览后扫码。请在手机上核对登录设备后再确认。二维码过期时请在客户端刷新。

“停止检测”只结束登录状态轮询。轮询最多持续 3 分钟，不控制预览。主窗口出现不能证明账号身份。

## 持续预览

连接本机后，点“选择微信进程”，再点对应的“预览微信 · PID …”。账号页、扫码页、手机确认页和登录后的窗口都可以预览。登录后可能显示聊天内容。切换标签页或停止登录检测不会停止预览。点“停止预览”、刷新或关闭网页会结束传输。

进程预览仅通过本机接口按需传输 PNG 帧，不保存图片。微信更换窗口时会在同一进程内重新查找，窗口最小化、暂时隐藏或存在多个候选窗口时暂停画面。若进程退出或重启，需重新选择。部分客户端可能无法渲染画面，可点“仅共享一个窗口”，在浏览器中授权共享指定窗口。此模式在浏览器本地显示，所选窗口关闭后需重新选择。

## 本机接口

| 请求 | 用途 |
| --- | --- |
| `POST /local/connect` | 用本机 Bearer 密钥换取 HttpOnly、Secure、SameSite=Strict Cookie |
| `GET /local/context` | 用 Cookie 获取 CSRF 令牌 |
| `POST /local/wechat/launch` | 提交空对象 `{}`，需要 Cookie、CSRF 令牌和幂等键。返回 `started` 或 `already_running` |
| `POST /local/wechat/login` | 提交空对象 `{}`，需要 Cookie、CSRF 令牌和幂等键。仅在已保存账号页调用唯一可用的登录按钮。`login_requested` 仅表示已触发按钮，登录结果以微信为准 |
| `GET /local/wechat/login-state` | 仅用本机用户 Cookie 读取指定客户端的窗口状态 |
| `GET /local/wechat/processes` | 返回可预览进程的 PID 和本次浏览器会话专用的引用 |
| `POST /local/wechat/preview/frame` | 使用 Cookie、CSRF 令牌、幂等键和 `{ "ref": "…" }` 请求一帧画面，或返回等待、退出、画面不可用状态 |

服务端只接受与配置路径匹配的本机微信进程引用，不接受任意 PID、窗口句柄、可执行文件或启动参数。

## 开发和验证

[apps/server](apps/server/) 提供本机接口和 Windows 窗口识别，[apps/web](apps/web/) 为同一服务托管的静态页面。默认服务不创建模拟数据库，不注册模拟会话或 `/v1` 业务路由。旧的适配器与[会话路由](tests/integration/session-routes.ts)仅用于回归测试。原有[设计文档](docs/architecture.md)和 [OpenAPI](packages/contracts/openapi.yaml) 描述的自动化能力尚未接入真实账号。

| 命令 | 范围 |
| --- | --- |
| `npm run check` | TypeScript 类型检查 |
| `npm test` | 登录接口鉴权、并发、幂等及隔离的会话回归测试 |
| `npm run test:web` | Edge 桌面和窄屏流程，使用合成画面测试窗口预览。可用 `CHROME_PATH` 选择 Chromium 浏览器 |
| `npm run validate` | 校验设计契约、示例和兼容性档案，生成[静态报告](reports/validation_report.json) |
