import type { IncomingMessage, ServerResponse } from 'node:http'
import { exists, requireThat, type Identity } from '@webridge/core'
import { readWrite, send, type RouteHandler } from '../../apps/server/src/http.ts'
import { routes, validQuery } from '../../apps/server/src/schema.ts'
import type { Service } from '../../apps/server/src/service.ts'
import type { RecordOfSession } from '../../apps/server/src/store.ts'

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

export function sessionRoutes(service: Service): RouteHandler {
  return async (req, res, { pathname, searchParams: q }, p, csrf) => {
    const route = exists(routes.find((r) => r.method === req.method && r.pattern.test(pathname)))
    const resource = route.pattern.exec(pathname)?.[1]
    const kind = route.kind
    validQuery(kind, q)
    if (kind === 'sessionEvents') return stream(service, p, resource!, q, req, res)
    let key: string | undefined,
      body = {}
    if (req.method === 'POST') {
      const write = await readWrite(req, csrf)
      key = write.key
      body = write.body
      requireThat(route.body?.(body), 400, 'BAD_INPUT', '请求不符合接口契约。')
    }
    const data = await service.handle({ kind, body, principal: p, resource, query: q, key })
    requireThat(!route.response || route.response(data), 500, 'CONTRACT_ERROR', '响应不符合接口契约。')
    send(res, route.status, data)
  }
}
