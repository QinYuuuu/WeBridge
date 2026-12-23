const $ = (selector) => document.querySelector(selector)
const form = $('#connect')
const input = $('#key')
const launch = $('#launch')
const preview = $('#preview')
const video = $('#window')
const feedback = $('#alert')
const messages = {
  NOT_RUNNING: '未检测到微信进程，请重新打开微信。',
  ACCOUNT_PICKER: '微信显示了已保存的账号。请在微信中点“切换账号”进入扫码页。',
  LOGIN_WINDOW: '微信登录窗口已打开，请按客户端提示操作。',
  QR_READY: '已检测到扫码页。请选择微信登录窗口。',
  WAITING_PHONE_CONFIRMATION: '等待手机确认。请核对登录设备后在手机上确认。',
  EXPIRED: '二维码已过期，请在微信客户端中刷新二维码。',
  MAIN_WINDOW: '已检测到微信主窗口，请在客户端核对登录账号。',
  MULTIPLE_WINDOWS: '检测到多个微信窗口，无法确定登录实例。请在客户端检查。',
  UNKNOWN: '暂时无法识别微信窗口，请从任务栏或系统托盘打开微信。',
}
let csrf
let check
let state
let selection = 0

$('#key-path').textContent = '.webridge/key-' + location.port

function notice(message = '') {
  feedback.textContent = message
  feedback.hidden = !message
}
function guide(title, detail) {
  $('#step').textContent = title
  $('#hint').textContent = detail
}
async function api(path, { token, write, signal } = {}) {
  const response = await fetch('/local/' + path, {
    method: write ? 'POST' : 'GET',
    headers: {
      ...(token && { Authorization: 'Bearer ' + token }),
      ...(write && {
        'Content-Type': 'application/json',
        'X-CSRF-Token': csrf || '',
        'Idempotency-Key': crypto.randomUUID(),
      }),
    },
    body: write ? '{}' : undefined,
    signal,
  })
  const data = await response.json()
  if (!response.ok) throw Object.assign(new Error(data.error.message), { status: response.status })
  return data
}

function connection(value) {
  csrf = value
  form.hidden = !!csrf
  $('#actions').hidden = !csrf
  $('#online').textContent = csrf ? '本机已连接' : '未连接'
  $('#online').classList.toggle('live', !!csrf)
  if (csrf) {
    $('#launch-status').textContent = '点击“扫码登录”打开或定位这台电脑上的微信。'
    guide('打开微信', '若微信显示已保存的账号，请点“切换账号”。')
  } else {
    guide('连接本机', '连接后可在此预览微信登录窗口。')
  }
}
async function connect(token) {
  const submit = $('button[type=submit]')
  submit.disabled = true
  notice()
  try {
    if (token) await api('connect', { token, write: true })
    const context = await api('context')
    connection(context.csrf)
  } catch (error) {
    connection()
    if (error.status === 404) notice('请重启 WeBridge 服务并刷新页面，再用新密钥连接。')
    else if (token || error.status !== 401) notice(error.message)
  } finally {
    submit.disabled = false
  }
}
form.onsubmit = (event) => {
  event.preventDefault()
  const token = input.value.trim()
  input.value = ''
  if (token) connect(token)
  else notice('请输入本机连接密钥。')
}

