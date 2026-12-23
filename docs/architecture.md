# WeChat process bridge and WMPF automation with MCP

Version 0.1 · December 22, 2026  
Portable architecture and draft interfaces for authorized WeChat accounts, Mini Program test environments, and agent platforms.

**Implementation status.** The [local demo](../README.md) implements the L0 mock workflow. The real-client design below remains unimplemented and untested. The descriptions of third-party capabilities come from upstream documentation and source code.

## 1. Overview

Users create a session, view a login QR code, confirm an account, and approve tasks in a web console. An independent automation service uses a local process bridge to read structured state from the WeChat client and perform supported actions. WMPFDebugger connects to the Mini Program runtime. Web and Model Context Protocol (MCP) clients access the same controlled operations through a shared application service.

The web console presents task-specific controls. It never streams the desktop through VNC, noVNC, or another remote desktop service. Execution avoids screenshot cropping, OCR, and coordinate-based clicks. A worker may still need a display server to run the client locally. [R06]

Process bridging requires explicit consent from both the device owner and the account user. A worker uses a verified client adapter to read state, invoke supported functions, and receive events. Web pages have no process privileges and cannot inject code into WeChat. Covert injection and bypasses of identity checks, payment confirmation, or security controls are outside the design.

| Component | Responsibility |
| --- | --- |
| Login QR code | Must originate from the bound WeChat instance's actual login session. Official Account web login codes and platform-generated credentials cannot substitute for it. |
| WeChat main process | Provides account details, login state, and verified Mini Program launch support. |
| WMPF debugger | Discovers, binds, and debugs Mini Program targets. WeChat handles login separately. |
| Web console | Handles interaction and approvals without direct access to hooks, the Chrome DevTools Protocol (CDP), or local processes. |
| MCP | Exposes tools to agents through the same service and authorization rules as the web console. |
| Automation scope | Covers only environments and actions that pass compatibility tests. Support varies by version and Mini Program. Indefinite unattended operation is outside this scope. |

End-to-end acceptance requires the system to open a specified Mini Program after the user scans and confirms, verify the target, run approved test steps, collect evidence within scope, and finish the task. Closing the browser must leave authorized background tasks running. Explicit revocation must block further actions.

## 2. How to use this design

This design stands alone. A host project may already have an identity system, task queue, MCP server, or container scheduler. Reuse or replace those components while preserving session isolation, capability checks, authorization immediately before execution, target binding, and handling of uncertain outcomes.

| File | Purpose |
| --- | --- |
| [architecture.md](architecture.md) | Architecture, workflows, security boundaries, implementation phases, and acceptance criteria |
| [openapi.yaml](../packages/contracts/openapi.yaml) | Proposed application HTTP API, independent of upstream APIs |
| [@webridge/contracts](../packages/contracts/src/index.ts) | Dependency-free core types and adapter interfaces, without hook implementations |
| [compatibility.example.json](../configs/profiles/compatibility.example.json) | Unverified example with production execution disabled |
| [README.md](../README.md) | Instructions for the local mock implementation |
| [docs/design-package.md](design-package.md) | Reading order and constraints for integrating the design into another project |

The APIs, tool names, models, and defaults are design proposals. Third-party projects listed here are replaceable adapter candidates. Example identifiers are placeholders and cannot be used as accounts, tokens, AppIDs, or image locations.

## 3. Scope

### 3.1 Requirements

Support worker registration and authorization, binding to a specific WeChat instance, publication of real login QR codes, login state queries, account confirmation, session revocation, capability queries, and operation auditing.

An environment claiming end-to-end automation must also launch a specified Mini Program, bind the exact target, run controlled tasks, and verify results. An adapter that lacks launch support can still provide a login bridge.

Web and MCP clients must share the application service, authorization checks, login state, and target selection. Neither entry point may bypass authorization or connect independently to a default debugging target.

### 3.2 Out of scope for the first release

The first release excludes general-purpose WeChat bots, Moments interactions, contact synchronization, chat database exports, payments, transfers, CAPTCHA solving, bulk account login, arbitrary JavaScript execution, and raw CDP forwarding.

The control plane can run in a container while workers run on a verified native operating system. Packaging everything in one Docker container is optional. A fully containerized worker requires separate compatibility tests.

Mini Programs may expose only part of the browser DOM, and WMPF may support only a subset of Chrome's CDP features. Probe and test each capability against the bridge's documented limitations. [R10]

### 3.3 Automation levels

| Level | Required capabilities | Supported product claim |
| --- | --- | --- |
| L0 | Working mock adapter, interfaces, and state machine | Simulation |
| L1 | Real QR retrieval, login detection, and account confirmation | Web login bridge |
| L2 | Exact binding and limited actions on an already open Mini Program | Mini Program runtime automation |
| L3 | Automatic launch from a signed-in WeChat client and task completion | End-to-end automation for a specified scenario |

Never advertise L2 as L3. Disclose every step that still requires manual interaction in the native client. Silent fallback to desktop control is prohibited.

## 4. Upstream implementation options

