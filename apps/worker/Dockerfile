# Use short Docker Hub names by default so the builder can use its own mirrors.
ARG IMAGE_SOURCE=
ARG IMAGE_PREFIX=${IMAGE_SOURCE:+${IMAGE_SOURCE}/}
ARG DEBIAN_MIRRORS=

# Share the installer across the two Debian stages without shipping it.
# COPY heredocs preserve Windows line endings, so strip CR before running sh.
FROM scratch AS apt-helper
COPY <<'INSTALL' /apt-install.sh
#!/bin/sh
# Use the Bookworm image's suites and signing keys for every mirror. The slim
# images do not have a CA bundle until this step installs ca-certificates.
set -eu

download=
if [ "$1" = "--download" ]; then
    download=$2
    shift 2
fi

sources=/tmp/webridge.sources
trap 'rm -f "$sources"' EXIT

apt() {
    # Keep archives outside the path cleared by Debian's docker-clean hook.
    apt-get -o Dir::Etc::sourcelist="$sources" -o Dir::Etc::sourceparts=- \
        -o Dir::Cache::archives=/var/cache/webridge-apt \
        -o Acquire::Retries=1 -o Acquire::http::Timeout=15 "$@"
}

fetch() {
    apt update --error-on=any &&
        apt install -y --no-install-recommends --download-only "$@" &&
        { [ -z "$download" ] || (cd /tmp && apt download "$download"); }
}

for host in $DEBIAN_MIRRORS deb.debian.org; do
    echo "Debian packages from $host"
    sed "s|http://deb.debian.org/|http://$host/|g" /etc/apt/sources.list.d/debian.sources > "$sources"
    if fetch "$@"; then
        # Never retry a partially executed package installation on a new mirror.
        apt install -y --no-install-recommends --no-download "$@"
        exit 0
    fi
    echo "Could not fetch Debian packages from $host" >&2
done
exit 1
INSTALL

