# WeBridge · Local WeChat sign-in

**English** | [简体中文](README.zh-CN.md)

Preview the WeChat login window in a browser on the same Windows desktop. Scan the real QR code on the page with WeChat on your phone. WeChat handles authentication. WeBridge does not upload, store or decode the QR code.

## Run locally

Use Node.js 22.13 or later, WeChat for Windows and a desktop browser with window sharing, such as Edge or Chrome. Run these commands at the repository root.

```powershell
npm ci
if (-not (Test-Path -LiteralPath config.toml)) {
    Copy-Item -LiteralPath config.example.toml -Destination config.toml
}
```

In `config.toml`, set `path` under `[wechat.windows]` to the absolute path of `Weixin.exe` or `WeChat.exe`. Rename the old `[wechat]` table if needed. Git ignores the local file. See the [configuration example](config.example.toml). Linux support is limited to reading configuration.

```powershell
npm start
```

Open the [local sign-in page](http://127.0.0.1:3780). Copy the connection key from a second PowerShell window at the repository root.

```powershell
Get-Content -LiteralPath .webridge/key-3780 -Raw | Set-Clipboard
```

Keep the service on 127.0.0.1, avoid port forwarding and keep the key out of URLs and uploads. Each start creates a new key valid for eight hours. Set `$env:PORT` before starting to change the port and key filename. For development, `npm run dev` watches TypeScript files and restarts the service.

## Scan in the browser

1. Paste the key, click “连接本机” (Connect), then “扫码登录” (Sign in by QR code). Check the taskbar or system tray if the WeChat window stays hidden.
2. If a saved account appears, click “切换账号” (Switch account) in WeChat. Leave the QR page visible and return to your browser.
3. Click “选择微信窗口” (Select WeChat window). In the browser picker, share only the WeChat login window. The whole selected window appears on the page. The browser requires a fresh selection each time. The page rejects monitors and tabs.
4. Check that the preview shows your own WeChat login window. Scan the code **in the browser preview** and verify the device on your phone before confirming. Refresh expired codes in WeChat and select the window again.
5. “停止预览” stops sharing. “停止检测” also stops polling. Use WeChat to cancel sign-in, verify the account or sign out.

Polling runs for up to three minutes. The preview stops when the page detects a change away from the QR screen, loses the connection or closes. Node.js launches WeChat directly and uses Koffi to call Win32 and Windows UI Automation without a PowerShell script. Detection varies by client version. A main window cannot verify account identity.

## Local endpoints

| Request | Purpose |
| --- | --- |
| `POST /local/connect` | Exchange the local bearer key for an HttpOnly, Secure, SameSite=Strict cookie |
| `GET /local/context` | Use the cookie to obtain the CSRF token |
| `POST /local/wechat/launch` | Send `{}` with the cookie, CSRF token and idempotency key. Returns `started` or `already_running` |
| `GET /local/wechat/login-state` | Read the configured client's window state using the local user cookie |

The server reads the executable path from configuration. The page cannot specify an executable, process or command-line arguments. The preview runs entirely in the browser. There is no QR image endpoint.

## Development and verification

[apps/server](apps/server/) provides the local endpoints, Windows window detection and static [web page](apps/web/). The default server creates no mock database and exposes no simulation or `/v1` routes. The previous adapter and [session routes](tests/integration/session-routes.ts) are retained for regression tests. The [architecture](docs/architecture.md) and [OpenAPI document](packages/contracts/openapi.yaml) describe automation that is not connected to real accounts.

| Command | Scope |
| --- | --- |
| `npm run check` | TypeScript checks |
| `npm test` | Local sign-in authorization, concurrency, idempotency and isolated session regressions |
| `npm run test:web` | Desktop and narrow layouts in Edge using synthetic window frames. Set `CHROME_PATH` to select a Chromium executable |
| `npm run validate` | Check design contracts, examples and compatibility profiles and generate the [static report](reports/validation_report.json) |
