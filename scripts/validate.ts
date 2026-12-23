import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import assert from 'node:assert/strict'
import { api, routes, validate } from '../apps/server/src/schema.ts'
import { sha } from '@webridge/core'

const root = new URL('../', import.meta.url)
const profilePath = 'configs/profiles/compatibility.example.json'
const profile = JSON.parse(readFileSync(new URL(profilePath, root), 'utf8'))
assert.equal(profile.production_allowed, false)
assert.equal(profile.verified_automation_level, null)
assert.equal(profile.status, 'unverified')
assert.deepEqual(
  profile.capabilities.map((c: { name: string }) => c.name).sort(),
  [...api.components.schemas.CapabilityName.enum].sort(),
)
for (const item of profile.capabilities) assert(validate('CapabilityRecord')(item))
const schemas = Object.keys(api.components.schemas)
for (const name of schemas) assert(validate(name))
let examples = 0
for (const path of Object.keys(api.paths)) {
  const entry = api.paths[path]
  for (const method of Object.keys(entry)) {
    const op = entry[method]
    const route = routes.find((r) => r.kind === op.operationId)
    assert(route && route.method === method.toUpperCase())
    assert.equal(op['x-authorization-required'], true)
    if (method === 'post') assert(route.body)
    for (const media of [
      op.requestBody?.content['application/json'],
      op.responses[route.status].content['application/json'],
    ]) {
      if (!media?.example) continue
      const check = validate(media.schema.$ref.split('/').pop())
      assert(check(media.example), op.operationId + ' ' + JSON.stringify(check.errors))
      examples++
    }
  }
}
const report = {
  scope: 'L0 mock / static contract checks only',
  openapi: api.openapi,
  paths: Object.keys(api.paths).length,
  schemas: schemas.length,
  validated_json_examples: examples,
  compatibility_status: profile.status,
  production_allowed: false,
  real_wechat_tested: false,
  real_wmpf_tested: false,
  sha256: Object.fromEntries(
    ['packages/contracts/src/index.ts', 'packages/contracts/openapi.yaml', profilePath].map((file) => [
      file,
      sha(readFileSync(new URL(file, root))),
    ]),
  ),
}
mkdirSync(new URL('reports/', root), { recursive: true })
writeFileSync(new URL('reports/validation_report.json', root), JSON.stringify(report, null, 2) + '\n')
console.log(report)
