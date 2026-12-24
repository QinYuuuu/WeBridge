const el = (id) => document.getElementById(id)
const dialog = el('details')
const toggle = el('toggle-preview')
const controlButton = el('toggle-control')
const desktop = el('desktop')
const fullscreen = el('fullscreen')
const viewer = desktop.closest('.viewer')
const messages = {
  PREVIEW_DISABLED: '请在 config.toml 的 [worker_config] 中设置 path，并在对应文件里设置 WEBRIDGE_API_KEY，重启控制中心后再启动新实例。',
  INSTANCE_NOT_RUNNING: '实例尚未就绪，请等待启动完成。',
  WORKER_UNAVAILABLE: '无法连接 Worker，请检查容器和端口。旧容器可能需要重新启动。',
  WORKER_UNAUTHORIZED: 'Worker 密钥不匹配。请使用启动该容器时的密钥重启控制中心。',
  WORKER_INVALID_RESPONSE: 'Worker 返回了无效数据，请检查镜像版本。',
  WORKER_TIMEOUT: 'Worker 响应超时。',
  FRAME_UNAVAILABLE: '等待微信窗口就绪或切换完成。',
  CAPTURE_BUSY: '窗口正在采集，请稍候。',
  RESOURCE_NOT_FOUND: '预览已失效，请重新开启。',
  CONNECTION: '控制中心连接中断。',
  INSTANCE_BUSY: '已有页面接管此实例，请先在原页面退出接管。',
  CONTROL_UNAVAILABLE: '无法接管，请检查 Worker 镜像是否已更新并包含 TigerVNC。',
}
const loginLabels = {
  LOGGED_OUT: '未登录',
  QR_READY: '等待扫码',
  WAITING_PHONE_CONFIRMATION: '待手机确认',
  LOGGED_IN: '已登录',
  EXPIRED: '二维码已过期',
  ACTION_REQUIRED: '需手动操作',
  UNKNOWN: '未确认',
}
const privacy = '登录后可能显示聊天内容，请注意周围环境。'
const text = (id, value) => {
  el(id).textContent = value
}

function uptime(item) {
  const start = Date.parse(item.worker_boot_id?.split('@')[1])
  if (!Number.isFinite(start) || item.state !== 'RUNNING') return '—'
  const seconds = Math.max(0, Math.floor((Date.now() - start) / 1000))
  return seconds < 60
    ? seconds + ' 秒'
    : Math.floor(seconds / 3600) + ' 小时 ' + (Math.floor(seconds / 60) % 60) + ' 分'
}

async function request(path, options = {}) {
  const response = await fetch(path, { cache: 'no-store', signal: AbortSignal.timeout(9000), ...options })
  if (!response.ok) throw new Error((await response.json()).error.code)
  return response
}