// A picker can resolve after polling has stopped or a different QR page has opened.
function stopPreview() {
  selection++
  video.srcObject?.getTracks().forEach((track) => track.stop())
  video.srcObject = null
  video.hidden = true
  $('#placeholder').hidden = false
  preview.disabled = false
  preview.textContent = '选择微信窗口'
  $('#launch-status').textContent = messages[state] ?? ''
}
preview.onclick = async () => {
  if (video.srcObject) return stopPreview()
  if (state !== 'QR_READY') return
  notice()
  if (!navigator.mediaDevices?.getDisplayMedia) {
    return notice('当前浏览器不支持窗口预览，请用本机 Edge 或 Chrome 打开此页。')
  }
  const request = ++selection
  preview.disabled = true
  try {
    // Only render the user-selected stream locally. Never encode, record or send frames.
    const media = await navigator.mediaDevices.getDisplayMedia({
      video: { displaySurface: 'window', frameRate: { ideal: 5, max: 10 } },
      audio: false,
      monitorTypeSurfaces: 'exclude',
      selfBrowserSurface: 'exclude',
      surfaceSwitching: 'exclude',
    })
    const [track] = media.getVideoTracks()
    if (
      request !== selection ||
      track?.getSettings().displaySurface !== 'window' ||
      track.readyState !== 'live'
    ) {
      media.getTracks().forEach((item) => item.stop())
      if (request === selection) notice('请选择“窗口”中的微信登录窗口，不能共享整个屏幕或标签页。')
      return
    }
    track.onended = track.onmute = () => {
      if (request === selection) stopPreview()
    }
    video.srcObject = media
    await video.play()
    if (request !== selection) return
    video.hidden = false
    $('#placeholder').hidden = true
    preview.textContent = '停止预览'
    $('#launch-status').textContent = '请确认预览的是本机微信登录窗口，再用手机微信扫描网页中的二维码。'
  } catch (error) {
    if (request !== selection) return
    stopPreview()
    notice(
      error.name === 'NotAllowedError'
        ? '未授权窗口预览，可重新选择。'
        : '无法预览，请保持微信窗口可见后重试。',
    )
  } finally {
    if (request === selection) preview.disabled = false
  }
}

function showState(next) {
  if (next === state) return
  state = next
  stopPreview()
  notice()
  preview.hidden = state !== 'QR_READY'
  if (state === 'QR_READY') {
    guide('选择微信登录窗口', '在弹窗的“窗口”中选择微信登录窗口。这里会显示整个所选窗口。')
  } else if (state === 'WAITING_PHONE_CONFIRMATION') {
    guide('手机确认', '请在手机微信中核对设备信息。')
  } else if (state === 'EXPIRED') {
    guide('请刷新二维码', '刷新后，可重新选择窗口进行预览。')
  } else {
    guide('正在检测微信', '请保持微信登录窗口可见。')
  }
}
function stopChecking(message) {
  check?.abort()
  check = undefined
  state = undefined
  stopPreview()
  preview.hidden = true
  launch.className = 'primary'
  launch.textContent = '扫码登录'
  $('#launch-status').textContent = message
  guide('预览已关闭', '停止检测不会关闭微信或退出账号。')
  notice()
}
launch.onclick = async () => {
  if (check) return stopChecking('已停止检测。')
  check = new AbortController()
  const { signal } = check
  notice()
  launch.className = ''
  launch.textContent = '停止检测'
  $('#launch-status').textContent = '正在打开微信登录窗口…'
  guide('正在检测微信', '请保持微信登录窗口可见。')
  try {
    await api('wechat/launch', { write: true, signal })
    const deadline = Date.now() + 180000
    while (!signal.aborted && Date.now() < deadline) {
      const result = await api('wechat/login-state', {
        signal: AbortSignal.any([signal, AbortSignal.timeout(12000)]),
      })
      if (signal.aborted) return
      if (['MAIN_WINDOW', 'MULTIPLE_WINDOWS', 'NOT_RUNNING'].includes(result.state)) {
        return stopChecking(messages[result.state])
      }
      showState(result.state)
      await new Promise((resolve) => setTimeout(resolve, 2000))
    }
    if (!signal.aborted) stopChecking('检测已超时，请核对登录状态或重新点击“扫码登录”。')
  } catch (error) {
    if (signal.aborted) return
    stopChecking('检测已停止。')
    if (error.status === 401 || error.status === 403) connection()
    notice(error.message)
  }
}

window.addEventListener('pagehide', () => {
  if (check) stopChecking('已停止检测。')
})
document.addEventListener('visibilitychange', () => {
  if (document.hidden && video.srcObject) stopPreview()
})
connect()
