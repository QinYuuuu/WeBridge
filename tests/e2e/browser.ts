import { chromium } from 'playwright-core'
import { createServer } from 'node:http'
import { once } from 'node:events'
import assert from 'node:assert/strict'
import { localUser } from '@webridge/core'
import { serverFor } from '../../apps/server/src/http.ts'
import type { WeChatWindowState } from '../../apps/server/src/wechat.ts'
import { join } from 'node:path'

let launches = 0
let desktop: WeChatWindowState = 'ACCOUNT_PICKER'
const http = createServer(
  serverFor(
    new Map([['test-user', localUser]]),
    async () => (++launches === 1 ? 'started' : 'already_running'),
    async () => desktop,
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
  await visible('微信扫码登录')
  await shot('start')
  const key = page.getByPlaceholder('输入本机连接密钥')
  await key.fill('incorrect')
  await click('连接本机')
  await visible('请使用本机密钥连接。')
  await key.fill('test-user')
  await click('连接本机')
  await visible('本机已连接')
  await page.reload()
  await visible('本机已连接')
  assert.doesNotMatch(await page.locator('body').innerText(), /模拟|Mock/i)
  for (const path of ['/mock/context', '/mock/connect', '/v1/sessions']) {
    const response = await page.request.fetch(new URL(path, page.url()).href, {
      method: path.endsWith('context') ? 'GET' : 'POST',
      headers: { Authorization: 'Bearer test-user' },
      data: {},
    })
    assert.equal(response.status(), 404)
  }

  // Synthetic window frames only. No real desktop or account appears in test artifacts.
  await page.evaluate(() => {
    navigator.mediaDevices.getDisplayMedia = async (options) => {
      if (options?.audio !== false) throw new Error('Unexpected audio request')
      const surface = document.body.dataset.surface
      if (!surface) throw new DOMException('Cancelled', 'NotAllowedError')
      const canvas = document.createElement('canvas')
      canvas.width = 320
      canvas.height = 420
      const media = canvas.captureStream(5)
      const [track] = media.getVideoTracks()
      const context = canvas.getContext('2d')!
      context.fillStyle = '#106b5c'
      context.fillRect(0, 0, canvas.width, canvas.height)
      track.getSettings = () => ({ displaySurface: surface })
      const stop = track.stop.bind(track)
      track.stop = () => {
        stop()
        document.body.dataset.ended = track.readyState
      }
      document.body.dataset.ended = ''
      return media
    }
  })
  const surface = (kind: string) =>
    page.evaluate((value) => {
      document.body.dataset.surface = value
    }, kind)
  const stopped = async () => {
    await page.waitForFunction(() => document.body.dataset.ended === 'ended')
    assert(await page.locator('#window').isHidden())
    assert(await page.evaluate(() => document.querySelector('video')!.srcObject === null))
  }
  await click('扫码登录')
  await visible('微信显示了已保存的账号。请在微信中点“切换账号”进入扫码页。')
  assert(await page.locator('#preview').isHidden())
  desktop = 'QR_READY'
  await visible('选择微信登录窗口')
  await shot('desktop-login')
  await click('选择微信窗口')
  await visible('未授权窗口预览，可重新选择。')
  await surface('monitor')
  await click('选择微信窗口')
  await visible('请选择“窗口”中的微信登录窗口，不能共享整个屏幕或标签页。')
  await stopped()
  await surface('window')
  await click('选择微信窗口')
  await visible('停止预览')
  await page.waitForFunction(() => document.querySelector('video')!.videoWidth === 320)
  await shot('window')
  await page.setViewportSize({ width: 375, height: 800 })
  await shot('mobile')
  await click('停止预览')
  await stopped()
  await click('选择微信窗口')
  await visible('停止预览')
  desktop = 'WAITING_PHONE_CONFIRMATION'
  await visible('等待手机确认。请核对登录设备后在手机上确认。')
  await stopped()
  desktop = 'MAIN_WINDOW'
  await visible('已检测到微信主窗口，请在客户端核对登录账号。')
  assert.equal(launches, 1)
  desktop = 'EXPIRED'
  await click('扫码登录')
  await visible('二维码已过期，请在微信客户端中刷新二维码。')
  desktop = 'QR_READY'
  await click('选择微信窗口')
  await visible('停止预览')
  await click('停止检测')
  await stopped()
  desktop = 'NOT_RUNNING'
  await click('扫码登录')
  await visible('未检测到微信进程，请重新打开微信。')
  assert.equal(launches, 3)
  assert.deepEqual(errors, [])
  console.log('Browser flow passed.')
} catch (e) {
  console.error(e, await page.locator('body').innerText())
  throw e
} finally {
  await browser.close()
  http.close()
}
