<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { api } from '../api.js'
import { useAuth } from '../auth.js'
import { newCommand, sign } from '../signer.js'
import { t } from '../i18n.js'

const route = useRoute()
const auth = useAuth()
const el = ref(null)
const machine = ref(null)
const state = ref(t('Connecting…'))
let term, fit, ws, signed

function onResize() {
  fit.fit()
  if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ rows: term.rows, cols: term.cols }))
}

onMounted(async () => {
  term = new Terminal({ cursorBlink: true, fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 14, scrollback: 5000 })
  fit = new FitAddon()
  term.loadAddon(fit)
  term.open(el.value)
  fit.fit()
  window.addEventListener('resize', onResize)

  try {
    machine.value = await api('GET', `/api/machines/${route.params.id}`)
    signed = await sign(newCommand('shell', [machine.value.fingerprint]))
    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    ws = new WebSocket(`${proto}://${location.host}/api/machines/${machine.value.id}/shell?csrf=${encodeURIComponent(auth.csrf)}`)
  } catch (e) {
    state.value = e.message
    return
  }
  ws.binaryType = 'arraybuffer'
  const enc = new TextEncoder()
  ws.onopen = () => {
    ws.send(JSON.stringify({ signed, rows: term.rows, cols: term.cols }))
    state.value = ''
    term.focus()
  }
  ws.onmessage = (e) => term.write(new Uint8Array(e.data))
  ws.onclose = (e) => {
    state.value = e.reason ? t('Terminal closed: {reason}', { reason: e.reason }) : t('Terminal closed')
    term.write(`\r\n\x1b[31m[${state.value}]\x1b[0m\r\n`)
  }
  term.onData((d) => ws.readyState === WebSocket.OPEN && ws.send(enc.encode(d)))
})

onUnmounted(() => {
  window.removeEventListener('resize', onResize)
  ws?.close()
  term?.dispose()
})
</script>

<template>
  <a-space direction="vertical" fill>
    <a-space>
      <router-link :to="`/machines/${route.params.id}`"><icon-left /> {{ t('Back') }}</router-link>
      <b>{{ machine?.name }}</b>
      <span class="muted">{{ state }}</span>
    </a-space>
    <div ref="el" class="term" />
  </a-space>
</template>

<style scoped>
.term { height: calc(100vh - 160px); background: #000; padding: 6px; border-radius: 4px; box-sizing: border-box; }
</style>
