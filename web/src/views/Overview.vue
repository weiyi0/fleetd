<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Message, Modal } from '@arco-design/web-vue'
import { api } from '../api.js'
import { ago, defaultNet, maxDiskPct, memPct, rate } from '../format.js'
import Meter from '../components/Meter.vue'
import { t, tn } from '../i18n.js'

const machines = ref([])
const loading = ref(true)
const pending = computed(() => machines.value.filter((m) => !m.approved))
const approved = computed(() => machines.value.filter((m) => m.approved))
const onlineCount = computed(() => approved.value.filter((m) => m.online).length)
const alertCount = computed(() => approved.value.reduce((n, m) => n + m.alerts, 0))
const summary = computed(() => {
  const n = approved.value.length
  if (!n) return t('No machines yet')
  const off = n - onlineCount.value
  const parts = [tn('{n} machine', '{n} machines', { n }), off ? t('{n} offline', { n: off }) : t('all online')]
  if (alertCount.value) parts.push(tn('{n} alert', '{n} alerts', { n: alertCount.value }))
  if (pending.value.length) parts.push(t('{n} waiting for approval', { n: pending.value.length }))
  return parts.join(t(', '))
})
const state = (m) => (!m.online ? 'bad' : m.alerts ? 'warn' : 'ok')
const note = (m) =>
  !m.online ? t('Offline, last seen {ago}', { ago: ago(m.last_seen) })
    : m.alerts ? tn('{n} alert', '{n} alerts', { n: m.alerts })
      : `CPU ${(m.report?.cpu ?? 0).toFixed(0)}%`

async function load() {
  try {
    machines.value = await api('GET', '/api/machines')
  } catch (e) {
    if (e.status !== 401) Message.error(e.message)
  } finally {
    loading.value = false
  }
}

let timer
onMounted(() => {
  load()
  timer = setInterval(load, 10000)
})
onUnmounted(() => clearInterval(timer))

function approve(m) {
  Modal.confirm({
    title: t('Approve {name}?', { name: m.name }),
    content: t('Make sure the installer on this machine printed the fingerprint {fp}.', { fp: m.fingerprint }),
    onOk: async () => {
      await api('POST', `/api/machines/${m.id}/approve`)
      Message.success(t('Approved'))
      load()
    },
  })
}

function reject(m) {
  Modal.confirm({
    title: t('Reject {name}?', { name: m.name }),
    content: t('From {ip}, fingerprint {fp}. Its connections will be refused from now on; you can undo this under Settings → Rejected machines.', { ip: m.remote_ip || t('unknown IP'), fp: m.fingerprint }),
    okButtonProps: { status: 'danger' },
    onOk: async () => {
      await api('POST', `/api/machines/${m.id}/reject`)
      Message.success(t('Rejected'))
      load()
    },
  })
}

</script>

