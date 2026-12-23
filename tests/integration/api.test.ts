import { test, type TestContext } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { setTimeout as wait } from 'node:timers/promises'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { serverFor } from '../../apps/server/src/http.ts'
import { sessionRoutes } from './session-routes.ts'
import { Service } from '../../apps/server/src/service.ts'
import { apps, fixture, id, localUser, sha, type Identity } from '@webridge/core'
import { validate, routes } from '../../apps/server/src/schema.ts'
import { ChallengeCache } from '../../apps/server/src/challenge.ts'
import {
  readWeChatConfig,
  type launchWeChat,
  type readWeChatWindow,
  type loginSavedAccount,
  type wechatPreview,
} from '../../apps/server/src/wechat.ts'

const gen = { session_generation: 1 }
async function start(
  t: TestContext,
  delay = 4,
  path = ':memory:',
  launch?: typeof launchWeChat,
  inspectWindow?: typeof readWeChatWindow,
  directLogin?: typeof loginSavedAccount,
  preview?: typeof wechatPreview,
) {
  const service = new Service(path, delay)
  const auth = new Map<string, Identity>([
    ['ok', localUser],
    ['other', { ...localUser, user_id: 'evil' }],
    ['tenant', { ...localUser, tenant_id: 'other' }],
    ['agent', { ...localUser, actor_type: 'agent', agent_id: 'bot' }],
    ['expired', { ...localUser, expires: 1 }],
  ])
  const server = createServer(
    serverFor(launch, inspectWindow, sessionRoutes(service), directLogin, preview, (authorization) =>
      auth.get(authorization.match(/^Bearer (\S+)$/)?.[1] ?? ''),
    ),
  ).listen(0, '127.0.0.1')
  await once(server, 'listening')
  const addr = server.address()
  assert(addr && typeof addr === 'object')
  const base = 'http://127.0.0.1:' + addr.port
  t.after(() => {
    server.close()
    server.closeAllConnections()
    service.shutdown()
  })
  async function request(
    path: string,
    body?: object,
    key = id('key'),
    token = 'ok',
    headers: Record<string, string> = {},
  ) {
    return fetch(base + path, {
      method: body ? 'POST' : 'GET',
      headers: {
        ...(token ? { Authorization: 'Bearer ' + token } : {}),
        ...(body ? { 'Content-Type': 'application/json', 'Idempotency-Key': key } : {}),
        ...headers,
      },
      body: JSON.stringify(body),
    })
  }
  async function browserSession() {
    const context = await request('/local/context', undefined, undefined, '', {
      'Sec-Fetch-Site': 'same-origin',
    })
    assert.equal(context.status, 200)
    const cookie = context.headers.get('set-cookie')!.split(';')[0]
    const { csrf } = (await context.json()) as { csrf: string }
    return { cookie, 'X-CSRF-Token': csrf }
  }
  async function call(path: string, body?: object, status = 200, key?: string, token?: string) {
    const r = await request(path, body, key, token)
    const data = (await r.json()) as any
    assert.equal(r.status, status, path + ' ' + JSON.stringify(data))
    assert.equal(r.headers.get('cache-control'), 'no-store')
    if (status >= 400) assert(validate('ErrorResponse')(data))
    return data
  }
  const key = id('key')
  const s = await call('/v1/sessions', fixture, 201, key)
  const root = '/v1/sessions/' + s.session_id
  const mock = '/mock/sessions/' + s.session_id
  const challenge = root + '/login/challenge'
  async function finish(op: any) {
    for (let i = 0; i < 100; i++) {
      const result = await call('/v1/operations/' + op.operation_id)
      if (!['QUEUED', 'RUNNING'].includes(result.status)) return result
      await wait(6)
    }
    assert.fail('operation timeout')
  }
  async function run(path: string, b: object) {
    const op = await finish(await call(root + path, b, 202))
    assert.equal(op.status, 'SUCCEEDED', JSON.stringify(op))
    return op
  }
  async function login() {
    await run('/login/attempts', gen)
    await call(mock + '/events', { ...gen, event: 'scan', revision: 1 })
    const account = await call(mock + '/events', { ...gen, event: 'login', revision: 1 })
    return { ...gen, expected_account_ref: account.account_ref }
  }
  async function bind() {
    await call(root + '/account-confirmations', await login())
    const { grant_ref } = await call(mock + '/state')
    const { items } = await call(root + '/miniapps')
    const b = {
      ...gen,
      grant_ref,
      candidate_ref: items[0].candidate_ref,
      expected_app_id: apps[0],
      expected_runtime_generation: 1,
    }
    const { target_ref, target_generation } = await call(root + '/miniapps/bind', b)
    await call(root + '/control', { ...gen, action: 'resume', reason: 'test' }, 202)
    const action = {
      ...gen,
      grant_ref,
      target_ref,
      target_generation,
      recipe_id: 'miniapp.inspect_basic',
      recipe_version: '1',
      inputs: {},
      timeout_ms: 5000,
    }
    return { action, b, items }
  }
  return { service, request, browserSession, call, root, mock, s, challenge, finish, login, bind, key, run }
}
test('WeChat reloads the Windows section and rejects missing or invalid Windows paths', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'webridge-config-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const file = join(dir, 'config.toml')
  const read = () => readWeChatConfig(file, 'win32')
  const configure = (path: string) => writeFileSync(file, "[wechat.windows]\npath = '" + path + "'\n")
  assert.throws(read, { code: 'CONFIG_UNREADABLE' })
  for (const toml of ['[wechat', '', '[wechat.windows]\npath = 1', "[wechat]\npath = 'C:\\Weixin.exe'"]) {
    writeFileSync(file, toml)
    assert.throws(read, { code: 'CONFIG_INVALID' })
  }
  for (const path of [
    '',
    'Weixin.exe',
    '\\\\server\\share\\WeChat.exe',
    'C:\\other.exe',
    'C:\\Weixin.exe -x',
  ]) {
    configure(path)
    assert.throws(read, { code: 'CONFIG_INVALID' })
  }
  for (const path of ['D:\\应用程序\\Weixin\\Weixin.exe', 'C:\\Program Files\\Tencent\\WeChat\\WeChat.exe']) {
    configure(path)
    assert.deepEqual(read(), { platform: 'windows', path })
  }
})
test('one TOML file supports both platforms and validates only the selected section', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'webridge-platform-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const file = join(dir, 'config.toml')
  const windows = "[wechat.windows]\npath = 'C:\\Weixin.exe'\n"
  const linux = "[wechat.linux]\npath = '/opt/wechat/wechat'\n"
  for (const display of [undefined, 'auto', 'desktop', 'xvfb']) {
    writeFileSync(file, windows + linux + (display ? "display = '" + display + "'" : ''))
    assert.deepEqual(readWeChatConfig(file, 'linux'), {
      platform: 'linux',
      path: '/opt/wechat/wechat',
      display: display ?? 'auto',
    })
    if (process.platform === 'linux' || process.platform === 'win32')
      assert.deepEqual(readWeChatConfig(file), readWeChatConfig(file, process.platform))
  }
  for (const settings of ['', "[wechat.linux]\npath = 'wechat'", linux + "display = 'offscreen'"]) {
    writeFileSync(file, windows + settings)
    assert.throws(() => readWeChatConfig(file, 'linux'), { code: 'CONFIG_INVALID' })
    assert.deepEqual(readWeChatConfig(file, 'win32'), { platform: 'windows', path: 'C:\\Weixin.exe' })
  }
  writeFileSync(file, linux)
  assert.equal(readWeChatConfig(file, 'linux').platform, 'linux')
  assert.throws(() => readWeChatConfig(file, 'win32'), { code: 'CONFIG_INVALID' })
  assert.throws(() => readWeChatConfig(file, 'darwin'), { code: 'UNSUPPORTED_PLATFORM' })
})
test('the console creates a session on same-origin page load and reuses it on refresh', async (t) => {
  const { request, browserSession } = await start(t)
  const context = (headers: Record<string, string>) =>
    request('/local/context', undefined, undefined, '', headers)
  assert.equal((await context({})).status, 403)
  for (const site of ['none', 'cross-site', 'same-site'])
    assert.equal((await context({ 'Sec-Fetch-Site': site })).status, 403)
  const headers = await browserSession()
  const res = await context({ cookie: headers.cookie, 'Sec-Fetch-Site': 'same-origin' })
  assert.equal(res.headers.get('set-cookie'), null)
  assert.deepEqual(await res.json(), { csrf: headers['X-CSRF-Token'] })
  assert.equal((await request('/local/connect', {}, undefined, '', headers)).status, 404)
  assert.equal((await browserSession()).cookie === headers.cookie, false)
})
test('desktop launch requires the console, rejects arguments, and merges concurrent clicks', async (t) => {
  let calls = 0
  const { request, browserSession } = await start(t, 4, ':memory:', async () => {
    calls++
    await wait(50)
    return calls === 1 ? 'started' : 'already_running'
  })
  const url = '/local/wechat/launch'
  assert.equal((await request(url, {}, undefined, '')).status, 401)
  assert.equal((await request(url, {})).status, 403)
  const headers = await browserSession()
  const { cookie } = headers
  assert.equal((await request(url, {}, undefined, '', { cookie })).status, 403)
  assert.equal(
    (await request(url, {}, undefined, '', { ...headers, Origin: 'https://example.org' })).status,
    403,
  )
  assert.equal((await request(url, { path: 'other.exe' }, undefined, '', headers)).status, 400)
  assert.equal((await request(url + '?args=x', {}, undefined, '', headers)).status, 400)
  assert.equal((await request(url, {}, 'bad', '', headers)).status, 400)
  assert.equal(calls, 0)
  const click = async (key = id('key')) => (await request(url, {}, key, '', headers)).json()
  const key = id('key')
  const started = { status: 'started' }
  assert.deepEqual(await Promise.all([click(key), click()]), [started, started])
  assert.deepEqual(await click(key), started)
  assert.equal(calls, 1)
  assert.deepEqual(await click(), { status: 'already_running' })
})
test('saved account login is an explicit console action with independent idempotency', async (t) => {
  let calls = 0
  const { request, browserSession } = await start(
    t,
    4,
    ':memory:',
    async () => 'already_running',
    async () => 'ACCOUNT_PICKER',
    async () => {
      calls++
      await wait(50)
      return 'login_requested'
    },
  )
  const url = '/local/wechat/login'
  assert.equal((await request(url, {}, undefined, '')).status, 401)
  assert.equal((await request(url, {})).status, 403)
  assert.equal((await request(url, {}, undefined, 'agent')).status, 403)
  const headers = await browserSession()
  const { cookie } = headers
  const key = id('key')
  assert.equal((await request(url, {}, key, '', { cookie })).status, 403)
  assert.equal((await request(url, {}, 'bad', '', headers)).status, 400)
  assert.equal((await request(url, { pid: 1 }, key, '', headers)).status, 400)
  assert.equal((await request(url + '?name=login', {}, key, '', headers)).status, 400)
  assert.equal((await request('/local/wechat/launch', {}, key, '', headers)).status, 200)
  assert.equal((await request('/local/wechat/login-state', undefined, undefined, '', headers)).status, 200)
  assert.equal(calls, 0)
  const click = async (idempotencyKey: string) => (await request(url, {}, idempotencyKey, '', headers)).json()
  const requested = { status: 'login_requested' }
  assert.deepEqual(await Promise.all([click(key), click(id('key'))]), [requested, requested])
  assert.deepEqual(await click(key), requested)
  assert.equal(calls, 1)
})
test('process preview accepts only a reference issued to this browser for this process lifetime', async (t) => {
  const client = { pid: 300, created: '1234' }
  let frames = 0
  const { request, browserSession } = await start(t, 4, ':memory:', undefined, undefined, undefined, {
    list: async () => [client],
    frame: async (target) => {
      assert.deepEqual(target, client)
      return ++frames === 1 ? Buffer.from('synthetic') : 'EXITED'
    },
  })
  const list = '/local/wechat/processes'
  const frame = '/local/wechat/preview/frame'
  assert.equal((await request(list)).status, 403)
  assert.equal((await request(frame, {}, undefined, 'agent')).status, 403)
  const headers = await browserSession()
  const res = await request(list, undefined, undefined, '', headers)
  const { processes } = (await res.json()) as { processes: { pid: number; ref: string }[] }
  const { ref } = processes[0]
  assert.deepEqual(processes, [{ pid: 300, ref }])
  assert.match(ref, /^[a-f0-9]{32}$/)
  const fetchFrame = (body: object, h: Record<string, string> = headers) =>
    request(frame, body, undefined, '', h)
  assert.equal((await fetchFrame({ ref }, { cookie: headers.cookie })).status, 403)
  assert.equal((await fetchFrame({ ref }, await browserSession())).status, 404)
  assert.equal((await fetchFrame({ pid: 300, ref })).status, 400)
  assert.equal(frames, 0)
  const picture = await fetchFrame({ ref })
  assert.equal(picture.headers.get('cache-control'), 'no-store')
  assert.equal(picture.headers.get('content-type'), 'image/png')
  assert.equal(await picture.text(), 'synthetic')
  assert.deepEqual(await (await fetchFrame({ ref })).json(), { state: 'EXITED' })
  assert.equal((await fetchFrame({ ref })).status, 404)
  assert.equal(frames, 2)
})
test('desktop login checks are console-only and cannot authenticate a mock session', async (t) => {
  let calls = 0
  const { request, browserSession, call, root, s } = await start(t, 4, ':memory:', undefined, async () => {
    calls++
    await wait(50)
    return 'MAIN_WINDOW'
  })
  const url = '/local/wechat/login-state'
  await call(url, undefined, 401, undefined, '')
  await call(url, undefined, 403)
  await call(url, undefined, 403, undefined, 'agent')
  const { cookie } = await browserSession()
  const get = (path = url) => request(path, undefined, undefined, '', { cookie })
  assert.equal((await get(url + '?pid=123')).status, 400)
  assert.equal(calls, 0)
  const responses = await Promise.all([get(), get()])
  assert.equal(calls, 1)
  for (const res of responses) {
    assert.equal(res.headers.get('cache-control'), 'no-store')
    assert.deepEqual(await res.json(), { state: 'MAIN_WINDOW' })
  }
  assert.deepEqual(await call(root), s)
})
test('OpenAPI routes, ownership, input validation and scoped idempotency', async (t) => {
  const { call, s, key, root } = await start(t)
  assert.equal(routes.filter((r) => !r.kind.startsWith('mock')).length, 20)
  assert.equal(s.verified_level, 'L0')
  assert.deepEqual(await call('/v1/sessions', fixture, 201, key), s)
  await call('/v1/sessions', { ...fixture, requested_level: 'L1' }, 409, key)
  await call('/v1/sessions', { ...fixture, tenant_id: 'evil' }, 400)
  await call('/v1/sessions', { ...fixture, worker_ref: 'other' }, 403)
  await call('/v1/sessions', fixture, 409)
  await call('/v1/sessions', fixture, 400, 'short')
  for (const [token, status] of [
    ['', 401],
    ['expired', 401],
    ['tenant', 404],
    ['other', 404],
    ['agent', 403],
  ] as const)
    await call(root, undefined, status, undefined, token)
  const caps = await call(root + '/capabilities')
  assert.equal(caps.items.length, 12)
  assert(caps.items.every((v: any) => v.status !== 'verified'))
  await call(root + '/logout', gen, 422)
  await call(
    root + '/miniapps/open',
    { ...gen, grant_ref: 'x', app_id: apps[0], entry_ref: null, parameters: {} },
    422,
  )
})
test('T01–06, T24 challenge read, concurrency, stale callback, expiry, no secrets', async (t) => {
  const { service, challenge, call, run, root, request, finish, mock, s } = await start(t)
  await call(challenge, undefined, 410)
  await run('/login/attempts', gen)
  const m = await call(challenge)
  assert.equal(m.provider_expires_at, null)
  assert.deepEqual(await call(challenge), m)
  const image = await request(m.render_path)
  assert.equal(image.headers.get('content-type'), 'image/png')
  assert.equal(image.headers.get('cache-control'), 'no-store')
  assert.equal(
    Buffer.from(await image.arrayBuffer())
      .subarray(1, 4)
      .toString(),
    'PNG',
  )
  await call(m.render_path, undefined, 404, undefined, 'other')
  await call(m.render_path.replace('generation=1', 'generation=2'), undefined, 410)
  assert.equal(service.worker!.client.refreshCount, 0)
  const key = id('key')
  const refresh = challenge + '/refresh'
  const requests = await Promise.all(
    Array.from({ length: 8 }, () => call(refresh, { ...gen, expected_revision: 1 }, 202, key)),
  )
  assert.equal(new Set(requests.map((r) => r.operation_id)).size, 1)
  assert.equal((await finish(requests[0])).status, 'SUCCEEDED')
  assert.equal(service.worker!.client.refreshCount, 1)
  await call(refresh, { ...gen, expected_revision: 2 }, 409, key)
  await call(refresh, { ...gen, expected_revision: 1 }, 409)
  await call(m.render_path, undefined, 410)
  await call(mock + '/events', { ...gen, event: 'login', revision: 1 }, 410)
  assert.equal((await call(challenge)).revision, 2)
  await call(mock + '/events', { ...gen, event: 'expire', revision: 2 })
  await call(challenge, undefined, 410)
  assert.equal((await call(root)).login_state, 'EXPIRED')
  const cache = new ChallengeCache(1)
  const old = cache.begin()
  const latest = cache.begin()
  const material = {
    kind: 'payload' as const,
    payload_bytes: Buffer.from('https://example.invalid/'),
    issued_at: new Date().toISOString(),
    provider_challenge_ref: null,
    provider_expires_at: null,
  }
  assert(cache.publish(s, { ...material, attempt_id: latest }))
  assert(!cache.publish(s, { ...material, attempt_id: old }))
  await wait(4)
  assert.throws(() => cache.read())
  assert.doesNotMatch(
    JSON.stringify(service.db.session(s.session_id)),
    /WEBRIDGE MOCK ONLY|payload_bytes|Cookie|Authorization/,
  )
})
test('T07–08 human account confirmation and existing login', async (t) => {
  const { login, call, root, run, challenge } = await start(t)
  const body = await login()
  const op = await run('/login/attempts', gen)
  assert(op.result.already_logged_in)
  await call(challenge, undefined, 410)
  await call(root + '/account-confirmations', { ...gen, expected_account_ref: 'other' }, 409)
  await call(root + '/account-confirmations', body, 403, undefined, 'agent')
  assert.equal((await call(root)).account_binding_state, 'CONFIRMATION_REQUIRED')
  await call(root + '/account-confirmations', body)
})
test('T10–12, T21–22, T26 exact binding, evidence, reconnect, account change', async (t) => {
  const { bind, call, root, run, mock } = await start(t)
  const { action, b, items } = await bind()
  for (const c of items.slice(1))
    await call(root + '/miniapps/bind', { ...b, candidate_ref: c.candidate_ref }, 409)
  await call(root + '/miniapps/bind', { ...b, expected_runtime_generation: 2 }, 409)
  for (const diff of [
    { inputs: { script: 'run' } },
    { recipe_version: '2' },
    { grant_ref: 'other' },
    { recipe_id: 'cdp' },
  ])
    await call(root + '/actions', { ...action, ...diff }, 403)
  const op = await run('/actions', action)
  assert.equal(op.result.output.app_id, apps[0])
  const path = '/v1/evidence/' + op.result.evidence_refs[0]
  const meta = await call(path)
  assert.equal(meta.sha256, sha(JSON.stringify(await call(path + '/content'))))
  await call(path, undefined, 404, undefined, 'tenant')
  await call(path + '/content', undefined, 404, undefined, 'other')
  await call('/v1/operations/' + op.operation_id, undefined, 404, undefined, 'other')
  await call(mock + '/events', { ...gen, event: 'reconnect' })
  await call(root + '/actions', action, 409)
  await call(root + '/miniapps/bind', b, 409)
  const s = await call(mock + '/events', { ...gen, event: 'switch' })
  assert.equal(s.session_generation, 2)
  assert.equal(s.control_state, 'PAUSED')
  await call(root + '/actions', action, 409)
  await call(path, undefined, 404)
  await call(root + '/account-confirmations', {
    session_generation: 2,
    expected_account_ref: s.account_ref,
  })
  await call(
    root + '/miniapps/bind',
    {
      ...b,
      session_generation: 2,
      candidate_ref: (await call(root + '/miniapps')).items[0].candidate_ref,
      expected_runtime_generation: 3,
    },
    403,
  )
})
test('T15, T28 unknown effects cannot be replayed or rolled back', async (t) => {
  const { bind, call, root, finish } = await start(t)
  const { action } = await bind()
  const input = { ...action, recipe_id: 'mock.unknown_effect' }
  const key = id('key')
  const op = await finish(await call(root + '/actions', input, 202, key))
  assert.equal(op.status, 'UNKNOWN_EFFECT')
  assert.equal((await call(root + '/actions', input, 202, key)).operation_id, op.operation_id)
  await call(root + '/actions', input, 409)
  assert.equal(
    (await call('/v1/operations/' + op.operation_id + '/cancel', { reason: 'test' }, 202)).status,
    'UNKNOWN_EFFECT',
  )
})
test('T16 queue checks expiry, cancellation, revoke and close', async (t) => {
  const { bind, call, root, service, finish } = await start(t, 32)
  const { action } = await bind()
  const submit = () => call(root + '/actions', action, 202)
  const a = await submit(),
    b = await submit()
  const cancel = '/v1/operations/' + b.operation_id + '/cancel'
  await call(cancel, { reason: 'test' }, 404, undefined, 'other')
  assert.equal((await call(cancel, { reason: 'cancel' }, 202)).status, 'CANCELLED')
  const grant = service.worker!.grant!
  Object.assign(grant, { expires: 1 })
  assert.equal((await finish(a)).error.code, 'GRANT_EXPIRED')
  Object.assign(grant, { expires: Date.now() + 5000 })
  const c = await submit()
  await call(root + '/control', { ...gen, action: 'revoke', reason: 'user' }, 202)
  assert.equal((await finish(c)).status, 'FAILED')
  await call(root + '/actions', action, 403)
  await call(root + '/control', { ...gen, action: 'resume', reason: 'test' }, 403)
  await call(root + '/close', gen, 202)
  const closed = await call(root)
  assert.equal(closed.login_state, 'LOGGED_IN')
  assert.equal(closed.lifecycle, 'CLOSED')
})
test('T18–19 SSE ordering, stale cursor, authorization, disconnect on revoke', async (t) => {
  const { request, call, root, s } = await start(t)
  await call(root + '/events?cursor=expired', undefined, 409)
  assert.equal(
    (await request(root + '/events?cursor=a', undefined, undefined, 'ok', { 'Last-Event-ID': 'b' })).status,
    400,
  )
  await call(root + '/events', undefined, 404, undefined, 'other')
  await call(root + '/control', { ...gen, action: 'pause', reason: 'test' }, 202)
  const r = await request(root + '/events?cursor=' + s.event_cursor)
  await call(root + '/control', { ...gen, action: 'revoke', reason: 'test' }, 202)
  const stream = await r.text()
  const events = stream
    .split('\n')
    .filter((x) => x.startsWith('data: '))
    .map((x) => JSON.parse(x.slice(6)))
  assert(events.some((e) => e.type === 'authorization.revoked'))
  events.forEach((e, i) => {
    assert(validate('SessionEvent')(e))
    assert.equal(e.sequence, i + 2)
  })
})
test('cookie CSRF and restart never replay a pending operation', async (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'webridge-'))
  const path = join(dir, 'test.sqlite')
  try {
    const { request, root, service, s, browserSession } = await start(t, 500, path)
    const { cookie, 'X-CSRF-Token': csrf } = await browserSession()
    const url = root + '/login/attempts'
    assert.equal((await request(url, gen, undefined, '', { cookie })).status, 403)
    const op = (await (
      await request(url, gen, undefined, '', { cookie, 'X-CSRF-Token': csrf })
    ).json()) as any
    service.shutdown()
    const next = new Service(path)
    assert.equal(next.db.session(s.session_id).snapshot.lifecycle, 'CLOSED')
    assert.equal(next.db.operation(op.operation_id).status, 'CANCELLED')
    next.shutdown()
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})
test('old references cannot cross sessions on a reused profile', async (t) => {
  const { root, bind, call, run, finish } = await start(t)
  const { action, b } = await bind()
  const result = await run('/actions', action)
  await call(root + '/close', gen, 202)
  const next = await call('/v1/sessions', fixture, 201)
  const sid = next.session_id
  const path = '/v1/sessions/' + sid
  await finish(await call(path + '/login/attempts', gen, 202))
  const event = '/mock/sessions/' + sid + '/events'
  await call(event, { ...gen, event: 'scan', revision: 1 })
  const s = await call(event, { ...gen, event: 'login', revision: 1 })
  await call(path + '/account-confirmations', { ...gen, expected_account_ref: s.account_ref })
  const { grant_ref } = await call('/mock/sessions/' + sid + '/state')
  const candidate_ref = (await call(path + '/miniapps')).items[0].candidate_ref
  await call(path + '/miniapps/bind', { ...b, grant_ref }, 409)
  await call(path + '/miniapps/bind', { ...b, candidate_ref }, 403)
  await call(path + '/miniapps/bind', { ...b, candidate_ref, grant_ref })
  await call(path + '/actions', { ...action, grant_ref }, 409)
  await call('/v1/evidence/' + result.result.evidence_refs[0], undefined, 409)
})
test('competing refreshes recheck revision in queue', async (t) => {
  const { run, root, call, finish, service } = await start(t, 25)
  await run('/login/attempts', gen)
  const submit = () => call(root + '/login/challenge/refresh', { ...gen, expected_revision: 1 }, 202)
  const ops = await Promise.all([submit(), submit()])
  const results = await Promise.all(ops.map(finish))
  assert.deepEqual(results.map((r) => r.status).sort(), ['FAILED', 'SUCCEEDED'])
  assert.equal(service.worker!.client.refreshCount, 1)
})
test('deadline, pause and changed target generation block dispatch', async (t) => {
  const { root, bind, call, finish } = await start(t, 20)
  const { action } = await bind()
  const timed = await finish(await call(root + '/actions', { ...action, timeout_ms: 5 }, 202))
  assert.equal(timed.error.code, 'DEADLINE_EXCEEDED')
  await call(root + '/actions', { ...action, target_generation: 9 }, 409)
  const queued = await call(root + '/actions', action, 202)
  await call(root + '/control', { ...gen, action: 'pause', reason: 'test' }, 202)
  await call(root + '/control', { ...gen, action: 'resume', reason: 'test' }, 202)
  assert.equal((await finish(queued)).status, 'FAILED')
})
