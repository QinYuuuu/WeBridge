const $ = (s) => document.querySelector(s)
const panel = $('#panel')
const launch = $('#launch')
const launchStatus = $('#launch-status')
const labels = {
  ACTIVE: '活动中',
  CLOSED: '已关闭',
  QR_READY: '等待扫码',
  LOGGED_OUT: '未登录',
  LOGGED_IN: '已登录',
  UNKNOWN: '未知',
  EXPIRED: '已过期',
  WAITING_PHONE_CONFIRMATION: '等待确认',
  UNBOUND: '未绑定',
  BOUND: '已确认',
  CONFIRMATION_REQUIRED: '待确认',
  STOPPED: '未启动',
  READY: '已就绪',
  WAITING_MINIAPP: '等待绑定',
  PAUSED: '已暂停',
  RUNNING: '运行中',
  REVOKED: '已撤销',
  'login.challenge.changed': '二维码已更新',
  'login.state.changed': '登录状态变化',
  'account.confirmation.required': '等待账号确认',
  'miniapp.connected': '小程序已连接',
  'miniapp.disconnected': '小程序已断开',
  'authorization.revoked': '控制已撤销',
  loginBegin: '发起登录',
  loginChallengeRefresh: '刷新二维码',
  sessionControl: '会话控制',
  sessionClose: '关闭会话',
  actionSubmit: '模板执行',
  SUCCEEDED: '成功',
  FAILED: '失败',
  UNKNOWN_EFFECT: '结果未知',
  CANCELLED: '已取消',
}
let csrf,
  session,
  base,
  stream,
  busy = false,
  timer,
  refreshTimer,
  view = 0,
  binding,
  output
