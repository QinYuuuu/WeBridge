import { msg, setText, t } from './i18n.js'
const el = (id) => document.getElementById(id)
const dialog = el('details')
const toggle = el('toggle-preview')
const controlButton = el('toggle-control')
const desktop = el('desktop')
const fullscreen = el('fullscreen')
const viewer = desktop.closest('.viewer')
const failure = (code, fallback = code) => msg([`previewFault.${code}`, `fault.${code}`, fallback])
const privacy = msg('preview.privacy')
const text = (id, value) => {
  setText(el(id), value)
}

function uptime(item) {
  const start = Date.parse(item.worker_boot_id?.split('@')[1])
  if (!Number.isFinite(start) || item.state !== 'RUNNING') return '—'
  const seconds = Math.max(0, Math.floor((Date.now() - start) / 1000))
  return seconds < 60
    ? msg('uptime.seconds', { seconds })
    : msg('uptime.hoursMinutes', {
        hours: Math.floor(seconds / 3600),
        minutes: Math.floor(seconds / 60) % 60,
      })
}

async function request(path, options = {}) {
  const response = await fetch(path, {
    cache: 'no-store',
    signal: AbortSignal.timeout(9000),
    ...options,
  })
  if (!response.ok) throw new Error((await response.json()).error.code)
  return response
}

export function openDetails(item) {
  const base = '/v1/instances/' + encodeURIComponent(item.instance_id)
  const headers = { 'X-Preview-Token': crypto.randomUUID() }
  let closed = false
  let detailTimer
  let active
  let control
  let objectURL
  let ready = false
  let loginState
  function showLogin() {
    const label = loginState ? msg([`login.${loginState}`, 'login.UNKNOWN']) : '—'
    text('login', active?.qr ? msg('login.qrVisible') : label)
  }
  text('instance-title', item.name || msg('instance.unnamed'))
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
    text('stage-title', msg('preview.title'))
    text('stage-note', note)
    text('preview-state', msg('preview.off'))
    text('toggle-preview', msg('preview.open'))
    toggle.className = 'primary'
    toggle.disabled = !ready
  }

  function render(detail, loading = false) {
    const w = detail.wechat
    const running = detail.state === 'RUNNING' && !detail.pending_operation_id
    const error =
      detail.worker_error ||
      detail.last_error ||
      (!loading && running && !w ? 'PREVIEW_DISABLED' : '')
    ready = running && !!w?.display_ready && w.process_running && !error
    text('lifecycle', msg([`state.${detail.state}`, 'state.UNKNOWN']))
    text('uptime', uptime(detail))
    text('process', w ? (w.process_running ? msg('state.RUNNING') : msg('process.exited')) : '—')
    text(
      'window',
      w ? (w.window ? w.window.width + ' × ' + w.window.height : msg('window.waiting')) : '—',
    )
    loginState = running ? detail.login_state || 'UNKNOWN' : undefined
    showLogin()
    text('detail-error', failure(error))
    el('detail-error').hidden = !error
    if (active && (!ready || active.generation !== detail.session_generation)) {
      stop(msg('preview.changed'))
    }
    if (!active) {
      toggle.disabled = !ready
      if (!ready)
        text(
          'stage-note',
          error
            ? msg('preview.unavailable')
            : running
              ? msg('preview.waitingService')
              : msg('preview.startFirst'),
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
      stop(msg('preview.retryStatus'))
      text('detail-error', msg('previewFault.CONNECTION'))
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
      if (response.headers.get('Content-Type') !== 'image/png')
        throw new Error('WORKER_INVALID_RESPONSE')
      const blob = await response.blob()
      if (active !== session || controller.signal.aborted) return
      nextURL = URL.createObjectURL(blob)
      const image = new Image()
      image.dataset.i18nAlt = 'preview.imageAlt'
      image.src = nextURL
      await image.decode()
      if (active !== session || controller.signal.aborted) return
      el('placeholder').hidden = true
      image.alt = t('preview.imageAlt')
      el('image').replaceChildren(image)
      if (objectURL) URL.revokeObjectURL(objectURL)
      objectURL = nextURL
      nextURL = undefined
      session.qr = response.headers.get('X-WeBridge-Login-QR') === 'visible'
      showLogin()
      text('preview-state', session.qr ? msg('preview.scan') : msg('preview.live'))
    } catch (error) {
      if (active !== session || controller.signal.aborted) return
      const code = error.message
      session.qr = false
      clearImage()
      if (!['FRAME_UNAVAILABLE', 'CAPTURE_BUSY', 'WORKER_TIMEOUT'].includes(code)) {
        stop(failure(code, 'previewFault.CONNECTION'))
        return
      }
      text('stage-title', msg('preview.waitingFrame'))
      text('stage-note', failure(code))
      text('preview-state', msg('preview.retrying'))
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
    text('toggle-control', msg('control.take'))
  }

  function resumePreview(error) {
    disconnectControl()
    text('stage-title', msg('preview.title'))
    text('stage-note', privacy)
    if (error) {
      text('control-error', error)
      el('control-error').hidden = false
    }
    text('preview-state', msg('preview.resuming'))
    active.controller = new AbortController()
    frame(active)
  }

  fullscreen.onclick = async () => {
    try {
      if (document.fullscreenElement === viewer) await document.exitFullscreen()
      else await viewer.requestFullscreen()
    } catch {
      text('control-error', msg('control.fullscreenError'))
      el('control-error').hidden = false
    }
  }
  viewer.onfullscreenchange = () => {
    text(
      'fullscreen',
      document.fullscreenElement === viewer
        ? msg('control.exitFullscreen')
        : msg('control.fullscreen'),
    )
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
    text('stage-title', msg('control.connecting'))
    text('stage-note', msg('control.note'))
    text('preview-state', msg('control.pending'))
    text('toggle-control', msg('control.cancel'))
    const session = {}
    control = session
    function failed(reason) {
      if (control !== session) return
      resumePreview(
        failure(
          reason,
          session.connected ? 'control.disconnected' : 'previewFault.CONTROL_UNAVAILABLE',
        ),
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
        text('preview-state', msg('control.active'))
        text('toggle-control', msg('control.release'))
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
    text('preview-state', msg('preview.connecting'))
    text('toggle-preview', msg('preview.close'))
    toggle.className = ''
    try {
      const response = await request(base + '/previews', {
        method: 'POST',
        headers: {
          ...headers,
          'Content-Type': 'application/json',
          'Idempotency-Key': crypto.randomUUID(),
        },
        body: '{}',
      })
      const preview = await response.json()
      session.path = base + '/previews/' + encodeURIComponent(preview.preview_id)
      if (active !== session) return release(session.path)
      if (preview.session_generation !== session.generation) return stop(msg('preview.restarted'))
      session.expiry = setTimeout(
        () => stop(msg('previewFault.RESOURCE_NOT_FOUND')),
        Date.parse(preview.expires_at) - Date.now(),
      )
      controlButton.hidden = false
      frame(session)
    } catch (error) {
      if (active === session) stop(failure(error.message, 'previewFault.CONNECTION'))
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
