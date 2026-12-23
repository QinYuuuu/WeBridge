import type { LoginChallengeMaterial, LoginChallengeMetadata, SessionSnapshot } from '@webridge/contracts'
import { id, iso, requireThat } from '@webridge/core'
import { png } from '@webridge/adapter-mock'

export class ChallengeCache {
  private meta?: LoginChallengeMetadata
  private image?: Buffer
  private revision = 0
  private pending?: string
  constructor(private readonly windowMs: number) {}
  begin() {
    return (this.pending = id('attempt'))
  }
  publish(s: SessionSnapshot, m: LoginChallengeMaterial) {
    if (m.attempt_id !== this.pending) return false
    const image = m.kind === 'payload' ? png(m.payload_bytes) : Buffer.from(m.image_bytes)
    this.clear()
    this.image = image
    const revision = ++this.revision
    this.meta = {
      session_id: s.session_id,
      session_generation: s.session_generation,
      revision,
      issued_at: m.issued_at,
      display_until: iso(Date.now() + this.windowMs),
      provider_expires_at: m.provider_expires_at,
      status: 'active',
      challenge_id: id('challenge'),
      attempt_id: m.attempt_id,
      render_path: `/v1/sessions/${s.session_id}/login/challenge/image?session_generation=${s.session_generation}&revision=${revision}`,
    }
    return true
  }
  expired() {
    return !!this.meta && Date.parse(this.meta.display_until) <= Date.now()
  }
  read() {
    requireThat(
      this.meta && this.image && !this.expired(),
      410,
      'CHALLENGE_GONE',
      '二维码已失效，请重新发起登录。',
    )
    return this.meta
  }
  render(generation: number, revision: number) {
    const m = this.read()
    requireThat(
      m.revision === revision && m.session_generation === generation,
      410,
      'CHALLENGE_GONE',
      '二维码已更新。',
    )
    return Buffer.from(this.image!)
  }
  clear() {
    this.image?.fill(0)
    this.image = undefined
    this.meta = undefined
    this.pending = undefined
  }
}
