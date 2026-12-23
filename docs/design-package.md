# WeBridge design and contracts

The [Go control center](../README.md) manages isolated containers running WeChat for Linux on Xvfb. The [architecture](architecture.md) covers the current instance lifecycle and future WeChat integration, authorization and automation.

## Reading guide

| File | Scope |
| --- | --- |
| [Platform architecture](architecture.md) | Deployment plan, instance API proposal, automation levels L0–L3 and acceptance matrix T01–T34 |
| [Worker startup guide](wechat-launch.zh-CN.md) | Linux verification plan and historical Windows behavior |
| [OpenAPI draft](../packages/contracts/openapi.yaml) | Historical session, operation and evidence endpoints. The [instance API](../README.md#api) is separate |
| [TypeScript contracts](../packages/contracts/src/index.ts) | Adapter interfaces and capability names |
| [Compatibility profile](../configs/profiles/compatibility.example.json) | Example environment and capability records awaiting verification |
| [Validation report](../reports/validation_report.json) | Static checks for the contracts and examples |

## Integration

The current service runs locally without access control. For future remote deployments, keep identity, worker selection and task authorization in the control center. Web and MCP clients should use the same application service.

Record client versions, file digests, test evidence and license review results before enabling a capability. Verify login and Mini Program operations together on the same instance before relying on their combination. The example profile disables production execution.

## Local checks

Run these commands from the repository root.

```bash
npm ci
npm run check
npm test
npm run validate
```

The static validation report covers schema examples, routes and profile consistency. Record real-client and container results separately against the architecture's acceptance matrix.
