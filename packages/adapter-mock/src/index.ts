import QRCode from 'qrcode'
import { PNG } from 'pngjs'
import type {
  AccountIdentity,
  AdapterResult,
  CapabilityName,
  CapabilityRecord,
  ChallengeIssueResult,
  CommandContext,
  EnvironmentFingerprint,
  InternalTargetBinding,
  LoginObservation,
  ProcessIdentity,
  RecipeResult,
  TargetCandidate,
  VerifiedRecipeCall,
  WeChatProcessAdapter,
  WmpfAdapter,
  ProcessAdapterEvent,
  WmpfAdapterEvent,
} from '@webridge/contracts'
import { apps, digest, id, iso, Problem, recipes, recipeHash, requireThat, sha } from '@webridge/core'

export const profile = 'mock_l0'
function capabilities(names: CapabilityName[]): CapabilityRecord[] {
  return names.map((name) => {
    const unsupported = ['account.logout', 'miniapp.open', 'evidence.network.read'].includes(name)
    return {
      name,
      status: unsupported ? 'unsupported' : 'unverified',
      compatibility_profile_ref: profile,
      verified_at: null,
      evidence_refs: [],
      constraints: ['MOCK_ONLY'],
      reason: unsupported ? '阶段 A 不提供此能力。' : '仅供 L0 模拟，未经实机验证。',
    }
  })
}
const ok = <T>(value: T): AdapterResult<T> => ({ ok: true, value })
const unsupported = (): AdapterResult<never> => ({
  ok: false,
  effect: 'none',
  error: new Problem(422, 'CAPABILITY_UNAVAILABLE', 'This capability is not supported in the mock environment.').fault(),
})
const processIdentity = (name: string, pid: number): ProcessIdentity => ({
  pid,
  started_at: iso(),
  architecture: 'unknown',
  executable_ref: name,
  image_sha256: sha(name),
})

// Encode opaque bytes locally. Neither the payload nor the PNG leaves the short-lived cache.
export function png(bytes: Uint8Array) {
  const { modules } = QRCode.create([{ data: Buffer.from(bytes), mode: 'byte' }])
  const scale = 7,
    size = (modules.size + 8) * scale
  const image = new PNG({ width: size, height: size })
  image.data.fill(255)
  for (let y = 0; y < modules.size; y++)
    for (let x = 0; x < modules.size; x++) {
      if (!modules.get(y, x)) continue
      for (let j = 0; j < scale; j++)
        for (let i = 0; i < scale; i++) {
          image.data.writeUInt32BE(0x142d36ff, 4 * (((y + 4) * scale + j) * size + (x + 4) * scale + i))
        }
    }
  return PNG.sync.write(image)
}
type Guard = (ctx: CommandContext) => void
export class MockProcess implements WeChatProcessAdapter {
  readonly adapter_id = 'mock_process'
  readonly adapter_revision = 'mock-v1'
  readonly identity = processIdentity('mock_wechat', 1)
  account: AccountIdentity | null = null
  state: LoginObservation['state'] = 'LOGGED_OUT'
  refreshCount = 0
  constructor(readonly guard: Guard) {}
  async detect_environment(): Promise<AdapterResult<EnvironmentFingerprint>> {
    return ok({
      os: 'windows',
      os_version: 'MOCK',
      execution_runtime: 'native',
      worker_architecture: 'unknown',
      wechat_version: null,
      wechat_architecture: 'unknown',
      wechat_image_sha256: null,
      wmpf_version: null,
      wmpf_architecture: 'unknown',
      wmpf_image_sha256: null,
      process_adapter_ref: this.adapter_id,
      process_adapter_revision: this.adapter_revision,
      wmpf_adapter_ref: 'mock_wmpf',
      wmpf_debugger_revision: 'mock-v1',
      container_image_digest: null,
    })
  }
  async describe_capabilities() {
    return capabilities([
      'process.attach',
      'login.qr.issue',
      'login.qr.refresh',
      'login.state.read',
      'account.read',
      'miniapp.open',
      'account.logout',
    ])
  }
  async attach(ctx: CommandContext) {
    this.guard(ctx)
    return ok(this.identity)
  }
  async observe_login(ctx: CommandContext): Promise<AdapterResult<LoginObservation>> {
    this.guard(ctx)
    return ok({
      state: this.state,
      source: 'provider_query',
      observed_at: iso(),
      reliable: true,
      reason: 'MOCK',
    })
  }
  async begin_login(ctx: CommandContext, attempt_id: string): Promise<AdapterResult<ChallengeIssueResult>> {
    this.guard(ctx)
    if (this.account)
      return ok({
        disposition: 'already_logged_in',
        observation: {
          state: 'LOGGED_IN',
          source: 'provider_event',
          observed_at: iso(),
          reliable: true,
          reason: 'MOCK',
        },
      })
    this.state = 'QR_READY'
    return ok({
      disposition: 'ready',
      material: {
        attempt_id,
        provider_challenge_ref: null,
        kind: 'payload',
        issued_at: iso(),
        provider_expires_at: null,
        payload_bytes: Buffer.from('WEBRIDGE MOCK ONLY ' + id('demo')),
      },
    })
  }
  async refresh_login_challenge(ctx: CommandContext, attempt: string) {
    this.guard(ctx)
    this.refreshCount++
    return this.begin_login(ctx, attempt)
  }
  simulateAccount() {
    this.state = 'LOGGED_IN'
    this.account = {
      account_ref: id('account'),
      masked_display_label: this.account ? '模拟用户 · 林**' : '模拟用户 · 陈**',
      observed_at: iso(),
      source: 'provider_event',
    }
  }
  async read_account(ctx: CommandContext) {
    this.guard(ctx)
    requireThat(this.account, 409, 'ACCOUNT_MISMATCH', 'No account has been observed.')
    return ok(this.account)
  }
  async open_miniapp() {
    return unsupported()
  }
  async logout() {
    return unsupported()
  }
  async *events(): AsyncIterable<ProcessAdapterEvent> {
    /* Mock observations are explicitly injected. */
  }
  async detach() {
    return ok(undefined)
  }
}