# Build the Worker entirely inside the image. Keep the Go version in sync with
# apps/worker/go.mod; only the executable is copied into the runtime stage.
FROM ${IMAGE_PREFIX}golang:1.26.12-bookworm AS worker-build
WORKDIR /src
ENV GOOS=linux GOARCH=amd64 CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local
COPY worker/go.mod worker/go.sum ./
# Leave the Go toolchain's default alone unless a proxy was requested.
ARG GOPROXY
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY worker/*.go ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -trimpath -buildvcs=false -o /out/webridge-worker .

# Build the Linux x64 WMPF debugger (single executable, embeds Frida and the
# per-version hook configs). The Node 24 image already includes Yarn Classic.
FROM ${IMAGE_PREFIX}node:24-bookworm-slim AS wmpfdebugger
# Frida falls back to a native build when its prebuilt binding is unavailable.
ARG DEBIAN_MIRRORS
RUN --mount=type=bind,from=apt-helper,source=/apt-install.sh,target=/tmp/apt-install.sh \
    --mount=type=cache,id=webridge-debugger-archives,target=/var/cache/webridge-apt,sharing=locked \
    --mount=type=cache,id=webridge-debugger-lists,target=/var/lib/apt/lists,sharing=locked \
    sed 's/\r$//' /tmp/apt-install.sh | sh -s -- \
        ca-certificates git build-essential python3 pkg-config ninja-build
WORKDIR /src
COPY wmpfdebugger/package.json wmpfdebugger/yarn.lock ./
# Use a local release archive when the builder cannot reach GitHub.
COPY worker/prebuilds/ /opt/prebuilds/
COPY worker/npm-registry.mjs /tmp/
ARG NPM_REGISTRY
RUN --mount=type=cache,target=/var/cache/yarn \
    --mount=type=cache,id=webridge-debugger-npm,target=/root/.npm \
    YARN_CACHE_FOLDER=/var/cache/yarn npm_config_frida_local_prebuilds=/opt/prebuilds \
    node /tmp/npm-registry.mjs yarn install --frozen-lockfile --prefer-offline
# Restore only the protocol modules from upstream WMPFDebugger v0.2.2.
ARG WMPF_COMMIT=8171941c88d544cd5c9d70c024c0454695a41508
ADD --checksum=sha256:0e9f1d376f8d530720399dda3c8a5e5af6bf96e2b67fc9d8310c1cf0d5adef6f \
    https://codeload.github.com/evi0s/WMPFDebugger/tar.gz/${WMPF_COMMIT} /tmp/wmpf.tar.gz
RUN tar -xzf /tmp/wmpf.tar.gz --strip-components=1 "WMPFDebugger-${WMPF_COMMIT}/src/third-party" \
    && rm /tmp/wmpf.tar.gz
COPY wmpfdebugger/ ./
RUN yarn build && ./dist/wmpfdebugger --help >/dev/null

# Build the MCP bridge and keep only its production dependencies.
FROM ${IMAGE_PREFIX}node:22-bookworm-slim AS wmpf-mcp
WORKDIR /src
COPY wmpf-mcp-bridge/package.json wmpf-mcp-bridge/package-lock.json ./
COPY worker/npm-registry.mjs /tmp/
ARG NPM_REGISTRY
RUN --mount=type=cache,id=webridge-bridge-npm,target=/root/.npm \
    node /tmp/npm-registry.mjs npm ci --prefer-offline --no-audit --no-fund
COPY wmpf-mcp-bridge/ ./
RUN --mount=type=cache,id=webridge-bridge-npm,target=/root/.npm \
    npm run build && node /tmp/npm-registry.mjs npm prune --omit=dev --no-audit --no-fund --prefer-offline

# Shared WeChat environment. Keep Worker sources out of the base layers.
FROM ${IMAGE_PREFIX}debian:bookworm-slim AS base

# The upstream package only declares its font dependency.
ARG DEBIAN_MIRRORS
RUN --mount=type=bind,from=apt-helper,source=/apt-install.sh,target=/tmp/apt-install.sh \
    --mount=type=cache,id=webridge-base-archives,target=/var/cache/webridge-apt,sharing=locked \
    --mount=type=cache,id=webridge-base-lists,target=/var/lib/apt/lists,sharing=locked \
    sed 's/\r$//' /tmp/apt-install.sh | sh -s -- --download tigervnc-scraping-server \
        ca-certificates openssl libnss3-tools curl dbus-daemon fonts-noto-cjk tini iptables redsocks \
        xauth x11-utils xvfb libxdamage1 libxrandr2 libjpeg62-turbo \
        libasound2 libatomic1 libegl1 libgbm1 libgl1 libgtk-3-0 libnss3 \
        libpulse0 libsecret-1-0 libxkbcommon-x11-0 libxss1 libxtst6 libstdc++6 \
        libxcb-cursor0 libxcb-icccm4 libxcb-image0 libxcb-keysyms1 \
        libxcb-randr0 libxcb-render-util0 libxcb-shape0 libxcb-xinerama0 \
    && cd /tmp \
    && dpkg-deb -x tigervnc-scraping-server_*.deb /tmp/tiger \
    && install -m 755 tiger/usr/bin/X0tigervnc /usr/bin/X0tigervnc \
    && install -D -m 644 tiger/usr/share/doc/tigervnc-scraping-server/copyright /usr/share/doc/tigervnc-scraping-server/copyright \
    && X0tigervnc -version \
    && rm -rf /tmp/tiger /tmp/tigervnc-scraping-server_*.deb

# Install the Linux x86_64 package from the official WeChat download URL.
RUN curl -fsSL --retry 3 -o /tmp/wechat.deb \
        https://dldir1v6.qq.com/weixin/Universal/Linux/WeChatLinux_x86_64.deb \
    && dpkg -i /tmp/wechat.deb && rm /tmp/wechat.deb \
    && test -x /usr/bin/wechat

RUN useradd --create-home --uid 10001 worker \
    && install -d -o worker -g worker -m 0700 /home/worker/wmpf \
    && install -d -m 0755 /opt/wmpf-mcp /usr/share/doc/wmpfdebugger /usr/share/doc/wmpf-mcp

# Debugger: self-contained SEA, GPLv2 notice and source pointer.
COPY --from=wmpfdebugger --chmod=0755 /src/dist/wmpfdebugger /usr/local/bin/wmpfdebugger
COPY --from=wmpfdebugger /src/LICENSE /usr/share/doc/wmpfdebugger/LICENSE
COPY --from=wmpfdebugger /src/README.md /usr/share/doc/wmpfdebugger/README.md

# Bridge: Node runtime, compiled ESM, production dependencies, bundled rules.
COPY --from=wmpf-mcp --chmod=0755 /usr/local/bin/node /usr/local/bin/node
COPY --from=wmpf-mcp /src/package.json /opt/wmpf-mcp/package.json
COPY --from=wmpf-mcp /src/dist /opt/wmpf-mcp/dist
COPY --from=wmpf-mcp /src/node_modules /opt/wmpf-mcp/node_modules
COPY --from=wmpf-mcp /src/rules /opt/wmpf-mcp/rules
COPY --from=wmpf-mcp /src/third_party /opt/wmpf-mcp/third_party
COPY --from=wmpf-mcp /src/LICENSE /usr/share/doc/wmpf-mcp/LICENSE

# Even --help extracts Frida into $HOME. Keep the smoke test cache out of the image.
RUN node --version \
    && HOME=/tmp /usr/local/bin/wmpfdebugger --help >/dev/null \
    && rm -rf /tmp/.wmpfdebugger

LABEL webridge.wmpf.port=43827
LABEL webridge.wmpf=1
EXPOSE 43827

FROM base AS runtime
COPY wmpf-boot.sh /usr/local/bin/webridge-wmpf-boot
# Windows build contexts can contain CRLF, which breaks the Linux shebang.
RUN sed -i 's/\r$//' /usr/local/bin/webridge-wmpf-boot \
    && sh -n /usr/local/bin/webridge-wmpf-boot \
    && chmod 0755 /usr/local/bin/webridge-wmpf-boot

USER worker
WORKDIR /home/worker
ENV DISPLAY=:99 XAUTHORITY=/home/worker/.Xauthority LANG=C.UTF-8

# Instance configuration arrives via environment variables.
ENV WEBRIDGE_WORKER_PORT=23100
LABEL webridge.worker.port=${WEBRIDGE_WORKER_PORT}
LABEL webridge.worker.environment=1
LABEL webridge.worker.proxy=1
LABEL webridge.worker.proxy-ca=1
COPY --from=worker-build --chmod=0755 /out/webridge-worker /usr/local/bin/webridge-worker
HEALTHCHECK --interval=2s --timeout=2s --retries=5 CMD curl --noproxy '*' -fsS --max-time 1 "http://127.0.0.1:$WEBRIDGE_WORKER_PORT/health" >/dev/null
# A previous shutdown can leave the private display's PID lock behind.
CMD ["tini", "-g", "--", "sh", "-ec", "umask 077; rm -f /tmp/.X99-lock; touch \"$XAUTHORITY\"; exec xvfb-run -f \"$XAUTHORITY\" -s '-screen 0 1280x720x24 -nolisten tcp' dbus-run-session -- /usr/local/bin/webridge-worker"]
