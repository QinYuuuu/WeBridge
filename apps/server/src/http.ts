import { randomBytes } from 'node:crypto'
import { type RequestListener, type IncomingMessage, type ServerResponse } from 'node:http'
import { readFileSync } from 'node:fs'
import { exists, human, Problem, requireThat, type Identity } from '@webridge/core'
import {
  launchWeChat,
  loginSavedAccount,
  readWeChatWindow,
  wechatPreview,
  type WeChatWindowState,
} from './wechat.ts'
import type { PreviewTarget } from './platform/desktop.ts'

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
// Share concurrent clicks across tabs and replay retries within the browser session.
function desktopAction<T>(action: () => Promise<T>) {
  const results = new Map<string, Promise<T>>()
  let pending: Promise<T> | undefined
  return (scope: string) => {
    const prior = results.get(scope)
    if (prior) return prior
    pending ??= action().finally(() => {
      pending = undefined
    })
    results.set(scope, pending)
    if (results.size > 128) results.delete(results.keys().next().value!)
    return pending
  }
}

export function serverFor(
  tokens: Map<string, Identity>,
  launch = launchWeChat,
  inspectWindow = readWeChatWindow,
  additionalRoutes?: RouteHandler,
  login = loginSavedAccount,
  preview = wechatPreview,
): RequestListener {
  const cookies = new Map<string, { p: Identity; csrf: string; targets: Map<string, PreviewTarget> }>()
  const startClient = desktopAction(launch)
  const signIn = desktopAction(login)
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
        cookies.set(key, { p, csrf: randomBytes(24).toString('hex'), targets: new Map() })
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
      if (pathname === '/local/wechat/processes' && req.method === 'GET') {
        human(p)
        requireThat(cookie && !auth)
        const targets = await preview.list()
        const processes = targets.map((target) => {
          let ref = [...cookie.targets].find(
            ([, item]) => item.pid === target.pid && item.created === target.created,
          )?.[0]
          if (!ref) ref = randomBytes(16).toString('hex')
          else cookie.targets.delete(ref)
          cookie.targets.set(ref, target)
          return { ref, pid: target.pid }
        })
        while (cookie.targets.size > Math.max(32, processes.length))
          cookie.targets.delete(cookie.targets.keys().next().value!)
        return send(res, 200, { processes })
      }
      if (pathname === '/local/wechat/preview/frame' && req.method === 'POST') {
        human(p)
        requireThat(cookie && !auth)
        const { body } = await readWrite(req, cookie.csrf)
        requireThat(
          typeof body?.ref === 'string' && Object.keys(body).length === 1,
          400,
          'BAD_INPUT',
          '请选择微信进程。',
        )
        const target = cookie.targets.get(body.ref)
        requireThat(target, 404, 'PREVIEW_NOT_FOUND', '请重新选择微信进程。')
        const frame = await preview.frame(target)
        if (frame === 'EXITED') cookie.targets.delete(body.ref)
        return send(res, 200, Buffer.isBuffer(frame) ? frame : { state: frame })
      }
      if (
        req.method === 'POST' &&
        (pathname === '/local/wechat/launch' || pathname === '/local/wechat/login')
      ) {
        human(p)
        requireThat(cookie && !auth)
        const { key, body } = await readWrite(req, cookie.csrf)
        requireThat(
          body && typeof body === 'object' && !Array.isArray(body) && !Object.keys(body).length,
          400,
          'BAD_INPUT',
          '此操作只接受空对象。',
        )
        const scope = cookie.csrf + ':' + key
        const action = pathname === '/local/wechat/login' ? signIn : startClient
        return send(res, 200, { status: await action(scope) })
      }
      await exists(additionalRoutes)(req, res, url, p, cookie?.csrf)
    } catch (e) {
      const err = e instanceof Problem ? e : new Problem(500, 'INTERNAL_ERROR', '服务处理失败。')
      if (!res.headersSent) send(res, err.status, { error: err.fault() })
      else res.end()
    }
  }
}
