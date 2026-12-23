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

// Keep blocking UI Automation calls off the HTTP thread. Reuse one worker for
// consecutive polls, but discard it if a native provider hangs or crashes.
let worker: ChildProcess | undefined
let idle: NodeJS.Timeout | undefined
let queue: Promise<unknown> = Promise.resolve()

async function query(exe: string, mode: 'launch' | 'status') {
  clearTimeout(idle)
  if (!worker?.connected) {
    const entry = fileURLToPath(new URL('./windows-worker.ts', import.meta.url))
    worker = spawn(process.execPath, ['--import', import.meta.resolve('tsx'), entry], {
      stdio: ['ignore', 'ignore', 'ignore', 'ipc'],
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
    child.send({ exe, mode })
    const [value] = await response
    const state = states.find((entry) => entry === value)
    if (!state) throw new Error('Windows inspection failed')
    idle = setTimeout(() => {
      if (child.connected) child.disconnect()
      worker = undefined
    }, 15000).unref()
    return state
  } catch (error) {
    worker = undefined
    child.kill()
    throw error
  } finally {
    clearTimeout(timeout)
    controller.abort()
  }
}

export function inspectDesktop(exe: string, mode: 'launch' | 'status') {
  // Only one request may own the IPC reply at a time.
  const task = queue.then(() => query(exe, mode))
  queue = task.catch(() => undefined)
  return task
}
