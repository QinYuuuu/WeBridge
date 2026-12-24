# Third-party projects

This directory holds upstream projects that the Worker image builds against. It is outside the npm workspaces. The L0 mock and the normal test suite run without any external checkouts.

Keep WeBridge integration code in `packages/` and independently runnable applications in `apps/`.

## Vendored sources

| Directory | License | Source | Used for |
| --- | --- | --- | --- |
| `WMPFDebugger/` | GPL-2.0-only | `QinYuuuu/WMPFDebugger`, branch `person-dev`, commit `2db589a` (upstream `evi0s/WMPFDebugger` 0.2.2 plus Linux WMPF 26281 offsets from PR #327) | Builds the Linux x64 debugger binary copied into the Worker image |
| `wmpf-mcp-bridge/` | MIT | `QinYuuuu/wmpf-mcp-bridge`, `main`, commit `78c5eeb` | Builds the containerized MCP bridge copied into the Worker image |

The Worker image build consumes these checkouts as build context only. `node_modules/`, `dist/`, local settings and captured reports are never copied into the image or committed here. Each directory keeps its upstream license and attribution; those licenses apply to that directory and its build output, not to WeBridge's own code.

The bridge retains upstream MCP token authentication. WeBridge publishes MCP only on the host loopback interface and saves the platform-supplied environment, including `MCP_TOKEN`, with each instance.

`WMPFDebugger` runs as a separate process and injects its hooks into `WeChatAppEx` with Frida. Redistributing the debugger binary (for example, sharing the built Worker image) keeps the GPLv2 source-availability obligation: point recipients at the source commit above and include the license shipped in the image under `/usr/share/doc/wmpfdebugger/`.
