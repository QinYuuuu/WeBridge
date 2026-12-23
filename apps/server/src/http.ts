import { randomBytes } from 'node:crypto'
import { type RequestListener, type IncomingMessage, type ServerResponse } from 'node:http'
import { readFileSync } from 'node:fs'
import { exists, human, Problem, requireThat, type Identity } from '@webridge/core'
import { launchWeChat, readWeChatWindow, type LaunchStatus, type WeChatWindowState } from './wechat.ts'

export type RouteHandler = (
  req: IncomingMessage,
  res: ServerResponse,
  url: URL,
  principal: Identity,
  csrf?: string,
) => Promise<void>

const files = new Map([
  ['/', ['index.html', 'text/html']],
  ['/app.js', ['app.js', 'text/javascript']],
  ['/style.css', ['style.css', 'text/css']],
])
export function send(res: ServerResponse, status: number, data: unknown) {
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
export async function readWrite(req: IncomingMessage, csrf?: string) {
  if (!req.headers.authorization)
    requireThat(csrf && req.headers['x-csrf-token'] === csrf, 403, 'CSRF_INVALID', '请求校验失败。')
  const key = req.headers['idempotency-key']
  requireThat(
    typeof key === 'string' && key.length >= 16 && key.length <= 200,
    400,
    'BAD_INPUT',
    '缺少有效幂等键。',
  )
  return { key, body: await readBody(req) }
}
export function serverFor(
  tokens: Map<string, Identity>,
  launch = launchWeChat,
  inspectWindow = readWeChatWindow,
  additionalRoutes?: RouteHandler,
): RequestListener {
  const cookies = new Map<string, { p: Identity; csrf: string }>()
  const launches = new Map<string, Promise<LaunchStatus>>()
  let pending: Promise<LaunchStatus> | undefined
  let inspection: Promise<WeChatWindowState> | undefined
  return async (req, res) => {
    res.setHeader('Cache-Control', 'no-store')
    res.setHeader('X-Content-Type-Options', 'nosniff')
    res.setHeader('Referrer-Policy', 'no-referrer')
    res.setHeader(
      'Content-Security-Policy',
      "default-src 'self'; media-src 'self' blob:; form-action 'none'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'",
    )
    try {
      const host = req.headers.host
      requireThat(
        host === '127.0.0.1:' + req.socket.localPort &&
          (!req.headers.origin || req.headers.origin === 'http://' + host),
      )
      const url = new URL(req.url!, 'http://' + host)
      const { pathname, searchParams: q } = url
      const asset = files.get(pathname)
      if (asset && req.method === 'GET') {
        const data = readFileSync(new URL(import.meta.resolve('@webridge/web/' + asset[0])))
        res.writeHead(200, { 'Content-Type': asset[1] + '; charset=utf-8' })
        return res.end(data)
      }
      const auth = req.headers.authorization
      const cookie = cookies.get(req.headers.cookie?.match(/(?:^|;\s*)bridge_session=([a-f0-9]+)/)?.[1] ?? '')
      const p = auth ? tokens.get(auth.match(/^Bearer (\S+)$/)?.[1] ?? '') : cookie?.p
      requireThat(p && p.expires > Date.now(), 401, 'AUTH_REQUIRED', '请使用本机密钥连接。')
      if (pathname.startsWith('/local/')) requireThat(!q.size, 400, 'BAD_INPUT', '不接受查询参数。')
      if (pathname === '/local/connect' && req.method === 'POST') {
        human(p)
        requireThat(auth)
        const key = randomBytes(32).toString('hex')
        cookies.set(key, { p, csrf: randomBytes(24).toString('hex') })
        res.setHeader('Set-Cookie', 'bridge_session=' + key + '; Path=/; HttpOnly; SameSite=Strict; Secure')
        return send(res, 200, { connected: true })
      }
      if (pathname === '/local/context' && req.method === 'GET' && cookie && !auth) {
        human(p)
        return send(res, 200, { csrf: cookie.csrf })
      }
      if (pathname === '/local/wechat/login-state' && req.method === 'GET') {
        human(p)
        requireThat(cookie && !auth)
        inspection ??= inspectWindow().finally(() => {
          inspection = undefined
        })
        return send(res, 200, { state: await inspection })
      }
      if (pathname === '/local/wechat/launch' && req.method === 'POST') {
        human(p)
        requireThat(cookie && !auth)
        const { key, body } = await readWrite(req, cookie.csrf)
        requireThat(
          body && typeof body === 'object' && !Array.isArray(body) && !Object.keys(body).length,
          400,
          'BAD_INPUT',
          '启动微信只接受空对象。',
        )
        // Share concurrent clicks across tabs and replay retries within the browser session.
        const scope = cookie.csrf + ':' + key
        let result = launches.get(scope)
        if (!result) {
          pending ??= launch().finally(() => {
            pending = undefined
          })
          result = pending
          launches.set(scope, result)
          if (launches.size > 128) launches.delete(launches.keys().next().value!)
        }
        return send(res, 200, { status: await result })
      }
      await exists(additionalRoutes)(req, res, url, p, cookie?.csrf)
    } catch (e) {
      const err = e instanceof Problem ? e : new Problem(500, 'INTERNAL_ERROR', '服务处理失败。')
      if (!res.headersSent) send(res, err.status, { error: err.fault() })
      else res.end()
    }
  }
}
