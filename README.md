# WeBridge · Go control center

**English** | [简体中文](README.zh-CN.md)

Manage isolated instances and preview the WeChat window in a browser. The [Dockerfile](apps/worker/Dockerfile) installs WeChat for Linux at build time. Each container starts WeChat as a non-root user on a private Xvfb display. The previous Windows Node service and its `/local/*` endpoints have been retired.

## Run locally

Use the Go toolchain in [go.mod](go.mod) and the [native WSLC CLI](https://learn.microsoft.com/en-us/windows/wsl/wsl-container) on Windows. The Docker backend selected by default on other platforms is a placeholder. Set `WEBRIDGE_API_KEY` to a private random string at the top of `config.toml` before any table headers. See [config.example.toml](config.example.toml). Run these commands from the repository root in PowerShell.

```powershell
wslc build -f apps/worker/Dockerfile -t webridge/wechat:local .
go run ./apps/server
```

To run the image independently on x86_64 Linux without a volume, use the following commands.

```sh
docker build -f apps/worker/Dockerfile -t webridge/wechat:local .
docker run --rm --shm-size=256m webridge/wechat:local
```

The build checks the SHA-256 digest of the [official WeChat package](https://linux.weixin.qq.com/). When Tencent replaces the download, verify the new package and pass `--build-arg WECHAT_SHA256=<new-digest>`.

For an offline setup, export an existing image with `docker save -o wechat.tar webridge/wechat:local`. Copy the archive to Windows and run `wslc load --input wechat.tar`. Check the tag with `wslc image ls` before starting the server.

Open the [console](http://127.0.0.1:3780). The service listens on loopback and has **no authentication or access control**. Anyone with access to the port can manage every instance. Keep it local.

At startup the server reads `config.toml` from the working directory and uses defaults if the file is missing. Set `port` (default `3780`), `runtime` and `db_path` at the top of the file as shown in [config.example.toml](config.example.toml). Restart the server after editing. The `PORT` environment variable and the `-runtime` and `-db` flags are no longer used.

Instances start in `STOPPED`. An instance becomes `RUNNING` after a successful health check. Login remains `UNKNOWN`. New containers run without data volumes. **Stopping an instance removes the container and its local WeChat data.** The next start creates a fresh environment. Closing the server leaves containers running.

Use a single server process per SQLite file. When `db_path` is empty, WSLC uses `.webridge/instances-wslc.db`. On startup the controller checks container identity and resumes pending lifecycle operations.

## Worker HTTP

The control center reads `WEBRIDGE_API_KEY` exclusively from `config.toml` and ignores the host environment variable. WSLC passes this shared key to new containers and maps port `18080` to a random port on `127.0.0.1`. Find the port with `wslc container ls`. Existing containers retain their original settings. Without a key, WSLC publishes no port and only the internal health check is available.

`GET /health` checks X11 and the WeChat process. Send `Authorization: Bearer <API_KEY>` for `GET /v1/wechat/status` (JSON) and `GET /v1/wechat/frame` (PNG). The worker composites verified WeChat windows, including pop-ups and supported WeChatAppEx windows, in stacking order. PNG previews are read-only by default. A frame may contain a sign-in code or private conversations. Keep it in memory. This key protects only the worker endpoints. The control center still has no authentication.

The [server client](apps/server/builder/worker/client.go) discovers the current WSLC loopback port when reading a running instance with a configured key. `GET /v1/instances/{id}` includes a live `wechat` object or a separate `worker_error`. List requests skip Worker calls. Keep the same key when restarting the server with running containers.

Open **详情与登录 → 开启预览** on a running instance. Scan the code using WeChat and confirm on your phone. The read-only preview may show private conversations. Check the account yourself. The checkbox is local to the preview. QR detection cannot confirm sign-in or expiry. Closing the preview leaves WeChat running.

Choose **接管操作** for exclusive keyboard and pointer control of the instance’s entire virtual display. **退出接管** returns to PNG previews. The Worker starts TigerVNC on demand with a private Unix socket. The embedded noVNC client connects through the control center. Rebuild the image and start a fresh instance to enable control on older installations. Rebuild bundled client assets with `npm ci` and `npm run build:novnc -w @webridge/web` after upgrading noVNC.

Use a random per-page UUID in `X-Preview-Token` for all three preview requests. POST `{}` to `/v1/instances/{id}/previews` with an idempotency key. GET `/v1/instances/{id}/previews/{preview_id}/frame` for a non-cacheable PNG. DELETE `/v1/instances/{id}/previews/{preview_id}` to close it. For control, open a same-origin WebSocket at `/v1/instances/{id}/previews/{preview_id}/control`, send the page token as the first text message, then use binary RFB frames. The 10-minute limit includes control time. Idle previews expire after 90 seconds without requests or an active control connection. Any local client can start a preview and take control.

## API

| Request | Response |
| --- | --- |
| `POST /v1/instances` | 201 with instance details. Send `{"name":"Example"}` or `{}`. Maximum name length is 64 characters |
| `GET /v1/instances` | Runtime and items |
| `GET /v1/instances/{id}` | Desired and observed state, generation and last error |
| `POST /v1/instances/{id}/start`, `POST /v1/instances/{id}/stop` | Send `{}`. Returns 202 with the operation and its `Location` |
| `GET /v1/operations/{id}` | Status of the operation, including `UNKNOWN_EFFECT` if the outcome could not be confirmed |

POST requests require `Content-Type: application/json` and a 16–200 byte `Idempotency-Key`. Reuse the key to retrieve the same operation for that instance and action. Changing the name for a creation key or submitting a new action while another is pending returns 409.

## Development

[Handlers](apps/server/api/handler/) call [components](apps/server/component/), which coordinate [SQLite](apps/server/builder/store/database/) and [container operations](apps/server/builder/container/). The Go server embeds the [web console](apps/web/).

```sh
go test ./...
go vet ./...
# Regenerate test doubles from the repository root after editing interfaces listed in .mockery.yaml
go run github.com/vektra/mockery/v2@v2.53.8
```

Mockery writes to [apps/server/_mocks](apps/server/_mocks/). Handler tests mock the component. Component unit tests use only builder mocks for the stores, container runtime and Worker client. SQLite integration tests and the opt-in WSLC test live in [tests/integration](tests/integration/).

For development tools, install Node.js 22.13+ and run `npm ci`. Use `npm run check`, `npm test`, `npm run test:web` (Edge or `CHROME_PATH`) and `npm run validate`. The [session contract](packages/contracts/openapi.yaml) and its regression fixtures are separate from the running instance API. See the [architecture](docs/architecture.md) for future work.
