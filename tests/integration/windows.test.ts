import assert from 'node:assert/strict'
import { test } from 'node:test'
import { inspectDesktop } from '../../apps/server/src/platform/desktop.ts'
import { loginState } from '../../apps/server/src/platform/login-state.ts'

test('a QR image and scan label must appear together on the current Weixin login screen', () => {
  const image = { className: 'mmui::XImageView', name: '二维码' }
  const label = { className: 'mmui::XTextView', name: '扫码登录' }
  assert.equal(loginState([]), 'LOGIN_WINDOW')
  assert.equal(loginState([image]), 'LOGIN_WINDOW')
  assert.equal(loginState([label]), 'LOGIN_WINDOW')
  assert.equal(loginState([{ ...image, className: 'other' }, label]), 'LOGIN_WINDOW')
  assert.equal(loginState([label, image]), 'QR_READY')
  assert.equal(loginState([{ ...label, name: '切换账号' }]), 'ACCOUNT_PICKER')
})

test('expiration and phone confirmation take priority over an old scan prompt', () => {
  const scan = { name: '请使用微信扫描二维码登录', className: 'Text' }
  assert.equal(loginState([scan]), 'QR_READY')
  assert.equal(loginState([scan, { ...scan, name: '二维码已失效' }]), 'EXPIRED')
  assert.equal(loginState([scan, { ...scan, name: '请在手机上确认登录' }]), 'WAITING_PHONE_CONFIRMATION')
})

test(
  'native inspection ignores unrelated executable paths without opening a client',
  { skip: process.platform !== 'win32' },
  async () => {
    const states = await Promise.all([
      inspectDesktop(process.execPath, 'status'),
      inspectDesktop(process.execPath, 'launch'),
    ])
    for (const state of states) assert.ok(state === 'NOT_RUNNING' || state === 'UNKNOWN')
  },
)