export function openDetails(item, labels, faults) {
  const base = '/v1/instances/' + encodeURIComponent(item.instance_id)
  const headers = { 'X-Preview-Token': crypto.randomUUID() }
  let closed = false
  let detailTimer
  let active
  let control
  let objectURL
  let ready = false
  let loginState
  const checked = el('checked-account')
  function showLogin() {
    const label = loginState ? loginLabels[loginState] || '未确认' : '—'
    text('login', active?.qr ? '可见登录二维码' : label)
    const canCheck = objectURL && !active?.qr && (loginState === 'LOGGED_IN' || loginState === 'UNKNOWN')
    el('account-check').hidden = !canCheck
    if (!canCheck) checked.checked = false
  }
  text('instance-title', item.name || '未命名实例')
  text('instance-id', item.instance_id)
  el('dismiss').onclick = () => dialog.close()

  function clearImage() {
    el('image').replaceChildren()
    if (objectURL) URL.revokeObjectURL(objectURL)
    objectURL = undefined
    el('placeholder').hidden = false
    showLogin()
  }

  function release(path) {
    fetch(path, { method: 'DELETE', headers, keepalive: true }).catch(() => {})
  }

  function stop(note = privacy) {
    disconnectControl()
    controlButton.hidden = true
    el('control-error').hidden = true
    if (active) {
      clearTimeout(active.timer)
      clearTimeout(active.expiry)
      active.controller.abort()
      if (active.path) release(active.path)
      active = undefined
    }
    clearImage()
    text('stage-title', '微信窗口预览')
    text('stage-note', note)
    text('preview-state', '未开启预览')
    text('toggle-preview', '开启预览')
    toggle.className = 'primary'
    toggle.disabled = !ready
  }

  function render(detail, loading = false) {
    const w = detail.wechat
    const running = detail.state === 'RUNNING' && !detail.pending_operation_id
    const error =
      detail.worker_error || detail.last_error || (!loading && running && !w ? 'PREVIEW_DISABLED' : '')
    ready = running && !!w?.display_ready && w.process_running && !error
    text('lifecycle', labels[detail.state])
    text('uptime', uptime(detail))
    text('process', w ? (w.process_running ? '运行中' : '已退出') : '—')
    text('window', w ? (w.window ? w.window.width + ' × ' + w.window.height : '等待窗口') : '—')
    loginState = running ? detail.login_state || 'UNKNOWN' : undefined
    showLogin()
    text('detail-error', messages[error] || faults[error] || error)
    el('detail-error').hidden = !error
    if (active && (!ready || active.generation !== detail.session_generation)) {
      stop('实例状态发生变化，已关闭预览。')
    }
    if (!active) {
      toggle.disabled = !ready
      if (!ready)
        text(
          'stage-note',
          error ? '预览不可用，请查看实例详情。' : running ? '正在等待微信服务可用。' : '请先启动实例。',
        )
      else if (!item.wechat) text('stage-note', privacy)
    }
    item = detail
  }

  async function refresh() {
    try {
      const detail = await (await request(base)).json()
      if (closed) return
      render(detail)
    } catch (error) {
      if (closed) return
      if (error.message === 'RESOURCE_NOT_FOUND') return close()
      ready = false
      loginState = 'UNKNOWN'
      stop('无法读取实例状态，正在重试。')
      text('detail-error', messages.CONNECTION)
      el('detail-error').hidden = false
    }
    detailTimer = setTimeout(refresh, 5000)
  }

  async function frame(session) {
    const controller = session.controller
    let nextURL
    let delay = 850
    try {
      const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(9000)])
      const response = await request(session.path + '/frame', { headers, signal })
      if (response.headers.get('Content-Type') !== 'image/png') throw new Error('WORKER_INVALID_RESPONSE')
      const blob = await response.blob()
      if (active !== session || controller.signal.aborted) return
      nextURL = URL.createObjectURL(blob)
      const image = new Image()
      image.alt = '当前实例的微信窗口'
      image.src = nextURL
      await image.decode()
      if (active !== session || controller.signal.aborted) return
      el('placeholder').hidden = true
      el('image').replaceChildren(image)
      if (objectURL) URL.revokeObjectURL(objectURL)
      objectURL = nextURL
      nextURL = undefined
      session.qr = response.headers.get('X-WeBridge-Login-QR') === 'visible'
      const size = image.naturalWidth + 'x' + image.naturalHeight
      if (size !== session.size) checked.checked = false
      session.size = size
      showLogin()
      text('preview-state', session.qr ? '请用手机微信扫码' : '实时预览 · 以微信画面为准')
    } catch (error) {
      if (active !== session || controller.signal.aborted) return
      const code = error.message
      session.qr = false
      clearImage()
      if (!['FRAME_UNAVAILABLE', 'CAPTURE_BUSY', 'WORKER_TIMEOUT'].includes(code)) {
        stop(messages[code] || messages.CONNECTION)
        return
      }
      text('stage-title', '等待画面')
      text('stage-note', messages[code])
      text('preview-state', '正在重试')
      delay = 1500
    } finally {
      if (nextURL) URL.revokeObjectURL(nextURL)
    }
    session.timer = setTimeout(() => frame(session), delay)
  }

  function disconnectControl() {
    if (!control) return
    const previous = control
    control = undefined
    clearTimeout(previous.timeout)
    previous.rfb?.disconnect()
    previous.socket?.close()
    desktop.replaceChildren()
    desktop.hidden = true
    fullscreen.hidden = true
    if (document.fullscreenElement === viewer) document.exitFullscreen().catch(() => {})
    text('toggle-control', '接管操作')
  }

  function resumePreview(error) {
    disconnectControl()
    text('stage-title', '微信窗口预览')
    text('stage-note', privacy)
    if (error) {
      text('control-error', error)
      el('control-error').hidden = false
    }
    text('preview-state', '正在恢复只读预览…')
    active.controller = new AbortController()
    frame(active)
  }

  fullscreen.onclick = async () => {
    try {
      if (document.fullscreenElement === viewer) await document.exitFullscreen()
      else await viewer.requestFullscreen()
    } catch {
      text('control-error', '浏览器无法切换全屏，请检查全屏权限。')
      el('control-error').hidden = false
    }
  }
  viewer.onfullscreenchange = () => {
    text('fullscreen', document.fullscreenElement === viewer ? '退出全屏' : '全屏')
    control?.rfb?.focus()
  }

  controlButton.onclick = async () => {
    if (control) return resumePreview()
    if (!active?.path) return
    clearTimeout(active.timer)
    active.controller.abort()
    active.qr = false
    clearImage()
    el('control-error').hidden = true
    text('stage-title', '正在连接虚拟桌面')
    text('stage-note', '接管后，鼠标和键盘将直接操作当前实例。')
    text('preview-state', '正在接管…')
    text('toggle-control', '取消接管')
    const session = {}
    control = session
    function failed(reason) {
      if (control !== session) return
      resumePreview(
        messages[reason] || (session.connected ? '接管连接已断开。' : messages.CONTROL_UNAVAILABLE),
      )
    }
    session.timeout = setTimeout(failed, 12000)
    try {
      const { default: RFB } = await import('./vendor/novnc.js')
      if (control !== session) return
      const socket = new WebSocket('ws://' + location.host + active.path + '/control')
      session.socket = socket
      socket.addEventListener('open', () => {
        if (control === session) socket.send(headers['X-Preview-Token'])
      })
      socket.addEventListener('close', (event) => failed(event.reason))
      const mount = document.createElement('div')
      desktop.replaceChildren(mount)
      desktop.hidden = false
      el('placeholder').hidden = true
      const rfb = new RFB(mount, socket)
      session.rfb = rfb
      rfb.scaleViewport = true
      rfb.addEventListener('connect', () => {
        if (control !== session) return
        session.connected = true
        clearTimeout(session.timeout)
        text('preview-state', '正在操作 · 实例虚拟桌面')
        text('toggle-control', '退出接管')
        fullscreen.hidden = !document.fullscreenEnabled
        rfb.focus()
      })
      rfb.addEventListener('disconnect', () => failed())
    } catch {
      failed()
    }
  }

  toggle.onclick = async () => {
    if (active) return stop()
    if (!ready) return
    const session = { controller: new AbortController(), generation: item.session_generation }
    active = session
    text('preview-state', '连接微信窗口…')
    text('toggle-preview', '关闭预览')
    toggle.className = ''
    try {
      const response = await request(base + '/previews', {
        method: 'POST',
        headers: { ...headers, 'Content-Type': 'application/json', 'Idempotency-Key': crypto.randomUUID() },
        body: '{}',
      })
      const preview = await response.json()
      session.path = base + '/previews/' + encodeURIComponent(preview.preview_id)
      if (active !== session) return release(session.path)
      if (preview.session_generation !== session.generation) return stop('实例已重启，请重新开启预览。')
      session.expiry = setTimeout(
        () => stop(messages.RESOURCE_NOT_FOUND),
        Date.parse(preview.expires_at) - Date.now(),
      )
      controlButton.hidden = false
      frame(session)
    } catch (error) {
      if (active === session) stop(messages[error.message] || messages.CONNECTION)
    }
  }

  function close() {
    closed = true
    clearTimeout(detailTimer)
    stop()
    window.removeEventListener('pagehide', close)
    if (dialog.open) dialog.close()
  }
  window.addEventListener('pagehide', close)
  dialog.onclose = close
  stop()
  render(item, true)
  dialog.showModal()
  refresh()
}
