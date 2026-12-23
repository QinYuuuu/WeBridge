import koffi from 'koffi'
import { join } from 'node:path'
import type { DesktopResult } from './desktop.ts'
import { loginState, savedLoginButton, type LoginControl } from './login-state.ts'

const system = join(process.env.SystemRoot!, 'System32')
const ole = koffi.load(join(system, 'ole32.dll'))
const automation = koffi.load(join(system, 'oleaut32.dll'))
const user = koffi.load(join(system, 'user32.dll'))
const post = user.func('int __stdcall PostMessageW(void *, uint32_t, uintptr_t, intptr_t)')
const initialize = ole.func('int __stdcall CoInitializeEx(void *, uint32_t)')
const uninitialize = ole.func('void __stdcall CoUninitialize()')
const parseGuid = ole.func('int __stdcall CLSIDFromString(str16, void *)')
const create = ole.func('int __stdcall CoCreateInstance(void *, void *, uint32_t, void *, _Out_ void **)')
const freeString = automation.func('void __stdcall SysFreeString(void *)')

function check(result: number) {
  if (result < 0) throw new Error('UI Automation call failed')
}

function guid(value: string) {
  const buffer = Buffer.alloc(16)
  check(parseGuid(value, buffer))
  return buffer
}
const clientClass = guid('{ff48dba4-60ef-4201-aa87-54103eef594e}')
const clientInterface = guid('{30cbe57d-d9d0-452a-ab13-7ac5ac4825ee}')
const invokeInterface = guid('{fb377fbe-8ea6-46d5-9c73-6499642d3059}')

// UIAutomationClient.h COM vtables include the three inherited IUnknown slots.
const pointerSize = koffi.sizeof('void *')
function method(slot: number, ...args: (string | ReturnType<typeof koffi.out>)[]) {
  const signature = koffi.proto('__stdcall', null, 'int', ['void *', ...args])
  return (self: bigint, ...values: unknown[]): number => {
    const vtable = koffi.decode(self, 'void *')
    const fn = koffi.decode(vtable, slot * pointerSize, 'void *')
    return koffi.call(fn, signature, self, ...values)
  }
}
const release = method(2)

function getter(slot: number, type: 'int', ...args: string[]): (self: bigint, ...args: unknown[]) => number
function getter(
  slot: number,
  type: 'void *',
  ...args: string[]
): (self: bigint, ...args: unknown[]) => bigint | null
function getter(slot: number, type: 'int' | 'void *', ...args: string[]) {
  const invoke = method(slot, ...args, koffi.out(koffi.pointer(type)))
  return (self: bigint, ...values: unknown[]) => {
    const out: (number | bigint | null)[] = [null]
    check(invoke(self, ...values, out))
    return out[0]
  }
}
// IUIAutomation
const elementFromHandle = getter(6, 'void *', 'void *')
const trueCondition = getter(21, 'void *')
// IUIAutomationElement
const focus = method(3)
const findAll = getter(6, 'void *', 'int', 'void *')
const currentPatternAs = getter(14, 'void *', 'int', 'void *')
const processId = getter(20, 'int')
const controlType = getter(21, 'int')
const currentName = getter(23, 'void *')
const hasKeyboardFocus = getter(26, 'int')
const enabled = getter(28, 'int')
const currentClass = getter(30, 'void *')
const offscreen = getter(38, 'int')
// IUIAutomationElementArray
const length = getter(3, 'int')
const at = getter(4, 'void *', 'int')
// IUIAutomationInvokePattern
const invoke = method(3)
const buttonType = 50000 // UIA_ButtonControlTypeId
const invokePattern = 10000 // UIA_InvokePatternId

function text(value: bigint | null) {
  if (!value) return ''
  try {
    return koffi.decode.string16(value)
  } finally {
    freeString(value)
  }
}

