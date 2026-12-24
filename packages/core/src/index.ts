import { randomUUID, createHash } from 'node:crypto'
import type {
  AuthenticatedPrincipal,
  Fault,
  JsonObject,
  AdapterResult,
  SessionSnapshot,
} from '@webridge/contracts'

export const id = (prefix: string) => prefix + '_' + randomUUID()
export const iso = (ms = Date.now()) => new Date(ms).toISOString()
export const sha = (v: string | Uint8Array) => createHash('sha256').update(v).digest('hex')
export function digest(value: unknown) {
  return sha(
    JSON.stringify(value, (_, v) =>
      v && typeof v === 'object' && !Array.isArray(v)
        ? Object.fromEntries(
            Object.keys(v)
              .sort()
              .map((k) => [k, v[k]]),
          )
        : v,
    ),
  )
}
export class Problem extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message)
  }
  fault(): Fault {
    return {
      code: this.code,
      message: this.message,
      request_id: id('req'),
      retryable: this.status === 503 || this.status === 429,
    }
  }
}
export function requireThat(
  test: unknown,
  status = 403,
  code = 'PERMISSION_DENIED',
  message = 'Permission denied for this operation.',
): asserts test {
  if (!test) throw new Problem(status, code, message)
}
export function exists<T>(v: T | undefined | null): T {
  requireThat(v != null, 404, 'RESOURCE_NOT_FOUND', 'Resource not found.')
  return v
}
export function unwrap<T>(res: AdapterResult<T>): T {
  if (res.ok) return res.value
  throw new Problem(409, res.error.code, res.error.message)
}
export interface Identity extends AuthenticatedPrincipal {
  expires: number
}
export const owner = (p: Identity) => JSON.stringify([p.tenant_id, p.user_id])
export const actor = (p: Identity) => JSON.stringify([owner(p), p.actor_type, p.agent_id])
export function human(p: Identity) {
  requireThat(p.actor_type === 'human' && !p.agent_id)
}
export function generation(s: SessionSnapshot, b: JsonObject) {
  requireThat(
    s.session_generation === b.session_generation,
    409,
    'STALE_GENERATION',
    'The session has changed. Refresh its state before retrying.',
  )
}
export const localUser: Identity = {
  tenant_id: 'local',
  user_id: 'desktop',
  actor_type: 'human',
  agent_id: null,
  authenticated_at: iso(),
  expires: Date.now() + 8 * 3600000,
}
export const fixture = {
  deployment_mode: 'local_worker',
  worker_ref: 'worker_example',
  profile_ref: 'profile_example',
  requested_level: 'L0',
  consent_ref: 'consent_example',
} as const
export const apps = ['wx0000000000000001', 'wx0000000000000002']
export const recipes = ['miniapp.inspect_basic', 'mock.unknown_effect']
export function recipeHash(name: string) {
  return digest({ name, version: '1', adapter: 'mock-v1', inputs: {} })
}
