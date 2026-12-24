import { openDetails } from './preview.js'

const byId = (id) => document.getElementById(id)
const dialog = document.querySelector('dialog')
const form = document.querySelector('form')
const labels = {
  STOPPED: '已停止',
  STARTING: '启动中',
  RUNNING: '运行中',
  STOPPING: '停止中',
  DELETING: '删除中',
  ERROR: '异常',
  UNKNOWN: '状态未知',
}
const faults = {
  INSTANCE_BUSY: '实例正在执行其他操作，请稍后再试。',
  RESOURCE_NOT_FOUND: '实例不存在或已被删除，请刷新列表。',
  RUNTIME_UNAVAILABLE: '请检查容器运行环境。',
  IMAGE_UNAVAILABLE: 'Worker 镜像不可用，请点击「构建 Worker 镜像」后重试。',
  DISPLAY_UNAVAILABLE: '无法连接虚拟显示。',
  CONTAINER_MISMATCH: '容器标识或挂载配置与记录不符。',
  WORKER_MISSING: '没有找到运行中的容器。',
  START_TIMEOUT: '启动超时，请检查容器状态。',
  WORKER_STILL_PRESENT: '容器尚未停止，请重新检查。',
}

async function request(path, body, method = body ? 'POST' : 'GET') {
  const response = await fetch(
    '/v1/' + path,
    method !== 'GET'
      ? {
          method,
          headers: { 'Content-Type': 'application/json', 'Idempotency-Key': crypto.randomUUID() },
          body: JSON.stringify(body),
        }
      : {},
  )
  const data = await response.json()
  if (!response.ok) throw new Error(faults[data.error.code] || data.error.code)
  return data
}

function element(tag, text, className = '') {
  const node = document.createElement(tag)
  node.className = className
  node.textContent = text
  return node
}

function showError(error, id = 'error') {
  const panel = byId(id)
  panel.textContent = error.message
  panel.hidden = false
}

function row(item) {
  const article = element('article', '')
  const detail = element('div', '', 'detail')
  detail.append(element('h2', item.name || '未命名实例'), element('code', item.instance_id))
  if (item.wmpf_debug_main) detail.append(element('p', '调试日志已开启'))
  if (item.last_error) detail.append(element('p', faults[item.last_error] || item.last_error, 'fault'))
  const status = element('span', labels[item.state], 'state ' + item.state)
  const actions = element('div', '', 'actions')
  const view = element('button', item.state === 'RUNNING' ? '详情与登录' : '详情')
  view.disabled = item.state === 'DELETING'
  view.onclick = () => openDetails(item, labels, faults)
  actions.append(view)
  const choices = item.last_error ? ['stop', 'start'] : [item.desired_state === 'STOPPED' ? 'start' : 'stop']
  for (const kind of [...choices, 'delete']) {
    const button = element('button', { start: '启动', stop: '停止', delete: '删除' }[kind], kind)
    button.disabled = !!item.pending_operation_id
    button.onclick = async () => {
      if (kind === 'stop' && !confirm('停止会关闭预览和接管，保留容器及其中的微信数据。确定停止吗？')) return
      if (kind === 'delete') {
        const target = `「${item.name || '未命名实例'}」\n${item.instance_id}`
        if (!confirm(`确定删除以下实例吗？\n${target}\n\n将移除实例及其容器，清空容器内的微信数据，无法撤销。`)) return
      }
      for (const action of actions.children) action.disabled = true
      byId('error').hidden = true
      try {
        const path = 'instances/' + item.instance_id
        if (kind === 'delete') await request(path, undefined, 'DELETE')
        else await request(path + '/' + kind, {})
      } catch (error) {
        showError(error)
      }
      await refresh(true)
    }
    actions.append(button)
  }
  article.append(detail, status, actions)
  return article
}

const buildDialog = byId('build-dialog')
const buildStart = byId('build-start')
const buildLabels = {
  IDLE: '请确认本机已安装 Go 和 WSLC。',
  RUNNING: '正在构建，关闭窗口后会继续运行。',
  SUCCEEDED: '构建成功，可以启动实例了。',
  FAILED: '构建失败，请检查下方日志后重试。',
}
let buildTimer
let buildPending = false