export function withAutomation<T>(use: (client: bigint) => T): T {
  check(initialize(null, 0)) // COINIT_MULTITHREADED
  const inProcess = 1 // CLSCTX_INPROC_SERVER
  const out: (bigint | null)[] = [null]
  try {
    check(create(clientClass, null, inProcess, clientInterface, out))
    if (!out[0]) throw new Error('Missing UI Automation client')
    return use(out[0])
  } finally {
    if (out[0]) release(out[0])
    uninitialize()
  }
}

export function windowClass(client: bigint, hwnd: bigint, pid: number) {
  const element = elementFromHandle(client, hwnd)
  if (!element) throw new Error('Missing window')
  try {
    if (processId(element) !== pid) throw new Error('Window changed')
    return text(currentClass(element))
  } finally {
    release(element)
  }
}

export function focusLogin(client: bigint, hwnd: bigint, pid: number) {
  const element = elementFromHandle(client, hwnd)
  if (!element) return
  try {
    if (processId(element) === pid && isLogin(text(currentClass(element)))) check(focus(element))
  } finally {
    release(element)
  }
}

export function isLogin(name: string) {
  return name === 'mmui::LoginWindow' || name === 'WeChatLoginWndForPC'
}

export function inspectLogin(client: bigint, hwnd: bigint, pid: number, direct: boolean): DesktopResult {
  const window = elementFromHandle(client, hwnd)
  if (!window) throw new Error('Missing login window')
  let condition, controls
  try {
    if (processId(window) !== pid || !isLogin(text(currentClass(window))))
      throw new Error('Login window changed')
    condition = trueCondition(client)
    controls = findAll(window, 4, condition) // TreeScope_Descendants
    if (!controls) throw new Error('Missing controls')
    const count = length(controls)
    const visible: (LoginControl & { index: number })[] = []
    for (let i = 0; i < count; i++) {
      const item = at(controls, i)
      if (!item) continue
      try {
        if (offscreen(item)) continue
        visible.push({
          index: i,
          name: text(currentName(item)),
          className: text(currentClass(item)),
          button: controlType(item) === buttonType,
        })
      } finally {
        release(item)
      }
    }
    if (!direct) return loginState(visible)
    // Resolve the action from this fresh tree, never from a previous status poll.
    const target = savedLoginButton(visible)
    if (!target) return 'UNKNOWN'
    const button = at(controls, target.index)
    if (!button) return 'UNKNOWN'
    let pattern
    try {
      if (
        processId(button) !== pid ||
        controlType(button) !== buttonType ||
        offscreen(button) ||
        !enabled(button) ||
        text(currentName(button)) !== target.name ||
        !isLogin(windowClass(client, hwnd, pid))
      )
        return 'UNKNOWN'
      if (target.className === 'mmui::XOutlineButton') {
        // Weixin 4.2 can accept Invoke without activating this Qt button.
        // Target only the verified login HWND. Never send desktop-wide input.
        if (!hasKeyboardFocus(button)) check(focus(button))
        if (
          !hasKeyboardFocus(button) ||
          offscreen(button) ||
          !enabled(button) ||
          text(currentName(button)) !== target.name ||
          text(currentClass(button)) !== target.className ||
          windowClass(client, hwnd, pid) !== 'mmui::LoginWindow'
        )
          return 'UNKNOWN'
        const enter = 0x0d
        const keyDown = 0x001c0001 // scan code 0x1c, repeat count 1
        const keyUp = keyDown | 0xc0000000 // previous state and transition bits
        if (!post(hwnd, 0x0100, enter, keyDown) || !post(hwnd, 0x0101, enter, keyUp)) return 'UNKNOWN'
        return 'LOGIN_REQUESTED'
      }
      pattern = currentPatternAs(button, invokePattern, invokeInterface)
      if (!pattern) return 'UNKNOWN'
      check(invoke(pattern))
      return 'LOGIN_REQUESTED'
    } finally {
      if (pattern) release(pattern)
      release(button)
    }
  } finally {
    if (controls) release(controls)
    if (condition) release(condition)
    release(window)
  }
}
