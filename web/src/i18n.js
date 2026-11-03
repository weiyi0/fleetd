// UI strings are written in English; zh.js maps them to Chinese. t('{n} machines', { n }) fills placeholders.
import { computed, ref } from 'vue'
import enUS from '@arco-design/web-vue/es/locale/lang/en-us'
import zhCN from '@arco-design/web-vue/es/locale/lang/zh-cn'
import zh from './zh.js'

const saved = localStorage.getItem('fleetd-locale')
export const locale = ref(saved || (navigator.language.toLowerCase().startsWith('zh') ? 'zh' : 'en'))
export const arcoLocale = computed(() => (locale.value === 'zh' ? zhCN : enUS))

export function setLocale(l) {
  locale.value = l
  localStorage.setItem('fleetd-locale', l)
  document.documentElement.lang = l === 'zh' ? 'zh-CN' : 'en'
}
document.documentElement.lang = locale.value === 'zh' ? 'zh-CN' : 'en'

// tn picks the singular or plural English text by params.n; Chinese uses one form for both.
export function tn(one, other, params) {
  return t(params.n === 1 ? one : other, params)
}

export function t(text, params) {
  let s = (locale.value === 'zh' && zh[text]) || text
  if (params) s = s.replace(/\{(\w+)\}/g, (m, k) => (k in params ? params[k] : m))
  return s
}
