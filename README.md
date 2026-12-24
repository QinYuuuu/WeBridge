# WeBridge · Go control center

**English** | [简体中文](README.zh-CN.md)

Manage isolated instances and preview the WeChat window in a browser. The [Worker image](apps/worker/Dockerfile) includes WeChat for Linux and its dependencies. Each container starts WeChat as a non-root user on a private Xvfb display.

## Run locally

Use the Go toolchain in [go.work](go.work) and the [native WSLC CLI](https://learn.microsoft.com/en-us/windows/wsl/wsl-container) on Windows. The Docker backend selected by default on other platforms is a placeholder. Copy [config.example.toml](config.example.toml) to `config.toml` and [worker-config.example.toml](worker-config.example.toml) to `worker-config.toml`. Set a private random `WEBRIDGE_API_KEY` in the Worker file. The platform's `[worker_config]` table points to that file with `path = "./worker-config.toml"`. Run these commands from the repository root in PowerShell.

```powershell
go run ./apps/server
```

Open the [console](http://127.0.0.1:3780), choose **构建 Worker 镜像**, then click **开始构建**. Close and reopen the dialog to check progress. Skip this step if you already have a local `webridge/wechat:local` image with the `webridge.worker.port` and `webridge.worker.config` labels.

Each build needs network access. The host Go toolchain cross-compiles the Worker for Linux amd64 and downloads missing modules as needed. WSLC builds a single `webridge/wechat:local` image from Debian Bookworm slim with the build cache disabled. It installs system dependencies and WeChat, then adds the Worker binary. No prebuilt WeChat image is required. See the [build requirements](docs/wechat-launch.zh-CN.md#准备本地运行环境).

The service listens on loopback and has **no authentication or access control**. Anyone with access to the port can manage every instance and rebuild the local image. Keep it local.

At startup the server reads `config.toml` from the working directory and uses defaults if the file is missing. Set `port` (default `3780`), `runtime` and `db_path` at the top of the file as shown in [config.example.toml](config.example.toml). Restart the server after editing. The `PORT` environment variable and the `-runtime` and `-db` flags are no longer used.

Instances start in `STOPPED`. An instance becomes `RUNNING` after a successful health check. The details dialog checks login status about every five seconds even with preview off. The Worker infers `LOGGED_IN` from the main WeChat window and `LOGGED_OUT` from the sign-in window. Ambiguous cases return `UNKNOWN`.

**Stopping an instance preserves its container and local WeChat data.** The console closes previews and control sessions and runs `wslc stop`. The next start uses `wslc start` with the original image, config mount and port bindings; the Worker rereads the mounted configuration. WeChat may still require sign-in. Closing the server leaves containers running.

Choose **删除** to close previews and control sessions, remove the container and its local WeChat data, and remove the instance from the list. You cannot restart a deleted ID. If cleanup fails, the instance stays visible so you can retry. SQLite retains the instance marked as deleted and its operation history.

Use a single server process per SQLite file. When `db_path` is empty, WSLC uses `.webridge/instances-wslc.db`. On startup the controller checks container identity and resumes pending lifecycle operations.

## Worker HTTP

The control center reads `WEBRIDGE_API_KEY` from the file referenced by `[worker_config].path` and ignores the host environment variable. Relative paths resolve against the platform's `config.toml` directory. WSLC mounts that file read-only at `/etc/webridge/config.toml`; the Worker API key is not added to the image or container environment. It maps Worker port `23100` to a random port on `127.0.0.1`. Find the port with `wslc container ls`. Without a key, WSLC publishes no Worker HTTP port and only the internal health check is available. After changing the key, restart the platform and the instances using that file. Changing the mount source or debug switch requires recreating containers. Existing containers created before this change retain their original configuration. Keep both local configuration files out of Git.

`GET /health` checks X11 and the WeChat process. Send `Authorization: Bearer <API_KEY>` for `GET /v1/wechat/status` (JSON) and `GET /v1/wechat/frame` (PNG). The worker composites verified WeChat windows, including pop-ups and supported WeChatAppEx windows, in stacking order. PNG previews are read-only by default. A frame may contain a sign-in code or private conversations. Keep it in memory. This key protects only the worker endpoints. The control center still has no authentication.

The [server client](apps/server/builder/worker/client.go) discovers the current WSLC loopback port when reading a running instance with a configured key. `GET /v1/instances/{id}` includes a live `wechat` object or a separate `worker_error`. List requests skip Worker calls. Keep the same key when restarting the server with running containers.

Open **详情与登录 → 开启预览** on a running instance. Scan the code using WeChat and confirm on your phone. The read-only preview may show private conversations. Check the account yourself. The checkbox is local to the preview. QR detection cannot confirm sign-in or expiry. Closing the preview leaves WeChat running.

Choose **接管操作** for exclusive keyboard and pointer control of the instance’s entire virtual display. **退出接管** returns to PNG previews. The Worker starts TigerVNC on demand with a private Unix socket. The embedded noVNC client connects through the control center. Rebuild the image and start a fresh instance to enable control on older installations. Rebuild bundled client assets with `npm ci` and `npm run build:novnc` after upgrading noVNC.

If Mini Programs and web links do nothing when clicked, older containers may be unable to start WeChatAppEx. Restart the updated control center and create a new instance. You can reuse the current Worker image. Restarting an old instance preserves its original container settings and WeChat data.

**To debug mini programs**, set a separate private random `MCP_TOKEN` and `wmpf_enabled = true` in `worker-config.toml`, restart the platform, rebuild the Worker image, and create a new instance. That container also runs WMPFDebugger and a loopback MCP bridge; `GET /v1/instances/{id}` returns its token-bearing `wmpf.mcp_url` for Codex or Claude. The platform saves the supplied container environment with each instance and reuses it on later starts. The switch is off by default; old instances need to be recreated to receive the required ports, capabilities and token. See [the WMPF guide](docs/wmpf-debugger.zh-CN.md).

Use a random per-page UUID in `X-Preview-Token` for all three preview requests. POST `{}` to `/v1/instances/{id}/previews` with an idempotency key. GET `/v1/instances/{id}/previews/{preview_id}/frame` for a non-cacheable PNG. DELETE `/v1/instances/{id}/previews/{preview_id}` to close it. For control, open a same-origin WebSocket at `/v1/instances/{id}/previews/{preview_id}/control`, send the page token as the first text message, then use binary RFB frames. The 10-minute limit includes control time. Idle previews expire after 90 seconds without requests or an active control connection. Any local client can start a preview and take control.

## API

| Request | Response |
| --- | --- |
| `POST /v1/worker-image/build` | WSLC only. Send `{}` to start a build or join the active one. Returns 202 with the build state and log |
| `GET /v1/worker-image/build` | Latest build state and last 16 KiB of output, held in memory until the next build or server restart |
| `POST /v1/instances` | 201 with instance details. Send `{"name":"Example"}` or `{}`. Maximum name length is 64 characters |
| `GET /v1/instances` | Runtime and items |
| `GET /v1/instances/{id}` | Desired and observed state, generation and last error |
| `POST /v1/instances/{id}/start`, `POST /v1/instances/{id}/stop` | Send `{}`. Returns 202 with the operation and its `Location` |
| `DELETE /v1/instances/{id}` | Send a 16–200 byte `Idempotency-Key` without a body. Returns 202 and the operation `Location`. After success, GET returns 404 for the instance. Retrying DELETE with the same key returns the original operation |
| `GET /v1/operations/{id}` | Status of the operation, including `UNKNOWN_EFFECT` if the outcome could not be confirmed |

POST requests require `Content-Type: application/json` and a 16–200 byte `Idempotency-Key`. Reuse the key to retrieve the same operation for that instance and action. Changing the name for a creation key or submitting a new action while another is pending returns 409.

## Development

The root [Go workspace](go.work) includes the [Server](apps/server/go.mod) and [Worker](apps/worker/go.mod) modules. Run the commands below from the repository root or use `go test ./...` inside either module. After editing Worker code, rebuild the image and start a new instance. Running containers keep their original image.

[Handlers](apps/server/api/handler/) call [components](apps/server/component/), which coordinate [SQLite](apps/server/builder/store/database/) and [container operations](apps/server/builder/container/). The Go server embeds the [web console](apps/server/web/).

```sh
go test ./apps/server/... ./apps/worker/...
go vet ./apps/server/... ./apps/worker/...
# Regenerate test doubles from the repository root after editing interfaces listed in .mockery.yaml
go run github.com/vektra/mockery/v2@v2.53.8
```

Mockery writes to [apps/server/_mocks](apps/server/_mocks/). Handler tests mock the component. Component unit tests use only builder mocks for the stores, container runtime and Worker client. SQLite integration tests and the opt-in WSLC test live in [apps/server/tests/integration](apps/server/tests/integration/).

For development tools, install Node.js 22.13+ and run `npm ci`. Use `npm run check`, `npm test`, `npm run test:web` (Edge or `CHROME_PATH`) and `npm run validate`. The [session contract](packages/contracts/openapi.yaml) and its regression fixtures are separate from the running instance API. See the [architecture](docs/architecture.md) for future work.
