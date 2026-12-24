# WeBridge · Go control center

**English** | [简体中文](README.zh-CN.md)

WeBridge's own code is licensed under the [MIT License](LICENSE). Third-party code and bundled assets retain their respective licenses, including the projects in [third_party/](third_party/README.md), the bridge's [GPL-2.0-only rules](third_party/wmpf-mcp-bridge/third_party/WMPFDebugger-MCP/NOTICE.md), and [noVNC](apps/server/web/vendor/novnc-LICENSE.txt). The MIT License does not grant rights to the WeChat client installed during Worker image builds.

Manage isolated instances and preview the WeChat window in a browser. The [Worker image](apps/worker/Dockerfile) includes WeChat for Linux and its dependencies. Each container starts WeChat as a non-root user on a private Xvfb display.

## Screenshots

These screenshots were captured from a running local WSLC control center. They show instance management, creation options, the image build dialog, and live preview and desktop control of WeChat for Linux. Avatars, account names, instance names, contacts and message previews have been replaced with placeholders. Mini Program names, icons and content are also anonymized.

**Instance management** — View instance states, start or stop instances, and open their details.

![Instance management with two running WSLC instances](docs/screenshots/instances_en.PNG)

**Create an instance** — Choose a name and optionally enable Mini Program debug logs.

![Create an instance with a name field and optional debug logging](docs/screenshots/create-instance_en.PNG)

**Build the Worker image** — Start a build in the browser and follow its progress and logs. The screenshot shows the dialog before a build starts.

![Worker image build dialog in a WSLC environment](docs/screenshots/worker-image-build_en.PNG)

**Details and login** — Check the WeChat process, window and login status alongside a live preview of the sign-in window.

![Instance details with a live read-only preview of the WeChat sign-in window](docs/screenshots/instance-details_en.PNG)

**Desktop control** — Control the instance's entire virtual desktop in the browser with mouse, keyboard and full-screen support.

![Live WeChat virtual desktop with full-screen and release-control buttons](docs/screenshots/desktop-control_en.PNG)

**Signed-in WeChat** — Preview the main WeChat panel and verify the instance's signed-in status.

![Signed-in WeChat main panel with anonymized contacts and message previews](docs/screenshots/wechat-panel_en.PNG)

**Mini Programs** — Preview an open Mini Program alongside the WeChat window.

![Live Mini Program preview with placeholder application names, icons and content](docs/screenshots/mini-program_en.PNG)

## Run locally

