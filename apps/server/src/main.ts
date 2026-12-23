import { randomBytes } from 'node:crypto'
import { createServer } from 'node:http'
import { mkdirSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { localUser } from '@webridge/core'
import { serverFor } from './http.ts'
import { Service } from './service.ts'

const port = Number(process.env.PORT ?? 3780)
if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('PORT 需要是 1 到 65535 的整数。')
const token = randomBytes(32).toString('hex')
// npm runs workspace scripts from apps/server. Keep the journal and key at the repository root.
const dataDir = resolve(import.meta.dirname, '../../../.webridge')
mkdirSync(dataDir, { recursive: true })
// Bind before opening the worker journal so a second launch cannot close the first session.
const http = createServer()
http.listen(port, '127.0.0.1', () => {
  const service = new Service(resolve(dataDir, `mock-${port}.sqlite`))
  const bridge = serverFor(service, new Map([[token, localUser]]))
  http.on('request', bridge)
  writeFileSync(resolve(dataDir, `key-${port}`), token, { mode: 0o600 })
  console.log(
    'WeBridge · L0 Mock   http://127.0.0.1:' +
      port +
      '\n本机连接密钥已写入 .webridge/key-' +
      port +
      '，8 小时后失效。',
  )
})
