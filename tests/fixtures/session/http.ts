import { type RequestListener, type IncomingMessage, type ServerResponse } from 'node:http'
import { Problem, requireThat, type Identity } from '@webridge/core'

export type RouteHandler = (
  req: IncomingMessage,
  res: ServerResponse,
  url: URL,
  principal: Identity,
  csrf?: string,
) => Promise<void>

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
// Only used by the mock session contract tests.
export function serverFor(
  routes: RouteHandler,
  resolve: (authorization: string) => Identity | undefined,
): RequestListener {
  return async (req, res) => {
    res.setHeader('Cache-Control', 'no-store')
    try {
      const p = resolve(req.headers.authorization ?? '')
      requireThat(p && p.expires > Date.now(), 401, 'AUTH_REQUIRED', 'Session expired')
      await routes(req, res, new URL(req.url!, 'http://localhost'), p)
    } catch (e) {
      const err = e instanceof Problem ? e : new Problem(500, 'INTERNAL_ERROR', '服务处理失败。')
      if (!res.headersSent) send(res, err.status, { error: err.fault() })
      else res.end()
    }
  }
}
