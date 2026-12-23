# WeBridge · Go control center

**English** | [简体中文](README.zh-CN.md)

Create, inspect, start and stop isolated instances in a browser. Each running instance has its own Linux container and persistent volume. The [test image](apps/worker/Dockerfile) runs Xvfb and checks display access and volume writability. **WeChat sign-in and preview are pending.** The previous Windows Node service and its `/local/*` endpoints have been retired.

## Run locally

Use the Go toolchain in [go.mod](go.mod) and a Docker CLI connected to a Linux engine. From the repository root run

```sh
docker build -t webridge/xvfb-test:local apps/worker
go run ./apps/server
```

For Go on Windows and Docker inside WSL, run these commands in PowerShell with your distribution name.

```powershell
wsl.exe -d Ubuntu-22.04 -- docker build -t webridge/xvfb-test:local apps/worker
go run ./apps/server -docker-wsl Ubuntu-22.04
```

Open the [console](http://127.0.0.1:3780). The service listens on loopback and has **no authentication or access control**. Anyone with access to the port can manage every instance. Keep it local. Set `PORT` to change the port.

Instances start in `STOPPED`. The test environment becomes `RUNNING` after a successful health check. Login remains `UNKNOWN`. Stopping an instance removes the container and retains its volume. Closing the server leaves containers running. Use a single server process and Docker engine per SQLite file. The default path is `.webridge/instances-docker.db` and can be changed with `-db`. On startup the controller checks container labels and mounts and resumes pending lifecycle operations.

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

[Handlers](apps/server/api/handler/) call [components](apps/server/component/), which coordinate [SQLite](apps/server/builder/store/database/) and [container operations](apps/server/builder/container/). The Go server embeds the [web console](apps/web/). Only Docker is implemented. The WSL flag selects where to run its CLI.

```sh
go test ./...
go vet ./...
# Regenerate test doubles after changing container.Runtime
go run github.com/vektra/mockery/v2@v2.53.8
# Requires Docker and the test image on Linux
WEBRIDGE_DOCKER_TEST=1 go test -count=1 -v ./apps/server/builder/container
```

For development tools, install Node.js 22.13+ and run `npm ci`. Use `npm run check`, `npm test`, `npm run test:web` (Edge or `CHROME_PATH`) and `npm run validate`. The [session contract](packages/contracts/openapi.yaml) and its regression fixtures are separate from the running instance API. See the [architecture](docs/architecture.md) for future work.
