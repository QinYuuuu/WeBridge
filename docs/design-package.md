# WeBridge design and contracts

Start with the [platform architecture](architecture.md). It brings the instance lifecycle, automation levels, authorization rules, acceptance tests and source review into one specification. The planned Go control plane manages one Linux container per WeChat instance. The [current Windows prototype](../README.md) runs locally.

## Reading guide

| File | Scope |
| --- | --- |
| [Platform architecture](architecture.md) | Deployment plan, instance API proposal, automation levels L0–L3 and acceptance matrix T01–T34 |
| [Worker startup guide](wechat-launch.zh-CN.md) | Linux verification plan and the existing Windows behavior |
| [OpenAPI draft](../packages/contracts/openapi.yaml) | Session, operation and evidence endpoints. Instance management still needs a contract |
| [TypeScript contracts](../packages/contracts/src/index.ts) | Adapter interfaces and capability names |
| [Compatibility profile](../configs/profiles/compatibility.example.json) | Example environment and capability records awaiting verification |
| [Validation report](../reports/validation_report.json) | Static checks for the contracts and examples |

## Integration

Keep the platform in charge of identity, instance ownership, worker selection and task authorization. Web and MCP clients use the same application service. Resolve the worker and profile from the authorized instance when adapting the session API. Use trusted services for consent and `TaskGrant` issuance.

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