<template>
  <div>
    <header class="page-head">
      <div>
        <h1>{{ t('Machines') }}</h1>
        <p>{{ summary }}</p>
      </div>
      <router-link to="/settings"><a-button><icon-plus /> {{ t('Add a machine') }}</a-button></router-link>
    </header>

    <!-- One tile per machine: the whole fleet's state at a glance. -->
    <section v-if="approved.length" class="fleet" :aria-label="t('Machine status')">
      <router-link v-for="m in approved" :key="m.id" :to="`/machines/${m.id}`" class="tile" :class="state(m)">
        <span class="dot" />
        <span class="tile-name">{{ m.name }}</span>
        <span class="tile-note">{{ note(m) }}</span>
      </router-link>
    </section>

    <section v-if="pending.length" class="panel panel-gap pending">
      <div class="panel-head"><h2>{{ t('Waiting for approval') }}</h2><span class="muted">{{ t('Approve only if the fingerprint matches what the installer printed') }}</span></div>
      <a-table :data="pending" :pagination="false" row-key="id">
        <template #columns>
          <a-table-column :title="t('Hostname')" data-index="name" />
          <a-table-column :title="t('Fingerprint')"><template #cell="{ record }"><span class="mono">{{ record.fingerprint }}</span></template></a-table-column>
          <a-table-column :title="t('Source IP')" data-index="remote_ip" />
          <a-table-column :title="t('Registered')"><template #cell="{ record }">{{ ago(record.created_at) }}</template></a-table-column>
          <a-table-column :title="t('Actions')" :width="180">
            <template #cell="{ record }">
              <a-space>
                <a-button type="primary" size="small" @click="approve(record)">{{ t('Approve') }}</a-button>
                <a-button status="danger" size="small" @click="reject(record)">{{ t('Reject') }}</a-button>
              </a-space>
            </template>
          </a-table-column>
        </template>
      </a-table>
    </section>

    <section class="panel panel-gap">
      <div class="panel-head"><h2>{{ t('All machines') }}</h2></div>
      <a-table :data="approved" :loading="loading" :pagination="false" row-key="id" :scroll="{ x: 1000 }">
        <template #columns>
          <a-table-column :title="t('Name')" :width="180">
            <template #cell="{ record }">
              <a-space>
                <span class="dot" :class="state(record)" />
                <router-link :to="`/machines/${record.id}`">{{ record.name }}</router-link>
              </a-space>
            </template>
          </a-table-column>
          <a-table-column title="CPU" :width="150">
            <template #cell="{ record }">
              <Meter :value="record.report?.cpu" />
            </template>
          </a-table-column>
          <a-table-column :title="t('Memory')" :width="150">
            <template #cell="{ record }">
              <Meter :value="memPct(record.report) ?? undefined" />
            </template>
          </a-table-column>
          <a-table-column :title="t('Disk (fullest)')" :width="150">
            <template #cell="{ record }">
              <Meter :value="maxDiskPct(record.slow) ?? undefined" />
            </template>
          </a-table-column>
          <a-table-column :title="t('Load')" :width="80">
            <template #cell="{ record }">{{ record.report?.load?.[0]?.toFixed(2) ?? '-' }}</template>
          </a-table-column>
          <a-table-column :title="t('Down / up')" :width="190">
            <template #cell="{ record }">{{ rate(defaultNet(record.report)?.rx_rate) }} / {{ rate(defaultNet(record.report)?.tx_rate) }}</template>
          </a-table-column>
          <a-table-column :title="t('Alerts')" :width="80">
            <template #cell="{ record }">
              <a-tag v-if="record.alerts" color="orangered">{{ record.alerts }}</a-tag>
              <span v-else class="muted">0</span>
            </template>
          </a-table-column>
          <a-table-column :title="t('Version')" :width="90">
            <template #cell="{ record }">{{ record.info?.agent_version || '-' }}</template>
          </a-table-column>
          <a-table-column :title="t('Last report')">
            <template #cell="{ record }"><span :class="{ muted: record.online }">{{ ago(record.last_seen) }}</span></template>
          </a-table-column>
        </template>
        <template #empty>
          <a-empty :description="t('No machines yet. Copy the install command from Settings → Add a machine and run it on the machine you want to manage.')" />
        </template>
      </a-table>
    </section>
  </div>
</template>

<style scoped>
.fleet { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 8px; }
.tile {
  display: grid; grid-template-columns: auto 1fr; column-gap: 8px; align-items: center;
  padding: 10px 12px; background: #fff; border: 1px solid var(--color-border-2); border-radius: var(--radius);
  color: var(--color-text-1); text-decoration: none; transition: border-color 150ms;
}
.tile:hover { border-color: rgb(var(--primary-4)); }
.tile.bad { border-color: rgba(185, 28, 28, 0.35); background: #fef7f7; }
.tile.warn { border-color: rgba(180, 83, 9, 0.35); background: #fffaf3; }
.tile-name { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tile-note { grid-column: 2; font-size: 12px; color: var(--color-text-3); font-variant-numeric: tabular-nums; }
.tile.bad .tile-note { color: var(--bad); }
.tile.warn .tile-note { color: var(--warn); }
.dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--ok); flex: none; }
.dot.warn { background: var(--warn); }
.dot.bad { background: var(--bad); }
.pending { border-color: rgba(180, 83, 9, 0.35); }
</style>

<style scoped>
.panel :deep(.arco-table-cell) { white-space: nowrap; }
.panel :deep(.arco-table-td a) { text-decoration: none; font-weight: 500; }
.tile.warn .dot { background: var(--warn); }
.tile.bad .dot { background: var(--bad); }
</style>
