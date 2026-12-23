import assert from 'node:assert/strict'
import { join } from 'node:path'
import { chromium } from 'playwright-core'

const url = process.env.WEBRIDGE_TEST_URL
assert(url)
const browser = await chromium.launch(
  process.env.CHROME_PATH ? { executablePath: process.env.CHROME_PATH } : { channel: 'msedge' },
)
try {
  const page = await browser.newPage()
  page.setDefaultTimeout(8000)
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  async function check(name: string) {
    if (process.env.SHOT_DIR)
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
    await entry.getByRole('button', { name: '停止' }).click()
    await entry.getByText('已停止').waitFor()
  }
  assert.deepEqual(errors, [])
  console.log('Instance console passed (desktop and mobile)')
} finally {
  await browser.close()
}
