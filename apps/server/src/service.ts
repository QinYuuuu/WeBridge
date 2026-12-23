import { EventEmitter } from 'node:events'
import type { AutomationLevel, JsonObject, Operation, SessionSnapshot } from '@webridge/contracts'
import {
  actor,
  digest,
  exists,
  fixture,
  generation,
  human,
  id,
  iso,
  owner,
  Problem,
  requireThat,
  unwrap,
  type Identity,
} from '@webridge/core'
import { profile } from '@webridge/adapter-mock'
import { checkConsent } from '@webridge/policy'
import { Store, type RecordOfSession } from './store.ts'
import { Worker, type Job } from './worker/worker.ts'

export interface RequestData {
  kind: string
  resource?: string
  body: JsonObject
  key?: string
  principal: Identity
  query: URLSearchParams
}
const terminal = (s: SessionSnapshot) => s.lifecycle === 'CLOSED' || s.control_state === 'REVOKED'
export class Service {
  readonly db: Store
  readonly events = new EventEmitter()
  worker?: Worker
  private queue: Job[] = []
  private serial: Promise<unknown> = Promise.resolve()
  private tick: NodeJS.Timeout
  private running = false
  private stopped = false
  constructor(
    path = ':memory:',
    private delay = 80,
    private windowMs = 120000,
  ) {
    this.db = new Store(path)
    this.tick = setInterval(
      () =>
        this.transaction(async () => {
          const w = this.worker
          if (!w?.qr.expired()) return
          const state = this.db.session(w.session)
          w.qr.clear()
          w.client.state = state.snapshot.login_state = 'EXPIRED'
          this.db.event(state, 'login.challenge.changed', { status: 'expired' })
          this.db.event(state, 'login.state.changed', { state: 'EXPIRED' })
          this.save(state)
          return w.session
        })
          .then((sid) => {
            if (sid) this.notify(sid)
          })
          .catch(() => this.shutdown()),
      250,
    )
    this.tick.unref()
  }
  shutdown() {
    if (this.stopped) return
    clearInterval(this.tick)
    this.stopped = true
    this.worker?.qr.clear()
    this.db.db.close()
  }
  // All local adapter calls finish in-process. Queue delays occur outside the transaction.
  private transaction<T>(fn: () => Promise<T>): Promise<T> {
    const run = this.serial.then(async () => {
      requireThat(!this.stopped, 503, 'WORKER_OFFLINE', '模拟服务已停止。')
      this.db.db.exec('BEGIN IMMEDIATE')
      try {
        const value = await fn()
        this.db.db.exec('COMMIT')
        return value
      } catch (e) {
        this.db.db.exec('ROLLBACK')
        throw e
      }
    })
    this.serial = run.catch(() => {})
    return run
  }
  private save(state: RecordOfSession) {
    this.db.put('sessions', state.snapshot.session_id, state)
  }
  private notify(sid: string) {
    this.events.emit(sid, this.db.session(sid))
  }
  owned(p: Identity, sid: string) {
    const state = this.db.session(sid)
    exists(state.owner === owner(p) ? state : null)
    human(p)
    return state
  }
  async handle(req: RequestData) {
    const { kind, resource = '', principal: p, body, key } = req
    let changed: string | undefined
    let job: Job | undefined
    const value = await this.transaction(async () => {
      requireThat(p.expires > Date.now(), 401, 'AUTH_REQUIRED', '认证已过期。')
      human(p)
      const scope = digest([
        actor(p),
        kind,
        kind === 'sessionCreate' ? [body.worker_ref, body.profile_ref] : resource,
        key,
      ])
      const hash = digest(body)
      if (key) {
        const cached = this.db.retry(scope, hash)
        if (cached) {
          if ('operation_id' in cached) return this.db.operation(String(cached.operation_id))
          return cached
        }
      }
      let result: object
      if (kind === 'sessionCreate') {
        checkConsent(p, body)
        requireThat(!this.worker, 409, 'PROFILE_BUSY', '此模拟实例已有活动会话。')
        const session_id = id('session'),
          worker_boot_id = id('boot')
        const { deployment_mode, worker_ref, profile_ref } = fixture
        const s: SessionSnapshot = {
          deployment_mode,
          worker_ref,
          profile_ref,
          session_id,
          session_generation: 1,
          worker_boot_id,
          requested_level: body.requested_level as AutomationLevel,
          verified_level: 'L0',
          lifecycle: 'ACTIVE',
          login_state: 'LOGGED_OUT',
          account_binding_state: 'UNBOUND',
          runtime_state: 'STOPPED',
          control_state: 'PAUSED',
          account_ref: null,
          account_display_label: null,
          compatibility_profile_ref: profile,
          event_cursor: null,
          updated_at: iso(),
        }
        const state = { owner: owner(p), snapshot: s, events: [], sequence: 0 }
        const w = new Worker(session_id, worker_boot_id, this.windowMs)
        unwrap(await w.client.attach(w.context(p, s)))
        this.worker = w
        this.db.event(state, 'session.updated', { mock: true })
        this.save(state)
        changed = session_id
        result = s
      } else {
        const op = kind.startsWith('operation') ? this.db.operation(resource) : undefined
        const evidence = kind.startsWith('evidence') ? this.db.evidence(resource) : undefined
        const sid = op?.session_id ?? evidence?.meta.session_id ?? resource
        const state = this.owned(p, sid)
        const s = state.snapshot
        if (kind === 'sessionGet') return s
        if (kind === 'operationGet') return op!
        if (kind === 'operationCancel') {
          if (op!.status === 'QUEUED' || op!.status === 'RUNNING') {
            op!.status = 'CANCELLED'
            this.update(state, op!)
            this.save(state)
            changed = sid
          }
          result = op!
        } else {
          requireThat(s.lifecycle === 'ACTIVE', 409, 'SESSION_CLOSED', '会话已关闭。')
          if (kind !== 'sessionClose') requireThat(!terminal(s), 403, 'REVOKED', '此会话已撤销。')
          const w = exists(this.worker?.session === sid ? this.worker : null)
          if (evidence) {
            exists(
              w.grant?.ref === evidence.grant &&
                w.grant.expires > Date.now() &&
                Date.parse(evidence.meta.expires_at) > Date.now()
                ? evidence
                : null,
            )
            return kind === 'evidenceGet' ? evidence.meta : evidence.content
          }
          if (!key) return this.read(req, w, s)
          generation(s, body)
          switch (kind) {
            case 'mockEvent':
              result = await w.simulate(p, state, body, this.db)
              break
            case 'accountConfirm':
              result = await w.confirm(p, s, body)
              this.db.event(state, 'miniapp.connected')
              break
            case 'miniappBind':
              result = await w.bind(p, s, body)
              break
            case 'miniappOpen':
            case 'accountLogout':
              throw new Problem(422, 'CAPABILITY_UNAVAILABLE', 'L0 不支持自动启动小程序或退出微信。')
            case 'sessionControl':
            case 'sessionClose': {
              const control = this.newOperation(s, kind)
              if (kind === 'sessionClose' || body.action === 'revoke') {
                await w.stop(s)
                if (kind === 'sessionClose') {
                  s.lifecycle = 'CLOSED'
                  s.worker_boot_id = null
                  this.worker = undefined
                }
              } else if (body.action === 'pause') w.suspend(s)
              else {
                w.assertAccount(s)
                requireThat(w.target, 409, 'TARGET_CHANGED', '请先绑定目标。')
                s.control_state = 'RUNNING'
              }
              Object.assign(control, {
                status: 'SUCCEEDED',
                effect: 'confirmed',
                result: { control_state: s.control_state, lifecycle: s.lifecycle },
              })
              this.update(state, control)
              result = control
              if (body.action === 'revoke') this.db.event(state, 'authorization.revoked')
              break
            }
            default: {
              const queued = this.newOperation(s, kind)
              const ctx = w.context(p, s, queued.operation_id, Number(body.timeout_ms ?? 30000))
              job = { principal: p, body, ctx, op: queued }
              await w.check(s, job)
              this.update(state, queued)
              result = queued
            }
          }
          this.db.event(state, 'session.updated')
          this.save(state)
          changed = sid
        }
      }
      if (key) this.db.put('retries', scope, { hash, result })
      return result
    })
    if (changed) this.notify(changed)
    if (job) {
      this.queue.push(job)
      void this.drain().catch(() => this.shutdown())
    }
    return value
  }
  private async read({ kind, principal: p, query }: RequestData, w: Worker, s: SessionSnapshot) {
    const header = { session_id: s.session_id, session_generation: s.session_generation }
    switch (kind) {
      case 'loginChallengeGet':
        return w.qr.read()
      case 'loginChallengeImageGet':
        return w.qr.render(Number(query.get('session_generation')), Number(query.get('revision')))
      case 'capabilitiesGet':
        return {
          ...header,
          items: [
            ...(await w.client.describe_capabilities()),
            ...(await w.runtime.describe_capabilities()),
          ],
        }
      case 'miniappList':
        w.assertAccount(s)
        return { ...header, items: unwrap(await w.runtime.enumerate(w.context(p, s))) }
      case 'mockState':
        return { grant_ref: w.grant?.ref ?? null, binding: w.publicBinding() }
      default:
        throw new Problem(404, 'RESOURCE_NOT_FOUND', '未知资源。')
    }
  }
  private newOperation(s: SessionSnapshot, kind: string): Operation {
    return {
      session_id: s.session_id,
      session_generation: s.session_generation,
      operation_id: id('op'),
      kind,
      status: 'QUEUED',
      created_at: iso(),
      updated_at: iso(),
      effect: 'none',
      result: null,
      error: null,
    }
  }
  private update(state: RecordOfSession, op: Operation) {
    op.updated_at = iso()
    this.db.put('operations', op.operation_id, op)
    this.db.event(state, 'operation.updated', {
      operation_id: op.operation_id,
      status: op.status,
      kind: op.kind,
    })
  }
  private async drain() {
    if (this.running) return
    this.running = true
    while (this.queue.length && !this.stopped) {
      const job = this.queue.shift()!
      for (const phase of ['start', 'execute']) {
        await new Promise((resolve) => setTimeout(resolve, this.delay))
        if (this.stopped) return
        const sid = job.op.session_id
        const proceed = await this.transaction(async () => {
          const op = this.db.operation(job.op.operation_id)
          if (op.status !== (phase === 'start' ? 'QUEUED' : 'RUNNING')) return false
          const state = this.db.session(sid)
          job.op = op
          try {
            const w = this.worker
            requireThat(w && w.session === sid && state.owner === owner(job.principal))
            if (phase === 'start') {
              await w.check(state.snapshot, job)
              op.status = 'RUNNING'
            } else await w.run(state, job, this.db)
          } catch (e) {
            const known = e instanceof Problem
            op.status = known ? 'FAILED' : 'UNKNOWN_EFFECT'
            op.effect = known ? 'none' : 'unknown'
            op.error = (known ? e : new Problem(500, 'UNKNOWN_EFFECT', '无法确认执行结果。')).fault()
          }
          this.update(state, op)
          this.save(state)
          return op.status === 'RUNNING'
        })
        this.notify(sid)
        if (!proceed) break
      }
    }
    this.running = false
  }
}
