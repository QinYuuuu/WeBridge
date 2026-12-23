import type { WeChatWindowState } from './desktop.ts'

export type LoginControl = { name: string; className: string }

// Only consider visible controls inside an identified login window.
export function loginState(controls: Iterable<LoginControl>): WeChatWindowState {
  let hasImage = false
  let scanLabel = false
  let picker = false
  let qr = false
  for (const { name, className } of controls) {
    if (['二维码已失效', '二维码已过期', '刷新二维码', '点击刷新二维码'].includes(name)) return 'EXPIRED'
    if (['请在手机上确认登录', '请在手机微信上确认登录', '请在手机上点击确认登录'].includes(name))
      return 'WAITING_PHONE_CONFIRMATION'
    if (['请使用微信扫描二维码登录', '使用微信扫一扫登录', '请用微信扫码登录', '登录二维码'].includes(name))
      qr = true
    if (name === '切换账号' || name === '切换帐号') picker = true
    if (className === 'mmui::XImageView' && name === '二维码') hasImage = true
    if (className === 'mmui::XTextView' && name === '扫码登录') scanLabel = true
  }
  if (qr) return 'QR_READY'
  if (picker) return 'ACCOUNT_PICKER'
  return hasImage && scanLabel ? 'QR_READY' : 'LOGIN_WINDOW'
}
