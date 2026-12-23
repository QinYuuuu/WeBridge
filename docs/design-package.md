# WeChat process bridge design package

Version 0.1 · December 22, 2026

This package describes how to integrate a web console, a WeChat process bridge, WMPF Mini Program debugging, and MCP tools into another project. It contains design files only. It includes no WeChat client, hook binaries, login credentials, or verified container images. See the [project README](../README.md) to run the local mock implementation.

## Reading order

Start with the [architecture and automation levels](architecture.md#33-automation-levels). Decide whether your project needs L1 login bridging, L2 runtime operations, or L3 end-to-end automation. Use the OpenAPI contract for application routes and the TypeScript interfaces for internal adapters.

The example compatibility profile deliberately disables production execution. Record actual file digests, versions, test evidence, and license review results before marking any capability as `verified`.

## Files

| File | Contents |
| --- | --- |
| [architecture.md](architecture.md) | Standalone design with 28 acceptance tests and upstream references |
| [openapi.yaml](../packages/contracts/openapi.yaml) | Draft OpenAPI 3.1.0 contract for the application API |
| [@webridge/contracts](../packages/contracts/src/index.ts) | TypeScript types and internal adapter interfaces with no runtime dependencies |
| [compatibility.example.json](../configs/profiles/compatibility.example.json) | Example environment and capability records awaiting verification |
| [validation_report.json](../reports/validation_report.json) | Static checks for the package, excluding real-client testing |

## Integration

Keep the design in the destination project's `docs` directory. Include both the OpenAPI file and the types in its shared contracts module. Reuse the existing identity system, approval service, and task queue. Implement the mock adapter and run contract tests before choosing a real adapter.

The public API has no endpoint for issuing your own grants. Use trusted identity services for device pairing, consent, and `TaskGrant` issuance. Web and MCP clients must share the application service and its client-control logic.

## Constraints

- Keep QR reads separate from refreshes. Never silently fall back to remote desktop or screenshot coordinates.
- Check account and target generations before execution. Keep arbitrary JavaScript, raw CDP, and hook ports unavailable by default.
- If a write's outcome is uncertain, preserve `UNKNOWN_EFFECT` and skip automatic retries.

The design records an upstream source review. The package has undergone no integration tests with real WeChat clients, Docker, hooks, or WMPF. Static validation only checks consistency within the documentation and contracts.

## Local type check

From the repository root, install dependencies with `npm ci` and run both checks.

```bash
npm run check
npm run validate
```

TypeScript checks development-time constraints. Validate API inputs against their schemas at runtime and enforce permissions and version checks inside the adapters.