export class MockWmpf implements WmpfAdapter {
  readonly adapter_id = 'mock_wmpf'
  readonly adapter_revision = 'mock-v1'
  private readonly instance = id('mock_debugger')
  private readonly identity = processIdentity('mock_wmpf', 2)
  private generation = 0
  private targetSequence = 0
  candidates: TargetCandidate[] = []
  constructor(private readonly client: MockProcess) {}
  async start_or_attach(ctx: CommandContext) {
    this.client.guard(ctx)
    this.generation++
    this.candidates = [...apps, null].map((app_id) => ({
      app_id,
      candidate_ref: id('candidate'),
      miniapp_connection_id: id('connection'),
      cdp_target_id: id('page'),
      runtime_generation: this.generation,
      identity_status: app_id ? 'verified' : 'unverified',
      connected: true,
      observed_at: iso(),
    }))
    return ok(undefined)
  }
  async describe_capabilities() {
    return capabilities([
      'miniapp.enumerate',
      'miniapp.bind',
      'miniapp.inspect',
      'miniapp.recipe.execute',
      'evidence.network.read',
    ])
  }
  async enumerate(ctx: CommandContext) {
    this.client.guard(ctx)
    return ok(this.candidates)
  }
  async bind(
    ctx: CommandContext,
    candidate: TargetCandidate,
    target_ref: string,
    app_id: string,
  ): Promise<AdapterResult<InternalTargetBinding>> {
    this.client.guard(ctx)
    const c = this.candidates.find((v) => v.candidate_ref === candidate.candidate_ref)
    requireThat(
      this.client.account &&
        c?.connected &&
        c.identity_status === 'verified' &&
        c.app_id === app_id &&
        c.runtime_generation === candidate.runtime_generation,
      409,
      'TARGET_CHANGED',
      'The target candidate is no longer valid.',
    )
    return ok({
      session_id: ctx.session_id,
      session_generation: ctx.session_generation,
      app_id,
      target_ref,
      target_generation: ++this.targetSequence,
      candidate_ref: c.candidate_ref,
      account_ref: this.client.account.account_ref,
      bound_at: iso(),
      worker_boot_id: ctx.worker_boot_id,
      wechat_process: this.client.identity,
      wmpf_process: this.identity,
      debugger_instance_id: this.instance,
      miniapp_connection_id: c.miniapp_connection_id,
      cdp_target_id: c.cdp_target_id,
      execution_context_id: id('context'),
      execution_context_generation: this.generation,
    })
  }
  async run_recipe(
    ctx: CommandContext,
    t: InternalTargetBinding,
    r: VerifiedRecipeCall,
  ): Promise<AdapterResult<RecipeResult>> {
    this.client.guard(ctx)
    requireThat(
      t.worker_boot_id === ctx.worker_boot_id &&
        t.session_id === ctx.session_id &&
        t.session_generation === ctx.session_generation &&
        t.account_ref === this.client.account?.account_ref &&
        t.wechat_process === this.client.identity &&
        t.wmpf_process === this.identity &&
        t.debugger_instance_id === this.instance &&
        t.execution_context_generation === this.generation &&
        this.candidates.some(
          (c) =>
            c.connected &&
            c.candidate_ref === t.candidate_ref &&
            c.app_id === t.app_id &&
            c.miniapp_connection_id === t.miniapp_connection_id &&
            c.cdp_target_id === t.cdp_target_id,
        ),
      409,
      'TARGET_CHANGED',
      'The execution context has changed.',
    )
    requireThat(
      recipes.includes(r.recipe_id) &&
        r.recipe_version === '1' &&
        r.implementation_sha256 === recipeHash(r.recipe_id) &&
        r.normalized_inputs_sha256 === digest({}) &&
        digest(r.inputs) === digest({}),
    )
    if (r.recipe_id === 'mock.unknown_effect')
      return {
        ok: false,
        effect: 'unknown',
        error: new Problem(409, 'UNKNOWN_EFFECT', 'The connection was lost after the mock write. Do not retry automatically.').fault(),
      }
    return ok({
      effect: 'none',
      verified_postcondition: true,
      evidence_refs: [],
      output: { mock: true, app_id: t.app_id, target_generation: t.target_generation, page: '模拟首页' },
    })
  }
  async *events(): AsyncIterable<WmpfAdapterEvent> {
    /* Controlled by the local simulator. */
  }
  async close() {
    this.candidates = []
    return ok(undefined)
  }
}
