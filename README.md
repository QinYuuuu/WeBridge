# WeBridge · Go control center

**English** | [简体中文](README.zh-CN.md)

Create, inspect, start and stop isolated instances in a browser. Each running instance has its own Linux container and persistent volume. The [test image](apps/worker/Dockerfile) runs Xvfb and checks display access and volume writability. **WeChat sign-in and preview are pending.** The previous Windows Node service and its `/local/*` endpoints have been retired.

## Run locally

Use the Go toolchain in [go.mod](go.mod) and the [native WSLC CLI](https://learn.microsoft.com/en-us/windows/wsl/wsl-container) on Windows. The Docker backend selected by default on other platforms is a placeholder. Run these commands from the repository root in PowerShell.

```powershell
wslc build -t webridge/xvfb-test:local apps/worker
go run ./apps/server
```

For an offline setup, export an existing test image with `docker save -o xvfb-test.tar webridge/xvfb-test:local`. Copy the archive to Windows and run `wslc load --input xvfb-test.tar`. Check the tag with `wslc image ls` before starting the server.

Open the [console](http://127.0.0.1:3780). The service listens on loopback and has **no authentication or access control**. Anyone with access to the port can manage every instance. Keep it local.

At startup the server reads `config.toml` from the working directory and uses defaults if the file is missing. Set `port` (default `3780`), `runtime` and `db_path` at the top of the file as shown in [config.example.toml](config.example.toml). Restart the server after editing. The `PORT` environment variable and the `-runtime` and `-db` flags are no longer used.

Instances start in `STOPPED`. The test environment becomes `RUNNING` after a successful health check. Login remains `UNKNOWN`. Stopping an instance removes the container and retains its volume. Closing the server leaves containers running. Use a single server process per SQLite file. When `db_path` is empty, WSLC uses `.webridge/instances-wslc.db`. On startup the controller checks container labels and mounts and resumes pending lifecycle operations.

## API

| Request | Response |
| --- | --- |
| `POST /v1/instances` | 201 with instance details. Send `{"name":"Example"}` or `{}`. Maximum name length is 64 characters |
| `GET /v1/instances` | Runtime and items |
| `GET /v1/instances/{id}` | Desired and observed state, profile reference, generation and last error |
| `POST /v1/instances/{id}/start`, `POST /v1/instances/{id}/stop` | Send `{}`. Returns 202 with the operation and its `Location` |
| `GET /v1/operations/{id}` | Status of the operation, including `UNKNOWN_EFFECT` if the outcome could not be confirmed |

POST requests require `Content-Type: application/json` and a 16–200 byte `Idempotency-Key`. Reuse the key to retrieve the same operation for that instance and action. Changing the name for a creation key or submitting a new action while another is pending returns 409.

## Development

[Handlers](apps/server/api/handler/) call [components](apps/server/component/), which coordinate [SQLite](apps/server/builder/store/database/) and [container operations](apps/server/builder/container/). The Go server embeds the [web console](apps/web/).

```sh
go test ./...
go vet ./...
# Regenerate test doubles after changing container.Runtime or component.InstanceComponent
go run github.com/vektra/mockery/v2@v2.53.8
```

For development tools, install Node.js 22.13+ and run `npm ci`. Use `npm run check`, `npm test`, `npm run test:web` (Edge or `CHROME_PATH`) and `npm run validate`. The [session contract](packages/contracts/openapi.yaml) and its regression fixtures are separate from the running instance API. See the [architecture](docs/architecture.md) for future work.
