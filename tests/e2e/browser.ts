import assert from 'node:assert/strict'
import { join } from 'node:path'
import { chromium } from 'playwright-core'

const url = process.env.WEBRIDGE_TEST_URL
const real = process.env.WEBRIDGE_TEST_RUNTIME === 'wslc'
assert(url)
const browser = await chromium.launch(
  process.env.CHROME_PATH ? { executablePath: process.env.CHROME_PATH } : { channel: 'msedge' },
)
try {
  const page = await browser.newPage()
  page.setDefaultTimeout(real ? 40000 : 8000)
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  async function check(name: string) {
    if (!real && process.env.SHOT_DIR)
      await page.screenshot({ path: join(process.env.SHOT_DIR, name + '.png'), fullPage: true })
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  }
  await page.goto(url)
  await page.getByText('还没有实例').waitFor()
  await check('empty')
  for (const width of [1280, 375]) {
    await page.setViewportSize({ width, height: 800 })
    const name = '测试实例 ' + width
    await click('创建实例')
    await page.getByLabel('实例名称').fill(name)
    await click('创建')
    const entry = page.locator('article').filter({ hasText: name })
    await entry.getByText('已停止').waitFor()
    await entry.getByRole('button', { name: '启动' }).click()
    await entry.getByText('运行中').waitFor()
    await page.reload()
    await entry.getByText('运行中').waitFor()
    await check('instances-' + width)
    await entry.getByRole('button', { name: '详情与登录' }).click()
    await page.getByRole('dialog').getByText(name).waitFor()
    if (real) {
      await click('开启预览')
      await page.getByText('可见登录二维码').waitFor()
      assert.notEqual(await page.locator('#uptime').textContent(), '—')
      const image = page.locator('#image img')
      assert(await image.evaluate((img: HTMLImageElement) => img.naturalWidth > 0 && img.naturalHeight > 0))
      assert(await page.locator('#details').evaluate((el) => el.scrollWidth <= el.clientWidth))
      assert(await page.locator('#account-check').isHidden())
      // Simulate one unavailable window between two real frames. Never read the QR content.
      await page.route(
        '**/previews/*/frame',
        (route) => route.fulfill({ status: 503, json: { error: { code: 'FRAME_UNAVAILABLE' } } }),
        { times: 1 },
      )
      await page.getByText('正在重试', { exact: true }).waitFor()
      assert.equal(await image.count(), 0)
      await page.getByText('可见登录二维码').waitFor()
      assert.equal(await image.count(), 1)
      const closed = page.waitForResponse(
        (res) => res.request().method() === 'DELETE' && res.status() === 204,
      )
      await click('关闭预览')
      await closed
      assert.equal(await image.count(), 0)
    } else {
      await page.getByText(/WEBRIDGE_API_KEY/).waitFor()
      assert(await page.getByRole('button', { name: '开启预览' }).isDisabled())
      await check('detail-' + width)
    }
    await click('关闭详情')
    page.once('dialog', (dialog) => dialog.accept())
    await entry.getByRole('button', { name: '停止' }).click()
    await entry.getByText('已停止').waitFor()
  }
  assert.deepEqual(errors, [])
  console.log('Instance console passed (desktop and mobile)')
} finally {
  await browser.close()
}
