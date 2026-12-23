/**
 * Draft internal contracts for the WeChat process bridge and WMPF automation via MCP, v0.1.
 * These types are specific to this project and independent of WeChat, WMPFDebugger, and third-party SDKs.
 * Process attachment, QR retrieval, authentication, and task execution are outside this file.
 * Trusted services must construct every context. Never deserialize one directly from a caller's request.
 */

export type JsonValue =
  | null
  | boolean
  | number
  | string
  | JsonValue[]
  | { [key: string]: JsonValue };
export type JsonObject = { [key: string]: JsonValue };
export type IsoTimestamp = string;
export type OpaqueRef = string;
export type Sha256 = string;

export type DeploymentMode = "local_worker" | "hosted_worker";
export type AutomationLevel = "L0" | "L1" | "L2" | "L3";
export type Architecture = "x86" | "x86_64" | "arm64" | "unknown";
export type CapabilityStatus = "verified" | "unverified" | "unsupported" | "degraded";
export type CapabilityName =
  | "process.attach"
  | "login.qr.issue"
  | "login.qr.refresh"
  | "login.state.read"
  | "account.read"
  | "miniapp.open"
  | "miniapp.enumerate"
  | "miniapp.bind"
  | "miniapp.inspect"
  | "miniapp.recipe.execute"
  | "evidence.network.read"
  | "account.logout";

export interface CapabilityRecord {
  name: CapabilityName;
  status: CapabilityStatus;
  compatibility_profile_ref: OpaqueRef;
  verified_at: IsoTimestamp | null;
  evidence_refs: OpaqueRef[];
  constraints: string[];
  reason: string | null;
}

export interface AuthenticatedPrincipal {
  tenant_id: OpaqueRef;
  user_id: OpaqueRef;
  actor_type: "human" | "agent" | "service";
  agent_id: OpaqueRef | null;
  authenticated_at: IsoTimestamp;
}

export interface ProcessIdentity {
  pid: number;
  started_at: IsoTimestamp;
  image_sha256: Sha256;
  architecture: Architecture;
  executable_ref: OpaqueRef;
}

export interface EnvironmentFingerprint {
  os: "windows" | "linux" | "macos";
  os_version: string;
  execution_runtime: "native" | "wine";
  worker_architecture: Architecture;
  wechat_version: string | null;
  wechat_architecture: Architecture;
  wechat_image_sha256: Sha256 | null;
  wmpf_version: string | null;
  wmpf_architecture: Architecture;
  wmpf_image_sha256: Sha256 | null;
  process_adapter_ref: OpaqueRef;
  process_adapter_revision: string;
  wmpf_adapter_ref: OpaqueRef;
  wmpf_debugger_revision: string;
  container_image_digest: string | null;
}

/** Trusted command context. The worker must recheck authorization and generations before each execution. */
export interface CommandContext {
  principal: AuthenticatedPrincipal;
  worker_id: OpaqueRef;
  worker_boot_id: OpaqueRef;
  session_id: OpaqueRef;
  session_generation: number;
  operation_id: OpaqueRef;
  command_id: OpaqueRef;
  consent_ref: OpaqueRef;
  grant_ref: OpaqueRef | null;
  policy_revision: string;
  /** A monotonically increasing integer encoded as a decimal string to preserve precision in JSON. */
  fencing_token: string;
  deadline_at: IsoTimestamp;
  signal: AbortSignal;
}

export type SessionLifecycle = "CREATING" | "ACTIVE" | "CLOSING" | "CLOSED" | "FAILED";
export type LoginState =
  | "UNKNOWN"
  | "LOGGED_OUT"
  | "QR_READY"
  | "WAITING_PHONE_CONFIRMATION"
  | "LOGGED_IN"
  | "EXPIRED"
  | "ACTION_REQUIRED";
