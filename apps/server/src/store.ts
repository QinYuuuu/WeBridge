import { DatabaseSync } from 'node:sqlite'
import type {
  Operation,
  SessionEvent,
  SessionSnapshot,
  EvidenceMetadata,
  JsonObject,
} from '@webridge/contracts'
import { exists, id, iso, Problem, requireThat, sha } from '@webridge/core'

export interface RecordOfSession {
  owner: string
  snapshot: SessionSnapshot
  sequence: number
  events: SessionEvent[]
}
export class Store {
  readonly db: DatabaseSync
  constructor(path = ':memory:') {
    this.db = new DatabaseSync(path)
    this.db.exec(`
      CREATE TABLE IF NOT EXISTS sessions(id TEXT PRIMARY KEY, body TEXT);
      CREATE TABLE IF NOT EXISTS operations(id TEXT PRIMARY KEY, body TEXT);
      CREATE TABLE IF NOT EXISTS evidence(id TEXT PRIMARY KEY, body TEXT);
      CREATE TABLE IF NOT EXISTS retries(id TEXT PRIMARY KEY, body TEXT);
    `)
    // A new mock worker cannot inherit a live lease or replay interrupted commands.
    this.db.exec('BEGIN')
    for (const row of this.db
      .prepare("SELECT body FROM sessions WHERE json_extract(body,'$.snapshot.lifecycle')='ACTIVE'")
      .all()) {
      const state: RecordOfSession = JSON.parse(String(row.body))
      Object.assign(state.snapshot, {
        lifecycle: 'CLOSED',
        control_state: 'REVOKED',
        runtime_state: 'STOPPED',
        worker_boot_id: null,
      })
      this.event(state, 'session.updated', { reason: 'WORKER_RESTARTED' })
      this.put('sessions', state.snapshot.session_id, state)
    }
    for (const row of this.db
      .prepare(
        "SELECT body FROM operations WHERE json_extract(body,'$.status') IN ('QUEUED','RUNNING','CANCEL_REQUESTED')",
      )
      .all()) {
      const op: Operation = JSON.parse(String(row.body))
      op.status = op.status === 'QUEUED' ? 'CANCELLED' : 'UNKNOWN_EFFECT'
      op.effect = op.status === 'CANCELLED' ? 'none' : 'unknown'
      op.updated_at = iso()
      op.error = new Problem(409, 'WORKER_RESTARTED', '执行器重启，未重放操作。').fault()
      this.put('operations', op.operation_id, op)
      const state = this.session(op.session_id)
      this.event(state, 'operation.updated', { operation_id: op.operation_id, status: op.status })
      this.put('sessions', op.session_id, state)
    }
    this.db.exec('COMMIT')
  }
  private read<T>(table: string, key: string): T | undefined {
    const row = this.db.prepare('SELECT body FROM ' + table + ' WHERE id=?').get(key)
    return row && JSON.parse(String(row.body))
  }
  put(table: 'sessions' | 'operations' | 'retries' | 'evidence', key: string, value: unknown) {
    this.db.prepare('INSERT OR REPLACE INTO ' + table + ' VALUES (?,?)').run(key, JSON.stringify(value))
  }
  session(key: string) {
    return exists(this.read<RecordOfSession>('sessions', key))
  }
  operation(key: string) {
    return exists(this.read<Operation>('operations', key))
  }
  retry(key: string, hash: string) {
    const row = this.read<{ hash: string; result: object }>('retries', key)
    requireThat(!row || row.hash === hash, 409, 'IDEMPOTENCY_CONFLICT', '同一幂等键的请求内容不一致。')
    return row?.result
  }
  event(state: RecordOfSession, type: SessionEvent['type'], data: JsonObject = {}) {
    const s = state.snapshot
    const now = iso()
    s.updated_at = now
    s.event_cursor = id('evt')
    state.events.push({
      event_id: s.event_cursor,
      type,
      session_id: s.session_id,
      session_generation: s.session_generation,
      sequence: ++state.sequence,
      occurred_at: now,
      observed_at: now,
      data,
    })
    if (state.events.length > 128) state.events.shift()
  }
  saveEvidence(op: Operation, content: JsonObject, grant: string) {
    const raw = JSON.stringify(content)
    const meta: EvidenceMetadata = {
      evidence_id: id('evidence'),
      operation_id: op.operation_id,
      session_id: op.session_id,
      content_type: 'application/json',
      byte_size: Buffer.byteLength(raw),
      sha256: sha(raw),
      redacted: true,
      completeness: 'complete_for_scope',
      missing_reasons: [],
      created_at: iso(),
      expires_at: iso(Date.now() + 86400000),
    }
    this.put('evidence', meta.evidence_id, { meta, content, grant })
    return meta.evidence_id
  }
  evidence(key: string) {
    return exists(
      this.read<{ meta: EvidenceMetadata; content: JsonObject; grant: string }>('evidence', key),
    )
  }
}
