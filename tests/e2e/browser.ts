import { chromium } from 'playwright-core'
import { createServer } from 'node:http'
import { once } from 'node:events'
import assert from 'node:assert/strict'
import { localUser } from '@webridge/core'
import { serverFor } from '../../apps/server/src/http.ts'
import { Service } from '../../apps/server/src/service.ts'
import { join } from 'node:path'

const service = new Service()
let launches = 0
const http = createServer(
  serverFor(service, new Map([['test-user', localUser]]), async () =>
    ++launches === 1 ? 'started' : 'already_running',
  ),
).listen(0, '127.0.0.1')
await once(http, 'listening')
const addr = http.address()
assert(addr && typeof addr === 'object')
const browser = await chromium.launch(
  process.env.CHROME_PATH ? { executablePath: process.env.CHROME_PATH } : { channel: 'msedge' },
)
const page = await browser.newPage({ viewport: { width: 1280, height: 840 } })
page.setDefaultTimeout(5000)
const errors: string[] = []
page.on('pageerror', (e) => errors.push(e.message))
const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
const visible = async (text: string) => page.getByText(text, { exact: true }).first().waitFor()
async function shot(name: string) {
  if (process.env.SHOT_DIR)
    await page.screenshot({ path: join(process.env.SHOT_DIR, name + '.png'), fullPage: true })
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth))
}
try {
  await page.goto('http://127.0.0.1:' + addr.port)
  await visible('连接本地执行器')
  assert(await page.getByRole('button', { name: '启动微信' }).isDisabled())
  await shot('start')
  await page.getByPlaceholder('输入本机连接密钥').fill('test-user')
  await click('连接本机')
  await click('启动微信')
  await visible('已启动微信，请在微信客户端中完成登录。')
  assert.equal(service.worker, undefined)
  await click('启动微信')
  await visible('微信已在运行，请查看任务栏或系统托盘。')
  assert.equal(launches, 2)
  await click('创建会话并发起登录')
  await visible('等待模拟扫码')
  await page.waitForFunction(() => document.querySelector('img')?.naturalWidth)
  await shot('login')
  await click('刷新二维码')
  await page.getByText(/第 2 版/).waitFor()
  await page.reload()
  await page.getByText(/第 2 版/).waitFor()
  await page.setViewportSize({ width: 375, height: 800 })
  await shot('mobile')
  await click('模拟过期')
  await click('发起登录')
  await click('模拟扫码')
  await click('模拟手机确认')
  await click('确认账号')
  await page.getByRole('combobox').selectOption({ index: 2 })
  await click('绑定目标')
  await click('恢复控制')
  await visible('只读检查')
  await page.reload()
  await click('只读检查')
  await page.locator('pre').waitFor()
  assert.match(await page.locator('pre').innerText(), /wx0000000000000002/)
  await shot('targets')
  await click('暂停')
  await click('模拟目标重连')
  await visible('绑定目标')
  await click('模拟切换账号')
  await visible('确认登录账号')
  await click('撤销控制')
  await visible('控制已撤销')
  await click('关闭会话')
  await visible('开始模拟会话')
  assert.deepEqual(errors, [])
  console.log('Browser flow passed.')
} catch (e) {
  console.error(errors, await page.locator('body').innerText())
  throw e
} finally {
  await browser.close()
  http.close()
  service.shutdown()
}
