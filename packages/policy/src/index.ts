import type {
  CanonicalAction,
  PolicyDecision,
  PolicyVerifier,
  AuthenticatedPrincipal,
  SessionSnapshot,
  CapabilityName,
} from '@webridge/contracts'
import {
  apps,
  digest,
  fixture,
  id,
  iso,
  localUser,
  owner,
  recipes,
  recipeHash,
  requireThat,
  type Identity,
} from '@webridge/core'

// A preconfigured local fixture. No public API can choose principals or issue grants.
export function checkConsent(p: Identity, request: Record<string, unknown>) {
  requireThat(
    owner(p) === owner(localUser) &&
      request.deployment_mode === fixture.deployment_mode &&
      request.worker_ref === fixture.worker_ref &&
      request.profile_ref === fixture.profile_ref &&
      request.consent_ref === fixture.consent_ref,
  )
}
export class MockGrant implements PolicyVerifier {
  readonly ref = id('grant')
  readonly start = Date.now()
  readonly expires = this.start + 30 * 60_000
  remaining = 100
  private readonly allowed = new Map(recipes.map((name) => [name, recipeHash(name)]))
  constructor(
    private readonly principal: Identity,
    private readonly session: SessionSnapshot,
  ) {}
  async authorize(p: AuthenticatedPrincipal, a: CanonicalAction, now: string): Promise<PolicyDecision> {
    const denied: PolicyDecision = {
      allowed: false,
      code: 'PERMISSION_DENIED',
      reason: 'The operation is outside the authorized scope of the mock task.',
    }
    if (
      this.principal.tenant_id !== p.tenant_id ||
      this.principal.user_id !== p.user_id ||
      p.actor_type !== 'human' ||
      p.agent_id !== null ||
      a.grant_ref !== this.ref ||
      a.session_id !== this.session.session_id ||
      a.session_generation !== this.session.session_generation ||
      !a.account_ref ||
      a.account_ref !== this.session.account_ref ||
      !a.app_id ||
      !apps.includes(a.app_id)
    )
      return denied
    if (Date.parse(now) < this.start || Date.parse(now) >= this.expires || this.remaining <= 0)
      return { allowed: false, code: 'GRANT_EXPIRED', reason: 'The grant has expired or its budget is exhausted.' }
    let capability_scope: CapabilityName[] = ['miniapp.bind']
    if (a.action_name === 'actionSubmit') {
      if (
        !a.target_ref ||
        !a.target_generation ||
        !a.recipe_id ||
        this.allowed.get(a.recipe_id) !== a.implementation_sha256 ||
        a.recipe_version !== '1' ||
        a.inputs_sha256 !== digest({})
      )
        return denied
      capability_scope = ['miniapp.recipe.execute']
    } else if (a.action_name !== 'miniappBind') return denied
    return {
      allowed: true,
      decision_ref: id('decision'),
      policy_revision: 'mock-v1',
      valid_until: iso(this.expires),
      capability_scope,
    }
  }
}
