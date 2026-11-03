<script setup>
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { Message } from '@arco-design/web-vue'
import { api } from '../api.js'
import { datetime, duration } from '../format.js'
import { t } from '../i18n.js'

const tab = ref('active')
const rows = ref([])
const loading = ref(false)

async function load() {
  loading.value = true
  try {
    rows.value = await api('GET', tab.value === 'active' ? '/api/alerts?active=1' : '/api/alerts')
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
watch(tab, load)

const lasted = (a) => duration(((a.resolved_at ? new Date(a.resolved_at) : Date.now()) - new Date(a.started_at)) / 1000)
</script>

<template>
  <div>
    <header class="page-head">
      <div>
        <h1>{{ t('Alerts') }}</h1>
        <p>{{ t('Offline machines, resource limits, failed services, unhealthy containers and stale WireGuard handshakes. Alerts close by themselves when the problem goes away.') }}</p>
      </div>
    </header>
    <section class="panel">
      <div class="panel-body">
        <a-tabs v-model:active-key="tab">
          <a-tab-pane key="active" :title="t('Active')" />
          <a-tab-pane key="all" :title="t('History (latest 500)')" />
        </a-tabs>
        <a-table :data="rows" :loading="loading" row-key="id" :pagination="{ pageSize: 50 }" :scroll="{ x: 800 }">
          <template #columns>
            <a-table-column :title="t('Machine')" :width="160">
              <template #cell="{ record }"><router-link :to="`/machines/${record.machine_id}`">{{ record.machine }}</router-link></template>
            </a-table-column>
            <a-table-column :title="t('Message')" data-index="message" />
            <a-table-column :title="t('Started')" :width="180"><template #cell="{ record }">{{ datetime(record.started_at) }}</template></a-table-column>
            <a-table-column :title="t('Status')" :width="180">
              <template #cell="{ record }">
                <a-tag v-if="!record.resolved_at" color="orangered">{{ t('Ongoing for {d}', { d: lasted(record) }) }}</a-tag>
                <a-tag v-else-if="record.resolved_at === record.started_at" color="arcoblue">{{ t('Notice') }}</a-tag>
                <a-tag v-else color="green">{{ t('Resolved after {d}', { d: lasted(record) }) }}</a-tag>
              </template>
            </a-table-column>
          </template>
          <template #empty>
            <a-empty :description="tab === 'active' ? t('No active alerts') : t('No alerts yet')" />
          </template>
        </a-table>
      </div>
    </section>
  </div>
</template>
