import { t } from './i18n.js'

export function bytes(n) {
  if (n == null) return '-'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let i = 0
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024
    i++
  }
  return `${n.toFixed(i && n < 10 ? 1 : 0)} ${units[i]}`
}

export const rate = (n) => (n == null ? '-' : bytes(n) + '/s')

export const pct = (n) => (n == null || isNaN(n) ? '-' : `${n.toFixed(1)}%`)

export function duration(sec) {
  if (sec == null) return '-'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  return d ? t('{d}d {h}h', { d, h }) : h ? t('{h}h {m}m', { h, m }) : t('{m}m', { m })
}

export function ago(when) {
  if (!when) return t('never')
  const s = Math.max(0, (Date.now() - new Date(when)) / 1000)
  return s < 60 ? t('{n}s ago', { n: Math.floor(s) }) : t('{d} ago', { d: duration(s) })
}

export const datetime = (v) => (v ? new Date(v).toLocaleString(undefined, { hour12: false }) : '-')

export function memPct(r) {
  return r?.mem_total ? (100 * (r.mem_total - r.mem_available)) / r.mem_total : null
}

export function maxDiskPct(slow) {
  const ds = (slow?.disks || []).filter((d) => d.total)
  return ds.length ? Math.max(...ds.map((d) => (100 * d.used) / d.total)) : null
}

export function defaultNet(r) {
  return r?.net?.find((n) => n.name === r.default_iface) || null
}

// Arco status colors for a percentage.
export const level = (p) => (p == null ? 'normal' : p >= 90 ? 'danger' : p >= 75 ? 'warning' : 'normal')

// Mirrors proto.NewerVersion: true if a > b as MAJOR.MINOR.PATCH (suffixes ignored).
export function newerVersion(a, b) {
  const parse = (v) => (v || '').split('-')[0].split('.').map(Number)
  const pa = parse(a)
  const pb = parse(b)
  if (pa.length !== 3 || pb.length !== 3 || [...pa, ...pb].some(isNaN)) return false
  for (let i = 0; i < 3; i++) if (pa[i] !== pb[i]) return pa[i] > pb[i]
  return false
}
