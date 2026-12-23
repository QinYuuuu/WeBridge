# WeBridge · 本机微信扫码登录

[English](README.md) | **简体中文**

在 Windows 电脑上用浏览器预览微信登录窗口，用手机微信扫描网页中的真实二维码。登录和手机确认由微信处理。网页只显示你选择的窗口，WeBridge 不会上传、保存或解析二维码。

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

## 在网页上扫码

1. 粘贴密钥，点“连接本机”，再点“扫码登录”。网页会启动或定位本机微信。如果窗口未出现，请检查任务栏或系统托盘。
2. 若微信显示“进入微信”，在客户端点“切换账号”。保持扫码页可见，回到网页。
3. 点“选择微信窗口”。在浏览器弹窗中选“窗口”，只选择微信登录窗口并允许共享。网页将显示整个所选窗口。浏览器每次都要你手动选择，整屏和标签页共享会被拒绝。
4. 确认预览来自这台电脑的微信，用手机微信扫描**网页预览中的二维码**，核对登录设备后在手机上确认。若二维码过期，请在客户端刷新后重新选择窗口。
5. “停止预览”释放窗口共享。“停止检测”同时结束状态轮询。取消登录、确认账号或退出登录请在微信中操作。

网页最多轮询 3 分钟。检测到离开扫码页、连接失效或页面关闭时会停止预览。Node.js 直接启动微信，通过 Koffi 调用 Win32 和 Windows UI Automation 检测窗口，无需 PowerShell 脚本。不同版本的微信可能显示不同的控件，请以客户端为准。主窗口出现不能证明账号身份。

## 本机接口

| 请求 | 用途 |
| --- | --- |
| `POST /local/connect` | 用本机 Bearer 密钥换取 HttpOnly、Secure、SameSite=Strict Cookie |
| `GET /local/context` | 用 Cookie 获取 CSRF 令牌 |
| `POST /local/wechat/launch` | 提交空对象 `{}`，需要 Cookie、CSRF 令牌和幂等键。返回 `started` 或 `already_running` |
| `GET /local/wechat/login-state` | 仅用本机用户 Cookie 读取指定客户端的窗口状态 |

服务端从配置读取路径，网页不能指定可执行文件、进程或启动参数。窗口预览由浏览器直接在本机显示，没有二维码图片接口。

## 开发和验证

[apps/server](apps/server/) 提供本机接口和 Windows 窗口识别，[apps/web](apps/web/) 为同一服务托管的静态页面。默认服务不创建模拟数据库，不注册模拟会话或 `/v1` 业务路由。旧的适配器与[会话路由](tests/integration/session-routes.ts)仅用于回归测试。原有[设计文档](docs/architecture.md)和 [OpenAPI](packages/contracts/openapi.yaml) 描述的自动化能力尚未接入真实账号。

| 命令 | 范围 |
| --- | --- |
| `npm run check` | TypeScript 类型检查 |
| `npm test` | 登录接口鉴权、并发、幂等及隔离的会话回归测试 |
| `npm run test:web` | Edge 桌面和窄屏流程，使用合成画面测试窗口预览。可用 `CHROME_PATH` 选择 Chromium 浏览器 |
| `npm run validate` | 校验设计契约、示例和兼容性档案，生成[静态报告](reports/validation_report.json) |
