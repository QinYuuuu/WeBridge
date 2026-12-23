import { createServer } from 'node:http'
import { serverFor } from './http.ts'

const port = Number(process.env.PORT ?? 3780)
if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('PORT 需要是 1 到 65535 的整数。')
createServer(serverFor()).listen(port, '127.0.0.1', () => {
  console.log('WeBridge · WeChat   http://127.0.0.1:' + port)
})
