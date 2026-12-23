const $ = (selector) => document.querySelector(selector)
const form = $('#connect')
const input = $('#key')
const launch = $('#launch')
const direct = $('#direct')
const preview = $('#preview')
const video = $('#window')
const feedback = $('#alert')
const messages = {
  NOT_RUNNING: '未检测到微信进程，请重新打开微信。',
  ACCOUNT_PICKER: '请核对微信窗口中的账号，确认无误后点击“直接登录”。',
  LOGIN_WINDOW: '微信登录窗口已打开，请按客户端提示操作。',
  QR_READY: '请用手机微信扫描预览或客户端中的二维码。',
  WAITING_PHONE_CONFIRMATION: '等待手机确认。请核对登录设备后在手机上确认。',
  EXPIRED: '二维码已过期，请在微信客户端中刷新二维码。',
  MAIN_WINDOW: '已检测到微信主窗口，请在客户端核对登录账号。',
  MULTIPLE_WINDOWS: '检测到多个微信窗口，无法确定登录实例。请在客户端检查。',
  UNKNOWN: '暂时无法识别微信窗口，请从任务栏或系统托盘打开微信。',
}
let csrf
let check
let state
let loginRevision = 0
let loginRecheckAt = 0

$('#key-path').textContent = '.webridge/key-' + location.port

function notice(message = '') {
  feedback.textContent = message
  feedback.hidden = !message
}
function guide(title, detail) {
  $('#step').textContent = title
  $('#hint').textContent = detail
}
async function api(path, { token, write, signal, body = {} } = {}) {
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
    body: write ? JSON.stringify(body) : undefined,
    signal,
  })
  if (response.ok && response.headers.get('content-type') === 'image/png') return response.blob()
  const data = await response.json()
  if (!response.ok) throw Object.assign(new Error(data.error.message), { status: response.status })
  return data
}

