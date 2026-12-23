import { readFileSync } from 'node:fs'
import { parse } from 'yaml'
import { Ajv2020 } from 'ajv/dist/2020.js'
import formats from 'ajv-formats'
import { requireThat } from '@webridge/core'

const openapi = new URL(import.meta.resolve('@webridge/contracts/openapi.yaml'))
export const api = parse(readFileSync(openapi, 'utf8'), {
  maxAliasCount: 2000,
})
const ajv = new Ajv2020({ strict: false, ownProperties: true })
formats.default(ajv)
ajv.addSchema({ components: api.components }, 'bridge')
export const validate = (name: string) => ajv.getSchema('bridge#/components/schemas/' + name)!
export const routes = Object.keys(api.paths).map((path) => {
  const method = Object.keys(api.paths[path])[0]
  const op = api.paths[path][method]
  const kind: string = op.operationId
  const ref = op.requestBody?.content['application/json'].schema.$ref
  const status = Number(Object.keys(op.responses).find((k) => k.startsWith('2')))
  const response = op.responses[status].content['application/json']?.schema.$ref
  return {
    method: method.toUpperCase(),
    kind,
    pattern: new RegExp('^' + path.replace(/\{\w+\}/, '([a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127})') + '$'),
    body: ref ? validate(ref.split('/').pop()) : undefined,
    status,
    response: response ? validate(response.split('/').pop()) : undefined,
  }
})
for (const kind of ['mockEvent', 'mockState']) {
  const write = kind === 'mockEvent'
  const number = { type: 'integer', minimum: 1, maximum: Number.MAX_SAFE_INTEGER }
  routes.push({
    method: write ? 'POST' : 'GET',
    kind,
    pattern: new RegExp('^/mock/sessions/([a-z0-9_-]+)/' + (write ? 'events' : 'state') + '$'),
    status: 200,
    response: undefined,
    body: write
      ? ajv.compile({
          type: 'object',
          additionalProperties: false,
          required: ['event', 'session_generation'],
          properties: {
            event: { enum: ['scan', 'login', 'expire', 'switch', 'reconnect'] },
            session_generation: number,
            revision: number,
          },
        })
      : undefined,
  })
}
export const validKey = ajv.compile(api.components.parameters.IdempotencyKey.schema)
export function validQuery(kind: string, q: URLSearchParams) {
  const keys = Array.from(q.keys())
  const allowed =
    kind === 'loginChallengeImageGet'
      ? ['session_generation', 'revision']
      : kind === 'sessionEvents'
        ? ['cursor']
        : []
  requireThat(
    keys.every((k) => allowed.includes(k) && q.getAll(k).length === 1),
    400,
    'BAD_INPUT',
    '查询参数不合法。',
  )
  if (kind === 'loginChallengeImageGet')
    requireThat(
      allowed.every((k) => /^[1-9][0-9]*$/.test(q.get(k) ?? '') && Number.isSafeInteger(Number(q.get(k)))),
      400,
      'BAD_INPUT',
      '缺少有效代次或版本。',
    )
}
