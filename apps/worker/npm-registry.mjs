// Used only in the Node build stages. Both lockfiles pin absolute tarball URLs.
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { readFileSync, writeFileSync } from 'node:fs'

const [manager, ...args] = process.argv.slice(2)
const registry = process.env.NPM_REGISTRY?.replace(/\/+$/, '')
const file = manager === 'yarn' ? 'yarn.lock' : 'package-lock.json'

async function run(options) {
  const child = spawn(manager, [...args, ...options], { stdio: ['ignore', 'inherit', 'pipe'] })
  let errors = ''
  child.stderr.setEncoding('utf8').on('data', (chunk) => {
    process.stderr.write(chunk)
    errors = (errors + chunk).slice(-16384)
  })
  const [code] = await once(child, 'close')
  return { code: code ?? 1, errors }
}

async function install() {
  const defaults = manager === 'yarn' ? ['--network-timeout', '600000'] : []
  if (!registry) return (await run(defaults)).code

  const original = readFileSync(file, 'utf8')
  const official = /^(\s*(?:resolved\s+|"resolved":\s*)")https:\/\/registry\.(?:npmjs\.org|yarnpkg\.com)\//gm
  const mirror = original.replace(official, (_, prefix) => prefix + registry + '/')
  const options = manager === 'yarn'
    ? ['--network-timeout', '30000']
    : ['--fetch-retries=1', '--fetch-timeout=30000']
  console.log('Using npm registry ' + registry)
  let result
  try {
    writeFileSync(file, mirror)
    result = await run(['--registry', registry + '/', ...options])
  } finally {
    writeFileSync(file, original)
  }

  // A package's lifecycle script can fail independently of the registry.
  if (!result.code || /Command failed|error command (?:failed|sh )/i.test(result.errors)) return result.code
  const network = /ENOTFOUND|EAI_AGAIN|ECONN|ETIMEDOUT|ESOCKETTIMEDOUT|EHOSTUNREACH|ENETUNREACH|E[45]\d\d|FETCH_ERROR/
  if (!result.errors.includes(registry) && !network.test(result.errors)) return result.code
  console.warn('Registry request failed. Retrying once with the original registries.')
  return (await run(defaults)).code
}

process.exitCode = await install()
