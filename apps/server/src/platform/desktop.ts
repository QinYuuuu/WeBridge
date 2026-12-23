import { spawn, type ChildProcess } from 'node:child_process'
import { once } from 'node:events'
import { fileURLToPath } from 'node:url'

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
export type DesktopMode = 'launch' | 'status' | 'login'
export type DesktopResult = WeChatWindowState | 'LOGIN_REQUESTED'
export type PreviewTarget = { pid: number; created: string }
export type Frame = Buffer | 'WAITING' | 'EXITED' | 'UNAVAILABLE'
export type DesktopRequest =
  { exe: string; mode: DesktopMode | 'processes' } | { exe: string; mode: 'frame'; target: PreviewTarget }

// Keep blocking UI Automation calls off the HTTP thread. Reuse one worker for
// consecutive polls, but discard it if a native provider hangs or crashes.
let worker: ChildProcess | undefined
let idle: NodeJS.Timeout | undefined
let queue: Promise<unknown> = Promise.resolve()

async function query(request: DesktopRequest): Promise<unknown> {
  clearTimeout(idle)
  if (!worker?.connected) {
    const entry = fileURLToPath(new URL('./windows-worker.ts', import.meta.url))
    worker = spawn(process.execPath, ['--import', import.meta.resolve('tsx'), entry], {
      stdio: ['ignore', 'ignore', 'ignore', 'ipc'],
      serialization: 'advanced',
      windowsHide: true,
    })
    worker.unref()
  }
  const child = worker
  const controller = new AbortController()
  const options = { signal: controller.signal }
  const timeout = setTimeout(() => controller.abort(), 8000)
  try {
    const response = Promise.race([once(child, 'message', options), once(child, 'disconnect', options)])
    child.send(request)
    const [value] = await response
    if (value == null) throw new Error('Windows inspection failed')
    idle = setTimeout(() => {
      if (child.connected) child.disconnect()
      worker = undefined
    }, 15000).unref()
    return value
  } catch (error) {
    worker = undefined
    child.kill()
    throw error
  } finally {
    clearTimeout(timeout)
    controller.abort()
  }
}

function enqueue(request: DesktopRequest) {
  // Only one request may own the IPC reply at a time.
  const task = queue.then(() => query(request))
  queue = task.catch(() => undefined)
  return task
}

export function inspectDesktop(exe: string, mode: 'launch' | 'status'): Promise<WeChatWindowState>
export function inspectDesktop(exe: string, mode: 'login'): Promise<DesktopResult>
export async function inspectDesktop(exe: string, mode: DesktopMode): Promise<DesktopResult> {
  const value = await enqueue({ exe, mode })
  if (mode === 'login' && value === 'LOGIN_REQUESTED') return value
  const state = states.find((entry) => entry === value)
  if (!state) throw new Error('Unexpected window state')
  return state
}

export async function previewTargets(exe: string): Promise<PreviewTarget[]> {
  const value = await enqueue({ exe, mode: 'processes' })
  if (!Array.isArray(value) || !value.every((t) => Number.isInteger(t.pid) && typeof t.created === 'string'))
    throw new Error('Unexpected process list')
  return value
}

export async function previewFrame(exe: string, target: PreviewTarget): Promise<Frame> {
  const value = await enqueue({ exe, mode: 'frame', target })
  if (Buffer.isBuffer(value) || value === 'WAITING' || value === 'EXITED' || value === 'UNAVAILABLE')
    return value
  throw new Error('Unexpected frame')
}