export type AccountBindingState = "UNBOUND" | "CONFIRMATION_REQUIRED" | "BOUND" | "MISMATCH";
export type RuntimeState =
  | "STOPPED"
  | "STARTING"
  | "WAITING_MINIAPP"
  | "READY"
  | "DISCONNECTED"
  | "UNSUPPORTED"
  | "ERROR";
export type ControlState = "PAUSED" | "RUNNING" | "REVOKED";

export interface SessionSnapshot {
  session_id: OpaqueRef;
  session_generation: number;
  deployment_mode: DeploymentMode;
  worker_ref: OpaqueRef;
  worker_boot_id: OpaqueRef | null;
  profile_ref: OpaqueRef;
  requested_level: AutomationLevel;
  verified_level: AutomationLevel | null;
  lifecycle: SessionLifecycle;
  login_state: LoginState;
  account_binding_state: AccountBindingState;
  runtime_state: RuntimeState;
  control_state: ControlState;
  account_ref: OpaqueRef | null;
  account_display_label: string | null;
  compatibility_profile_ref: OpaqueRef | null;
  event_cursor: string | null;
  updated_at: IsoTimestamp;
}

export interface LoginObservation {
  state: LoginState;
  source: "provider_event" | "provider_query";
  observed_at: IsoTimestamp;
  reliable: boolean;
  reason: string | null;
}

/**
 * For short-lived internal transport only. Keep out of audit logs, the event outbox, and model context.
 * Treat payload_bytes as opaque QR data. Never automatically fetch a URL it contains.
 */
export type LoginChallengeMaterial = {
  attempt_id: OpaqueRef;
  provider_challenge_ref: string | null;
  issued_at: IsoTimestamp;
  provider_expires_at: IsoTimestamp | null;
} & (
  | { kind: "payload"; payload_bytes: Uint8Array }
  | { kind: "image"; image_bytes: Uint8Array; content_type: "image/png" }
);

export type ChallengeIssueResult =
  | { disposition: "ready"; material: LoginChallengeMaterial }
  | { disposition: "pending"; attempt_id: OpaqueRef }
  | { disposition: "already_logged_in"; observation: LoginObservation };

/** Public metadata excludes the raw QR payload. */
export interface LoginChallengeMetadata {
  challenge_id: OpaqueRef;
  attempt_id: OpaqueRef;
  session_id: OpaqueRef;
  session_generation: number;
  revision: number;
  issued_at: IsoTimestamp;
  provider_expires_at: IsoTimestamp | null;
  display_until: IsoTimestamp;
  render_path: string;
  status: "active" | "expired" | "consumed" | "cancelled";
}

export interface AccountIdentity {
  /** Generated by the server or a trusted worker. It grants no user permissions. */
  account_ref: OpaqueRef;
  masked_display_label: string;
  observed_at: IsoTimestamp;
  source: "provider_event" | "provider_query";
}

/** Resolve only through the worker registry. Reject PIDs and paths supplied directly by web clients. */
export interface RegisteredProcessSelection {
  profile_ref: OpaqueRef;
  executable_ref: OpaqueRef;
  expected_process: ProcessIdentity | null;
  allow_start: boolean;
}

export interface OpenMiniappInput {
  app_id: string;
  /** Registered entry point ID. Arbitrary URI strings and executable commands are forbidden. */
  entry_ref: OpaqueRef | null;
  parameters: JsonObject;
}

export interface OpenMiniappReceipt {
  requested_app_id: string;
  accepted_at: IsoTimestamp;
  /** An accepted request does not guarantee that a target has appeared or a task has succeeded. */
  status: "accepted" | "already_open";
}

export interface TargetCandidate {
  candidate_ref: OpaqueRef;
  app_id: string | null;
  miniapp_connection_id: string;
  cdp_target_id: string;
  runtime_generation: number;
  identity_status: "verified" | "unverified";
  connected: boolean;
  observed_at: IsoTimestamp;
}

