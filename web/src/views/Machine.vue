<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Message, Modal } from '@arco-design/web-vue'
import { api } from '../api.js'
import LineChart from '../components/LineChart.vue'
import Meter from '../components/Meter.vue'
import { ago, bytes, datetime, duration, memPct, newerVersion, pct, rate } from '../format.js'
import { t } from '../i18n.js'

const route = useRoute()
const router = useRouter()
const id = computed(() => route.params.id)
const m = ref(null)
const points = ref([])
const hours = ref(6)
const alerts = ref([])

const r = computed(() => m.value?.report)
const slow = computed(() => m.value?.slow)
const info = computed(() => m.value?.info || {})

async function load() {
  try {
    const [machine, metrics, active] = await Promise.all([
      api('GET', `/api/machines/${id.value}`),
      api('GET', `/api/machines/${id.value}/metrics?hours=${hours.value}`),
      api('GET', '/api/alerts?active=1'),
    ])
    m.value = machine
    points.value = metrics
    alerts.value = active.filter((a) => a.machine_id === machine.id)
  } catch (e) {
    if (e.status === 404) router.replace('/')
    else if (e.status !== 401) Message.error(e.message)
  }
}

let timer
onMounted(() => {
  load()
  timer = setInterval(load, 10000)
})
onUnmounted(() => clearInterval(timer))
watch([id, hours], load)

const editing = ref(false)
const newName = ref('')
function startEdit() {
  newName.value = m.value.name
  editing.value = true
}
async function rename() {
  try {
    await api('PATCH', `/api/machines/${id.value}`, { name: newName.value })
    editing.value = false
    load()
  } catch (e) {
    Message.error(e.message)
  }
}

function remove() {
  Modal.confirm({
    title: t('Delete {name}?', { name: m.value.name }),
    content: t('Its history is deleted too. If the agent on this machine is still running, it shows up again under "Waiting for approval"; to remove it for good, uninstall the agent first or reject it there.'),
    okButtonProps: { status: 'danger' },
    onOk: async () => {
      await api('DELETE', `/api/machines/${id.value}`)
      Message.success(t('Deleted'))
      router.replace('/')
    },
  })
}

const releases = ref([])
const releaseId = ref(null)
onMounted(async () => (releases.value = await api('GET', '/api/releases')))
const candidates = computed(() =>
  releases.value.filter((rel) => rel.arch === info.value.arch && newerVersion(rel.version, info.value.agent_version)),
)
async function update() {
  try {
    await api('POST', `/api/machines/${id.value}/update`, { release_id: releaseId.value })
    Message.success(t('Sent. The agent downloads and verifies the release, then restarts. The result appears under Alerts → History.'))
  } catch (e) {
    Message.error(e.message)
  }
}

const diskRows = computed(() =>
  (slow.value?.disks || []).map((d) => ({
    ...d,
    pct: d.total ? (100 * d.used) / d.total : 0,
    ipct: d.inodes ? (100 * d.inodes_used) / d.inodes : 0,
  })),
)
const handshake = (s) => (s ? ago(s * 1000) : t('never'))
const containerColor = (c) =>
  c.status.includes('(unhealthy)') || c.state === 'restarting' ? 'red' : c.state === 'running' ? 'green' : 'gray'

// Series names are computed so switching language updates the charts.
const cpuMem = computed(() => [
  { key: 'CPU', name: 'CPU', color: 'rgb(var(--arcoblue-6))' },
  { key: 'Mem', name: t('Memory'), color: 'rgb(var(--orange-6))' },
])
const load1 = computed(() => [{ key: 'Load', name: t('1 min'), color: 'rgb(var(--purple-6))' }])
const net = computed(() => [
  { key: 'Rx', name: t('Down'), color: 'rgb(var(--green-6))' },
  { key: 'Tx', name: t('Up'), color: 'rgb(var(--arcoblue-6))' },
])
const fixed2 = (v) => v.toFixed(2)
</script>

