import { execFile, spawn } from 'node:child_process'
import { once } from 'node:events'
import { readFileSync, statSync } from 'node:fs'
import { posix, win32 } from 'node:path'
import { promisify } from 'node:util'
import { parse, TomlError } from 'smol-toml'
import { Problem, requireThat } from '@webridge/core'

export type LaunchStatus = 'started' | 'already_running'

const states = [
  'NOT_RUNNING',
  'ACCOUNT_PICKER',
  'LOGIN_WINDOW',
  'QR_READY',
  'WAITING_PHONE_CONFIRMATION',
  'EXPIRED',
  'MAIN_WINDOW',
  'MULTIPLE_WINDOWS',
  'UNKNOWN',
] as const
export type WeChatWindowState = (typeof states)[number]

// Keep paths out of the command. Only a fixed state name may leave the UI Automation helper.
const inspect = readFileSync(new URL('./wechat-window.ps1', import.meta.url), 'utf8')
async function inspectDesktop(exe: string, mode: 'launch' | 'status') {
  const powershell = win32.join(
    process.env.SystemRoot!,
    'System32',
    'WindowsPowerShell',
    'v1.0',
    'powershell.exe',
  )
  const { stdout } = await promisify(execFile)(
    powershell,
    ['-NoProfile', '-NonInteractive', '-Command', inspect],
    {
      env: { ...process.env, WEBRIDGE_CLIENT: exe, WEBRIDGE_MODE: mode },
      windowsHide: true,
      timeout: 8000,
    },
  )
  const state = states.find((value) => value === stdout.trim())
  if (!state) throw new Error('Unexpected desktop state')
  return state
}

type WeChatConfig =
  | { platform: 'windows'; path: string }
  | { platform: 'linux'; path: string; display: 'auto' | 'desktop' | 'xvfb' }

function isTable(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

export function readWeChatConfig(
  file: string | URL = new URL('../../../config.toml', import.meta.url),
  platform: NodeJS.Platform = process.platform,
): WeChatConfig {
  requireThat(platform === 'win32' || platform === 'linux', 422, 'UNSUPPORTED_PLATFORM', '不支持当前系统。')
  const section = platform === 'win32' ? 'windows' : 'linux'
  let wechat: unknown
  try {
    wechat = parse(readFileSync(file, 'utf8')).wechat
  } catch (error) {
    if (error instanceof TomlError)
      throw new Problem(422, 'CONFIG_INVALID', 'config.toml 格式错误，请检查配置段和路径引号。')
    throw new Problem(422, 'CONFIG_UNREADABLE', '无法读取项目根目录的 config.toml，请检查文件和权限。')
  }
  const config = isTable(wechat) ? wechat[section] : undefined
  requireThat(
    isTable(config) && typeof config.path === 'string' && config.path && !/[\x00-\x1f]/.test(config.path),
    422,
    'CONFIG_INVALID',
    '请在 config.toml 的 [wechat.' + section + '] 下填写有效的 path。',
  )
  const { path } = config
  if (section === 'windows') {
    requireThat(
      /^[a-z]:[\\/]/i.test(path) && /^(Weixin|WeChat)\.exe$/i.test(win32.basename(path)),
      422,
      'CONFIG_INVALID',
      'wechat.windows.path 必须是 Weixin.exe 或 WeChat.exe 的绝对路径。',
    )
    return { platform: section, path: win32.normalize(path) }
  }
  requireThat(posix.isAbsolute(path), 422, 'CONFIG_INVALID', 'wechat.linux.path 必须是绝对路径。')
  const { display = 'auto' } = config
  requireThat(
    display === 'auto' || display === 'desktop' || display === 'xvfb',
    422,
    'CONFIG_INVALID',
    'wechat.linux.display 仅支持 auto、desktop 或 xvfb。',
  )
  return { platform: section, path, display }
}

function windowsClient() {
  const config = readWeChatConfig()
  requireThat(config.platform === 'windows', 422, 'UNSUPPORTED_PLATFORM', 'Linux 微信启动功能尚未实现。')
  return config.path
}

export async function readWeChatWindow(): Promise<WeChatWindowState> {
  const exe = windowsClient()
  try {
    return await inspectDesktop(exe, 'status')
  } catch {
    throw new Problem(503, 'WECHAT_STATUS_FAILED', '无法检测微信窗口，请在本机查看客户端。')
  }
}

export async function launchWeChat(): Promise<LaunchStatus> {
  const exe = windowsClient()
  try {
    requireThat(
      statSync(exe, { throwIfNoEntry: false })?.isFile(),
      422,
      'WECHAT_NOT_FOUND',
      '未找到微信程序，请检查 config.toml 中的 wechat.windows.path。',
    )
    if ((await inspectDesktop(exe, 'launch')) !== 'NOT_RUNNING') return 'already_running'
    const child = spawn(exe, [], {
      cwd: win32.dirname(exe),
      shell: false,
      stdio: 'ignore',
      detached: true,
    })
    await once(child, 'spawn')
    child.unref()
    return 'started'
  } catch (error) {
    if (error instanceof Problem) throw error
    throw new Problem(503, 'WECHAT_LAUNCH_FAILED', '无法启动微信，请检查安装路径和当前用户的运行权限。')
  }
}
