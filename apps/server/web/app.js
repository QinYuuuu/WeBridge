import { msg, setText, t } from './i18n.js'
import { openDetails } from './preview.js'

const byId = (id) => document.getElementById(id)
const dialog = document.querySelector('dialog')
const form = document.querySelector('form')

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
  if (!response.ok) throw new Error(data.error.code)
  return data
}

function element(tag, text, className = '') {
  const node = document.createElement(tag)
  node.className = className
  setText(node, text)
  return node
}

function showError(value, id = 'error') {
  const panel = byId(id)
  setText(panel, value instanceof Error ? msg([`fault.${value.message}`, 'fault.request']) : value)
  panel.hidden = false
}

function row(item) {
  const article = element('article', '')
  const detail = element('div', '', 'detail')
  detail.append(
    element('h2', item.name || msg('instance.unnamed')),
    element('code', item.instance_id),
  )
  if (item.wmpf_debug_main) detail.append(element('p', msg('instance.debugEnabled')))
  if (item.last_error)
    detail.append(element('p', msg([`fault.${item.last_error}`, item.last_error]), 'fault'))
  const status = element(
    'span',
    msg([`state.${item.state}`, 'state.UNKNOWN']),
    'state ' + item.state,
  )
  const actions = element('div', '', 'actions')
  const view = element(
    'button',
    item.state === 'RUNNING' ? msg('instance.detailsLogin') : msg('instance.details'),
  )
  view.disabled = item.state === 'DELETING'
  view.onclick = () => openDetails(item)
  actions.append(view)
  const choices = item.last_error
    ? ['stop', 'start']
    : [item.desired_state === 'STOPPED' ? 'start' : 'stop']
  for (const kind of [...choices, 'delete']) {
    const button = element('button', msg(`action.${kind}`), kind)
    button.disabled = !!item.pending_operation_id
    button.onclick = async () => {
      if (kind === 'stop' && !confirm(t('confirm.stop'))) return
      if (kind === 'delete') {
        if (
          !confirm(
            t('confirm.delete', { name: item.name || t('instance.unnamed'), id: item.instance_id }),
          )
        )
          return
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
const buildRefresh = byId('build-refresh')
let buildRuntime = 'wslc'
let buildTimer
let buildPending = false

async function updateBuild(options) {
  if (buildPending) return
  clearTimeout(buildTimer)
  buildPending = true
  buildStart.disabled = buildRefresh.disabled = true
  byId('build-error').hidden = true
  try {
    const { state, log } = await request('worker-image/build', options)
    const running = state === 'RUNNING'
    setText(byId('build'), running ? msg('build.progress') : msg('build.title'))
    setText(
      byId('build-status'),
      msg(state === 'IDLE' ? `build.${buildRuntime}` : `build.${state}`),
    )
    byId('build-status').classList.toggle('fault', state === 'FAILED')
    const output = byId('build-log')
    const follow = output.scrollHeight - output.scrollTop - output.clientHeight < 24
    output.hidden = !log
    if (output.textContent !== log) output.textContent = log
    if (follow || options) output.scrollTop = output.scrollHeight
    setText(
      buildStart,
      running
        ? msg('build.building')
        : state === 'IDLE'
          ? msg('build.start')
          : msg('build.rebuild'),
    )
    buildStart.disabled = buildRefresh.disabled = running
    if (running) buildTimer = setTimeout(updateBuild, 1500)
  } catch {
    setText(byId('build-status'), '')
    showError(msg('build.retry'), 'build-error')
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
buildStart.onclick = () => updateBuild({})
buildRefresh.onclick = () => updateBuild({ refresh_base: true })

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
    buildRuntime = runtime
    if ((runtime === 'wslc' || runtime === 'docker') && byId('build').hidden) {
      byId('build').hidden = false
      updateBuild()
    }
    setText(byId('runtime'), msg([`runtime.${runtime}`, runtime]))
    setText(
      byId('description'),
      runtime === 'mock' ? msg('instances.mock') : msg('instances.description'),
    )
    byId('add').disabled = false
    setText(
      byId('count'),
      msg('instances.count', {
        total: items.length,
        running: items.filter((i) => i.state === 'RUNNING').length,
      }),
    )
    if (items.some((i) => i.pending_operation_id)) delay = 500
    const snapshot = JSON.stringify(items)
    if (force || previous !== snapshot) byId('items').replaceChildren(...items.map(row))
    previous = snapshot
    byId('empty').hidden = items.length !== 0
  } catch (error) {
    if (current !== revision) return
    setText(byId('runtime'), msg('runtime.disconnected'))
    setText(byId('description'), msg('instances.retry'))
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
  if (!name) return showError(msg('instance.nameRequired'), 'form-error')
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
