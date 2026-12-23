import type {
  CanonicalAction,
  CommandContext,
  InternalTargetBinding,
  JsonObject,
  Operation,
  SessionSnapshot,
  TargetBinding,
  TargetCandidate,
  VerifiedRecipeCall,
} from '@webridge/contracts'
import { ChallengeCache } from '../challenge.ts'
import {
  digest,
  generation,
  id,
  iso,
  Problem,
  recipeHash,
  requireThat,
  unwrap,
  type Identity,
} from '@webridge/core'
import { MockProcess, MockWmpf } from '@webridge/adapter-mock'
import { MockGrant } from '@webridge/policy'
import type { RecordOfSession, Store } from '../store.ts'

export interface Job {
  op: Operation
  body: JsonObject
  ctx: CommandContext
  principal: Identity
}
export class Worker {
  readonly qr: ChallengeCache
  readonly client = new MockProcess((ctx) => this.guard(ctx))
  readonly runtime = new MockWmpf(this.client)
  target?: InternalTargetBinding
  grant?: MockGrant
  private fence = 1n
  private blocked = false
  constructor(
    readonly session: string,
    readonly boot: string,
    windowMs: number,
  ) {
    this.qr = new ChallengeCache(windowMs)
  }
  context(p: Identity, s: SessionSnapshot, operation_id = id('cmd'), timeout = 30000): CommandContext {
    return {
      principal: p,
      worker_id: s.worker_ref,
      worker_boot_id: this.boot,
      session_id: s.session_id,
      session_generation: s.session_generation,
      operation_id,
      command_id: id('cmd'),
      consent_ref: 'consent_example',
      grant_ref: this.grant?.ref ?? null,
      policy_revision: 'mock-v1',
      fencing_token: String(this.fence),
      deadline_at: iso(Math.min(p.expires, Date.now() + timeout)),
      signal: AbortSignal.timeout(timeout),
    }
  }
  guard(ctx: CommandContext) {
    requireThat(
      ctx.session_id === this.session &&
        ctx.worker_boot_id === this.boot &&
        ctx.fencing_token === String(this.fence),
      409,
      'STALE_GENERATION',
      '会话或执行租约已经改变。',
    )
    requireThat(
      !ctx.signal.aborted && Date.parse(ctx.deadline_at) > Date.now(),
      409,
      'DEADLINE_EXCEEDED',
      '命令已超时。',
    )
  }
  suspend(s: SessionSnapshot) {
    this.fence++
    s.control_state = 'PAUSED'
  }
  async stop(s: SessionSnapshot) {
    this.suspend(s)
    s.control_state = 'REVOKED'
    s.runtime_state = 'STOPPED'
    if (s.login_state !== 'LOGGED_IN') s.login_state = 'UNKNOWN'
    this.grant = undefined
    this.target = undefined
    this.qr.clear()
    await this.runtime.close()
    await this.client.detach()
  }
  async simulate(p: Identity, state: RecordOfSession, b: JsonObject, db: Store) {
    const s = state.snapshot
    generation(s, b)
    switch (b.event) {
      case 'scan':
      case 'login':
      case 'expire': {
        const current = this.qr.read()
        requireThat(current.revision === b.revision, 410, 'CHALLENGE_GONE', '二维码已更新。')
        if (b.event === 'scan') {
          this.client.state = s.login_state = 'WAITING_PHONE_CONFIRMATION'
        } else if (b.event === 'expire') {
          this.qr.clear()
          this.client.state = s.login_state = 'EXPIRED'
          db.event(state, 'login.challenge.changed', { status: 'expired', revision: current.revision })
        } else {
          requireThat(
            s.login_state === 'WAITING_PHONE_CONFIRMATION',
            409,
            'INVALID_STATE',
            '请先模拟扫码。',
          )
          this.client.simulateAccount()
          await this.observeAccount(p, state, db)
        }
        db.event(state, 'login.state.changed', { state: s.login_state })
        break
      }
      case 'switch':
        requireThat(s.login_state === 'LOGGED_IN', 409, 'INVALID_STATE', '尚未登录。')
        this.client.simulateAccount()
        await this.observeAccount(p, state, db)
        break
      case 'reconnect':
        requireThat(s.account_binding_state === 'BOUND', 409, 'INVALID_STATE', '请先确认账号。')
        this.suspend(s)
        this.target = undefined
        s.runtime_state = 'WAITING_MINIAPP'
        db.event(state, 'miniapp.disconnected')
        unwrap(await this.runtime.start_or_attach(this.context(p, s)))
        db.event(state, 'miniapp.connected')
        break
      default:
        throw new Problem(400, 'BAD_INPUT', '未知模拟事件。')
    }
    return s
  }
  async observeAccount(p: Identity, state: RecordOfSession, db: Store) {
    const s = state.snapshot
    const account = unwrap(await this.client.read_account(this.context(p, s)))
    this.qr.clear()
    if (account.account_ref === s.account_ref) return
    if (s.account_ref) s.session_generation++
    this.suspend(s)
    this.target = undefined
    this.grant = undefined
    await this.runtime.close()
    Object.assign(s, {
      account_ref: account.account_ref,
      account_display_label: account.masked_display_label,
      login_state: 'LOGGED_IN',
      account_binding_state: 'CONFIRMATION_REQUIRED',
      runtime_state: 'STOPPED',
    })
    db.event(state, 'account.confirmation.required')
  }
  async confirm(p: Identity, s: SessionSnapshot, b: JsonObject) {
    requireThat(
      s.login_state === 'LOGGED_IN' &&
        s.account_binding_state === 'CONFIRMATION_REQUIRED' &&
        b.expected_account_ref === s.account_ref &&
        this.client.account?.account_ref === s.account_ref,
      409,
      'ACCOUNT_MISMATCH',
      '账号不匹配或无需确认。',
    )
    unwrap(await this.runtime.start_or_attach(this.context(p, s)))
    s.account_binding_state = 'BOUND'
    s.runtime_state = 'WAITING_MINIAPP'
    this.grant = new MockGrant(p, { ...s })
    return s
  }
  async authorize(p: Identity, s: SessionSnapshot, kind: string, b: JsonObject) {
    this.assertAccount(s)
    const action: CanonicalAction = {
      session_id: s.session_id,
      session_generation: s.session_generation,
      account_ref: s.account_ref,
      grant_ref: String(b.grant_ref),
      action_name: kind,
      app_id: null,
      target_ref: null,
      target_generation: null,
      recipe_id: null,
      recipe_version: null,
      implementation_sha256: null,
      inputs_sha256: digest(b.inputs ?? {}),
    }
    let candidate: TargetCandidate | undefined
    if (kind === 'miniappBind') {
      candidate = this.runtime.candidates.find((c) => c.candidate_ref === b.candidate_ref)
      requireThat(
        candidate?.connected &&
          candidate.identity_status === 'verified' &&
          candidate.app_id === b.expected_app_id &&
          candidate.runtime_generation === b.expected_runtime_generation,
        409,
        'TARGET_CHANGED',
        '目标身份或代次不匹配。',
      )
      action.app_id = candidate.app_id
    } else {
      const t = this.target
      requireThat(
        t &&
          b.target_ref === t.target_ref &&
          b.target_generation === t.target_generation &&
          t.account_ref === s.account_ref &&
          t.session_generation === s.session_generation &&
          s.runtime_state === 'READY',
        409,
        'TARGET_CHANGED',
        '请重新绑定目标。',
      )
      requireThat(s.control_state === 'RUNNING' && !this.blocked, 409, 'CONTROL_PAUSED', '控制已暂停。')
      Object.assign(action, {
        app_id: t.app_id,
        target_ref: t.target_ref,
        target_generation: t.target_generation,
        recipe_id: b.recipe_id,
        recipe_version: b.recipe_version,
        implementation_sha256: recipeHash(String(b.recipe_id)),
      })
    }
    const decision = await this.grant!.authorize(p, action, iso())
    if (!decision.allowed) throw new Problem(403, decision.code, decision.reason)
    return candidate
  }
  assertAccount(s: SessionSnapshot) {
    requireThat(!this.blocked, 409, 'UNKNOWN_EFFECT', '存在未确认结果，请关闭模拟会话后重新开始。')
    requireThat(
      s.login_state === 'LOGGED_IN' &&
        s.account_binding_state === 'BOUND' &&
        s.account_ref === this.client.account?.account_ref &&
        this.grant,
      409,
      'ACCOUNT_MISMATCH',
      '请先确认当前账号。',
    )
    requireThat(
      this.grant.expires > Date.now() && this.grant.remaining > 0,
      403,
      'GRANT_EXPIRED',
      '任务授权已失效。',
    )
  }
  async bind(p: Identity, s: SessionSnapshot, b: JsonObject): Promise<TargetBinding> {
    const c = await this.authorize(p, s, 'miniappBind', b)
    this.suspend(s)
    const t = unwrap(
      await this.runtime.bind(this.context(p, s), c!, id('target'), String(b.expected_app_id)),
    )
    this.grant!.remaining--
    this.target = t
    s.runtime_state = 'READY'
    return this.publicBinding()!
  }
  publicBinding(): TargetBinding | null {
    const t = this.target
    if (!t) return null
    return {
      session_id: t.session_id,
      session_generation: t.session_generation,
      target_ref: t.target_ref,
      target_generation: t.target_generation,
      candidate_ref: t.candidate_ref,
      app_id: t.app_id,
      account_ref: t.account_ref,
      bound_at: t.bound_at,
    }
  }
  async check(s: SessionSnapshot, job: Job) {
    const { ctx, op, body, principal } = job
    generation(s, body)
    requireThat(
      s.lifecycle === 'ACTIVE' &&
        s.control_state !== 'REVOKED' &&
        s.worker_boot_id === ctx.worker_boot_id &&
        principal.expires > Date.now(),
    )
    this.guard(ctx)
    switch (op.kind) {
      case 'loginChallengeRefresh':
        requireThat(
          this.qr.read().revision === body.expected_revision,
          409,
          'STALE_REVISION',
          '二维码已更新。',
        )
        break
      case 'loginBegin':
        requireThat(
          !['QR_READY', 'WAITING_PHONE_CONFIRMATION'].includes(s.login_state),
          409,
          'CHALLENGE_ACTIVE',
          '二维码仍有效，请使用刷新。',
        )
        break
      case 'actionSubmit':
        await this.authorize(principal, s, op.kind, body)
        break
      default:
        throw new Problem(422, 'CAPABILITY_UNAVAILABLE', '没有可执行的模拟能力。')
    }
  }
  async run(state: RecordOfSession, job: Job, db: Store) {
    const { op, ctx, body, principal } = job
    const s = state.snapshot
    await this.check(s, job)
    if (op.kind !== 'actionSubmit') {
      const attempt = this.qr.begin()
      const issued = unwrap(
        await (op.kind === 'loginBegin'
          ? this.client.begin_login(ctx, attempt)
          : this.client.refresh_login_challenge(ctx, attempt)),
      )
      if (issued.disposition === 'already_logged_in') {
        await this.observeAccount(principal, state, db)
        op.result = { already_logged_in: true }
      } else {
        requireThat(
          issued.disposition === 'ready' && this.qr.publish(s, issued.material),
          409,
          'CHALLENGE_GONE',
          '登录请求已失效。',
        )
        s.login_state = 'QR_READY'
        op.result = { revision: this.qr.read().revision }
        db.event(state, 'login.challenge.changed', { ...op.result, status: 'active' })
      }
      db.event(state, 'login.state.changed', { state: s.login_state })
      op.effect = 'confirmed'
    } else {
      const recipe_id = String(body.recipe_id)
      const call: VerifiedRecipeCall = {
        recipe_id,
        recipe_version: '1',
        implementation_sha256: recipeHash(recipe_id),
        inputs: {},
        normalized_inputs_sha256: digest(body.inputs),
        required_capabilities: ['miniapp.recipe.execute'],
        effect_class: recipe_id === 'mock.unknown_effect' ? 'mutation' : 'read',
        approval_ref: this.grant!.ref,
        timeout_ms: Number(body.timeout_ms),
        maximum_output_bytes: 4096,
      }
      this.grant!.remaining--
      const result = await this.runtime.run_recipe(ctx, this.target!, call)
      if (!result.ok && result.effect === 'unknown') {
        this.blocked = true
        this.suspend(s)
        op.status = 'UNKNOWN_EFFECT'
        op.effect = 'unknown'
        op.error = result.error
        return
      }
      const { output } = unwrap(result)
      op.result = { output, evidence_refs: [db.saveEvidence(op, output, this.grant!.ref)] }
    }
    op.status = 'SUCCEEDED'
  }
}
