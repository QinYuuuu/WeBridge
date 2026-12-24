import en from './locales/en.js'
import zhCN from './locales/zh-CN.js'

const messages = { en, 'zh-CN': zhCN }
const storageKey = 'webridge.locale'
const parameters = new WeakMap()

function browserLocale() {
  for (const language of navigator.languages || [navigator.language]) {
    if (/^zh(?:-|$)/i.test(language)) return 'zh-CN'
    if (/^en(?:-|$)/i.test(language)) return 'en'
  }
  return 'en'
}

let locale = browserLocale()
try {
  const saved = localStorage.getItem(storageKey)
  if (Object.hasOwn(messages, saved)) locale = saved
} catch {
  // Language switching still works when browser storage is unavailable.
}

function resolveKey(keys) {
  const candidates = Array.isArray(keys) ? keys : [keys]
  return (
    candidates.find((key) => Object.hasOwn(messages[locale], key) || Object.hasOwn(en, key)) ??
    candidates.at(-1)
  )
}

export function t(keys, params = {}) {
  const key = resolveKey(keys)
  const template = Object.hasOwn(messages[locale], key)
    ? messages[locale][key]
    : Object.hasOwn(en, key)
      ? en[key]
      : key
  return template.replace(/\{(\w+)\}/g, (token, name) => params[name] ?? token)
}

// Keep a message's key and parameters so existing UI can update without
// reloading the page, rebuilding forms or interrupting preview/control sessions.
export const msg = (keys, params = {}) => ({ key: resolveKey(keys), params })

export function setText(node, value) {
  if (value && typeof value === 'object') {
    node.dataset.i18n = value.key
    parameters.set(node, value.params)
    node.textContent = t(value.key, value.params)
  } else {
    delete node.dataset.i18n
    parameters.delete(node)
    node.textContent = value ?? ''
  }
}

function translatePage() {
  document.documentElement.lang = locale
  document.querySelectorAll('[data-i18n]').forEach((node) => {
    node.textContent = t(node.dataset.i18n, parameters.get(node))
  })
  for (const attribute of ['aria-label', 'placeholder', 'alt']) {
    document.querySelectorAll(`[data-i18n-${attribute}]`).forEach((node) => {
      node.setAttribute(attribute, t(node.getAttribute(`data-i18n-${attribute}`)))
    })
  }
  document.getElementById('language').value = locale
}

document.getElementById('language').addEventListener('change', (event) => {
  const selected = event.target.value
  if (!Object.hasOwn(messages, selected)) return
  locale = selected
  try {
    localStorage.setItem(storageKey, locale)
  } catch {
    // Preserve the selection for this page even if it cannot be saved.
  }
  translatePage()
})

translatePage()