Use the Go toolchain in [go.work](go.work) and the [native WSLC CLI](https://learn.microsoft.com/en-us/windows/wsl/wsl-container) on Windows. Local Docker Engine / Docker Desktop in Linux container mode is also supported, with the Docker CLI and Buildx installed. Set `runtime = "docker"` at the top level of `config.toml` to select Docker. Windows defaults to WSLC; other platforms default to Docker. Copy [config.example.toml](config.example.toml) to `config.toml`. Both `WEBRIDGE_API_KEY` and `MCP_TOKEN` are required. Set two independent random values at the top level of `config.toml`. A non-empty environment variable overrides its matching file value. To use credentials for this PowerShell session only, run the following commands from the repository root.

```powershell
$env:WEBRIDGE_API_KEY = [guid]::NewGuid().ToString("N")
$env:MCP_TOKEN = [guid]::NewGuid().ToString("N")
go run ./apps/server
```

Open the [console](http://127.0.0.1:3780), choose **构建 Worker 镜像**, then click **开始构建**. Close and reopen the dialog to check progress. Skip this step if you already have a local `webridge/wechat:local` image with the `webridge.worker.port`, `webridge.worker.environment=1` and `webridge.wmpf.port` labels.

Each build needs network access. The server stages the source files and invokes the selected container runtime. The Dockerfile downloads Go modules and compiles the Linux amd64 Worker in a Go 1.26.12 build stage, and builds the debugger and MCP bridge in Node stages. The final `webridge/wechat:local` image uses Debian Bookworm slim with system dependencies, WeChat and the compiled artifacts; it does not contain the Go toolchain. Builds disable the cache. Building the Worker image does not require Go on the host; running the server with `go run` still does. A compiled server must also run from the repository root with the build sources present. No prebuilt WeChat image is required. See the [build requirements](docs/wechat-launch.zh-CN.md#准备本地运行环境).

To use multiple instances from one Agent, configure `http://127.0.0.1:3780/mcp`. No platform token is required. Use `list_instances`, then add `instance_id` to any bridge tool's original arguments. The platform discovers all tools from running Workers, preserves their names, parameter schemas and results, and opens and closes the selected Worker's MCP session for each call. See [Platform MCP](docs/wmpf-debugger.zh-CN.md#平台-mcp).

For clients that support the `mcpServers` format, add the following to your MCP configuration (for example, `.mcp.json`):

```json
{
  "mcpServers": {
    "wmpf-mcp": {
      "type": "http",
      "url": "http://127.0.0.1:3780/mcp"
    }
  }
}
```

The service listens on loopback. The management UI, REST API and platform MCP endpoint have **no user authentication**. Anyone with access to the port can manage every instance and rebuild the local image. Keep it local.

At startup the server reads `config.toml` from the working directory and uses defaults for non-credential settings if the file is missing. Set `port` (default `3780`), `runtime` and `db_path` at the top of the file as shown in [config.example.toml](config.example.toml). Restart the server after editing. The `PORT` environment variable and the `-runtime` and `-db` flags are no longer used.

Instances start in `STOPPED`. An instance becomes `RUNNING` after a successful health check. The details dialog checks login status about every five seconds even with preview off. The Worker infers `LOGGED_IN` from the main WeChat window and `LOGGED_OUT` from the sign-in window. Ambiguous cases return `UNKNOWN`.

**Stopping an instance preserves its container and local WeChat data.** The console closes previews and control sessions and runs `wslc stop` or `docker stop`. The next start uses the selected runtime's `start` command with the original image, saved environment and port bindings. WeChat may still require sign-in. Closing the server leaves containers running.

Choose **删除** to close previews and control sessions, remove the container and its local WeChat data, and remove the instance from the list. You cannot restart a deleted ID. If cleanup fails, the instance stays visible so you can retry. SQLite retains the instance marked as deleted and its operation history.

Use a single server process per SQLite file. When `db_path` is empty, WSLC uses `.webridge/instances-wslc.db` and Docker uses `.webridge/instances-docker.db`. On startup the controller checks container identity and resumes pending lifecycle operations.

Docker uses the context / daemon selected in the server's environment. Its published loopback ports must be reachable from the local server; remote Docker hosts are not supported. Docker builds target `linux/amd64` and load the image into the selected daemon. WSLC and Docker have separate images and instances, so build the image again after switching runtimes. The server continues to run on the host.

## Worker HTTP

The control center reads `WEBRIDGE_API_KEY` and `MCP_TOKEN` from `config.toml` or the environment and saves them with each new instance. The selected runtime passes the saved variables into the container; no Worker configuration file is mounted. Worker port `23100` is mapped to a random port on `127.0.0.1`. Find it with `wslc container ls` or `docker container ls`. Changing the server credentials affects newly created instances after a server restart. Existing instances keep their saved credentials, which the server also uses for status, preview and control requests.

`GET /health` checks X11 and the WeChat process. Send `Authorization: Bearer <API_KEY>` for `GET /v1/wechat/status` (JSON) and `GET /v1/wechat/frame` (PNG). The worker composites verified WeChat windows, including pop-ups and supported WeChatAppEx windows, in stacking order. PNG previews are read-only by default. A frame may contain a sign-in code or private conversations. Keep it in memory. This key protects only the worker endpoints. The management REST API has no authentication.

The [server client](apps/server/builder/worker/client.go) discovers the current container loopback port when reading a running instance with a configured key. `GET /v1/instances/{id}` includes a live `wechat` object or a separate `worker_error`. List requests skip Worker calls. The server uses each instance’s saved key even after its own environment changes.

Open **详情与登录 → 开启预览** on a running instance. Scan the code using WeChat and confirm on your phone. The read-only preview may show private conversations. Check the account yourself. The checkbox is local to the preview. QR detection cannot confirm sign-in or expiry. Closing the preview leaves WeChat running.

Choose **接管操作** for exclusive keyboard and pointer control of the instance’s entire virtual display. **退出接管** returns to PNG previews. The Worker starts TigerVNC on demand with a private Unix socket. The embedded noVNC client connects through the control center. Rebuild the image and start a fresh instance to enable control on older installations. Rebuild bundled client assets with `npm ci` and `npm run build:novnc` after upgrading noVNC.

If Mini Programs and web links do nothing when clicked, older containers may be unable to start WeChatAppEx. Restart the updated control center and create a new instance. You can reuse the current Worker image. Restarting an old instance preserves its original container settings and WeChat data.

**Workers include mini program debugging by default.** Set `WEBRIDGE_API_KEY` and a separate private random `MCP_TOKEN` in `config.toml` or the server environment, restart the platform, rebuild the Worker image, and create a new instance. That container also runs WMPFDebugger and a loopback MCP bridge; `GET /v1/instances/{id}` returns its token-bearing `wmpf.mcp_url` for Codex or Claude. The platform saves the supplied container environment with each instance and reuses it on later starts. Old instances need to be recreated to receive the required ports, capabilities and token. See [the WMPF guide](docs/wmpf-debugger.zh-CN.md).

Use a random per-page UUID in `X-Preview-Token` for all three preview requests. POST `{}` to `/v1/instances/{id}/previews` with an idempotency key. GET `/v1/instances/{id}/previews/{preview_id}/frame` for a non-cacheable PNG. DELETE `/v1/instances/{id}/previews/{preview_id}` to close it. For control, open a same-origin WebSocket at `/v1/instances/{id}/previews/{preview_id}/control`, send the page token as the first text message, then use binary RFB frames. The 10-minute limit includes control time. Idle previews expire after 90 seconds without requests or an active control connection. Any local client can start a preview and take control.

## API

| Request | Response |
| --- | --- |
| `POST /v1/worker-image/build` | WSLC and Docker. Send `{}` to start a build or join the active one. Returns 202 with the build state and log |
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