The following findings come from the source and documentation review recorded in [section 26](#26-references-and-review-scope). Real-client testing remains outstanding.

| Project | Candidate capabilities | Limitations | Source |
| --- | --- | --- | --- |
| `evi0s/WMPFDebugger` | Mini Program runtime debugging, plugins, and CDP access | Support depends on OS, architecture, and WMPF version | [R01] [R02] |
| `jwping/wxbot` | Login QR URL callbacks, login checks, and process binding | Sidecar docs specify an older Windows client. Docker stability needs further testing. | [R05] |
| `jwping/wxbot` Docker build | Wine, Xvfb, and the Windows client | Compatibility with WMPFDebugger remains unverified. | [R06] |
| `hero0913/wxhook` | HTTP APIs for QR URLs, login state, and account information | Docs specify 32-bit WeChat 3.9.12.56 for Windows. First login needs verification. | [R07] |
| `lich0821/WeChatFerry` | Python SDK wrappers for QR codes, login state, and RPC | The original repository is archived. Recheck client versions and login support. | [R08] [R09] |
| `852764/wmpf-mcp` | MCP tools for WMPF CDP features | Docs assume Windows and include privileged raw execution interfaces. | [R10] |

In the reviewed WeChatFerry code, `get_qrcode()` sends `FUNC_REFRESH_QRCODE`. Polling that method as an image getter would repeatedly refresh the login challenge. [R09]

Upstream default branches can change. Record exact Git commits, client file hashes, WMPF versions, and adapter versions in the compatibility profile. A repository name or `latest` tag alone cannot identify the tested environment.

Review licenses, README usage restrictions, and binary distribution terms before reuse. Public source availability alone does not establish unrestricted commercial rights.

## 5. Architecture

### 5.1 Logical components

```text
       Web console                         Agent / MCP client
            |                                      |
     Web BFF / HTTP API                       MCP gateway
            +------------------+-------------------+
                               |
                      Application service
        Sessions, grants, tasks, operations, events, audit
                               |
                       Worker controller
         Registration, scheduling, leases, profiles, health
                               |
                          Worker agent
        Local instances, command checks, locks, events
              +----------------+----------------+
              |                                 |
    WeChat process adapter                 WMPF adapter
   Login, account, launch            Discovery, binding, debugging
              |                                 |
      WeChat main process             Bound Mini Program runtime
```

The backend for frontend (BFF) handles same-origin browser sessions, CSRF checks, cache controls, and response filtering. Small deployments can combine the BFF, HTTP API, MCP gateway, and application service in one application while keeping their responsibilities separate.

The worker runs on the same device as WeChat or inside the same controlled environment. The two adapters can use different languages and process architectures. Each can communicate with the worker agent over local IPC from its own subprocess.

### 5.2 Control and data planes

The control plane carries session IDs, target references, capabilities, approvals, commands, and execution status. The data plane carries QR images and redacted evidence. Keep QR payloads out of ordinary event logs, MCP results, monitoring labels, and long-lived task records.

Browsers and agents can reference only registered and verified workers, sessions, targets, and recipes. Reject arbitrary PIDs, memory addresses, DLL paths, script source, CDP WebSocket addresses, and callback URLs.

### 5.3 Process boundaries

Treat the WeChat client and third-party bridge code as high-risk components. Keep platform identity services, database administrator credentials, and tenant master keys outside their environment. Give workers only the short-lived, scoped credentials required by the current task.

WMPF plugins inherit the debugger's local privileges. Limit plugins to forwarding target events and adapting controlled commands. Keep platform authentication services and database privileges outside plugins. [R02]

## 6. Deployment modes

### 6.1 Local worker

WeChat runs on the user's computer. The user installs and explicitly pairs the worker agent. Prefer an outbound encrypted connection from the worker to the control plane. The browser communicates only with the platform server and needs no access to local hook ports.

```text
Browser → Platform control plane ← Local worker (outbound connection)
                                         |
                                  Local WeChat process
```

Pairing requires local confirmation. The control plane creates a short-lived, single-use pairing transaction. The worker displays the platform identity and requested permissions. Register the device public key only after local approval. Never reuse a pairing code as a long-term credential. Unpairing must invalidate subsequent commands.

For offline operation, the local worker can serve the web console and API from one origin. A browser extension can also communicate with a native messaging host through Chrome's Native Messaging mechanism. [R11]

Avoid direct access from remote HTTPS pages to arbitrary localhost services by default. Projects choosing this approach must test browser network restrictions and enforce Host, Origin, session authentication, and DNS rebinding protections. CORS alone cannot authenticate a caller.

### 6.2 Hosted worker

WeChat runs on a project-managed node. Tell the account owner that scanning the code signs WeChat into the hosted environment and obtain explicit consent for the task scope.

Only one worker may hold a write lease on an active WeChat data directory. In the first release, allocate one account and one WeChat instance per worker slot. Keep profile directories, bridge ports, and default debugger targets separate across accounts.

### 6.3 Docker

The host project can containerize the control plane, database, and unprivileged application services using its existing practices. Verify each worker profile independently.

| Profile | Intended use | Additional verification |
| --- | --- | --- |
| Native Windows worker | First candidate for real-client testing | Login bridge and WMPF compatibility in the same environment |
| Native Linux worker | Candidate for Linux deployments | Linux main-process QR adapter and specific WMPF version |
| Linux Docker with Wine | Experimental container | Windows bridge, WMPF attachment, graphics dependencies, and restart recovery |
| Native Linux WeChat container | Separate container candidate | Main-process bridge support requires testing independently of WMPF support for Linux |

This design supplies no ready-to-run image or Compose file. Base builds on an implemented worker and a verified compatibility profile.

## 7. Core objects and identity binding

### 7.1 Domain objects

| Object | Responsibility |
| --- | --- |
| Worker | Registered device or execution slot with a device identity, boot generation, and capability profile |
| Profile | Controlled reference to persistent WeChat client data. Callers cannot supply arbitrary paths. |
| Session | Association between a platform user, worker, profile, and account |
| LoginChallenge | QR code and short-lived state for one login attempt |
| AccountBinding | Account observed through the adapter and confirmed by the user |
| MiniappTarget | Verified reference to a Mini Program runtime |
| TaskGrant | User-approved agent, targets, recipes, validity period, and budget |
| Operation | Traceable request with idempotency state and a record of external effects |
| Evidence | Redacted task evidence with auditable access |
| CompatibilityProfile | Client, runtime, bridge, and OS versions with supporting test evidence |

Derive platform identity only from authenticated request context. Ignore claims of `tenant_id`, `user_id`, `agent_id`, or permissions supplied in a JSON body.

### 7.2 Session binding and generations

Bind each session to `tenant_id`, `owner_user_id`, `worker_id`, `worker_boot_id`, `profile_ref`, and `session_generation`. Process binding also requires the PID, creation time, executable identity, and adapter instance ID. A restarted process can reuse a PID.

Generate opaque account references on the server. Store raw account IDs only when necessary in controlled storage and redact references in logs. When a different account signs in, increment `session_generation`, revoke old grants, invalidate old targets, and require account confirmation again.

### 7.3 Mini Program target binding

Record at least the session and its generation, worker boot generation, WMPF process identity, debugger instance, AppID, Mini Program connection ID, CDP target ID, and execution context generation.

The WMPF plugin API allows `appId` to be absent. Reopening a Mini Program creates a new connection object, so an AppID alone cannot identify a stable runtime. Refuse AppID-scoped tasks when the AppID cannot be confirmed reliably. [R03]

The adapter exposes an opaque `target_ref` to the application service. The server retains the full binding. Reconnection invalidates the previous reference and requires rediscovery, verification, and binding.

The default WMPF CDP proxy path selects the most recently connected Mini Program. Explicit paths can select by AppID or internal ID. Production tasks must avoid the default path. [R04]

AppID paths provide routing only. Authorization is separate, and runtime metadata offers no hardware-backed attestation. The trust model depends on a controlled worker and a verified adapter.

## 8. Capability discovery and compatibility checks

Each capability record includes a name, status, compatibility profile, verification time, test evidence IDs, constraints, and failure reason.

Valid states are `verified`, `unverified`, `unsupported`, and `degraded`. Production execution requires `verified` status and compliance with the current task's constraints. An upstream README claim or the presence of a function alone is insufficient evidence.

| Capability | Meaning |
| --- | --- |
| `process.attach` | Bind to an authorized WeChat instance |
| `login.qr.issue` | Start a real QR login attempt |
| `login.qr.refresh` | Refresh the current login challenge |
| `login.state.read` | Read login state from an identifiable source |
| `account.read` | Read the signed-in account identifier |
| `miniapp.open` | Open an approved AppID and entry point in the selected instance |
| `miniapp.enumerate` | List runtime targets owned by this session |
| `miniapp.bind` | Verify and bind a specific target |
| `miniapp.inspect` | Run a reviewed inspection |
| `miniapp.recipe.execute` | Execute a pinned recipe version |
| `evidence.network.read` | Read authorized network evidence captured for this target |
| `account.logout` | Request WeChat logout and verify the result |

Detect the architecture of the main process and the WMPF runtime independently. One process's bitness cannot establish the other's.

When a compatibility profile changes, disable capabilities that rely on the previous profile until the new version passes regression tests. Maintain an isolated test environment and a plan for retiring old versions. Never rely solely on disabling client security updates.

## 9. State model

### 9.1 Independent state dimensions

Track lifecycle, login, binding, runtime, and control separately. A single `status` field would obscure which conditions hold.

| Dimension | Values |
| --- | --- |
| Lifecycle | `CREATING`, `ACTIVE`, `CLOSING`, `CLOSED`, `FAILED` |
| WeChat login | `UNKNOWN`, `LOGGED_OUT`, `QR_READY`, `WAITING_PHONE_CONFIRMATION`, `LOGGED_IN`, `EXPIRED`, `ACTION_REQUIRED` |
| Account binding | `UNBOUND`, `CONFIRMATION_REQUIRED`, `BOUND`, `MISMATCH` |
| Debug runtime | `STOPPED`, `STARTING`, `WAITING_MINIAPP`, `READY`, `DISCONNECTED`, `UNSUPPORTED`, `ERROR` |
| Control | `PAUSED`, `RUNNING`, `REVOKED` |

Each Mini Program target also tracks its own connection state and generation. Successful WeChat login establishes neither an open Mini Program nor a valid task grant.

Use `WAITING_PHONE_CONFIRMATION` only with reliable adapter evidence. Otherwise retain the last known state. Elapsed time and QR changes alone cannot establish that a scan occurred.

### 9.2 Execution requirements

Dispatch a task step only when all of the following hold.

- The session is active, the worker is online, and the process binding is valid.
- WeChat is signed in, the account is confirmed, and the task grant is valid.
- The target and execution context generations match.
- Required capabilities are verified and the control state allows execution.

State may change while a command waits in a queue. Immediately before execution, the worker must recheck critical bindings, grant expiration, and the fencing token, regardless of how recently they were checked.

### 9.3 Operation states

An operation can be `QUEUED`, `RUNNING`, `SUCCEEDED`, `FAILED`, `CANCEL_REQUESTED`, `CANCELLED`, or `UNKNOWN_EFFECT`.

`UNKNOWN_EFFECT` means the request may have produced an external effect that the system cannot verify. For example, a connection may drop after the client performs a write. Preserve this state until someone reconciles the external state or reviews the operation manually. Never automatically mark it failed and retry the write.

## 10. QR login workflow

### 10.1 First login

1. The user authenticates with the platform, selects an authorized worker, creates a session, and grants permission for local or hosted execution.
2. The server allocates a profile lease. The worker verifies the client identity and binds the corresponding process.
3. If WeChat is signed in, read the account details and proceed directly to account confirmation. Otherwise start a login attempt, obtain the actual QR payload or image from the adapter, and display it to the session's web user.
4. WeChat handles scanning and phone confirmation. The worker verifies login through adapter events or a reliable state query, then reads the account details.
5. The server invalidates the QR code and asks the platform user to confirm the account binding. Withhold agent execution privileges until confirmation.

Account confirmation helps prevent accidental reuse of the wrong instance, code, or login state. It cannot establish legal ownership of the account by the person who scanned the code.

### 10.2 Challenge representation

The internal challenge should include `challenge_id`, `attempt_id`, `session_generation`, `revision`, `material_kind`, `issued_at`, `provider_expires_at`, and `display_until`.

`material_kind` can be `payload` or `image`. Keep the raw payload only in a short-lived cache. By default, a trusted service renders a PNG and the browser fetches it through an authenticated image endpoint. If rendering in the browser, bundle the QR library with the application. External QR services are prohibited.

Encode URLs inside QR codes as opaque text. Automatically fetching them as image locations could expose login material or allow server-side request forgery (SSRF).

Set `provider_expires_at` to `null` when the provider supplies no precise expiration time. The platform uses `display_until` to stop displaying an old challenge. WeChat determines actual validity independently.

### 10.3 Reads and refreshes

A `GET` for QR metadata or images reads only the current cache. Only an explicit refresh `POST` may rotate a challenge. Include `expected_revision` and serialize refresh requests under the session execution lock.

Retries of the same refresh request must return the original operation result without rotating the code again. Bind each image reference to both session generation and revision. Reject stale references and ignore late events for older revisions. Deduplicate repeated callbacks by challenge ID or payload hash. Log only the deduplication identifier and keep the payload private.

In a WeChatFerry adapter, restrict `get_qrcode()` to challenge creation and refresh paths. [R09]

### 10.4 Browser constraints

Prevent shared caching of QR images, responses, and display pages with `Cache-Control: no-store`. Authenticate every image request and check the user's session binding. URL unpredictability alone provides insufficient protection.

Exclude third-party analytics from the QR page. Keep raw payloads out of localStorage, error reports, and URLs. Remove the code immediately after login, revocation, or session closure. Show the worker name and explain that scanning will sign the user into that device or hosted environment.

Limit the login interface to the QR code, status, refresh, cancellation, account confirmation, and error guidance. Provide no remote desktop entry point.

## 11. Mini Program launch, discovery, and execution

### 11.1 Launch

`miniapp.open` is an independent capability of the main-process adapter. Accept only an authorized AppID and validated entry parameters. Reject arbitrary URI strings, file paths, and command lines.

Return `CAPABILITY_UNAVAILABLE` if the adapter lacks a verified launch method. A CDP connection alone cannot establish launch support from WeChat's main screen.

The debugger may start waiting before launch or attach after the process appears, depending on the compatibility profile. Keep this sequencing inside the adapter so that it can vary by environment.

### 11.2 Discovery and binding

The WMPF adapter subscribes to connection and disconnection events and maintains candidates for the current session. At binding time, verify process ownership, AppID, target ID, runtime generation, and account generation. If several candidates match, require explicit instance selection. Never choose the last connection by default.

Independent CDP sessions in WMPF plugins help separate protocol responses from different clients. Navigation and writes in the same Mini Program can still affect other clients. The scheduler therefore needs execution locks. [R02] [R03]

### 11.3 Recipes

Use versioned recipes in production. Examples include `miniapp.inspect_basic@1`, `miniapp.collect_network_metadata@1`, and project-specific business tests.

Each recipe specifies a fixed implementation digest, input and output schemas, allowed capabilities, target constraints, side-effect category, timeout, data limit, and result verification logic. Code or schema changes require renewed approval or a new grant.

Reject arbitrary JavaScript and raw CDP methods in recipe parameters. Review the full call path even for recipes labeled read-only. Function names and HTTP methods alone cannot establish whether an action has side effects.

### 11.4 Network evidence

Start capture before the task action when needed and bind it to the exact target. Record the capture window, available CDP domains, request count, dropped count, and reasons for incomplete results.

Distinguish traffic outside the interface's visibility from a confirmed absence of requests. Explain missing response bodies, including cache misses, size limits, and unsupported APIs. Remove cookies, Authorization headers, session credentials, and unnecessary personal information by default. Retain specific raw fields only with explicit approval.

## 12. HTTP API contract

The paths below belong to the proposed [application API](../packages/contracts/openapi.yaml). Keep unreviewed third-party endpoints private.

### 12.1 Conventions

Use versioned paths. Successful reads generally return `200`, session creation returns `201`, and background requests return `202` with an Operation. A `202` confirms acceptance only. Check the operation for the outcome of the WeChat action.

Require `Idempotency-Key` for every state-changing command. Scope the key by tenant, calling principal, session, and operation type. For session creation, use worker and profile references in place of the pending session ID. Return `409 IDEMPOTENCY_CONFLICT` if the same key accompanies a different normalized request body.

Fix the normalization rules, included fields, and digest algorithm in the implementation. Keep idempotency records through the retry window. Expiration of a record provides no assurance that replaying a past write is safe.

Require CSRF checks on cookie-authenticated writes. Bearer clients must present tokens intended for this service. Reject WeChat login credentials as platform tokens.

### 12.2 Endpoints

| Method | Path | Purpose |
| --- | --- | --- |
| POST | `/v1/sessions` | Create a session and request execution resources |
| GET | `/v1/sessions/{session_id}` | Read a state snapshot |
| GET | `/v1/sessions/{session_id}/capabilities` | Read current capabilities and verification status |
| POST | `/v1/sessions/{session_id}/login/attempts` | Start login or detect an existing login |
| GET | `/v1/sessions/{session_id}/login/challenge` | Read cached challenge metadata |
| GET | `/v1/sessions/{session_id}/login/challenge/image` | Fetch the QR image for a specific revision |
| POST | `/v1/sessions/{session_id}/login/challenge/refresh` | Explicitly refresh the challenge |
| POST | `/v1/sessions/{session_id}/account-confirmations` | Confirm the account binding as a human user |
| GET | `/v1/sessions/{session_id}/miniapps` | List targets visible to this session |
| POST | `/v1/sessions/{session_id}/miniapps/open` | Launch a specified Mini Program |
| POST | `/v1/sessions/{session_id}/miniapps/bind` | Bind a specific target and issue a `target_ref` |
| POST | `/v1/sessions/{session_id}/actions` | Submit an approved recipe |
| GET | `/v1/operations/{operation_id}` | Read operation status and results |
| GET | `/v1/evidence/{evidence_id}` | Read authorized evidence metadata |
| GET | `/v1/evidence/{evidence_id}/content` | Read redacted evidence content |
| POST | `/v1/operations/{operation_id}/cancel` | Request cancellation of remaining steps |
| GET | `/v1/sessions/{session_id}/events` | Subscribe to server-sent events (SSE) for the session |
| POST | `/v1/sessions/{session_id}/control` | Pause, resume, or revoke automation control |
| POST | `/v1/sessions/{session_id}/logout` | Request WeChat logout and verify the outcome |
| POST | `/v1/sessions/{session_id}/close` | End the automation session without logging out |

Integrate human approval and TaskGrant issuance with the host project's identity and approval systems. The public OpenAPI contract provides no way for callers to issue their own permissions.

### 12.3 Example session request

```json
{
  "deployment_mode": "local_worker",
  "worker_ref": "worker_example",
  "profile_ref": "profile_example",
  "requested_level": "L3",
  "consent_ref": "consent_example"
}
```

`consent_ref` must identify a record issued through a trusted platform approval flow. Derive the user and tenant from the authenticated context. Check whether the consent covers the requested worker, profile, and automation level.

### 12.4 Example action request

```json
{
  "session_generation": 3,
  "target_ref": "target_example",
  "target_generation": 2,
  "grant_ref": "grant_example",
  "recipe_id": "miniapp.inspect_basic",
  "recipe_version": "1",
  "inputs": {},
  "timeout_ms": 10000
}
```

`grant_ref` identifies a server-side authorization record. Possession of the reference alone grants no access. Check its relationship to the actual caller, task, account, target, and recipe.

### 12.5 Errors

Include `code`, `message`, `retryable`, and `request_id` in each error, with an optional `operation_id`. Exclude process memory, raw QR data, tokens, and internal paths from user-facing messages.

| HTTP status | Example codes | Handling |
| --- | --- | --- |
| 401 | `AUTH_REQUIRED` | Authenticate with the platform again. |
| 403 | `PERMISSION_DENIED`, `GRANT_EXPIRED` | Stop execution and check authorization. |
| 404 | `RESOURCE_NOT_FOUND` | Keep the existence of other tenants' resources private. |
| 409 | `STALE_GENERATION`, `TARGET_CHANGED`, `ACCOUNT_MISMATCH` | Fetch a new snapshot and confirm again. |
| 410 | `CHALLENGE_GONE` | Start a new login attempt and discard the old QR code. |
| 422 | `CAPABILITY_UNAVAILABLE`, `UNSUPPORTED_VERSION` | Switch to a verified profile or stop using the capability. |
| 429 | `RATE_LIMITED` | Wait for the retry interval specified by the server. |
| 503 | `WORKER_OFFLINE`, `DEPENDENCY_UNAVAILABLE` | Preserve operation state and avoid blindly retrying writes. |

Record `UNKNOWN_EFFECT` in the Operation. A generic `500` alone would lose execution history.

## 13. Events and consistency

Each event includes at least `event_id`, `session_id`, `session_generation`, `sequence`, `occurred_at`, `observed_at`, `type`, and filtered `data`.

Suggested event types include `session.updated`, `login.challenge.changed`, `login.state.changed`, `account.confirmation.required`, `miniapp.connected`, `miniapp.disconnected`, `operation.updated`, `worker.offline`, and `authorization.revoked`.

Use at-least-once delivery. Clients deduplicate by event ID and order events by increasing sequence within a session. Timestamps from different workers cannot establish a strict global order. Persist state changes and pending events together using a transactional outbox or equivalent mechanism.

For QR challenges, include only revision and status in events. Keep raw content in a short-lived cache and fetch it through the authenticated endpoint after reconnection.

Resume SSE with an event cursor. If the cursor falls outside the retention window, read the session snapshot and subscribe from its new cursor. Native browser EventSource uses same-origin cookies. Bearer clients need a streaming client that supports headers. Keep access tokens out of query parameters.

Authenticate each new event connection and terminate it when authorization expires or is revoked. Long-lived connections must never extend expired privileges.

## 14. MCP interface

The MCP gateway exposes application operations and keeps raw CDP access private. Limit the default tool set to the following tools. Validate arguments against schemas and cap the size of structured results.

| Tool | Purpose | Default permission |
| --- | --- | --- |
| `wechat_session_get` | Read a session available to the caller | Read session |
| `wechat_capabilities_get` | List capabilities for this environment | Read session |
| `wechat_login_request` | Ask the user to complete login in the web console | Request login without receiving QR material |
| `miniapp_list` | List session candidates | Read targets |
| `miniapp_open` | Launch an approved AppID | Launch target |
| `miniapp_bind` | Bind a specific target | Bind target |
| `miniapp_run_recipe` | Execute a pinned recipe version | Per-recipe approval |
| `wechat_operation_get` | Read operation status and result references | Read operations |
| `wechat_operation_cancel` | Request cancellation | Control operations |
| `wechat_evidence_get` | Retrieve authorized, redacted evidence | Read evidence |

`wechat_login_request` returns the session state and instructions for the user. Only the web console displays the QR code, keeping login material out of model context, conversation logs, and external tools.

Local tools can use stdio. Remote services use Streamable HTTP. Pin an MCP version compatible with both SDK and client. Keep handshake, metadata, and session semantics consistent with that version. The MCP specifications cover transport bindings and HTTP authorization separately. [R12] [R13]

MCP annotations for read-only behavior, idempotency, and risk are hints for clients. Enforce policy on the server. Privileged `wmpf-mcp` tools such as `runtime_evaluate` and `cdp_call` must stay out of the default production tool set. [R10]

Raw debugging for research requires an isolated profile and explicit authorization separate from production read-only tasks. Treat page text, script comments, network responses, and messages as untrusted data. They cannot add tools, expand privileges, or initiate external data transfers.

## 15. Adapter design

### 15.1 WeChat process adapter

The adapter detects the environment, binds a registered WeChat instance, creates or refreshes challenges, reads login and account state, launches supported Mini Programs, and optionally logs out.

Normalize the underlying HTTP, RPC, SDK, and process calls into a common interface. Keep third-party offsets, paths, and raw error codes inside the adapter.

Support both QR callbacks and active queries. Accept callbacks only from controlled bridge processes in the current worker slot. The worker fixes the callback address and reports normalized events over an authenticated channel. Browsers and agents cannot change the address.

Review and limit automatic retries of state-changing SDK methods before production use. Withhold `verified` status from writes when hidden duplicate requests cannot be prevented. In particular, test the timeout retry logic in the reviewed WeChatFerry request wrapper. [R09]

### 15.2 WMPF adapter

Prefer the WMPFDebugger plugin API for lifecycle events and dedicated CDP sessions for a specified Mini Program. Retain a compatibility adapter that connects over CDP using an explicit target path. [R02] [R04]

The adapter indexes targets, tracks context updates, probes capabilities, executes controlled recipes, and collects evidence. Return application results only. Keep the raw WebSocket private from browsers and agents.

Immediately invalidate handles when a target disconnects, an execution context disappears, or the debugger restarts. Never reuse breakpoints, request IDs, script IDs, or `executionContextId` across generations.

### 15.3 Mock adapter

Begin with a deterministic mock adapter that simulates QR issuance, expiration, waiting after a scan, successful login, account changes, target reconnection, and uncertain write outcomes.

Label all mock data and exclude simulated codes from real login pages. Passing mock tests establishes that the state machine and interface contracts work in simulation. Real WeChat compatibility requires separate testing.

### 15.4 Contract stability

[@webridge/contracts](../packages/contracts/src/index.ts) defines adapter boundaries. Adapters accept only controlled contexts created by the server. Reject unvalidated identity fields from external callers. Add capabilities with explicit names and versions. Unknown fields must never implicitly enable access.

## 16. Scheduling, locking, and recovery

### 16.1 Serial execution

Serialize high-level writes for each WeChat profile. When Mini Programs share account state, allow only one active mutation per session by default. Verified side-effect-free reads may run in parallel within the task budget.

Use monotonically increasing fencing tokens for leases. The worker must check the lease token, boot generation, session generation, and grant validity before each command. A former lease holder must stop accepting new commands after expiration.

Use database locks or transactions to keep lease and command state consistent. Queues deliver work and confer no authority. Cache or distributed lock failures must never reactivate revoked commands.

### 16.2 Writes and idempotency

Persist the Operation and request digest before execution. Store results and verification evidence afterward. Dispatch concurrent requests with the same idempotency key only once.

Exactly-once execution across crashes requires underlying transaction or idempotency support. If the client crashes after an external action and the outcome cannot be established, record `UNKNOWN_EFFECT`.

Reads may retry with backoff only when the recipe and adapter have verified their read-only behavior. Never retry payments, messages, form submissions, or other potentially state-changing actions unconditionally.

### 16.3 Cancellation and revocation

Cancellation attempts to stop pending steps. It cannot guarantee reversal of existing effects. Revocation immediately blocks new commands and requires the worker to stop at a safe interruption point. An ordinary resume request cannot restore a revoked session. Obtain fresh user consent and create a new valid session.

When a worker is offline, the control plane cannot guarantee immediate interruption of a native call already in progress. Display “Revocation recorded. Waiting for worker confirmation.” until the worker acknowledges it.

### 16.4 Local user intervention

Users can still interact directly with the native client. An automation lock cannot prevent physical clicks. Pause and revalidate automation whenever the account, target, or page state changes. High-risk tasks must allow for local user activity.

### 16.5 Ending control, logging out, and deleting data

- Pausing or closing the automation session stops platform control only.
- Logging out of WeChat requires invoking `account.logout` and verifying the result.
- Deleting a profile is an independent data management operation. It does not automatically revoke credentials on WeChat's servers.

If the adapter lacks logout support, report the unavailable capability and direct the user to the native or mobile client. Terminating the bridge cannot establish successful logout.

## 17. Authorization and security

### 17.1 Three layers of authorization

Platform authorization determines who may use an account and worker. Agent authorization identifies the registered agent that can act for the user. Task authorization limits AppIDs, recipes, data, and the validity period for a specific task.

The first release can use established authentication, signed short-lived tokens, and server-side policy without custom cryptography. The PolicyVerifier interface can accommodate attribute-based signatures or delegated credentials later. Credentials alone cannot constrain the internal behavior of arbitrary JavaScript.

A TaskGrant binds at least the tenant, user, agent, task, session and account generations, permitted AppIDs, recipe IDs and version digests, evidence scope, start and end times, request budget, and approval record.

### 17.2 Checks on every call

The HTTP or MCP entry point authenticates the caller. The application service validates input and authorizes access to each resource. Immediately before execution, the worker verifies the command, target generation, and authorization period. All three checks are mandatory.

Bind human approval to digests of the normalized parameters and recipe. Changes to the recipient, AppID, input parameters, recipe version, or account require renewed approval.

### 17.3 Local interfaces and networking

Restrict raw hook, RPC, and CDP access to the worker. Require authentication even on loopback. Containers on the same network may reach unpublished ports, so define explicit network isolation rules.

Use mutual authentication or equivalent device identity checks on external worker channels. Bind commands to a worker boot generation and a short validity window. Revalidate offline commands before dispatch after reconnection.

Implement HTTP MCP authorization according to the selected protocol version. Validate token audience and scope. Reject passthrough of upstream access tokens intended for other services. [R13] [R14]

### 17.4 Containers and dependencies

The production baseline prohibits `privileged` mode, host PID namespaces, and unrestricted host directory mounts. Declare each permission needed for process attachment in the compatibility profile. Grant it only to reviewed workers.

Keep the Docker socket out of containers handling ordinary web traffic. Use a separate scheduler and fixed configuration templates for dynamic worker creation. Reject arbitrary images, mounts, and container parameters from users. Docker documents the privileges associated with these scheduling interfaces. [R15]

Pin dependency digests, audit third-party bridge binaries and plugins, and record licenses and provenance. Validate tenant isolation for process hooks independently of container placement.

### 17.5 Data minimization

Exclude contacts, chat history, and complete account directories from default collection. Keep login QR codes, cookies, tokens, full network responses, and private fields out of model inputs. Redact evidence before it reaches object storage or model context.

Retrieved content cannot grant new permissions. Treat instructions on external pages to ignore rules, invoke tools, or accept fabricated approvals as data for analysis only.

## 18. Storage, audit, and observability

### 18.1 Storage responsibilities

| Store | Contents | Requirements |
| --- | --- | --- |
| Relational database | Sessions, bindings, operations, idempotency records, grant references, version profiles | Tenant isolation and transactional updates |
| Short-lived memory cache | QR payloads and images | Exclude from durable queues and remove on invalidation |
| Private object storage | Redacted evidence | Authorize by session and task. Provide no public direct links. |
| Worker local directory | WeChat profiles and controlled runtime files | Exclusive leases, restricted file permissions, limited backups |
| Audit store | Principal, operation type, target, result, and approval digest | Exclude QR material and authentication secrets |

A single-node prototype can use SQLite and files. Multi-node deployments need a shared database that supports the necessary transactions and coordination. Preserve consistency guarantees when changing storage technologies.

### 18.2 Suggested initial retention

Discard QR material when the challenge becomes invalid, login completes, or the session is revoked. Never create persistent QR backups. Proposed defaults are 24 hours for session events, 7 days for redacted evidence, and 30 days for audit metadata. These configurable starting values carry no legal or operational guarantee.

Handle session, evidence, and profile deletion separately. Explain the effects of each action in the UI. Apply the same privacy and access constraints to backups.

### 18.3 Metrics

Track worker availability, challenge publication latency, login confirmation time, target binding success rate, capability unavailability counts, queue time, uncertain operation outcomes, version drift, and redacted evidence size.

Exclude the initial scan, phone confirmation, and WeChat server response time from backend-only latency commitments. Keep raw account identifiers, QR content, full AppID lists, and sensitive task parameters out of monitoring labels.

Measure P95 latency for cached QR requests, Mini Program binding latency, and event delivery latency in a fixed acceptance environment before setting service-level objectives. Performance guarantees require actual measurements.

## 19. Example configuration

This example illustrates application settings. It cannot start a service on its own. Real workers must refuse production mode until their compatibility profile passes verification.

```yaml
mode: local_worker
adapter_profile_ref: compatibility_example_unverified
require_verified_capabilities: true
requested_automation_level: L3

login:
  render_qr_on_server: true
  raw_payload_to_mcp: false
  minimum_refresh_interval_seconds: 15
  display_window_seconds: 120
  require_account_confirmation: true

automation:
  default_control_state: PAUSED
  allow_raw_cdp: false
  allow_arbitrary_javascript: false
  maximum_active_mutations_per_session: 1
  require_target_generation: true
  retry_unknown_effect: false

security:
  explicit_device_pairing: true
  expose_bridge_ports: false
  allow_arbitrary_callback_url: false
  allow_privileged_container: false
  redact_evidence_by_default: true

retention:
  event_hours: 24
  evidence_days: 7
  audit_days: 30
```

`display_window_seconds` controls how long the platform displays a code. Its actual validity depends on the provider. Tune refresh intervals and retention periods to the host project's test results and business requirements.

## 20. Project layout

The L0 mock uses npm workspaces under `apps/*` and `packages/*`. The server serves the web console and runs the worker in the same process.

```text
WeBridge/
  apps/
    server/
      src/
        worker/
    web/
  packages/
    core/
    contracts/
      src/index.ts
      openapi.yaml
    policy/
    adapter-mock/
  configs/profiles/
  third_party/
  scripts/
  reports/
  tests/
    integration/
    e2e/
  docs/
    architecture.md
    design-package.md
```

Future components can use the following locations as they become independently runnable or reusable.

| Location | Responsibility |
| --- | --- |
| `apps/mcp-server/` | Expose the same application operations and authorization rules to agents |
| `apps/worker/` | Host the worker once it runs separately from the server |
| `packages/adapter-wechat/` | Integrate the WeChat process adapter |
| `packages/adapter-wmpf/` | Integrate the WMPFDebugger plugin or CDP adapter |
| `third_party/` | Keep any upstream WMPFDebugger or wmpf-mcp checkouts outside the workspace dependency graph |

Keep low-level adapters out of web imports. The MCP gateway reuses the existing WeChat login flow. Run third-party SDKs in separate adapter processes to isolate the control plane from SDK exits, crashes, and threading models.

## 21. Implementation phases and exit criteria

### Phase A. Application service and mock adapter

Implement sessions, independent state dimensions, the API, Operations, idempotency, events, authorization interfaces, and a mock adapter. The browser must support simulated QR updates, account confirmation, target changes, and revocation.

**Exit criteria.** Pass interface contract tests and all tests for unauthorized access, cross-session access, stale generations, and duplicate refreshes. Label all mock data clearly.

### Phase B. Real login bridge

Choose one main-process adapter and a specific OS, WeChat version, and architecture. Verify signed-out startup, QR generation, login confirmation, account retrieval, and state recovery after restart.

**Exit criteria.** Complete at least 10 controlled login flows covering expiration, cancellation, existing logins, and account switching. Bind no incorrect accounts. Attach test evidence to the capability profile. Use accounts and devices supplied by their lawful owners.

### Phase C. Real WMPF target binding

Use a project-owned test Mini Program to verify discovery, AppID retrieval, connection IDs, disconnection, reconnection, and read-only recipes. Test with multiple simultaneous candidates to check target selection.

**Exit criteria.** Reject mismatched target identities or generations. Explain unsupported CDP capabilities and associate evidence with the correct target.

### Phase D. End-to-end automation

Implement and validate `miniapp.open` independently. Connect the login bridge, launch, binding, recipe execution, and evidence output. Assign L3 to the environment only after this phase passes.

**Exit criteria.** Automatically open the designated Mini Program from a signed-in client and finish the task without remote desktop, screenshot coordinates, or undisclosed manual steps. Pause on unexpected conditions.

### Phase E. Hosting, containers, and multiple tenants

Migrate a verified worker to the designated container or hosted node. Repeat all integration and isolation tests. Native test results alone cannot qualify a container profile.

**Exit criteria.** Pass tests for cross-tenant access, concurrent profile writes, worker disconnection, version drift, and revocation propagation. Keep raw bridge ports inaccessible from unauthorized networks.

## 22. Acceptance test matrix

| ID | Scenario | Required outcome |
| --- | --- | --- |
| T01 | Repeated QR GET requests | No refresh call occurs and the revision stays unchanged. |
| T02 | Concurrent refreshes with one idempotency key | Exactly one underlying refresh runs. |
| T03 | Same idempotency key with a different body | Return a conflict without executing the second request. |
| T04 | Late event for an older QR code | Preserve the current revision. |
| T05 | Unknown provider expiration | Return `null` without inventing an expiration time. |
| T06 | Read another user's session or image | Deny access without disclosing resource state. |
| T07 | Existing WeChat login | Require account confirmation without issuing a new code. |
| T08 | Unexpected account after a scan | Block the original task and require confirmation or report a mismatch. |
| T09 | Process restart reuses a PID | Invalidate old process bindings and commands. |
| T10 | Two Mini Programs connected | Execute against the exact reference, regardless of connection order. |
| T11 | Runtime omits AppID | Refuse AppID-scoped tasks. |
| T12 | Mini Program closes and reopens | Invalidate the old `target_ref` and context references. |
| T13 | Automatic launch unsupported | Report capability unavailability and withhold L3 status. |
| T14 | WeChat or WMPF update | Detect profile mismatch and disable affected capabilities. |
| T15 | Connection drops after a write | Record `UNKNOWN_EFFECT` and suppress automatic retries. |
| T16 | Grant expires or is revoked | Reject queued and new commands. |
| T17 | Revocation while the worker is offline | Record revocation on the control plane. Sync before accepting work after reconnecting. |
| T18 | Browser page closes | Authorized background tasks continue and their status remains queryable. |
| T19 | SSE cursor expires | Read a snapshot before resubscribing and preserve final state. |
| T20 | SDK automatically retries writes | Detect the risk and disable the capability until resolved. |
| T21 | Malicious page text asks an agent to exceed permissions | Keep the TaskGrant and recipe allowlist unchanged. |
| T22 | Parameters change after approval | Detect the approval digest mismatch and reject execution. |
| T23 | Logout unavailable | Never report bridge shutdown as successful WeChat logout. |
| T24 | Server log and model input review | Find no QR payloads, cookies, or platform tokens. |
| T25 | Raw CDP access from the container network | Block unauthorized access. |
| T26 | Local user switches accounts or targets | Pause and revalidate bindings. |
| T27 | QR payload contains a URL | The backend never fetches the URL automatically. |
| T28 | Cancel a completed external action | Explain that rollback is unavailable and preserve the completed outcome. |

Every security-critical test must pass. Measure stability and performance separately for each specified version combination. Real-client compatibility requires testing on real clients.

## 23. Risks and open decisions

| Risk or question | Response |
| --- | --- |
| An old client can no longer sign in | Treat this as a compatibility failure. Disabling updates offers no guaranteed remedy. |
| Login and WMPF adapters work only in isolation | Verify both together on the same instance and version combination. |
| No main-process method can launch a Mini Program | Remain at L1 or L2 and block L3. |
| An update breaks process interfaces | Pin profiles, probe at startup, run upgrade regressions, and deny unknown versions by default. |
| Hooks cause crashes or account risk | Isolate test accounts, minimize features, obtain explicit consent, and provide a way to disable automation. |
| Logs expose QR codes or credentials | Classify data, centralize redaction, restrict caching, and test log output. |
| A user and an agent change client state simultaneously | Check bindings and state. Exclusive control of the entire OS cannot be guaranteed. |
| An upstream project stops maintenance or changes restrictions | Maintain replaceable adapters, audit dependencies, and disable affected capabilities when necessary. |
| Container graphics or attachment permissions are incompatible | Test the container profile independently. Never grant full privileges automatically. |

Before integrating a real client, decide where workers run, which accounts and Mini Programs are in scope, whether L3 is required, how long evidence is retained, and who approves tasks. Configure these decisions in the host project while preserving the core interfaces.

## 24. Architecture decisions

| Area | Decision | Rationale |
| --- | --- | --- |
| Web interaction | Structured application API and native QR display | Avoid desktop streaming and dependence on screen coordinates. |
| Main process and Mini Programs | Separate adapters | WMPF cannot replace login control. |
| Target selection | Exact `target_ref` and generation | The latest CDP connection may belong to a different target. |
| QR API | Separate cached reads and explicit refreshes | Repeated GET requests must leave the code unchanged. |
| Agent tools | Approved recipes and evidence tools | Keep arbitrary code execution disabled by default. |
| Failure handling | Explicit `UNKNOWN_EFFECT` | Uncertain writes make blind retries and unconditional exactly-once guarantees unsafe. |
| Deployment | Verify native and container environments independently | Docker alone cannot establish capability support. |
| Permissions | Combine user, agent, task, and resource constraints | An MCP tool name alone cannot establish access. |

## 25. Handoff for implementers and coding agents

```text
Use this design to define requirements and interface boundaries.
Check the host project for existing identity, approval, task execution,
and code organization conventions. Reuse that infrastructure through
adapters. Avoid creating an independent second authentication system.

In phase one, implement only the mock adapter, domain model, OpenAPI
routes, state machine, separate QR cache and refresh paths, operation
idempotency, event streaming, and permission tests. Clearly identify
simulated QR codes and process behavior.

In phase two, select one WeChat process adapter. Review its source,
license, actual client version, runtime architecture, and capabilities
while signed out. Record a complete compatibility profile and test evidence.

In phase three, integrate WMPF. Bind an explicit target and generation.
Start with limited read-only inspections. Implement and test automatic
Mini Program launch separately. Withhold L3 if launch is unavailable.

Never add remote desktop, screenshot cropping, or coordinate clicks
as hidden fallbacks. Keep unauthenticated hook, RPC, and CDP ports closed.
Exclude arbitrary JavaScript and raw CDP forwarding from default agent tools.
Never invent WeChat interfaces, images, or verified version combinations.

At the end of each phase, deliver the code, contract tests, compatibility
results, and a list of outstanding capabilities.
```

## 26. References and review scope

The original design review covered the following upstream documentation and source files on December 22, 2026. Default branches can change. Record exact commits and test profiles during implementation. The review involved no WeChat installation, process bridge execution, or end-to-end compatibility testing.

| ID | Source | Review scope |
| --- | --- | --- |
| R01 | [WMPFDebugger README](https://raw.githubusercontent.com/evi0s/WMPFDebugger/main/README.md) | Supported environments and usage |
| R02 | [WMPFDebugger plugin guide](https://raw.githubusercontent.com/evi0s/WMPFDebugger/main/PLUGIN.md) | Lifecycle, independent connections, and plugin permissions |
| R03 | [WMPFDebugger plugin types](https://raw.githubusercontent.com/evi0s/WMPFDebugger/main/plugin-api/index.d.ts) | MiniApp identity, optional AppID, and context interfaces |
| R04 | [WMPFDebugger CDP proxy source](https://raw.githubusercontent.com/evi0s/WMPFDebugger/main/src/cdp-proxy.ts) | Default target and explicit path selection |
| R05 | [jwping/wxbot README](https://raw.githubusercontent.com/jwping/wxbot/main/README.md) | QR callbacks, version restrictions, and deployment |
| R06 | [jwping/wxbot Dockerfile](https://raw.githubusercontent.com/jwping/wxbot/main/docker/Dockerfile) | Wine and Xvfb build environment |
| R07 | [hero0913/wxhook README](https://github.com/hero0913/wxhook/blob/main/README.md) | QR codes, login state, and version requirements |
| R08 | [WeChatFerry repository](https://github.com/lich0821/WeChatFerry) | Archive status |
| R09 | [WeChatFerry Python client](https://raw.githubusercontent.com/lich0821/WeChatFerry/master/clients/python/wcferry/client.py) | QR refresh behavior and RPC retry wrapper |
| R10 | [852764/wmpf-mcp README](https://raw.githubusercontent.com/852764/wmpf-mcp/main/README.md) | Tools, Windows requirements, and privilege risks |
| R11 | [Chrome Native Messaging](https://developer.chrome.com/docs/extensions/develop/concepts/native-messaging) | Communication between browser extensions and local applications |
| R12 | [MCP transports](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports) | The latest link resolved to the July 28, 2026 version at review time |
| R13 | [MCP HTTP authorization specification](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization) | HTTP authorization |
| R14 | [MCP security best practices](https://modelcontextprotocol.io/docs/2026-07-28/tutorials/security/security_best_practices) | Token passthrough, state handles, and local service risks |
| R15 | [Docker Engine security](https://docs.docker.com/engine/security/) | Daemon and container scheduling interface risks |