export interface TargetBinding {
  target_ref: OpaqueRef;
  session_id: OpaqueRef;
  session_generation: number;
  target_generation: number;
  account_ref: OpaqueRef;
  app_id: string;
  candidate_ref: OpaqueRef;
  bound_at: IsoTimestamp;
}

/** Internal to the worker. Never return this to the browser. */
export interface InternalTargetBinding extends TargetBinding {
  worker_boot_id: OpaqueRef;
  wechat_process: ProcessIdentity;
  wmpf_process: ProcessIdentity;
  debugger_instance_id: OpaqueRef;
  miniapp_connection_id: string;
  cdp_target_id: string;
  execution_context_id: string | null;
  execution_context_generation: number;
}

export type EffectStatus = "none" | "confirmed" | "unknown";
export interface Fault {
  code: string;
  message: string;
  retryable: boolean;
  request_id: OpaqueRef;
  operation_id?: OpaqueRef;
}
export type AdapterResult<T> =
  | { ok: true; value: T }
  | { ok: false; error: Fault; effect: EffectStatus };

export interface VerifiedRecipeCall {
  recipe_id: string;
  recipe_version: string;
  implementation_sha256: Sha256;
  inputs: JsonObject;
  normalized_inputs_sha256: Sha256;
  required_capabilities: CapabilityName[];
  effect_class: "read" | "mutation";
  approval_ref: OpaqueRef | null;
  timeout_ms: number;
  maximum_output_bytes: number;
}

export interface EvidenceMetadata {
  evidence_id: OpaqueRef;
  session_id: OpaqueRef;
  operation_id: OpaqueRef;
  content_type: string;
  byte_size: number;
  sha256: Sha256;
  redacted: boolean;
  completeness: "complete_for_scope" | "partial" | "unavailable";
  missing_reasons: string[];
  created_at: IsoTimestamp;
  expires_at: IsoTimestamp;
}

export interface RecipeResult {
  output: JsonObject;
  evidence_refs: OpaqueRef[];
  effect: EffectStatus;
  verified_postcondition: boolean;
}

export type OperationStatus =
  | "QUEUED"
  | "RUNNING"
  | "SUCCEEDED"
  | "FAILED"
  | "CANCEL_REQUESTED"
  | "CANCELLED"
  | "UNKNOWN_EFFECT";

export interface Operation {
  operation_id: OpaqueRef;
  session_id: OpaqueRef;
  session_generation: number;
  kind: string;
  status: OperationStatus;
  effect: EffectStatus;
  created_at: IsoTimestamp;
  updated_at: IsoTimestamp;
  result: JsonObject | null;
  error: Fault | null;
}

export type SessionEventType =
  | "session.updated"
  | "login.challenge.changed"
  | "login.state.changed"
  | "account.confirmation.required"
  | "miniapp.connected"
  | "miniapp.disconnected"
  | "operation.updated"
  | "worker.offline"
  | "authorization.revoked";

export interface SessionEvent {
  event_id: OpaqueRef;
  session_id: OpaqueRef;
  session_generation: number;
  sequence: number;
  occurred_at: IsoTimestamp;
  observed_at: IsoTimestamp;
  type: SessionEventType;
  /** Redact QR payloads, tokens, cookies, and raw process addresses. */
  data: JsonObject;
}

/** Keep raw adapter events separate from durable SessionEvent records to keep secrets out of the outbox. */
export type ProcessAdapterEvent =
  | { type: "login_material"; material: LoginChallengeMaterial }
  | { type: "login_observation"; observation: LoginObservation }
  | { type: "process_lost"; process: ProcessIdentity; observed_at: IsoTimestamp };

export type WmpfAdapterEvent =
  | { type: "candidate_connected"; candidate: TargetCandidate }
  | { type: "candidate_disconnected"; candidate_ref: OpaqueRef; observed_at: IsoTimestamp }
  | { type: "context_invalidated"; target_ref: OpaqueRef; observed_at: IsoTimestamp };