<template>
  <a-space v-if="m" direction="vertical" fill size="large">
    <router-link to="/" class="back"><icon-left /> {{ t('All machines') }}</router-link>
    <a-card>
      <template #title>
        <a-space>
          <a-badge :status="m.online ? 'success' : 'danger'" />
          <template v-if="!editing">
            {{ m.name }}
            <a-button size="mini" type="text" :aria-label="t('Rename')" @click="startEdit"><icon-edit /></a-button>
          </template>
          <template v-else>
            <a-input v-model="newName" size="small" style="width: 200px" @press-enter="rename" />
            <a-button size="small" type="primary" @click="rename">{{ t('Save') }}</a-button>
            <a-button size="small" @click="editing = false">{{ t('Cancel') }}</a-button>
          </template>
        </a-space>
      </template>
      <template #extra>
        <a-space wrap>
          <template v-if="m.online && candidates.length">
            <a-select v-model="releaseId" size="small" :placeholder="t('New version')" style="width: 140px">
              <a-option v-for="rel in candidates" :key="rel.id" :value="rel.id">{{ rel.version }}</a-option>
            </a-select>
            <a-button size="small" type="primary" :disabled="!releaseId" @click="update">{{ t('Update agent') }}</a-button>
          </template>
          <a-button size="small" :disabled="!m.online" @click="router.push(`/machines/${m.id}/terminal`)"><icon-code-square /> {{ t('Terminal') }}</a-button>
          <a-button size="small" @click="router.push({ path: '/commands', query: { machine: m.id } })"><icon-thunderbolt /> {{ t('Run a command') }}</a-button>
          <a-button status="danger" size="small" @click="remove">{{ t('Delete machine') }}</a-button>
        </a-space>
      </template>
      <a-descriptions :column="{ xs: 1, md: 3 }">
        <a-descriptions-item :label="t('OS')">{{ info.os || '-' }}</a-descriptions-item>
        <a-descriptions-item :label="t('Kernel')">{{ info.kernel || '-' }}</a-descriptions-item>
        <a-descriptions-item label="CPU">{{ info.cpu_model || '-' }} × {{ info.cores || '-' }}</a-descriptions-item>
        <a-descriptions-item :label="t('Memory')">{{ t('{total} ({used} used)', { total: bytes(r?.mem_total), used: pct(memPct(r)) }) }}</a-descriptions-item>
        <a-descriptions-item label="Swap">{{ r?.swap_total ? `${bytes(r.swap_total - r.swap_free)} / ${bytes(r.swap_total)}` : t('none') }}</a-descriptions-item>
        <a-descriptions-item :label="t('Load')">{{ r?.load?.map(fixed2).join(' / ') || '-' }}</a-descriptions-item>
        <a-descriptions-item :label="t('Uptime')">{{ duration(r?.uptime) }}</a-descriptions-item>
        <a-descriptions-item :label="t('Processes / TCP connections')">{{ r?.procs ?? '-' }} / {{ r?.tcp_conns ?? '-' }}</a-descriptions-item>
        <a-descriptions-item :label="t('Connected from')">{{ m.remote_ip || '-' }}</a-descriptions-item>
        <a-descriptions-item :label="t('Last report')">{{ ago(m.last_seen) }}</a-descriptions-item>
        <a-descriptions-item :label="t('Agent version')">{{ info.agent_version || '-' }}</a-descriptions-item>
        <a-descriptions-item :label="t('Fingerprint')"><span class="mono">{{ m.fingerprint }}</span></a-descriptions-item>
      </a-descriptions>
    </a-card>

    <a-alert v-for="a in alerts" :key="a.id" type="warning">{{ t('{msg} (since {ago})', { msg: a.message, ago: ago(a.started_at) }) }}</a-alert>

    <a-card :title="t('History')">
      <template #extra>
        <a-radio-group v-model="hours" type="button" size="small">
          <a-radio :value="1">{{ t('1 hour') }}</a-radio>
          <a-radio :value="6">{{ t('6 hours') }}</a-radio>
          <a-radio :value="24">{{ t('24 hours') }}</a-radio>
          <a-radio :value="168">{{ t('7 days') }}</a-radio>
        </a-radio-group>
      </template>
      <LineChart :title="t('CPU / memory')" :points="points" :max="100" :format="pct" :series="cpuMem" />
      <LineChart :title="t('Load')" :points="points" :format="fixed2" :series="load1" />
      <LineChart :title="t('Network ({iface})', { iface: r?.default_iface || t('default interface') })" :points="points" :format="rate" :series="net" />
    </a-card>

    <a-card :title="t('Disks')">
      <a-table :data="diskRows" :pagination="false" row-key="mount" size="small" :scroll="{ x: 700 }">
        <template #columns>
          <a-table-column :title="t('Mount point')" data-index="mount" />
          <a-table-column :title="t('Device')" data-index="device" />
          <a-table-column :title="t('File system')" data-index="fstype" />
          <a-table-column :title="t('Used / total')">
            <template #cell="{ record }">{{ bytes(record.used) }} / {{ bytes(record.total) }}</template>
          </a-table-column>
          <a-table-column :title="t('Usage')" :width="180">
            <template #cell="{ record }"><Meter :value="record.pct" /></template>
          </a-table-column>
          <a-table-column title="inode">
            <template #cell="{ record }">{{ pct(record.ipct) }}</template>
          </a-table-column>
        </template>
      </a-table>
    </a-card>

    <a-card :title="t('Network interfaces')">
      <a-table :data="r?.net || []" :pagination="false" row-key="name" size="small" :scroll="{ x: 700 }">
        <template #columns>
          <a-table-column :title="t('Name')">
            <template #cell="{ record }">
              {{ record.name }} <a-tag v-if="record.name === r.default_iface" size="small">{{ t('default route') }}</a-tag>
            </template>
          </a-table-column>
          <a-table-column :title="t('Down')"><template #cell="{ record }">{{ rate(record.rx_rate) }}</template></a-table-column>
          <a-table-column :title="t('Up')"><template #cell="{ record }">{{ rate(record.tx_rate) }}</template></a-table-column>
          <a-table-column :title="t('Received')"><template #cell="{ record }">{{ bytes(record.rx_bytes) }}</template></a-table-column>
          <a-table-column :title="t('Sent')"><template #cell="{ record }">{{ bytes(record.tx_bytes) }}</template></a-table-column>
        </template>
      </a-table>
    </a-card>

    <a-row :gutter="[16, 16]">
      <a-col :xs="24" :lg="12">
        <a-card :title="t('Failed systemd units')">
          <span v-if="slow?.failed_units == null" class="muted">{{ t('No systemd on this machine') }}</span>
          <span v-else-if="!slow.failed_units.length" class="muted">{{ t('No failed units') }}</span>
          <a-space v-else wrap><a-tag v-for="u in slow.failed_units" :key="u" color="red">{{ u }}</a-tag></a-space>
        </a-card>
      </a-col>
      <a-col :xs="24" :lg="12">
        <a-card :title="t('Docker containers')">
          <span v-if="slow?.containers == null" class="muted">{{ t('No Docker on this machine') }}</span>
          <a-table v-else :data="slow.containers" :pagination="false" row-key="name" size="small">
            <template #columns>
              <a-table-column :title="t('Name')" data-index="name" />
              <a-table-column :title="t('Status')">
                <template #cell="{ record }"><a-tag :color="containerColor(record)" size="small">{{ record.status }}</a-tag></template>
              </a-table-column>
            </template>
          </a-table>
        </a-card>
      </a-col>
    </a-row>

    <a-card v-if="slow?.wireguard" title="WireGuard">
      <a-table :data="slow.wireguard" :pagination="false" row-key="public_key" size="small" :scroll="{ x: 700 }">
        <template #columns>
          <a-table-column :title="t('Interface')" data-index="iface" />
          <a-table-column :title="t('Peer public key')">
            <template #cell="{ record }"><span class="mono">{{ record.public_key.slice(0, 12) }}…</span></template>
          </a-table-column>
          <a-table-column title="Endpoint"><template #cell="{ record }">{{ record.endpoint || '-' }}</template></a-table-column>
          <a-table-column :title="t('Last handshake')"><template #cell="{ record }">{{ handshake(record.last_handshake) }}</template></a-table-column>
          <a-table-column :title="t('Received / sent')">
            <template #cell="{ record }">{{ bytes(record.rx_bytes) }} / {{ bytes(record.tx_bytes) }}</template>
          </a-table-column>
        </template>
      </a-table>
    </a-card>
    <div class="muted">{{ t('Registered {when}', { when: datetime(m.created_at) }) }}</div>
  </a-space>
  <a-spin v-else style="display: block; margin: 80px auto" />
</template>

<style scoped>
.back { display: inline-flex; align-items: center; gap: 4px; color: var(--color-text-3); text-decoration: none; }
.back:hover { color: var(--color-text-1); }
</style>
