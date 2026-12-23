# WeBridge · Local WeChat sign-in

**English** | [简体中文](README.zh-CN.md)

Sign in with a saved WeChat account on the same Windows desktop or preview the login window and scan the QR code with your phone. WeChat handles authentication. WeBridge does not upload, store or decode the QR code. The [platform design](docs/architecture.md) proposes a Go control plane and one Linux container per instance. This deployment is still in planning.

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

Open the [local sign-in page](http://127.0.0.1:3780). It connects automatically. Set `$env:PORT` before starting to change the port. For development, `npm run dev` watches TypeScript files and restarts the service.

**Use a trusted, single-user development machine.** The service listens only on `127.0.0.1`. Other local users and programs with port access could operate WeChat or view previews. Do not expose it through port forwarding or a reverse proxy.

## Sign in from the browser

1. Click “打开微信” (Open WeChat). Check the taskbar or system tray if the WeChat window stays hidden.
2. **For a saved account**, verify the account in WeChat, click “直接登录” (Sign in directly) on the page and confirm on your phone if prompted. No window sharing is needed. If the account screen stays open for several seconds, click “重试直接登录” (Retry) or click “进入微信” in WeChat. To use another account, click “切换账号” in WeChat and proceed to the QR step.
3. **For QR sign-in**, scan the code in the client or in the preview described below. Verify the device on your phone before confirming. Refresh expired codes in WeChat.

“停止检测” stops login polling. Polling lasts up to three minutes and runs independently of preview. A main window cannot verify account identity.

## Continuous preview

Click “选择微信进程” (Select WeChat process), then “预览微信 · PID …” for the intended process. The preview continues through sign-in and may show chats afterwards. Switching tabs or stopping login polling keeps the preview active. Click “停止预览” (Stop preview), reload or close the page to end it.

The local service supplies PNG frames on demand without saving them. The preview follows replacement windows in the same process. It waits while the window is hidden, minimized or ambiguous. Select again after a process restart. If the client cannot render frames, use “仅共享一个窗口” to share a single window through the browser. That mode stays in the browser and ends when the selected window closes.

## Local endpoints

| Request | Purpose |
| --- | --- |
| `GET /local/context` | The same-origin page creates or reuses a local session with an HttpOnly, Secure, SameSite=Strict cookie and receives a CSRF token |
| `POST /local/wechat/launch` | Send `{}` with the cookie, CSRF token and idempotency key. Returns `started` or `already_running` |
| `POST /local/wechat/login` | Send `{}` with the cookie, CSRF token and idempotency key. Invokes the unique login button on the saved account screen. `login_requested` indicates the button was invoked. Check WeChat for the login result. |
| `GET /local/wechat/login-state` | Read the configured client's window state using the local user cookie |
| `GET /local/wechat/processes` | List eligible WeChat PIDs and browser-session references |
| `POST /local/wechat/preview/frame` | Send `{ "ref": "…" }` with the cookie, CSRF token and idempotency key for one PNG frame or a waiting, exited or unavailable status |

The server checks the configured executable path. It accepts references to eligible local WeChat processes and rejects arbitrary PIDs, window handles, executable paths and command-line arguments.

## Development and verification

[apps/server](apps/server/) provides the local endpoints, Windows window detection and static [web page](apps/web/). The default server creates no mock database and exposes no simulation or `/v1` routes. The previous adapter and [session routes](tests/integration/session-routes.ts) are retained for regression tests. The [architecture](docs/architecture.md) and [OpenAPI document](packages/contracts/openapi.yaml) describe automation that is not connected to real accounts.

| Command | Scope |
| --- | --- |
| `npm run check` | TypeScript checks |
| `npm test` | Local sign-in authorization, concurrency, idempotency and isolated session regressions |
| `npm run test:web` | Desktop and narrow layouts in Edge using synthetic window frames. Set `CHROME_PATH` to select a Chromium executable |
| `npm run validate` | Check design contracts, examples and compatibility profiles and generate the [static report](reports/validation_report.json) |
