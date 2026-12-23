import { randomBytes } from 'node:crypto'
import { type RequestListener, type IncomingMessage, type ServerResponse } from 'node:http'
import { readFileSync } from 'node:fs'
import { exists, human, Problem, requireThat, type Identity } from '@webridge/core'
import type { RecordOfSession } from './store.ts'
import { routes, validQuery, validKey } from './schema.ts'
import { Service } from './service.ts'

function stream(
  service: Service,
  p: Identity,
  sid: string,
  q: URLSearchParams,
  req: IncomingMessage,
  res: ServerResponse,
) {
  const state = service.owned(p, sid)
  requireThat(state.snapshot.control_state !== 'REVOKED')
  const cursor = q.get('cursor'),
    last = req.headers['last-event-id']
  requireThat(
    (cursor === null || last === undefined || cursor === last) &&
      (cursor?.length ?? 0) <= 512 &&
      (last?.length ?? 0) <= 512,
    400,
    'BAD_INPUT',
    '事件游标冲突。',
  )
  const ref = cursor ?? last
  const from = state.events.find((e) => e.event_id === ref)
  requireThat(ref === undefined || from, 409, 'CURSOR_EXPIRED', '请重新获取快照和游标。')
  let seq = from?.sequence ?? 0
  function push(current: RecordOfSession) {
    if (p.expires <= Date.now()) return res.end()
    for (const e of current.events) {
      if (e.sequence <= seq) continue
      if (!res.write('id: ' + e.event_id + '\nevent: ' + e.type + '\ndata: ' + JSON.stringify(e) + '\n\n'))
        return res.end()
      seq = e.sequence
    }
    if (current.snapshot.control_state === 'REVOKED') res.end()
  }
  res.writeHead(200, { 'Content-Type': 'text/event-stream; charset=utf-8' })
  res.write(': ready\n\n')
  const timer = setInterval(() => {
    if (Date.now() >= p.expires) res.end()
    else res.write(': ping\n\n')
  }, 10000)
  service.events.on(sid, push)
  res.on('close', () => {
    clearInterval(timer)
    service.events.off(sid, push)
  })
  push(state)
}
const files = new Map([
  ['/', ['index.html', 'text/html']],
  ['/app.js', ['app.js', 'text/javascript']],
  ['/style.css', ['style.css', 'text/css']],
])
function send(res: ServerResponse, status: number, data: unknown) {
  const png = Buffer.isBuffer(data)
  res.writeHead(status, { 'Content-Type': png ? 'image/png' : 'application/json; charset=utf-8' })
  res.end(png ? data : JSON.stringify(data))
}
async function readBody(req: IncomingMessage) {
  requireThat(
    req.headers['content-type']?.split(';')[0].trim() === 'application/json',
    400,
    'BAD_INPUT',
    '仅支持 JSON。',
  )
  const chunks: Buffer[] = []
  let size = 0
  for await (const part of req) {
    size += part.length
    requireThat(size <= 32768, 400, 'BAD_INPUT', '请求过大。')
    chunks.push(part)
  }
  try {
    return JSON.parse(Buffer.concat(chunks).toString())
  } catch {
    throw new Problem(400, 'BAD_INPUT', '无效 JSON。')
  }
}
export function serverFor(service: Service, tokens: Map<string, Identity>): RequestListener {
  const cookies = new Map<string, { p: Identity; csrf: string }>()
  return async (req, res) => {
    res.setHeader('Cache-Control', 'no-store')
    res.setHeader('X-Content-Type-Options', 'nosniff')
    res.setHeader('Referrer-Policy', 'no-referrer')
    res.setHeader(
      'Content-Security-Policy',
      "default-src 'self'; img-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'",
    )
    try {
      const host = req.headers.host
      requireThat(
        host === '127.0.0.1:' + req.socket.localPort &&
          (!req.headers.origin || req.headers.origin === 'http://' + host),
      )
      const { pathname, searchParams: q } = new URL(req.url!, 'http://' + host)
      const asset = files.get(pathname)
      if (asset && req.method === 'GET') {
        const data = readFileSync(new URL(import.meta.resolve('@webridge/web/' + asset[0])))
        res.writeHead(200, { 'Content-Type': asset[1] + '; charset=utf-8' })
        return res.end(data)
      }
      const auth = req.headers.authorization
      const cookie = cookies.get(
        req.headers.cookie?.match(/(?:^|;\s*)bridge_session=([a-f0-9]+)/)?.[1] ?? '',
      )
      const p = auth ? tokens.get(auth.match(/^Bearer (\S+)$/)?.[1] ?? '') : cookie?.p
      requireThat(p && p.expires > Date.now(), 401, 'AUTH_REQUIRED', '请使用本机模拟密钥连接。')
      if (pathname === '/mock/connect' && req.method === 'POST') {
        human(p)
        requireThat(auth)
        const key = randomBytes(32).toString('hex')
        cookies.set(key, { p, csrf: randomBytes(24).toString('hex') })
        res.setHeader('Set-Cookie', 'bridge_session=' + key + '; Path=/; HttpOnly; SameSite=Strict; Secure')
        return send(res, 200, { mock: true })
      }
      if (pathname === '/mock/context' && req.method === 'GET' && cookie && !auth) {
        human(p)
        const sid = service.worker?.session
        if (sid) service.owned(p, sid)
        return send(res, 200, { csrf: cookie.csrf, session_id: sid ?? null })
      }
      const route = exists(routes.find((r) => r.method === req.method && r.pattern.test(pathname)))
      const resource = route.pattern.exec(pathname)?.[1]
      const kind = route.kind
      validQuery(kind, q)
      if (kind === 'sessionEvents') return stream(service, p, resource!, q, req, res)
      let key: string | undefined,
        body = {}
      if (req.method === 'POST') {
        if (!auth)
          requireThat(
            cookie && req.headers['x-csrf-token'] === cookie.csrf,
            403,
            'CSRF_INVALID',
            '请求校验失败。',
          )
        const k = req.headers['idempotency-key']
        requireThat(typeof k === 'string' && validKey(k), 400, 'BAD_INPUT', '缺少有效幂等键。')
        key = k
        body = await readBody(req)
        requireThat(route.body?.(body), 400, 'BAD_INPUT', '请求不符合接口契约。')
      }
      const data = await service.handle({ kind, body, principal: p, resource, query: q, key })
      requireThat(!route.response || route.response(data), 500, 'CONTRACT_ERROR', '响应不符合接口契约。')
      send(res, route.status, data)
    } catch (e) {
      const err = e instanceof Problem ? e : new Problem(500, 'INTERNAL_ERROR', '服务处理失败。')
      if (!res.headersSent) send(res, err.status, { error: err.fault() })
      else res.end()
    }
  }
}
