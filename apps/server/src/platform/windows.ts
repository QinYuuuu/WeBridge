import { join, win32 } from 'node:path'
import koffi from 'koffi'
import type { WeChatWindowState } from './desktop.ts'
import { loginState } from './login-state.ts'
import { focusLogin, isLogin, visibleControls, windowClass, withAutomation } from './uia.ts'

const system = join(process.env.SystemRoot!, 'System32')
const kernel = koffi.load(join(system, 'kernel32.dll'))
const user = koffi.load(join(system, 'user32.dll'))
const wts = koffi.load(join(system, 'wtsapi32.dll'))
const processInfo = koffi.struct('WTS_PROCESS_INFOW', {
  session: 'uint32_t',
  pid: 'uint32_t',
  name: 'str16',
  userSid: 'void *',
})
const processes = wts.func(
  'int __stdcall WTSEnumerateProcessesW(void *, uint32_t, uint32_t, _Out_ void **, _Out_ uint32_t *)',
)
const free = wts.func('void __stdcall WTSFreeMemory(void *)')
const getSession = kernel.func('int __stdcall ProcessIdToSessionId(uint32_t, _Out_ uint32_t *)')
const open = kernel.func('void * __stdcall OpenProcess(uint32_t, int, uint32_t)')
const close = kernel.func('int __stdcall CloseHandle(void *)')
const imageName = kernel.func(
  'int __stdcall QueryFullProcessImageNameW(void *, uint32_t, void *, _Inout_ uint32_t *)',
)
koffi.proto('int __stdcall EnumWindowsProc(void *, intptr_t)')
const enumerate = user.func('int __stdcall EnumWindows(EnumWindowsProc *, intptr_t)')
const visible = user.func('int __stdcall IsWindowVisible(void *)')
const owner = user.func('uint32_t __stdcall GetWindowThreadProcessId(void *, _Out_ uint32_t *)')
const minimized = user.func('int __stdcall IsIconic(void *)')
const show = user.func('int __stdcall ShowWindowAsync(void *, int)')
const foreground = user.func('int __stdcall SetForegroundWindow(void *)')

function clientIds() {
  const session = [0],
    count = [0],
    list = [null]
  if (!getSession(process.pid, session) || !processes(null, 0, 1, list, count))
    throw new Error('Cannot enumerate processes')
  const ids = new Set<number>()
  try {
    const entries: { session: number; pid: number; name: string }[] = koffi.decode(
      list[0],
      processInfo,
      count[0],
    )
    for (const item of entries) {
      if (item.session === session[0] && /^(Weixin|WeChat)\.exe$/i.test(item.name)) ids.add(item.pid)
    }
  } finally {
    free(list[0])
  }
  return ids
}

function matchesExecutable(pid: number, exe: string) {
  const handle = open(0x1000, 0, pid) // PROCESS_QUERY_LIMITED_INFORMATION
  if (!handle) return false
  try {
    const size = [32768]
    const buffer = Buffer.alloc(size[0] * 2)
    return (
      imageName(handle, 0, buffer, size) &&
      win32.normalize(buffer.toString('utf16le', 0, size[0] * 2)).toLowerCase() === exe.toLowerCase()
    )
  } finally {
    close(handle)
  }
}

function windows(ids: Set<number>, exe: string) {
  const result: { hwnd: bigint; pid: number }[] = []
  const pid = [0]
  const ok = enumerate((hwnd: bigint) => {
    if (visible(hwnd) && owner(hwnd, pid) && ids.has(pid[0])) result.push({ hwnd, pid: pid[0] })
    return 1
  }, 0)
  if (!ok) throw new Error('Cannot enumerate windows')
  return result.filter((entry) => matchesExecutable(entry.pid, exe))
}

export function inspectWindows(exe: string, mode: 'launch' | 'status'): WeChatWindowState {
  // Any same-session client prevents a duplicate launch, even if its window is hidden.
  const ids = clientIds()
  if (!ids.size) return 'NOT_RUNNING'
  try {
    const candidates = windows(ids, exe)
    if (!candidates.length) return 'UNKNOWN'
    return withAutomation((client) => {
      const known = candidates
        .map(({ hwnd, pid }) => ({ hwnd, pid, name: windowClass(client, hwnd, pid) }))
        .filter(({ name }) => isLogin(name) || name === 'mmui::MainWindow' || name === 'WeChatMainWndForPC')
      if (known.length > 1) return 'MULTIPLE_WINDOWS'
      if (!known.length) return 'UNKNOWN'
      const { hwnd, pid, name } = known[0]
      if (!isLogin(name)) return 'MAIN_WINDOW'
      if (mode === 'launch') {
        if (minimized(hwnd)) show(hwnd, 9) // SW_RESTORE
        foreground(hwnd)
        focusLogin(client, hwnd, pid)
        return 'LOGIN_WINDOW'
      }
      return loginState(visibleControls(client, hwnd, pid))
    })
  } catch {
    // The window may disappear while the client is switching screens.
    return 'UNKNOWN'
  }
}
