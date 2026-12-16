import en from './en.js'
import enExtra from './en_extra.js'
import enBackend from './en_backend.js'
// en.js 是人工校对过的优先词典；en_backend.js 覆盖后端接口返回的文案；
// en_extra.js 是全量 UI 文案兜底。冲突时优先级 en > en_backend > en_extra。
const dict = { ...enExtra, ...enBackend, ...en }

// 参考 k8s 的自研 i18n：扁平「中文原文 → 英文」字典，未翻译的文案自动回落中文，
// 因此可以渐进迁移，不必一次性改完 app.js / work.js / orca.js 里的数千处硬编码。
const LOCALE_KEY = 'openiter-locale'

export const LOCALE_OPTIONS = [
  { id: 'zh-CN', label: '简体中文', short: '中' },
  { id: 'en-US', label: 'English', short: 'EN' },
]

function resolveInitialLocale() {
  const saved = localStorage.getItem(LOCALE_KEY)
  if (saved === 'zh-CN' || saved === 'en-US') return saved
  return (navigator.language || '').toLowerCase().startsWith('zh') ? 'zh-CN' : 'en-US'
}

let currentLocale = resolveInitialLocale()
const textOriginals = new WeakMap()
const attrOriginals = new WeakMap()
const TRANSLATED_ATTRS = ['title', 'placeholder', 'aria-label', 'alt']

export function locale() { return currentLocale }
export function isEnglish() { return currentLocale === 'en-US' }

// t(中文, {参数})：显式入口；模板里的 {name} 用第二个参数插值。
export function t(text, params) {
  const value = currentLocale === 'en-US' && text != null ? (dict[text] ?? translateLoose(String(text))) : text
  if (!params) return value
  return String(value).replace(/\{(\w+)\}/g, (_, key) => (params[key] ?? `{${key}}`))
}

// 动态拼接的文案（如「1 个新建任务」「codebuddy 已启动，正在理解任务…」）整句查不到词典，
// 退化为逐 token 翻译。中文句子通常不含空格，不会被拆成可命中的短词，用户输入不会被误改。
function translateLoose(text) {
  return text.split(/(\s+)/).map((part) => {
    if (!part.trim()) return part
    if (dict[part] !== undefined) return dict[part]
    return part.replace(/(\d+(?:\.\d+)?)万/g, (_, n) => {
      const value = Number(n)
      return value >= 1000 ? `${(value / 100).toFixed(1)}M` : `${value * 10}K`
    })
  }).join('')
}

function translateTextNode(node) {
  if (!textOriginals.has(node)) textOriginals.set(node, node.nodeValue)
  const original = textOriginals.get(node)
  const key = original.trim()
  const value = currentLocale === 'en-US' && key ? (dict[key] ?? translateLoose(original)) : ''
  const next = value ? original.replace(key, value) : original
  // 只在文本真正变化时赋值。无条件赋值会触发 characterData mutation，
  // 而 initI18n 的 MutationObserver 监听了 characterData，进而再次 applyDOM，
  // 形成微任务死循环把页面卡成白屏。
  if (node.nodeValue !== next) node.nodeValue = next
}

function translateAttributes(element) {
  for (const name of TRANSLATED_ATTRS) {
    const value = element.getAttribute?.(name)
    if (!value) continue
    let store = attrOriginals.get(element)
    if (!store) { store = new Map(); attrOriginals.set(element, store) }
    if (!store.has(name)) store.set(name, value)
    const original = store.get(name)
    const translated = currentLocale === 'en-US' ? (dict[original.trim()] ?? translateLoose(original)) : original
    if (translated !== value) element.setAttribute(name, translated)
  }
}

// applyDOM 扫描新增节点做精确匹配翻译；restoreDOM 用于切回中文时还原原文。
export function applyDOM(root = document.body) {
  if (!root) return
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  while (walker.nextNode()) translateTextNode(walker.currentNode)
  const elements = [root, ...root.querySelectorAll('*')]
  for (const element of elements) translateAttributes(element)
}

export function restoreDOM(root = document.body) {
  if (!root) return
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  while (walker.nextNode()) {
    const node = walker.currentNode
    if (textOriginals.has(node)) node.nodeValue = textOriginals.get(node)
  }
  const elements = [root, ...root.querySelectorAll('*')]
  for (const element of elements) {
    const store = attrOriginals.get(element)
    if (!store) continue
    for (const [name, value] of store) if (element.getAttribute(name) !== value) element.setAttribute(name, value)
  }
}

export function setLocale(next) {
  if (!LOCALE_OPTIONS.some((option) => option.id === next) || next === currentLocale) return
  // 先把上次 applyDOM 改写的节点还原成中文原文，再切换语言：
  // 弹窗等内容挂在 #app 之外，render() 不会重建它们，不还原就会停在旧语言。
  restoreDOM()
  currentLocale = next
  localStorage.setItem(LOCALE_KEY, next)
  syncDocumentLang()
  window.dispatchEvent(new CustomEvent('openiter:localechange', { detail: next }))
}

export function toggleLocale() {
  setLocale(currentLocale === 'zh-CN' ? 'en-US' : 'zh-CN')
}

function syncDocumentLang() {
  document.documentElement.lang = currentLocale
  document.documentElement.dataset.locale = currentLocale
}

let observerStarted = false
let applying = false
export function initI18n() {
  syncDocumentLang()
  if (observerStarted) { applyDOM(); return }
  observerStarted = true
  applyDOM()
  new MutationObserver(() => {
    if (applying) return
    applying = true
    applyDOM()
    applying = false
  }).observe(document.body, { childList: true, subtree: true, characterData: true })
}

export default { t, locale, isEnglish, setLocale, toggleLocale, applyDOM, restoreDOM, initI18n, LOCALE_OPTIONS }
