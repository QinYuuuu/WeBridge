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
  const page = await browser.newPage({ locale: 'zh-CN' })
  page.setDefaultTimeout(real ? 40000 : 8000)
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  page.on('console', (m) => {
    if (m.type() === 'error' && m.text().includes('Content Security Policy'))
      errors.push('Browser blocked a resource. Check the content security policy.')
  })
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  async function check(name: string) {
    if (!real && process.env.SHOT_DIR)
      await page.screenshot({ path: join(process.env.SHOT_DIR, name + '.png'), fullPage: true })
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  }
  await page.goto(url)
  await page.getByText('还没有实例').waitFor()
  await check('empty')
  if (!real) {
    assert(await page.locator('#build').isHidden())
    // Exercise the WSLC controls without replacing a developer's local image.
    let state = 'IDLE'
    let starts = 0
    await page.route('**/v1/instances', (route) =>
      route.fulfill({ json: { runtime: 'wslc', items: [] } }),
    )
    await page.route('**/v1/worker-image/build', (route) => {
      const post = route.request().method() === 'POST'
      if (post) {
        assert.deepEqual(route.request().postDataJSON(), starts === 2 ? { refresh_base: true } : {})
        assert(route.request().headers()['idempotency-key'])
        starts++
        state = 'RUNNING'
      }
      return route.fulfill({
        status: post ? 202 : 200,
        json: { state, log: 'WSLC <step> ' + state },
      })
    })
    await page.reload()
    await click('构建 Worker 镜像')
    const build = page.locator('#build-dialog')
    assert.equal(await build.locator('input, select').count(), 0)
    assert.deepEqual(await build.locator('code').allTextContents(), ['webridge/wechat:local'])
    assert.match(await build.innerText(), /联网下载/)
    await click('开始构建')
    await page.getByText('WSLC <step> RUNNING').waitFor()
    assert.equal(starts, 1)
    assert(await page.locator('#build-start').isDisabled())
    assert(await page.locator('#build-refresh').isDisabled())
    await click('关闭')
    await page.setViewportSize({ width: 375, height: 800 })
    await page.reload()
    await click('查看构建进度')
    await page.getByText('WSLC <step> RUNNING').waitFor()
    await check('build')
    state = 'FAILED'
    await page.getByText(/构建失败/).waitFor()
    await click('重新构建')
    await page.getByText('WSLC <step> RUNNING').waitFor()
    state = 'SUCCEEDED'
    await page.getByText(/构建成功/).waitFor()
    assert.equal(starts, 2)
    await click('更新基础镜像')
    await page.getByText('WSLC <step> RUNNING').waitFor()
    assert.equal(starts, 3)
    assert(await page.locator('#build-start').isDisabled())
    state = 'SUCCEEDED'
    await page.getByText(/构建成功/).waitFor()
    await click('关闭')
    await page.unroute('**/v1/worker-image/build')
    await page.unroute('**/v1/instances')
    await page.reload()
    await page.getByText('还没有实例').waitFor()
  }
  for (const width of [1280, 375]) {
    await page.setViewportSize({ width, height: 800 })
    const name = '测试实例 ' + width
    await click('创建实例')
    await page.getByLabel('实例名称').fill(name)
    const debugLog = page.getByRole('checkbox', { name: '开启调试日志' })
    assert.equal(await debugLog.isChecked(), false)
    if (!real && width === 1280) await debugLog.check()
    await click('创建')
    const entry = page.locator('article').filter({ hasText: name })
    await entry.getByText('已停止').waitFor()
    assert.equal(await entry.getByText('调试日志已开启').count(), !real && width === 1280 ? 1 : 0)
    await entry.getByRole('button', { name: '启动' }).click()
    await entry.getByText('运行中').waitFor()
    await page.reload()
    await entry.getByText('运行中').waitFor()
    assert.equal(await entry.getByText('调试日志已开启').count(), !real && width === 1280 ? 1 : 0)
    await check('instances-' + width)
    await entry.getByRole('button', { name: '详情与登录' }).click()
    await page.getByRole('dialog').getByText(name).waitFor()
    if (real) {
      await page.locator('#login').getByText('未登录', { exact: true }).waitFor()
      await click('开启预览')
      await page.getByText('可见登录二维码').waitFor()
      assert.notEqual(await page.locator('#uptime').textContent(), '—')
      const image = page.locator('#image img')
      assert(
        await image.evaluate(
          (img: HTMLImageElement) => img.naturalWidth > 0 && img.naturalHeight > 0,
        ),
      )
      assert(await page.locator('#details').evaluate((el) => el.scrollWidth <= el.clientWidth))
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
      await click('接管操作')
      await page
        .locator('#toggle-control')
        .filter({ hasText: /退出接管/ })
        .or(page.locator('#control-error:visible'))
        .waitFor()
      assert(
        await page.locator('#control-error').isHidden(),
        await page.locator('#control-error').innerText(),
      )
      const canvas = page.locator('#desktop canvas')
      await canvas.waitFor()
      assert.equal(await image.count(), 0)
      assert(await canvas.evaluate((c: HTMLCanvasElement) => c.width === 1280 && c.height === 720))
      // A successful handshake alone can leave a blank canvas. Check for
      // rendered light and dark pixels without exporting the login image.
      await page.waitForFunction(() => {
        const ctx = document.querySelector<HTMLCanvasElement>('#desktop canvas')?.getContext('2d')
        if (!ctx) return false
        const row = ctx.getImageData(540, 360, 200, 1).data
        return (
          row.some((v, i) => i % 4 === 0 && v > 180) && row.some((v, i) => i % 4 === 0 && v < 70)
        )
      })
      await check('control-' + width)
      await canvas.hover()
      await page.keyboard.press('Shift')
      if (width === 1280) {
        await click('全屏')
        await click('退出全屏')
        const second = await browser.newPage({ locale: 'zh-CN' })
        try {
          await second.goto(url)
          const other = second.locator('article').filter({ hasText: name })
          await other.getByRole('button', { name: '详情与登录' }).click()
          await second.getByRole('button', { name: '开启预览' }).click()
          await second.getByRole('button', { name: '接管操作' }).click()
          await second.getByText(/已有页面接管/).waitFor()
          await second.getByText('可见登录二维码').waitFor()
          assert(await canvas.isVisible())
        } finally {
          await second.close()
        }
      }
      await click('退出接管')
      await page.getByText('可见登录二维码').waitFor()
      assert.equal(await canvas.count(), 0)
      await click('接管操作')
      await page.getByRole('button', { name: '退出接管' }).waitFor()
      const closed = page.waitForResponse(
        (res) => res.request().method() === 'DELETE' && res.status() === 204,
      )
      await click('关闭预览')
      await closed
      assert.equal(await image.count(), 0)
      assert.equal(await canvas.count(), 0)
    } else {
      await page.getByText(/WEBRIDGE_API_KEY/).waitFor()
      assert(await page.getByRole('button', { name: '开启预览' }).isDisabled())
      await check('detail-' + width)
      if (width === 1280) {
        // A new detail response must update the label without opening a preview.
        await page.route(
          '**/v1/instances/*',
          async (route) => {
            const response = await route.fetch()
            const detail = await response.json()
            detail.login_state = 'LOGGED_IN'
            detail.wechat = { display_ready: true, process_running: true, login_state: 'LOGGED_IN' }
            await route.fulfill({ json: detail })
          },
          { times: 1 },
        )
        await page.locator('#login').getByText('已登录', { exact: true }).waitFor()
        await page.route('**/v1/instances/*', (route) => route.abort(), { times: 1 })
        await page.getByText(/控制中心连接中断/).waitFor()
        assert.equal(await page.locator('#login').textContent(), '未确认')
      }
    }
    await click('关闭详情')
    const remove = entry.getByRole('button', { name: '删除' })
    let question = ''
    page.once('dialog', (dialog) => {
      question = dialog.message()
      return dialog.dismiss()
    })
    await remove.click()
    assert(question.includes(name) && question.includes('无法撤销'))
    assert(await entry.getByText('运行中').isVisible())
    if (width === 1280) {
      page.once('dialog', (dialog) => dialog.accept())
      await entry.getByRole('button', { name: '停止' }).click()
      await entry.getByText('已停止').waitFor()
    }
    page.once('dialog', (dialog) => dialog.accept())
    await remove.click()
    await page.getByText('还没有实例').waitFor()
    await page.reload()
    await page.getByText('还没有实例').waitFor()
    assert.equal(await entry.count(), 0)
  }
  assert.deepEqual(errors, [])
  console.log('Instance console passed (desktop and mobile)')
} finally {
  await browser.close()
}