function connection(value) {
  if (!value) stopPreview()
  csrf = value
  form.hidden = !!csrf
  $('#actions').hidden = !csrf
  $('#online').textContent = csrf ? '本机已连接' : '未连接'
  $('#online').classList.toggle('live', !!csrf)
  if (csrf) {
    $('#launch-status').textContent = '点击“打开微信”启动或定位本机微信。'
    guide('选择登录方式', '微信打开后，这里会显示当前账号的登录提示或扫码步骤。')
  } else {
    guide('连接本机', '连接后可选择微信进程持续预览。')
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

// Preview and sign-in have independent lifetimes. A new window can replace the login window.
const processes = $('#processes')
const sources = $('#sources')
const previewStatus = $('#preview-status')
const frame = $('#frame')
const stop = $('#stop-preview')
let sharing

function renderPreview(element) {
  video.hidden = element !== video
  frame.hidden = element !== frame
  $('#placeholder').hidden = !!element
  $('.login').classList.toggle('streaming', !!element)
}

function stopPreview(message = '') {
  sharing?.abort()
  sharing = undefined
  video.srcObject?.getTracks().forEach((track) => track.stop())
  video.srcObject = null
  frame.width = 0
  renderPreview()
  preview.hidden = processes.hidden = false
  sources.hidden = stop.hidden = true
  sources.replaceChildren()
  previewStatus.textContent = message
}
stop.onclick = () => stopPreview()

function startPreview(message) {
  stopPreview(message)
  sharing = new AbortController()
  preview.hidden = processes.hidden = true
  stop.hidden = false
  return sharing.signal
}

function previewError(error) {
  stopPreview(error.message)
  if (error.status === 401 || error.status === 403) {
    stopChecking('请重新连接本机。')
    connection()
    notice('连接已失效，请重新连接本机。')
  }
}

processes.onclick = async () => {
  const signal = startPreview('正在查找本机微信窗口…')
  try {
    const result = await api('wechat/processes', { signal })
    if (signal.aborted) return
    if (!result.processes.length) return stopPreview('请先打开微信并显示窗口，再选择进程。')
    previewStatus.textContent = '选择要持续预览的微信进程。'
    sources.hidden = false
    for (const target of result.processes) {
      const button = document.createElement('button')
      button.className = 'primary'
      button.textContent = '预览微信 · PID ' + target.pid
      button.onclick = () => followProcess(target)
      sources.append(button)
    }
  } catch (error) {
    if (!signal.aborted && error.status === 404)
      return stopPreview('当前服务尚未加载进程预览，请重启 WeBridge 后重新连接。')
    if (!signal.aborted) previewError(error)
  }
}

async function followProcess({ ref, pid }) {
  const signal = startPreview('正在连接微信 · PID ' + pid)
  const context = frame.getContext('2d')
  let misses = 0
  try {
    while (!signal.aborted) {
      const result = await api('wechat/preview/frame', { write: true, body: { ref }, signal })
      if (signal.aborted) return
      if (result.state === 'EXITED') return stopPreview('所选微信进程已退出，请重新选择。')
      // A newly mapped window can briefly return an empty image during sign-in.
      misses = result.state === 'UNAVAILABLE' ? misses + 1 : 0
      if (misses >= 5) return stopPreview('无法读取微信画面，可改用“仅共享一个窗口”。')
      if (result.state) {
        frame.width = 0
        renderPreview()
        previewStatus.textContent = '正在等待微信窗口 · PID ' + pid + '。若已最小化，请恢复窗口。'
      } else {
        const bitmap = await createImageBitmap(result)
        try {
          if (signal.aborted) return
          if (frame.width !== bitmap.width) frame.width = bitmap.width
          if (frame.height !== bitmap.height) frame.height = bitmap.height
          context.drawImage(bitmap, 0, 0)
          renderPreview(frame)
          previewStatus.textContent = '正在持续预览微信 · PID ' + pid
        } finally {
          bitmap.close()
        }
      }
      // Keep at most one frame in flight, including decode time.
      await new Promise((resolve) => setTimeout(resolve, result.state ? 800 : 200))
    }
  } catch (error) {
    if (!signal.aborted) previewError(error)
  }
}

preview.onclick = async () => {
  if (!navigator.mediaDevices?.getDisplayMedia)
    return stopPreview('当前浏览器不支持窗口共享，请用本机 Edge 或 Chrome 打开此页。')
  const signal = startPreview('请在浏览器中选择微信窗口。')
  try {
    const media = await navigator.mediaDevices.getDisplayMedia({
      video: { displaySurface: 'window', frameRate: { ideal: 5, max: 10 } },
      audio: false,
      monitorTypeSurfaces: 'exclude',
      selfBrowserSurface: 'exclude',
      surfaceSwitching: 'exclude',
    })
    const [track] = media.getVideoTracks()
    if (signal.aborted || track?.getSettings().displaySurface !== 'window' || track.readyState !== 'live') {
      media.getTracks().forEach((item) => item.stop())
      if (!signal.aborted) stopPreview('请选择“窗口”中的微信窗口，不能共享整个屏幕或标签页。')
      return
    }
    track.onended = () => {
      if (!signal.aborted) stopPreview('窗口共享已结束。要跟随登录后的新窗口，请选择微信进程。')
    }
    video.srcObject = media
    await video.play()
    if (signal.aborted) return
    const heartbeat = setInterval(async () => {
      try {
        await api('context', { signal })
      } catch (error) {
        if (!signal.aborted) previewError(error)
      }
    }, 30000)
    signal.addEventListener('abort', () => clearInterval(heartbeat), { once: true })
    renderPreview(video)
    previewStatus.textContent = '正在预览所选窗口。关闭该窗口后共享结束。'
  } catch (error) {
    if (!signal.aborted)
      stopPreview(
        error.name === 'NotAllowedError'
          ? '未授权窗口预览，可重新选择。'
          : '无法预览，请保持微信窗口可见后重试。',
      )
  }
}

direct.onclick = async () => {
  if (state !== 'ACCOUNT_PICKER' || !check || direct.disabled) return
  const { signal } = check
  const request = loginRevision
  direct.disabled = true
  direct.textContent = '正在请求登录…'
  notice()
  try {
    await api('wechat/login', { write: true, signal })
    if (signal.aborted || request !== loginRevision) return
    loginRecheckAt = performance.now() + 5000
    direct.textContent = '已请求登录'
    $('#launch-status').textContent = '已发送登录请求，正在检查微信窗口是否变化。'
    guide('等待微信响应', '请按微信提示操作，如需手机确认，请核对登录设备。')
  } catch (error) {
    if (signal.aborted || request !== loginRevision) return
    direct.disabled = false
    direct.textContent = '直接登录'
    if (error.status === 401 || error.status === 403) {
      stopChecking('请重新连接本机。')
      connection()
    }
    notice(error.message)
  }
}

function showState(next) {
  if (next === state) {
    // An accepted UI Automation call does not guarantee that WeChat changed screens.
    if (next === 'ACCOUNT_PICKER' && loginRecheckAt && performance.now() >= loginRecheckAt) {
      loginRecheckAt = 0
      direct.disabled = false
      direct.textContent = '重试直接登录'
      $('#launch-status').textContent = '微信仍停留在账号页，尚未检测到登录进展。'
      guide('检查微信窗口', '请核对账号后重试，或在微信中点击“进入微信”。')
    }
    return
  }
  loginRecheckAt = 0
  state = next
  loginRevision++
  $('#launch-status').textContent = messages[state] ?? ''
  notice()
  direct.hidden = state !== 'ACCOUNT_PICKER'
  direct.disabled = false
  direct.textContent = '直接登录'
  if (state === 'ACCOUNT_PICKER') {
    guide('使用已保存的账号', '无需共享窗口。若要登录其他账号，请在微信中点击“切换账号”后扫码。')
  } else if (state === 'QR_READY') {
    guide('扫码登录', '选择微信进程即可在此预览二维码，也可以直接扫描客户端中的二维码。')
  } else if (state === 'WAITING_PHONE_CONFIRMATION') {
    guide('手机确认', '请在手机微信中核对设备信息。')
  } else if (state === 'EXPIRED') {
    guide('请刷新二维码', '请在微信中刷新二维码，预览会继续更新。')
  } else {
    guide('正在检测微信', '请保持微信登录窗口可见。')
  }
}
function stopChecking(message) {
  check?.abort()
  check = undefined
  state = undefined
  loginRevision++
  direct.hidden = true
  launch.className = 'primary'
  launch.textContent = '打开微信'
  $('#launch-status').textContent = message
  guide('检测已结束', '停止检测不会关闭微信或退出账号。')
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
    if (!signal.aborted) stopChecking('检测已超时，请核对登录状态或重新点击“打开微信”。')
  } catch (error) {
    if (signal.aborted) return
    stopChecking('检测已停止。')
    if (error.status === 401 || error.status === 403) connection()
    notice(error.message)
  }
}

window.addEventListener('pagehide', () => {
  if (check) stopChecking('已停止检测。')
  stopPreview()
})
connect()
