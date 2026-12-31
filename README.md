# WeBridge

WeBridge lets you manage multiple isolated WeChat for Linux instances in a browser: sign in by scanning a QR code, preview WeChat and Mini Program windows, and take control with your mouse and keyboard. Its MCP endpoint connects AI agents to the Mini Program debugging tools in each instance.

**English** | [简体中文](README.zh-CN.md)

[Features](#features) · [Deployment](#deployment) · [AI agents](#connect-an-ai-agent) · [Screenshots](#screenshots)

## Features

| Feature | What you can do |
| --- | --- |
| Instance management | Create, start, stop and delete independent containers; inspect their status, uptime and errors |
| Sign-in and preview | Scan the WeChat login code and view the main window, pop-ups and supported Mini Program / built-in browser windows |
| Desktop control | Take exclusive mouse and keyboard control of an instance's virtual desktop, use full screen, then return to read-only preview |
| Mini Program debugging | Run WMPFDebugger and its MCP bridge in each Worker; optionally enable protocol debug logs when creating an instance |
| Multi-instance MCP | Connect an AI agent to one endpoint, discover available Worker tools and select their target with `instance_id` |
| Image builds | Build the local Worker image from the console and follow build progress and logs |

WeChat sign-in and phone confirmation remain manual. Login status reflects the observed WeChat window; verify the account in WeChat. Mini Program debugging depends on a debugger configuration matching the installed WeChat/WMPF version.

## Deployment

In the default **host mode**, the Go control center runs on the host and serves the web console, REST API and MCP endpoint at `http://127.0.0.1:3780`. It uses a local **WSLC or Docker** runtime to create one Linux Worker container per instance. Each Worker contains WeChat, a private Xvfb display, the debugger and the MCP bridge. SQLite stores instance records on the host.

The management UI, REST API and platform MCP endpoint have **no user authentication**; keep them on loopback and do not publish the port to a shared or public network.

### Docker Compose deployment (internal mode)

Use [compose.yaml](compose.yaml) to publish only the control center port. From the repository root, run the commands below with local Docker running Linux containers, Compose with `gw_priority` support, Buildx and OpenSSL. Compose builds Go inside the image.

Compose mounts `./config.toml` read-only by default. **If you already use that file for host mode**, run `export WEBRIDGE_CONFIG=./config.internal.toml` in the current shell first. After setup, add `WEBRIDGE_CONFIG=./config.internal.toml` to `.env` to keep using that path in future shells. The commands below only create missing files. For an existing Compose configuration, check that `runtime = "docker"`, `network.mode = "internal"` and the container port is `3780`.

```sh
config=${WEBRIDGE_CONFIG:-./config.toml}
if [ ! -e "$config" ]; then
  (umask 077
   sed -e 's/^runtime = "wslc"/runtime = "docker"/' \
       -e 's/^mode = "host"/mode = "internal"/' config.example.toml > "$config")
  if [ ! -e .env ]; then
    (umask 077
     printf 'WEBRIDGE_API_KEY=%s\nMCP_TOKEN=%s\n' "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" > .env)
  fi
fi
mkdir -p -m 700 ./data
docker compose up -d --build
```

Open [http://127.0.0.1:3780](http://127.0.0.1:3780) and continue with step 4 to build the Worker image. Connect MCP clients to `http://127.0.0.1:3780/mcp`. If the port is taken, set `WEBRIDGE_PORT=13780` in `.env`, rerun `docker compose up -d` and adjust both URLs.

The control center [Dockerfile](apps/server/Dockerfile) downloads Go modules from `https://goproxy.cn` and falls back to `https://proxy.golang.org` on any error, including timeouts. The Worker image uses a separate `build.go_proxy` setting in `config.toml`.

- Both modes use [config.example.toml](config.example.toml). The commands above select Docker and `internal` mode when generating the configuration. Set `WEBRIDGE_API_KEY` and `MCP_TOKEN` in the mounted TOML file or in `.env`. Non-empty environment values take precedence. Apply file changes with `docker compose up -d --force-recreate` without rebuilding the image.
- Compose mounts `./data` at `/app/.webridge`. The default database is `./data/instances-docker.db`. Protect this directory because it contains instance credentials. When upgrading, stop the control center and copy the contents of the old `<project>_data` volume into an empty `./data` before starting. Migration is manual.
- Only the control center joins the ingress network. It reaches Workers on a shared Docker bridge. Workers publish no host ports and can reach the internet and each other.
- The Worker network defaults to `<Compose project name>_workers`, typically `webridge_workers`. Set `WEBRIDGE_WORKER_NETWORK=my-webridge-net` in `.env` before the first deployment to customize the name for both Compose and Workers. Existing instances require their original network name.
- **Only the control center mounts the Docker socket** at `/var/run/docker.sock`, giving it control over host containers. Use a trusted machine and keep the loopback binding.
- `docker compose stop` and `docker compose start` manage only the control center. Stop instances in the console first to shut down WeChat. Keep the `./data` directory and Compose project name to retain instance records.

### 1. Prepare the host (host mode)

Install Git and the Go toolchain declared in [go.work](go.work), currently **Go 1.26.12**. If you use [mise or asdf](#development), you can install Go after cloning the repository in step 2.

Choose one container runtime.

| Runtime | Requirements | `config.toml` setting |
| --- | --- | --- |
| Windows + WSLC | WSL 2.9.3 or later with `wslc.exe` available in PowerShell; see [Microsoft's WSL container setup](https://learn.microsoft.com/en-us/windows/wsl/wsl-container) | `runtime = "wslc"` |
| Local Docker | [Docker Engine](https://docs.docker.com/engine/install/) or Docker Desktop in Linux container mode, with Docker CLI and [Buildx](https://docs.docker.com/build/buildx/) | `runtime = "docker"` |

Check the selected runtime from the same terminal that will start WeBridge:

```powershell
# Windows / WSLC
wsl --version
wslc --help
```

```sh
# Docker
docker info
docker buildx version
```

Workers target **linux/amd64**. ARM hosts require amd64 emulation; WeChat and debugger compatibility under emulation has not been verified. Docker must run locally: WeBridge connects to the ports it publishes on `127.0.0.1`, so remote Docker daemons are not supported.

Normal use does not require a host Node.js installation or a separate frontend build. Worker image builds compile the Go and Node components inside the image. The build environment needs network access to base images, Go modules, npm/Yarn packages, Debian packages and the official WeChat download.

### 2. Get the source and configure it

```sh
git clone https://github.com/QinYuuuu/WeBridge.git
cd WeBridge
```

For a first installation, copy [config.example.toml](config.example.toml) to `config.toml`. Preserve your existing configuration on upgrades.

PowerShell:

```powershell
Copy-Item config.example.toml config.toml
```

Linux shell:

```sh
cp config.example.toml config.toml
```

Edit `config.toml`. The example uses WSLC; **change `runtime` to `"docker"` when using Docker**.

```toml
port = 3780
runtime = "wslc" # Use "docker" for Docker Engine / Docker Desktop.
db_path = ""

WEBRIDGE_API_KEY = ""
MCP_TOKEN = ""

[network]
mode = "host"
proxy = ""
# proxy_ca = ".webridge/ca/yakit.cer"
```

| Setting | Meaning |
| --- | --- |
| `port` | Control-center port, default `3780`. Host mode binds to `127.0.0.1` |
| `runtime` | `wslc` or `docker`; when omitted, Windows defaults to WSLC and other platforms to Docker |
| `db_path` | SQLite path; empty selects `.webridge/instances-wslc.db` or `.webridge/instances-docker.db` |
| `WEBRIDGE_API_KEY` | Required credential for control-center requests to the Worker HTTP API |
| `MCP_TOKEN` | Required, separate credential for direct access to each Worker's MCP bridge |
| `network.mode` | Defaults to `host`. Workers keep the runtime's default network and publish API and MCP ports on host loopback. WSLC supports only this mode. Use Compose for Docker `internal` mode |
| `network.name` | Worker network for manual `internal` deployments, default `webridge-workers`. Compose sets `WEBRIDGE_WORKER_NETWORK`, which takes precedence |
| `network.proxy` | Leave empty for direct access or specify a reachable HTTP CONNECT or SOCKS5 proxy, e.g. `http://192.168.1.10:3128` or `socks5://192.168.1.10:1080` |
| `network.proxy_ca` | Optional proxy CA certificate path. With a proxy, omit it to discover a certificate in `.webridge/ca/`. Set it to `""` to disable discovery. A non-empty `WEBRIDGE_PROXY_CA` overrides this setting |

Set two independent random credentials in the file, or use the environment-variable examples below. Non-empty environment variables override file values. These credentials secure Worker connections; they do not add a login to the management console. Configuration is read from the working directory at startup, so restart the control center after editing it.

**Optional Worker proxy.** A non-empty `WEBRIDGE_PROXY_URL` environment variable overrides `network.proxy`. Omitting `network.proxy` keeps support for the legacy top-level `WEBRIDGE_PROXY_URL`. Include the port and omit credentials. Inside a container, `127.0.0.1` refers to that container.

**Windows + WSLC example.** If your MITM proxy on Windows supports HTTP CONNECT and listens on `0.0.0.0:8083`, set `proxy` in the existing `[network]` section of `config.toml` as shown below. The listen address `0.0.0.0` covers all IPv4 interfaces. The Worker can reach the proxy through [WSLC's default hostname for the Windows host](https://learn.microsoft.com/en-us/windows/wsl/wsl-container-settings), `host.wslc.internal`, without needing the host's LAN IP address.

```toml
proxy = "http://host.wslc.internal:8083"
```

**If the proxy decrypts HTTPS**, put one trusted public CA certificate in `.webridge/ca/` in PEM or DER format with a `.crt`, `.cer`, `.pem` or `.der` extension. Never include a private key. An empty or missing directory adds no trust. If multiple files match, set `proxy_ca` to one file using an absolute path or a path relative to the repository root.

Rebuild the Worker image before using a proxy CA for the first time. The control center reads the certificate at startup and saves a copy with each new instance. The Worker adds it to the container's system, NSS and Node.js trust settings. The host is unchanged. Only trust a proxy you allow to decrypt traffic. Apps with separate trust stores or certificate pinning may still reject connections.

When configured, the boot script uses `NET_ADMIN` to set up forwarding before dropping privileges and starting WeChat. Outbound IPv4 TCP connections must use the proxy, even if it goes offline. External IPv6 TCP is blocked. UDP and ordinary DNS queries stay outside the proxy. **Each instance keeps its original proxy and CA settings.** After a change, restart the control center and create a new instance.

### 3. Start the control center

After setting both credentials, choose the script for your shell. Both scripts switch to the repository root and run `go run ./apps/server` by default. Press `Ctrl+C` to stop the server.

Linux shell ([start.sh](start.sh))

```sh
./start.sh
```

PowerShell ([start.ps1](start.ps1))

```powershell
.\start.ps1
```

To use a server binary compiled in the repository root, run `./start.sh --use-binary` or `.\start.ps1 -UseBinary`.

If Windows PowerShell blocks scripts by default, run `powershell.exe -NoProfile -ExecutionPolicy RemoteSigned -File .\start.ps1`. This setting applies only to that process.

If you left the credentials blank in `config.toml`, run the following commands from the **repository root** to generate credentials for the current shell session and start the control center.

PowerShell (WSLC or Docker):

```powershell
$env:WEBRIDGE_API_KEY = [guid]::NewGuid().ToString("N")
$env:MCP_TOKEN = [guid]::NewGuid().ToString("N")
.\start.ps1
```

Linux shell (Docker; uses OpenSSL to generate credentials):

```sh
export WEBRIDGE_API_KEY="$(openssl rand -hex 32)"
export MCP_TOKEN="$(openssl rand -hex 32)"
./start.sh
```

Open [http://127.0.0.1:3780](http://127.0.0.1:3780), or the port you configured. The console automatically selects English or Simplified Chinese from your browser preferences; use the header selector to change it.

For repeated use, you can compile the control center once:

```powershell
# Windows
go build -o webridge-server.exe ./apps/server
.\webridge-server.exe
```

```sh
# Linux
go build -o webridge-server ./apps/server
./webridge-server
```

A compiled server does not need Go to run, but still needs the selected container CLI, configuration and repository build sources. Keep `apps/worker/` and `third_party/` available and keep the working directory at the repository root so **Build Worker image** can find them.

### 4. Build the Worker image

In the console, choose **Build Worker image → Start build**. Wait for the build to succeed before starting an instance. The build creates `webridge/wechat:local`, including WeChat, the Worker, WMPFDebugger and the MCP bridge. No prebuilt WeChat image is needed.

WeBridge uses short image names such as `debian:bookworm-slim` by default, so Docker builds can use the builder's existing Docker Hub mirror settings.

Because [WSLC currently lacks a global Docker Hub mirror setting](https://github.com/microsoft/WSL/issues/40951), WeBridge provides an optional `image_sources` setting under `[build]` in `config.toml`. If Docker Hub is slow or unreachable, list trusted registries in the order you want the control center to try them. If a base image pull fails, it tries the next registry.

In the same section, set `debian_mirrors` for Debian packages, `go_proxy` for Go modules, or `npm_registry` for npm and Yarn. If the npm mirror is unreachable, the build retries once with the original registries. See the [example configuration](config.example.toml) and restart the control center after making changes.

The first build needs access to `codeload.github.com` to extract the [debug protocol modules](third_party/README.md) from a pinned WMPFDebugger archive. Starting an instance requires no further download of these modules.

The Worker build always compiles Frida's Node binding, core and Gum from source. It downloads archives from `https://codeload.github.com/frida` by default and verifies their SHA-256 digests. To use a mirror, set `frida_source` under `[build]` to a base URL serving the same archives at `<base>/<repository>/tar.gz/refs/tags/<version>`. The build uses the Node image's headers and downloads the Frida toolchain and SDK.

Regular builds reuse cached base layers. When only the Worker code changes, a cache hit skips installation of WeChat, WMPFDebugger and the MCP bridge. To fetch a newer WeChat release, choose **Refresh base image**. This pulls upstream images and rebuilds the entire Worker image without using the build cache. Existing containers keep their original image.

Closing the dialog leaves the build running. **View build progress** reopens its log. Exiting the control center cancels an active build. WSLC and Docker use separate image stores, so build again after switching runtimes.

### Sign in and use an instance

1. Choose **Create instance**, enter a name and optionally enable debug logs. New instances are stopped by default.
2. Choose **Start** and wait for **Running**, then open **Details & login**.
3. Choose **Open preview**, scan the QR code with WeChat on your phone and confirm sign-in. If WeChat shows a saved-account screen, use **Take control** to continue its login flow.
4. Verify the current account in the WeChat main window. **Take control** lets you operate WeChat, open Mini Programs and use full screen. **Release control** restores read-only preview.

To separate overlapping windows while in control, hold **Alt** and drag anywhere in a window with the left mouse button. Click any visible part of a window to bring it to the front. Release Alt to select text normally.

Only one page can control an instance at a time. Closing preview leaves WeChat running. Debug logs may contain application data; enable them when troubleshooting. See the [Worker and preview guide](docs/wechat-launch.zh-CN.md) for implementation details and checks.

## Data and upgrades

| Action | Result |
| --- | --- |
| Stop an instance | Closes preview/control sessions and stops the container, preserving its WeChat data |
| Start it again | Reuses the container and its original image, credentials and port mappings; WeChat may request sign-in again |
| Delete an instance | Removes the container and its WeChat data; the deleted instance cannot be restarted |
| Close the control center | Leaves running instance containers running |
| Rebuild the Worker image | Makes the new image available to new containers; existing containers keep their original image |

SQLite holds instance metadata, operation history and saved container credentials. WeChat data lives in each container's writable layer, with no data volume mounted. **Copying SQLite alone does not back up WeChat data.** Use one control-center process per database, and separate databases for different runtimes or Docker daemons.

After updating the source, restart or rebuild the control center. If Worker or bundled debugger code changed, rebuild the Worker image and create a new instance to use it. Changing server credentials affects newly created instances; existing ones retain their saved credentials. Deleting an old instance discards its data, so validate the replacement first.

## Connect an AI agent

Use the platform's Streamable HTTP MCP endpoint: `http://127.0.0.1:3780/mcp`. Replace the port if you changed it. Clients that accept `mcpServers` can use:

```json
{
  "mcpServers": {
    "webridge": {
      "type": "http",
      "url": "http://127.0.0.1:3780/mcp"
    }
  }
}
```

1. Start an instance, sign in and open a Mini Program in WeChat.
2. Ask the agent to call `list_instances` and select the intended instance ID.
3. Refresh the client's tool list after an instance starts. The Worker connects automatically and selects AppService when you open a mini program in WeChat. Call `wmpf_status` with `instance_id` and wait for `appservice_state=READY`. Call `wmpf_start` if you need request hooks.

The platform always exposes `list_instances`, `get_instance` and `wmpf_status`; additional tools are discovered from reachable running Workers. The platform endpoint requires no token. The control center uses each instance's saved credentials when forwarding requests. Direct Worker MCP access requires that Worker's token. See the [MCP guide](docs/wmpf-debugger.zh-CN.md#平台-mcp) for direct connections and debugging details.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Startup says credentials are required | Set both `WEBRIDGE_API_KEY` and `MCP_TOKEN` in the root `config.toml` or the launching shell |
| Runtime unavailable | Run `wslc --help` or `docker info` in that same shell; for Docker, verify Linux container mode and a local daemon |
| Image unavailable or build failed | Build the Worker image in the selected runtime and inspect the log; verify network access to the build dependencies |
| Mini Programs or web links do not open in an older container | Update the control center and create a new instance; restarting preserves the old container settings |
| No Mini Program debugging tools / CDP connection | Open a Mini Program, refresh the MCP tool list and check the [debugger status and version compatibility](docs/wmpf-debugger.zh-CN.md#故障排查) |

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

## API

The management API uses the control-center address. It is separate from the authenticated Worker HTTP API described in the [Worker guide](docs/wechat-launch.zh-CN.md#worker-http).

| Request | Behavior |
| --- | --- |
| `GET /v1/instances` | List instances and the selected runtime |
| `POST /v1/instances` | Create an instance, e.g. `{"name":"Example","wmpf_debug_main":false}`; names are limited to 64 characters |
| `GET /v1/instances/{id}` | Read instance and live WeChat status; includes `worker_error` if the Worker cannot be queried |
| `POST /v1/instances/{id}/start`, `POST /v1/instances/{id}/stop` | Submit `{}`; return an operation and its `Location` |
| `DELETE /v1/instances/{id}` | Schedule container and instance removal |
| `GET /v1/operations/{id}` | Read an operation's progress and result |
| `GET`, `POST /v1/worker-image/build` | Read status and logs, submit `{}` for a cached build, or submit `{"refresh_base":true}` to refresh the base and rebuild the Worker image |
| `POST /v1/instances/{id}/previews` | Create a preview session |
| `GET /v1/instances/{id}/previews/{preview}/frame` | Fetch a PNG frame |
| `GET /v1/instances/{id}/previews/{preview}/control` | Upgrade to a WebSocket for desktop control |
| `DELETE /v1/instances/{id}/previews/{preview}` | Close a preview and release control |

POST requests use JSON and a 16–200 byte `Idempotency-Key`; deleting an instance also requires that key. Preview creation, frame requests and deletion share a per-page UUID in `X-Preview-Token`; the control WebSocket sends it as its first text message. See the [preview protocol](docs/wechat-launch.zh-CN.md#人工接管) for details.

## Development

The repository pins Go and Node.js versions in [`.tool-versions`](.tool-versions). Set up one of the following version managers in your shell, then run its commands from the repository root.

**[mise](https://mise.jdx.dev/getting-started.html)**

```sh
mise install
mise current
```

**[asdf](https://asdf-vm.com/guide/getting-started.html)** (skip any plugins you already have)

```sh
asdf plugin add golang https://github.com/asdf-community/asdf-golang.git
asdf plugin add nodejs https://github.com/asdf-vm/asdf-nodejs.git
asdf install
asdf current
```

When `.tool-versions` changes, run `mise install` or `asdf install` again.

With GNU Make installed, run `make` at the repository root to build the server, `make run` to start it from source, `make check` for static checks, or `make test` for tests.

Run `make build-server-image` to build the server image separately. After preparing the configuration, credentials and data directory as described in the Docker Compose deployment section, run `make docker-up` to start the server in the background. Compose reuses the existing image or builds it if missing.

The [Go workspace](go.work) contains the Server and Worker modules. The web console and noVNC assets are embedded in the server. Node.js 22.13+ is needed for development tooling:

```sh
npm ci
npm run check
npm test
npm run test:web
npm run validate
```

`test:web` uses Edge, or the browser specified by `CHROME_PATH`. Run `npm run build:novnc` after upgrading noVNC. After changing interfaces listed in `.mockery.yaml`, regenerate mocks with `make mocks-gen` or `go run github.com/vektra/mockery/v2@v2.53.8`.

The [architecture document](docs/architecture.md) includes future plans. The [historical session contract](packages/contracts/openapi.yaml) is separate from the instance API above.

## License

WeBridge's own code is licensed under the [MIT License](LICENSE). Third-party code and bundled assets retain their respective licenses, including the projects in [third_party/](third_party/README.md), the bridge's [GPL-2.0-only rules](third_party/wmpf-mcp-bridge/third_party/WMPFDebugger-MCP/NOTICE.md), and [noVNC](apps/server/web/vendor/novnc-LICENSE.txt). The MIT License does not grant rights to the WeChat client installed during Worker image builds.
