# Third-party projects

This directory holds upstream projects that the Worker image builds against. It is outside the npm workspaces. The L0 mock and the normal test suite run without any external checkouts.

Keep WeBridge integration code in `packages/` and independently runnable applications in `apps/`.

## Vendored sources

| Directory | License | Source | Used for |
| --- | --- | --- | --- |
| `WMPFDebugger/` | GPL-2.0-only | `QinYuuuu/WMPFDebugger`, branch `person-dev`, commit `2db589a` (upstream `evi0s/WMPFDebugger` 0.2.2 plus Linux WMPF 26281 offsets from PR #327) | Builds the Linux x64 debugger binary copied into the Worker image |
| `wmpf-mcp-bridge/` | MIT | `QinYuuuu/wmpf-mcp-bridge`, `main`, commit `78c5eeb` | Builds the containerized MCP bridge copied into the Worker image |

The Worker image build consumes these checkouts as build context only. `node_modules/`, `dist/`, local settings and captured reports are excluded from that context. Each directory keeps its upstream license and attribution.

### WMPFDebugger protocol modules

WeBridge omits `WMPFDebugger/src/third-party/` from the checkout and build context. The [Worker Dockerfile](../apps/worker/Dockerfile) downloads [evi0s/WMPFDebugger v0.2.2](https://github.com/evi0s/WMPFDebugger/tree/8171941c88d544cd5c9d70c024c0454695a41508/src/third-party) from `codeload.github.com`, verifies the archive's SHA-256 and extracts only that directory. When updating the protocol modules, update `WMPF_COMMIT`, the archive checksum and this upstream link together.

The [upstream copyright notice](WMPFDebugger/README.md#disclaimer) attributes these four JavaScript files to Tencent. The debugger executable in the Worker image still embeds them. Review their redistribution terms separately before publishing an image.

### Runtime integration

The bridge retains upstream MCP token authentication. WeBridge publishes MCP only on the host loopback interface and saves the platform-supplied environment, including `MCP_TOKEN`, with each instance.

`WMPFDebugger` runs as a separate process and injects its hooks into `WeChatAppEx` with Frida. Redistributing the debugger binary (for example, sharing the built Worker image) keeps the GPLv2 source-availability obligation: point recipients at the source commit above and include the license shipped in the image under `/usr/share/doc/wmpfdebugger/`.
