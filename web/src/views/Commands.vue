<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Message, Modal } from '@arco-design/web-vue'
import { api } from '../api.js'
import { newCommand, sign } from '../signer.js'
import { datetime } from '../format.js'
import { t, tn } from '../i18n.js'

const route = useRoute()
const machines = ref([])
const selected = ref(route.query.machine ? [Number(route.query.machine)] : [])
const script = ref('')
const timeout = ref(60)
const running = ref(false)
const current = ref(null) // command id being shown
const results = ref([])
const history = ref([])

const approved = computed(() => machines.value.filter((m) => m.approved))

async function loadHistory() {
  const rows = await api('GET', '/api/commands')
  const byId = new Map()
  for (const r of rows) {
    const g = byId.get(r.id) || { ...r, targets: [] }
    g.targets.push(r)
    byId.set(r.id, g)
  }
  history.value = [...byId.values()]
}

onMounted(async () => {
  machines.value = await api('GET', '/api/machines')
  loadHistory()
})

let timer
onUnmounted(() => clearTimeout(timer))

async function show(id) {
  clearTimeout(timer)
  current.value = id
  results.value = await api('GET', `/api/commands/${id}`)
  if (results.value.some((r) => !r.finished_at)) timer = setTimeout(() => show(id), 1000)
  else loadHistory()
}

function submit() {
  const targets = approved.value.filter((m) => selected.value.includes(m.id))
  if (!targets.length || !script.value.trim()) {
    Message.warning(t('Choose machines and enter a command'))
    return
  }
  Modal.confirm({
    title: tn('Run as root on {n} machine?', 'Run as root on {n} machines?', { n: targets.length }),
    content: `${targets.map((m) => m.name).join(', ')}\n\n${script.value}`,
    modalStyle: { whiteSpace: 'pre-wrap' },
    onOk: async () => {
      running.value = true
      try {
        const cmd = newCommand('exec', targets.map((m) => m.fingerprint), {
          argv: ['sh', '-c', script.value],
          timeout: timeout.value,
        })
        const r = await api('POST', '/api/exec', await sign(cmd))
        show(r.id)
      } catch (e) {
        Message.error(e.message)
      } finally {
        running.value = false
      }
    },
  })
}

const status = (r) =>
  !r.finished_at
    ? { color: 'arcoblue', text: t('Running') }
    : r.error
      ? { color: 'red', text: r.error }
      : r.exit_code === 0
        ? { color: 'green', text: t('Exit code {code}', { code: 0 }) }
        : { color: 'orangered', text: t('Exit code {code}', { code: r.exit_code }) }
const groupStatus = (g) => {
  if (g.targets.some((r) => !r.finished_at)) return { color: 'arcoblue', text: t('Running') }
  const bad = g.targets.filter((r) => r.error || r.exit_code !== 0).length
  return bad ? { color: 'red', text: t('{n} failed', { n: bad }) } : { color: 'green', text: t('All succeeded') }
}
</script>

<template>
  <a-space direction="vertical" fill size="large">
    <header class="page-head">
      <div>
        <h1>{{ t('Commands') }}</h1>
        <p>{{ t("Run commands as root on one or more machines. Every command is signed with this browser's key, and each machine checks the signature before running it.") }}</p>
      </div>
    </header>
    <a-card :title="t('Run a command')">
      <a-form layout="vertical">
        <a-form-item :label="t('Machines')">
          <a-select v-model="selected" multiple allow-search :placeholder="t('Choose one or more')" :max-tag-count="6">
            <a-option v-for="m in approved" :key="m.id" :value="m.id" :disabled="!m.online">
              {{ m.name }}{{ m.online ? '' : ` (${t('offline')})` }}
            </a-option>
          </a-select>
        </a-form-item>
        <a-form-item :label="t('Command (run with sh -c as root)')">
          <a-textarea v-model="script" :auto-size="{ minRows: 3, maxRows: 12 }" class="mono" :placeholder="t('For example: systemctl status nginx --no-pager')" />
        </a-form-item>
        <a-form-item :label="t('Timeout (seconds)')">
          <a-input-number v-model="timeout" :min="1" :max="3600" style="width: 160px" />
        </a-form-item>
        <a-button type="primary" :loading="running" @click="submit">{{ t('Sign and run') }}</a-button>
      </a-form>
    </a-card>

    <a-card v-if="current" :title="t('Results')">
      <a-space direction="vertical" fill>
        <div v-for="r in results" :key="r.machine_id">
          <a-space>
            <b>{{ r.machine }}</b>
            <a-tag :color="status(r).color" size="small">{{ status(r).text }}</a-tag>
            <span v-if="r.truncated" class="muted">{{ t('Output over 1 MB was cut off') }}</span>
          </a-space>
          <pre class="mono output">{{ r.output || (r.finished_at ? t('(no output)') : '…') }}</pre>
        </div>
      </a-space>
    </a-card>

    <a-card :title="t('History (audit log)')">
      <a-table :data="history" row-key="id" :pagination="{ pageSize: 20 }" :scroll="{ x: 1000 }">
        <template #columns>
          <a-table-column :title="t('Time')" :width="180"><template #cell="{ record }">{{ datetime(record.started_at) }}</template></a-table-column>
          <a-table-column :title="t('Type')" :width="100">
            <template #cell="{ record }">{{ record.kind === 'shell' ? t('Terminal') : t('Command') }}</template>
          </a-table-column>
          <a-table-column :title="t('Content')" :width="280" ellipsis tooltip><template #cell="{ record }"><span class="mono">{{ record.summary }}</span></template></a-table-column>
          <a-table-column :title="t('Machines')" :width="200" ellipsis tooltip><template #cell="{ record }">{{ record.targets.map((x) => x.machine).join(', ') }}</template></a-table-column>
          <a-table-column :title="t('Signing key')" :width="190"><template #cell="{ record }"><span class="mono">{{ record.signer }}</span></template></a-table-column>
          <a-table-column :title="t('Result')" :width="140">
            <template #cell="{ record }">
              <a-tag v-if="record.kind === 'shell'" size="small">{{ record.finished_at ? t('Closed') : t('In use') }}</a-tag>
              <a-link v-else @click="show(record.id)"><a-tag :color="groupStatus(record).color" size="small">{{ groupStatus(record).text }}</a-tag></a-link>
            </template>
          </a-table-column>
        </template>
      </a-table>
    </a-card>
  </a-space>
</template>

<style scoped>
.output { background: var(--color-fill-2); padding: 10px; border-radius: 4px; max-height: 420px; overflow: auto; white-space: pre-wrap; word-break: break-all; margin: 6px 0 0; }
</style>
