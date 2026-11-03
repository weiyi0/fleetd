// Fails if a t('...') string in src/ has no entry in src/zh.js, or zh.js has entries nothing uses.
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'
import zh from './src/zh.js'

const files = (dir) =>
  readdirSync(dir).flatMap((f) => {
    const p = join(dir, f)
    return statSync(p).isDirectory() ? files(p) : /\.(vue|js)$/.test(f) && f !== 'zh.js' ? [p] : []
  })

const used = new Set()
// t('...') or t("...") with the matching quote; keys are plain strings without escapes.
const re = /\bt\(\s*(?:'([^'\\]*)'|"([^"\\]*)")/g
// tn('one', 'other', ...) uses two keys.
const reN = /\btn\(\s*'([^'\\]*)'\s*,\s*'([^'\\]*)'/g
for (const f of files('src')) {
  const src = readFileSync(f, 'utf8')
  for (const m of src.matchAll(re)) used.add(m[1] ?? m[2])
  for (const m of src.matchAll(reN)) used.add(m[1]).add(m[2])
}
// Nav labels are translated via t(n.label).
for (const label of ['Machines', 'Commands', 'Alerts', 'Settings']) used.add(label)

const missing = [...used].filter((k) => !(k in zh))
const unused = Object.keys(zh).filter((k) => !used.has(k))
if (missing.length) console.log('missing in zh.js:\n  ' + missing.join('\n  '))
if (unused.length) console.log('unused in zh.js:\n  ' + unused.join('\n  '))
if (missing.length || unused.length) process.exit(1)
console.log(`i18n ok: ${used.size} strings`)
