# WeBridge: A WeChat Process Bridge for Web Applications and AI Agents

**English** | [简体中文](README.zh-CN.md)

WeBridge currently runs at **L0 Mock**, covering [Phase A of the design](docs/architecture.md#phase-a-application-service-and-mock-adapter). Use the browser console to simulate login, confirm an account, bind a Mini Program instance, run a read-only inspection, and revoke control.

The QR code contains random test data. Use the simulator buttons in the console to scan and confirm. No WeChat client or phone is needed.

## Run locally

Use Node.js 22.13 or later. The project has been tested on Windows with Node.js 22.23.2. Node.js 22 prints an experimental warning for its built-in SQLite module.

```powershell
npm ci
npm start
```

Open the [local session console](http://127.0.0.1:3780). In a second PowerShell window, run the following command from the project directory and paste the key into the console.

```powershell
Get-Content -LiteralPath .webridge/key-3780 -Raw | Set-Clipboard
```

Each start generates a new key valid for eight hours. To change the port, set `$env:PORT` before starting the server. The key and database filenames include the port. The server listens only on `127.0.0.1`. Keep it local, avoid port forwarding, and never upload the key or put it in a URL.

### Launch WeChat on Windows

Before launching the real client for the first time, copy [config.example.toml](config.example.toml) to `config.toml` in the repository root. Git ignores this local file. You can skip this step for mock sessions.

```powershell
if (-not (Test-Path -LiteralPath config.toml)) {
    Copy-Item -LiteralPath config.example.toml -Destination config.toml
}
```

In `config.toml`, set `path` under `[wechat.windows]` to the absolute path of `Weixin.exe` or `WeChat.exe`. To migrate an existing file, rename `[wechat]` to `[wechat.windows]` and keep the path.

Paste the key, click “连接本机” (Connect), then click “启动微信” (Launch WeChat). This opens the real client on the Windows desktop running WeBridge, independently of mock sessions. If WeChat is already running, check the taskbar or system tray. Sign in using the client. The console cannot read your login state, and closing a mock session leaves WeChat running.

Only the current platform's section is required. The Linux configuration reader accepts `auto` (default), `desktop`, and `xvfb`. Launching WeChat on Linux and starting Xvfb are pending.

The launcher reads the path exclusively from this file on each click. If the file, setting, or executable is missing or invalid, the console displays an error and mock sessions remain available. PowerShell only checks whether WeChat is already running in the current desktop session.

The console sends `{}` to `POST /local/wechat/launch` with a local user cookie, CSRF token, and idempotency key. The endpoint accepts no paths or command-line arguments. The status is `started` when Windows creates the process or `already_running` if the client is detected.

### Try the mock workflow

The console uses Simplified Chinese. Follow these steps in the order the controls appear.

1. Connect to the local server and create a session to start login. Try refreshing the QR code, simulating expiration, and starting another login attempt.
2. Simulate a scan and phone confirmation. Check the mock account details, then confirm the account.
3. Select a specific Mini Program instance, bind the target, resume control, and run a read-only inspection. The result comes from redacted mock evidence for that operation.
4. Simulate a reconnect or account switch. Automation pauses and the old binding becomes invalid. Revoke control to try the final state. A revoked session can only be closed. Create a new session to continue. Closing a session does not send a logout request to WeChat.

## Repository layout

Run npm commands from the repository root. The six npm workspaces share one lockfile. Use `npm run dev` to restart the server automatically when TypeScript files change. A restart rotates the local key and closes previous mock sessions.

| Location | Contents |
| --- | --- |
| [apps/server](apps/server/) | HTTP API, session service, SQLite store and in-process [worker](apps/server/src/worker/) |
| [apps/web](apps/web/) | Static console served by the API process |
| [packages](packages/) | Shared `@webridge/core`, `@webridge/contracts`, `@webridge/policy` and `@webridge/adapter-mock` packages |
| [configs/profiles](configs/profiles/), [scripts](scripts/), [reports](reports/) | Compatibility profiles, validation scripts and reports |
| [tests/integration](tests/integration/), [tests/e2e](tests/e2e/) | API and browser tests |
| [third_party](third_party/) | Reserved for upstream checkouts outside npm workspaces |

See the [project layout](docs/architecture.md#20-project-layout) for the planned MCP server and WMPF adapter.

## Verification

| Command | What it checks |
| --- | --- |
| `npm run check` | Runs strict TypeScript type checking. |
| `npm run validate` | Compiles OpenAPI schemas, checks JSON examples, capability names, and the unverified profile, then writes the [static report](reports/validation_report.json). |
| `npm test` | Starts a temporary HTTP server to test authentication, idempotency, state transitions, expiration, concurrency, SSE, restarts, and session isolation. |
| `npm run test:web` | Runs desktop and narrow-screen flows in headless Edge. Set `CHROME_PATH` to use another installed Chromium executable. |

## API and test identity

The [OpenAPI contract](packages/contracts/openapi.yaml) defines 20 application routes and their runtime validation rules. The [TypeScript contracts](packages/contracts/src/index.ts) define internal adapters and authorization boundaries. The [design package guide](docs/design-package.md) explains how to reuse the design. Files from the original package have been renamed to match their contents. The current validation script generates the static report.

The local demo has one test user and one exclusive profile. Scripts can use the key as a bearer token. The browser exchanges it for an `HttpOnly`, `Secure`, `SameSite=Strict` cookie. Cookie-authenticated writes also require CSRF validation.

Every write to the application API requires an `Idempotency-Key` of 16 to 200 characters. Reuse the same key when retrying an operation. To compute the request digest, the service recursively sorts object keys, preserves array order, serializes the result as JSON, and hashes it with SHA-256.

### Create a session from PowerShell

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

If a session already holds the profile, the example returns `409 PROFILE_BUSY`. You can take over the current mock session in the browser. When a request returns `202`, poll `GET /v1/operations/{operation_id}` for the final result.

### Local demo endpoints

These endpoints support the simulator. API callers cannot assign themselves identities or permissions, and they cannot issue credentials.

| Endpoint | Purpose |
| --- | --- |
| `POST /mock/connect` | Exchange the local bearer key for a browser session. |
| `GET /mock/context` | Use the browser cookie to retrieve the CSRF token and current mock session ID. |
| `POST /mock/sessions/{session_id}/events` | Send `event` and `session_generation`. Include the current `revision` for `scan`, `login` (phone confirmation), and `expire`. Use `switch` to change accounts or `reconnect` to reconnect the target. |
| `GET /mock/sessions/{session_id}/state` | Read the user's predefined mock task grant reference and public binding details. |

After account confirmation, the mock grant covers two test AppIDs for 30 minutes and up to 100 binds or executions. Recipes accept only version `1` and an empty input object. `miniapp.inspect_basic` returns fixed mock fields. `mock.unknown_effect` simulates a disconnect during a write and blocks further execution. Close and recreate the session to continue. Agents cannot use the mock grant.

## State and limitations

- `apps/server/src/service.ts` and `apps/server/src/store.ts` serialize local commands. SQLite stores operations, idempotency digests, snapshots, and the latest 128 events per session in one transaction. If a cursor expires, fetch a new snapshot and subscribe with its `event_cursor`. On restart, old sessions close, queued operations are cancelled, and running operations become `UNKNOWN_EFFECT`.
- `apps/server/src/challenge.ts` keeps QR images in memory as PNGs for a 120-second display window. QR GET requests only read the cache. Access to mock evidence in the local database ends when the task grant expires or after 24 hours, whichever comes first. The database has no scheduled cleanup yet.
- `apps/server/src/worker/worker.ts` rechecks authorization, generations, target, lease, and deadline before execution. The simulator runs in process. Separate workers, production identity services, distributed leases, offline revocation sync, and multi-tenant deployments remain unimplemented.
- The [compatibility profile](configs/profiles/compatibility.example.json) is unverified and production execution is disabled. Real client support is limited to detecting and starting WeChat on Windows. Login state observation, WMPF integration, network capture, MCP, containers, and testing on real devices are pending. Automatic Mini Program launch and WeChat logout return `422 CAPABILITY_UNAVAILABLE`. Mock tests cannot establish real-client compatibility.
