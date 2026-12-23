import type { WeChatWindowState } from './desktop.ts'

export type LoginControl = { name: string; className: string; button?: boolean }

function isLoginButton(control: LoginControl) {
  return (
    control.button && ['进入微信', '登录微信', '直接登录', '登录'].includes(control.name.replace(/\s/g, ''))
  )
}

// Only consider visible controls inside an identified login window.
export function loginState(controls: Iterable<LoginControl>): WeChatWindowState {
  let hasImage = false
  let scanLabel = false
  let picker = false
  let qr = false
  for (const control of controls) {
    const { name, className } = control
    if (['二维码已失效', '二维码已过期', '刷新二维码', '点击刷新二维码'].includes(name)) return 'EXPIRED'
    if (['请在手机上确认登录', '请在手机微信上确认登录', '请在手机上点击确认登录'].includes(name))
      return 'WAITING_PHONE_CONFIRMATION'
    if (['请使用微信扫描二维码登录', '使用微信扫一扫登录', '请用微信扫码登录', '登录二维码'].includes(name))
      qr = true
    if (name === '切换账号' || name === '切换帐号' || isLoginButton(control)) picker = true
    if (className === 'mmui::XImageView' && name === '二维码') hasImage = true
    if (className === 'mmui::XTextView' && name === '扫码登录') scanLabel = true
  }
  if (qr || (hasImage && scanLabel)) return 'QR_READY'
  return picker ? 'ACCOUNT_PICKER' : 'LOGIN_WINDOW'
}

export function savedLoginButton<T extends LoginControl>(controls: T[]) {
  if (loginState(controls) !== 'ACCOUNT_PICKER') return
  const matches = controls.filter(isLoginButton)
  if (matches.length === 1) return matches[0]
}