async function updateBuild(start = false) {
  if (buildPending) return
  clearTimeout(buildTimer)
  buildPending = true
  buildStart.disabled = true
  byId('build-error').hidden = true
  try {
    const { state, log } = await request('worker-image/build', start ? {} : undefined)
    const running = state === 'RUNNING'
    byId('build').textContent = running ? '查看构建进度' : '构建 Worker 镜像'
    byId('build-status').textContent = buildLabels[state]
    byId('build-status').classList.toggle('fault', state === 'FAILED')
    const output = byId('build-log')
    const follow = output.scrollHeight - output.scrollTop - output.clientHeight < 24
    output.hidden = !log
    if (output.textContent !== log) output.textContent = log
    if (follow || start) output.scrollTop = output.scrollHeight
    buildStart.textContent = running ? '构建中…' : state === 'IDLE' ? '开始构建' : '重新构建'
    buildStart.disabled = running
    if (running) buildTimer = setTimeout(updateBuild, 1500)
  } catch {
    byId('build-status').textContent = ''
    showError(new Error('暂时无法确认构建状态，正在重试。'), 'build-error')
    if (buildDialog.open) buildTimer = setTimeout(updateBuild, 3000)
  } finally {
    buildPending = false
  }
}
byId('build').onclick = () => {
  buildDialog.showModal()
  updateBuild()
}
byId('build-close').onclick = () => buildDialog.close()
buildStart.onclick = () => updateBuild(true)

let revision = 0
let previous
let timer
async function refresh(force = false) {
  clearTimeout(timer)
  const current = ++revision
  let delay = 3000
  try {
    const data = await request('instances')
    if (current !== revision) return
    const { items, runtime } = data
    buildLabels.IDLE = runtime === 'docker'
      ? '请确认本机已安装 Go、Docker 和 Buildx，并启动 Docker 的 Linux 容器服务。'
      : '请确认本机已安装 Go 和 WSLC。'
    if ((runtime === 'wslc' || runtime === 'docker') && byId('build').hidden) {
      byId('build').hidden = false
      updateBuild()
    }
    byId('runtime').textContent = { mock: '模拟环境', docker: 'Docker · Linux 微信', wslc: 'WSLC · Linux 微信' }[runtime] ?? runtime
    byId('description').textContent =
      runtime === 'mock'
        ? '当前为模拟环境，不会启动微信。'
        : '启动后，在「详情与登录」中扫码。停止会保留容器和微信数据，删除会清空数据并移除实例。'
    byId('add').disabled = false
    byId('count').textContent =
      '全部实例 · ' + items.length + '　运行中 · ' + items.filter((i) => i.state === 'RUNNING').length
    if (items.some((i) => i.pending_operation_id)) delay = 500
    const snapshot = JSON.stringify(items)
    if (force || previous !== snapshot) byId('items').replaceChildren(...items.map(row))
    previous = snapshot
    byId('empty').hidden = items.length !== 0
  } catch (error) {
    if (current !== revision) return
    byId('runtime').textContent = '连接中断'
    byId('description').textContent = '暂时无法加载最新状态，正在重试。'
    byId('add').disabled = true
    previous = undefined
    document.querySelectorAll('article button').forEach((button) => (button.disabled = true))
  } finally {
    if (current === revision) timer = setTimeout(refresh, delay)
  }
}

byId('refresh').onclick = () => {
  byId('error').hidden = true
  refresh(true)
}
byId('add').onclick = () => {
  form.reset()
  byId('form-error').hidden = true
  dialog.showModal()
}
byId('cancel').onclick = () => dialog.close()
form.onsubmit = async (event) => {
  event.preventDefault()
  const name = byId('name').value.trim()
  if (!name) return showError(new Error('请输入实例名称。'), 'form-error')
  const button = form.querySelector('.primary')
  button.disabled = true
  try {
    await request('instances', { name, wmpf_debug_main: byId('wmpf-debug-main').checked })
    dialog.close()
    await refresh()
  } catch (error) {
    showError(error, 'form-error')
  } finally {
    button.disabled = false
  }
}
refresh()