const warning = (message) => {
  $('#alert').textContent = message
  $('#alert').hidden = !message
}
const node = (tag, text, cls = '') => {
  const el = document.createElement(tag)
  el.className = cls
  el.textContent = text
  return el
}
function button(text, fn, cls = '') {
  const el = node('button', text, cls)
  el.type = 'button'
  el.onclick = () => perform(fn)
  return el
}
const row = (...items) => {
  const el = node('div', '', 'row')
  el.append(...items)
  return el
}
const gen = () => ({ session_generation: session.session_generation })
async function api(url, body, token) {
  const response = await fetch(url, {
    method: body ? 'POST' : 'GET',
    headers: {
      ...(token ? { Authorization: 'Bearer ' + token } : {}),
      ...(body
        ? {
            'Content-Type': 'application/json',
            'Idempotency-Key': crypto.randomUUID(),
            'X-CSRF-Token': csrf || '',
          }
        : {}),
    },
    body: JSON.stringify(body),
  })
  const data = await response.json()
  if (!response.ok) throw Object.assign(new Error(data.error.message), { status: response.status })
  return data
}
async function operation(path, body) {
  let op = await api(base + path, { ...gen(), ...body })
  while (['QUEUED', 'RUNNING'].includes(op.status)) {
    await new Promise((r) => setTimeout(r, 130))
    op = await api('/v1/operations/' + op.operation_id)
  }
  if (op.error) throw new Error(op.error.message)
  return op.result
}
async function perform(fn) {
  if (busy) return
  busy = true
  warning('')
  document.querySelectorAll('#panel button, #controls button').forEach((el) => (el.disabled = true))
  try {
    await fn()
  } catch (e) {
    warning(e.message)
  } finally {
    busy = false
    document.querySelectorAll('#panel button, #controls button').forEach((el) => (el.disabled = false))
    await sync()
  }
}
launch.onclick = async () => {
  launch.disabled = true
  launchStatus.textContent = '正在检查并启动微信…'
  try {
    const { status } = await api('/local/wechat/launch', {})
    launchStatus.textContent =
      status === 'already_running'
        ? '微信已在运行，请查看任务栏或系统托盘。'
        : '已启动微信，请在微信客户端中完成登录。'
  } catch (e) {
    launchStatus.textContent = e.message
    if (e.status === 401) await sync()
  } finally {
    launch.disabled = !csrf
  }
}
function status(s) {
  const items = {
    执行器: 'worker_example',
    会话: s?.lifecycle,
    登录: s?.login_state,
    账号: s?.account_binding_state,
    小程序: s?.runtime_state,
    自动化: s?.control_state,
  }
  $('#status').replaceChildren(
    ...Object.entries(items).flatMap(([k, v]) => [node('dt', k), node('dd', labels[v] ?? v ?? '—')]),
  )
  $('#generation').textContent = s ? '代次 ' + s.session_generation : ''
  const step = !s ? 0 : s.login_state !== 'LOGGED_IN' ? 1 : s.account_binding_state !== 'BOUND' ? 2 : 3
  document
    .querySelectorAll('nav span')
    .forEach((el, i) => (el.className = i === step ? 'current' : i < step ? 'done' : ''))
}
function log(text, at = new Date()) {
  const el = node('li', text)
  el.append(node('time', at.toTimeString().slice(0, 8)))
  const list = $('#history')
  list.prepend(el)
  if (list.children.length > 30) list.lastChild.remove()
}
function follow() {
  const es = (stream = new EventSource(base + '/events?cursor=' + session.event_cursor))
  const seen = new Set()
  for (const type of [
    'session.updated',
    'operation.updated',
    ...Object.keys(labels).filter((k) => k.includes('.')),
  ]) {
    es.addEventListener(type, (msg) => {
      if (es !== stream || seen.has(msg.lastEventId)) return
      seen.add(msg.lastEventId)
      const event = JSON.parse(msg.data)
      const { status, kind } = event.data
      if (type === 'operation.updated' && ['QUEUED', 'RUNNING'].includes(status)) return
      if (type !== 'session.updated')
        log(labels[type] ?? labels[kind] + ' · ' + labels[status], new Date(event.occurred_at))
      clearTimeout(refreshTimer)
      refreshTimer = setTimeout(sync, 100)
    })
  }
  es.onerror = () => {
    if (es !== stream) return
    es.close()
    stream = null
    clearTimeout(refreshTimer)
    refreshTimer = setTimeout(sync, 900)
  }
}
async function create() {
  const s = await api('/v1/sessions', {
    deployment_mode: 'local_worker',
    worker_ref: 'worker_example',
    profile_ref: 'profile_example',
    requested_level: 'L0',
    consent_ref: 'consent_example',
  })
  $('#history').replaceChildren()
  log('模拟会话已创建')
  base = '/v1/sessions/' + s.session_id
  session = s
  await operation('/login/attempts', {})
}
function disconnected() {
  const form = node('form', '')
  const input = document.createElement('input')
  input.type = 'password'
  input.required = true
  input.autocomplete = 'off'
  input.placeholder = '输入本机连接密钥'
  input.setAttribute('aria-label', input.placeholder)
  const submit = node('button', '连接本机', 'primary')
  form.append(input, submit)
  form.onsubmit = (e) => {
    e.preventDefault()
    perform(async () => {
      await api('/mock/connect', {}, input.value.trim())
      input.value = ''
    })
  }
  const hint = node('p', '请复制项目目录中 ')
  hint.append(node('code', '.webridge/key-' + location.port), ' 的内容。')
  panel.replaceChildren(node('h3', '连接本地执行器'), hint, form)
}
async function sync() {
  if (busy) return
  // This snapshot also covers any queued event refresh, which could reset a new selection.
  clearTimeout(refreshTimer)
  const n = ++view
  clearInterval(timer)
  try {
    const context = await api('/mock/context')
    if (n !== view) return
    if (!csrf) {
      launch.disabled = false
      launchStatus.textContent = '启动后请在微信客户端中登录，无需创建模拟会话。'
    }
    csrf = context.csrf
    $('#online').textContent = '本机已连接'
    $('#online').className = 'live'
    if (context.session_id !== session?.session_id) {
      stream?.close()
      stream = null
      binding = null
      output = null
    }
    const path = '/v1/sessions/' + context.session_id
    const current = context.session_id ? await api(path) : null
    if (n !== view) return
    base = path
    session = current
    status(session)
    $('#controls').replaceChildren()
    $('#scene').hidden = false
    if (!session) {
      panel.replaceChildren(
        node('h3', '开始模拟会话'),
        node('p', '创建会话后，将在本机模拟登录与小程序操作。'),
        row(button('创建会话并发起登录', create, 'primary')),
      )
      return
    }
    $('#controls').append(button('关闭会话', () => operation('/close', {})))
    if (session.control_state === 'REVOKED') {
      stream?.close()
      stream = null
      panel.replaceChildren(node('h3', '控制已撤销'), node('p', '本次授权已失效。关闭会话后可重新创建。'))
      return
    }
    if (!stream) follow()
    $('#controls').prepend(button('撤销控制', () => control('revoke'), 'danger'))
    await render(n)
  } catch (e) {
    if (n !== view) return
    if (e.status === 401) {
      csrf = undefined
      launch.disabled = true
      launchStatus.textContent = '连接本机后，可直接启动 Windows 微信客户端。'
      stream?.close()
      stream = null
      status(null)
      $('#scene').hidden = false
      $('#online').textContent = '未连接'
      $('#online').className = ''
      $('#controls').replaceChildren()
      disconnected()
    } else {
      warning(e.message)
      panel.replaceChildren(node('h3', '暂时无法读取会话'), row(button('重新获取', sync)))
    }
  }
}
const control = (action) => operation('/control', { action, reason: '本地控制台操作' })
const mock = () => '/mock/sessions/' + session.session_id
const simulate = (event, revision) => async () => {
  await api(mock() + '/events', { ...gen(), event, revision })
  binding = null
  output = null
}
function simulator(...buttons) {
  const el = node('div', '', 'sim')
  el.append(node('small', '模拟器 · 仅改变测试状态'), row(...buttons))
  return el
}
async function render(n) {
  const s = session
  if (['QR_READY', 'WAITING_PHONE_CONFIRMATION'].includes(s.login_state)) {
    const m = await api(base + '/login/challenge')
    if (n !== view) return
    $('#scene').hidden = true
    const waiting = s.login_state === 'WAITING_PHONE_CONFIRMATION'
    const img = node('img', '', 'qr')
    img.src = m.render_path
    img.alt = '模拟二维码，不能用于微信登录'
    const time = node('p', '')
    const tick = () => {
      const left = Math.ceil((Date.parse(m.display_until) - Date.now()) / 1000)
      time.textContent = '模拟二维码 · 第 ' + m.revision + ' 版 · 展示剩余 ' + Math.max(0, left) + ' 秒'
      if (left <= 0) {
        clearInterval(timer)
        img.remove()
        setTimeout(sync, 350)
      }
    }
    timer = setInterval(tick, 1000)
    tick()
    panel.replaceChildren(
      node('h3', waiting ? '等待模拟手机确认' : '等待模拟扫码'),
      node('p', '此码仅供演示。请使用下方模拟器，无需手机扫码。'),
      img,
      time,
      row(
        button('刷新二维码', () => operation('/login/challenge/refresh', { expected_revision: m.revision })),
        button('取消登录', () => operation('/close', {})),
      ),
      simulator(
        button(
          waiting ? '模拟手机确认' : '模拟扫码',
          simulate(waiting ? 'login' : 'scan', m.revision),
          'primary',
        ),
        button('模拟过期', simulate('expire', m.revision)),
      ),
    )
    return
  }
  if (s.login_state !== 'LOGGED_IN') {
    panel.replaceChildren(
      node('h3', s.login_state === 'EXPIRED' ? '二维码已过期' : '等待登录'),
      row(button('发起登录', () => operation('/login/attempts', {}), 'primary')),
    )
    return
  }
  if (s.account_binding_state !== 'BOUND') {
    panel.replaceChildren(
      node('h3', '确认登录账号'),
      node('p', s.account_display_label + ' · ' + s.worker_ref),
      row(
        button(
          '确认账号',
          () => api(base + '/account-confirmations', { ...gen(), expected_account_ref: s.account_ref }),
          'primary',
        ),
      ),
      simulator(button('模拟切换账号', simulate('switch'))),
    )
    return
  }
  $('#scene').hidden = true
  const { grant_ref, binding: current } = await api(mock() + '/state')
  const { items } = await api(base + '/miniapps')
  if (n !== view) return
  const select = node('select', '')
  select.setAttribute('aria-label', '选择小程序目标')
  select.append(new Option('选择要绑定的小程序实例', ''))
  for (const c of items) {
    const opt = new Option(
      c.app_id ? c.app_id + ' · 运行时代次 ' + c.runtime_generation : '未知 AppID · 禁止绑定',
      c.candidate_ref,
    )
    opt.disabled = !c.app_id
    select.append(opt)
  }
  if (binding?.target_ref !== current?.target_ref) output = null
  binding = current
  if (binding) select.value = binding.candidate_ref
  async function bind() {
    const c = items.find((v) => v.candidate_ref === select.value)
    if (!c) throw new Error('请明确选择一个小程序实例。')
    binding = await api(base + '/miniapps/bind', {
      ...gen(),
      grant_ref,
      candidate_ref: c.candidate_ref,
      expected_app_id: c.app_id,
      expected_runtime_generation: c.runtime_generation,
    })
    output = null
  }
  const active = s.control_state === 'RUNNING'
  panel.replaceChildren(
    node('h3', '小程序目标'),
    node(
      'p',
      s.account_display_label + ' · ' + (binding ? '已绑定 ' + binding.app_id : '请选择并确认目标实例'),
    ),
    select,
    row(button(binding ? '重新绑定' : '绑定目标', bind, binding ? '' : 'primary')),
  )
  if (binding) {
    const inspect = async () => {
      const result = await operation('/actions', {
        grant_ref,
        target_ref: binding.target_ref,
        target_generation: binding.target_generation,
        recipe_id: 'miniapp.inspect_basic',
        recipe_version: '1',
        timeout_ms: 10000,
        inputs: {},
      })
      output = await api('/v1/evidence/' + result.evidence_refs[0] + '/content')
    }
    panel.append(
      active
        ? row(
            button('暂停', () => control('pause')),
            button('只读检查', inspect, 'primary'),
          )
        : row(button('恢复控制', () => control('resume'), 'primary')),
    )
    if (output) panel.append(node('pre', JSON.stringify(output, null, 2)))
  }
  panel.append(
    simulator(button('模拟目标重连', simulate('reconnect')), button('模拟切换账号', simulate('switch'))),
  )
}
sync()