export interface WeChatProcessAdapter {
  readonly adapter_id: string;
  readonly adapter_revision: string;

  detect_environment(signal: AbortSignal): Promise<AdapterResult<EnvironmentFingerprint>>;
  describe_capabilities(environment: EnvironmentFingerprint): Promise<CapabilityRecord[]>;
  attach(
    context: CommandContext,
    selection: RegisteredProcessSelection,
  ): Promise<AdapterResult<ProcessIdentity>>;
  begin_login(
    context: CommandContext,
    attempt_id: OpaqueRef,
  ): Promise<AdapterResult<ChallengeIssueResult>>;
  /** Explicit state-changing command. Never invoke implicitly from a public GET endpoint. */
  refresh_login_challenge(
    context: CommandContext,
    attempt_id: OpaqueRef,
  ): Promise<AdapterResult<ChallengeIssueResult>>;
  /** Verify that this query neither refreshes a QR code nor causes other side effects. */
  observe_login(context: CommandContext): Promise<AdapterResult<LoginObservation>>;
  read_account(context: CommandContext): Promise<AdapterResult<AccountIdentity>>;
  open_miniapp(
    context: CommandContext,
    input: OpenMiniappInput,
  ): Promise<AdapterResult<OpenMiniappReceipt>>;
  logout(context: CommandContext): Promise<AdapterResult<LoginObservation>>;
  events(context: CommandContext): AsyncIterable<ProcessAdapterEvent>;
  /** Release adapter resources without logging out or terminating a user-started WeChat instance. */
  detach(context: CommandContext): Promise<AdapterResult<void>>;
}

export interface WmpfAdapter {
  readonly adapter_id: string;
  readonly adapter_revision: string;

  start_or_attach(context: CommandContext): Promise<AdapterResult<void>>;
  describe_capabilities(context: CommandContext): Promise<CapabilityRecord[]>;
  enumerate(context: CommandContext): Promise<AdapterResult<TargetCandidate[]>>;
  bind(
    context: CommandContext,
    candidate: TargetCandidate,
    assigned_target_ref: OpaqueRef,
    expected_app_id: string,
  ): Promise<AdapterResult<InternalTargetBinding>>;
  run_recipe(
    context: CommandContext,
    target: InternalTargetBinding,
    recipe: VerifiedRecipeCall,
  ): Promise<AdapterResult<RecipeResult>>;
  events(context: CommandContext): AsyncIterable<WmpfAdapterEvent>;
  close(context: CommandContext): Promise<AdapterResult<void>>;
}

export interface CanonicalAction {
  action_name: string;
  session_id: OpaqueRef;
  session_generation: number;
  account_ref: OpaqueRef | null;
  target_ref: OpaqueRef | null;
  target_generation: number | null;
  app_id: string | null;
  recipe_id: string | null;
  recipe_version: string | null;
  implementation_sha256: Sha256 | null;
  inputs_sha256: Sha256;
  grant_ref: OpaqueRef | null;
}

export type PolicyDecision =
  | {
      allowed: true;
      decision_ref: OpaqueRef;
      policy_revision: string;
      valid_until: IsoTimestamp;
      capability_scope: CapabilityName[];
    }
  | { allowed: false; code: string; reason: string };

export interface PolicyVerifier {
  authorize(
    principal: AuthenticatedPrincipal,
    action: CanonicalAction,
    now: IsoTimestamp,
  ): Promise<PolicyDecision>;
}

/** This service can only read the cache. It has no access to QR refresh methods. */
export interface LoginChallengeReader {
  get_metadata(
    principal: AuthenticatedPrincipal,
    session_id: OpaqueRef,
  ): Promise<AdapterResult<LoginChallengeMetadata>>;
  get_image(
    principal: AuthenticatedPrincipal,
    session_id: OpaqueRef,
    revision: number,
  ): Promise<AdapterResult<Uint8Array>>;
}
