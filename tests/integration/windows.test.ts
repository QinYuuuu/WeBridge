import assert from 'node:assert/strict'
import { test } from 'node:test'
import { inspectDesktop } from '../../apps/server/src/platform/desktop.ts'
import { loginState, savedLoginButton } from '../../apps/server/src/platform/login-state.ts'

test('Weixin 4.2 exposes the same text on the outline button and its child label', () => {
  const outline = { name: '进入微信', className: 'mmui::XOutlineButton', button: true }
  const controls = [
    { name: '', className: 'mmui::XAvatarImage', button: true },
    outline,
    { name: '进入微信', className: 'mmui::XTextView', button: false },
    { name: '切换账号', className: 'mmui::XButton', button: true },
    { name: '切换账号', className: 'mmui::XTextView', button: false },
  ]
  assert.equal(loginState(controls), 'ACCOUNT_PICKER')
  assert.equal(savedLoginButton(controls), outline)
})

test('direct sign-in requires one login button and never acts on the switch-account link', () => {
  const picker = { name: '切换帐号', className: 'mmui::XTextView' }
  const button = { name: '进入微信', className: 'mmui::XButton', button: true }
  assert.equal(loginState([button]), 'ACCOUNT_PICKER')
  assert.equal(savedLoginButton([picker, button]), button)
  for (const name of ['登 录', '直接登录', '登录微信']) {
    const other = { ...button, name }
    assert.equal(savedLoginButton([picker, other]), other)
    assert.equal(savedLoginButton([button, other]), undefined)
  }
  assert.equal(savedLoginButton([picker]), undefined)
  assert.equal(savedLoginButton([picker, { ...button, button: false }]), undefined)
  assert.equal(savedLoginButton([picker, { ...button, name: '取消登录' }]), undefined)
  for (const name of ['二维码已过期', '请在手机上确认登录', '请使用微信扫描二维码登录']) {
    assert.equal(savedLoginButton([button, { ...picker, name }]), undefined)
  }
  const qr = [
    { className: 'mmui::XImageView', name: '二维码' },
    { ...picker, name: '扫码登录' },
  ]
  assert.equal(loginState([picker, button, ...qr]), 'QR_READY')
  assert.equal(savedLoginButton([picker, button, ...qr]), undefined)
})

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
      inspectDesktop(process.execPath, 'login'),
    ])
    for (const state of states) assert.ok(state === 'NOT_RUNNING' || state === 'UNKNOWN')
  },
)
