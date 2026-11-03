<script setup>
import { computed, onMounted, ref } from 'vue'
import { Message, Modal } from '@arco-design/web-vue'
import { api } from '../api.js'
import { bytes, datetime, newerVersion } from '../format.js'
import { t, tn } from '../i18n.js'
import { createKey, deleteKey, loadKey, publicKey } from '../signer.js'

const serverKey = ref('')
const version = ref('')
const internalURL = ref('')
const blocked = ref([])
const loadBlocked = async () => (blocked.value = await api('GET', '/api/blocked'))

const signerKey = ref('')
const signers = ref([]) // public keys registered on the server, from every browser
// Registered keys are written into trusted_signers by the one-line installer.
async function loadSigner() {
  const pair = await loadKey()
  signerKey.value = pair ? await publicKey(pair) : ''
  signers.value = await api('GET', '/api/signers')
  if (signerKey.value && !signers.value.some((k) => k.public_key === signerKey.value)) {
    await api('POST', '/api/signers', { public_key: signerKey.value, name: browserName() })
    signers.value = await api('GET', '/api/signers')
  }
}
function browserName() {
  const ua = navigator.userAgent
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : 'Browser'
  const os = /Windows/.test(ua) ? 'Windows' : /Mac OS/.test(ua) ? 'macOS' : /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Linux/.test(ua) ? 'Linux' : ''
  return `${browser} ${os} ${new Date().toISOString().slice(0, 10)}`.replace(/\s+/g, ' ')
}
async function newSigner() {
  try {
    await createKey()
    await loadSigner()
  } catch (e) {
    Message.error(e.message)
  }
}
function removeSigner(k) {
  const mine = k.public_key === signerKey.value
  Modal.confirm({
    title: mine ? t("Delete this browser's signing key?") : t('Remove "{name}" from the server?', { name: k.name }),
    content: (mine ? t('The private key is deleted from this browser and cannot be recovered. ') : '') +
      t('Machines installed from now on will not trust it. Machines already installed still do; remove it from their trusted_signers to revoke it.'),
    okButtonProps: { status: 'danger' },
    onOk: async () => {
      await api('DELETE', `/api/signers?public_key=${encodeURIComponent(k.public_key)}`)
      if (mine) {
        await deleteKey()
        signerKey.value = ''
      }
      signers.value = await api('GET', '/api/signers')
    },
  })
}

const releases = ref([])
const uploading = ref(false)
const loadReleases = async () => (releases.value = await api('GET', '/api/releases'))

onMounted(async () => {
  const info = await api('GET', '/api/server-info')
  serverKey.value = info.server_key
  version.value = info.version
  internalURL.value = info.internal_agent_url
  loadReleases()
  loadBlocked()
  loadSigner()
})

async function upload(e) {
  const file = e.target.files[0]
  e.target.value = ''
  if (!file) return
  uploading.value = true
  try {
    const r = await api('POST', '/api/releases', file)
    Message.success(t('Uploaded {version} ({arch})', r))
    loadReleases()
  } catch (err) {
    Message.error(err.message)
  } finally {
    uploading.value = false
  }
}

function removeRelease(rel) {
  Modal.confirm({
    title: t('Delete release {version}?', { version: rel.version }),
    onOk: async () => {
      await api('DELETE', `/api/releases/${rel.id}`)
      loadReleases()
    },
  })
}

// Update every online machine that runs an older version on the same architecture.
async function updateAll(rel) {
  const ms = await api('GET', '/api/machines')
  const targets = ms.filter(
    (m) => m.approved && m.online && m.info?.arch === rel.arch && newerVersion(rel.version, m.info?.agent_version),
  )
  if (!targets.length) {
    Message.info(t('No online machine needs this update'))
    return
  }
  Modal.confirm({
    title: tn('Update {n} machine to {version}?', 'Update {n} machines to {version}?', { n: targets.length, version: rel.version }),
    content: targets.map((m) => `${m.name} (${m.info.agent_version})`).join(', ') + '. ' +
      t('Update a single machine first and check that it comes back before updating the rest.'),
    onOk: async () => {
      const results = await Promise.allSettled(
        targets.map((m) => api('POST', `/api/machines/${m.id}/update`, { release_id: rel.id })),
      )
      const failed = results.filter((r) => r.status === 'rejected').length
      if (failed) Message.warning(t('Updating {ok}, could not reach {failed}', { ok: targets.length - failed, failed }))
      else Message.success(tn('{n} machine is updating. Results appear under Alerts → History.', '{n} machines are updating. Results appear under Alerts → History.', { n: targets.length }))
    },
  })
}

async function unblock(b) {
  await api('DELETE', `/api/blocked?public_key=${encodeURIComponent(b.public_key)}`)
  Message.success(t('Unblocked. The machine shows up under "Waiting for approval" when it connects again.'))
  loadBlocked()
}

const permission = ref('full')
const viaInternal = ref(false)
// One line to paste on the new machine; the server renders install.sh with its own address and keys.
const installArgs = computed(() =>
  [`--permission ${permission.value}`, viaInternal.value && internalURL.value ? `--server ${internalURL.value}` : '']
    .filter(Boolean)
    .join(' '),
)
const curlCmd = computed(() => `curl -fsSL ${location.origin}/install.sh | sh -s -- ${installArgs.value}`)
const wgetCmd = computed(() => `wget -qO- ${location.origin}/install.sh | sh -s -- ${installArgs.value}`)

async function copy(text) {
  await navigator.clipboard.writeText(text)
  Message.success(t('Copied'))
}
</script>

<template>
  <a-space direction="vertical" fill size="large">
    <header class="page-head">
      <div>
        <h1>{{ t('Settings') }}</h1>
        <p>{{ t('Signing keys, adding machines and agent releases.') }}</p>
      </div>
    </header>

    <a-card :title="t('Add a machine')">
      <a-space direction="vertical" fill>
        <div>
          {{ t('Run this command as root on the new machine. It works on systemd distributions (Ubuntu, Debian, CentOS, ...) and on OpenWrt / iStoreOS.') }}
          {{ t('The machine then appears under "Waiting for approval". Approve it only if the fingerprint matches what the installer printed; until then nothing it sends is stored and it receives no commands.') }}
        </div>
        <a-space wrap>
          <span>{{ t('Permission') }}</span>
          <a-radio-group v-model="permission" type="button" size="small">
            <a-radio value="full">{{ t('full: commands and terminal') }}</a-radio>
            <a-radio value="monitor">{{ t('monitor: metrics only') }}</a-radio>
          </a-radio-group>
          <a-checkbox v-if="internalURL" v-model="viaInternal">{{ t('Use private network ({url})', { url: internalURL }) }}</a-checkbox>
        </a-space>
        <div v-if="permission === 'full' && !signers.length" class="muted">
          {{ t('No signing key is registered yet, so new machines would refuse every command. Create one below first.') }}
        </div>
        <pre class="mono code">{{ curlCmd }}</pre>
        <a-space wrap>
          <a-button type="primary" @click="copy(curlCmd)"><icon-copy /> {{ t('Copy command') }}</a-button>
          <a-button @click="copy(wgetCmd)"><icon-copy /> {{ t('Copy wget version (OpenWrt without curl)') }}</a-button>
        </a-space>
        <div class="muted">{{ t('The same command works on any number of machines. On a machine that already has the agent, it only updates the program and keeps the config.') }}</div>
      </a-space>
    </a-card>

    <a-card :title="t('Signing keys')">
      <a-space direction="vertical" fill>
        <div>
          {{ t('Commands and terminals must be signed. The private key stays in the browser that created it and cannot be exported; the server only stores public keys and writes them into new machines when they are installed.') }}
          {{ t('After switching browsers or clearing browser data, create a new key here; machines installed earlier need the new public key added by hand.') }}
        </div>
        <div v-if="!signerKey"><a-button type="primary" @click="newSigner">{{ t('Create a signing key in this browser') }}</a-button></div>
        <a-table :data="signers" :pagination="false" row-key="public_key" size="small">
          <template #columns>
            <a-table-column :title="t('Name')">
              <template #cell="{ record }">
                {{ record.name }} <a-tag v-if="record.public_key === signerKey" color="green" size="small">{{ t('this browser') }}</a-tag>
              </template>
            </a-table-column>
            <a-table-column :title="t('Public key')">
              <template #cell="{ record }">
                <span class="mono">{{ record.public_key }}</span>
                <a-button size="mini" type="text" :aria-label="t('Copy')" @click="copy(record.public_key)"><icon-copy /></a-button>
              </template>
            </a-table-column>
            <a-table-column :title="t('Added')" :width="180"><template #cell="{ record }">{{ datetime(record.created_at) }}</template></a-table-column>
            <a-table-column title="" :width="90">
              <template #cell="{ record }"><a-button size="mini" status="danger" @click="removeSigner(record)">{{ t('Delete') }}</a-button></template>
            </a-table-column>
          </template>
          <template #empty><a-empty :description="t('No signing keys yet')" /></template>
        </a-table>
      </a-space>
    </a-card>

    <a-card :title="t('Agent releases')">
      <a-space direction="vertical" fill>
        <div>
          {{ t('Build and sign agents on your own computer with deploy/build.sh, then upload the resulting bin/fleetd-agent-<version>-<arch>.release here. Agents only install releases signed with your release key and newer than themselves.') }}
        </div>
        <div>
          <a-button type="primary" :loading="uploading" @click="$refs.file.click()"><icon-upload /> {{ t('Upload release') }}</a-button>
          <input ref="file" type="file" accept=".release" style="display: none" @change="upload" />
        </div>
        <a-table :data="releases" :pagination="false" row-key="id" size="small">
          <template #columns>
            <a-table-column :title="t('Version')" data-index="version" />
            <a-table-column :title="t('Architecture')" data-index="arch" />
            <a-table-column :title="t('Size')"><template #cell="{ record }">{{ bytes(record.size) }}</template></a-table-column>
            <a-table-column :title="t('Uploaded')"><template #cell="{ record }">{{ datetime(record.uploaded_at) }}</template></a-table-column>
            <a-table-column :title="t('Actions')" :width="260">
              <template #cell="{ record }">
                <a-space>
                  <a-button size="small" @click="updateAll(record)">{{ t('Update older agents') }}</a-button>
                  <a-button size="small" status="danger" @click="removeRelease(record)">{{ t('Delete') }}</a-button>
                </a-space>
              </template>
            </a-table-column>
          </template>
          <template #empty><a-empty :description="t('No releases uploaded yet')" /></template>
        </a-table>
      </a-space>
    </a-card>

    <a-card v-if="blocked.length" :title="t('Rejected machines')">
      <a-table :data="blocked" :pagination="false" row-key="public_key" size="small">
        <template #columns>
          <a-table-column :title="t('Hostname')" data-index="name" />
          <a-table-column :title="t('Fingerprint')"><template #cell="{ record }"><span class="mono">{{ record.fingerprint }}</span></template></a-table-column>
          <a-table-column :title="t('Source IP')" data-index="remote_ip" />
          <a-table-column :title="t('Rejected')"><template #cell="{ record }">{{ datetime(record.blocked_at) }}</template></a-table-column>
          <a-table-column title="" :width="100">
            <template #cell="{ record }"><a-button size="mini" @click="unblock(record)">{{ t('Unblock') }}</a-button></template>
          </a-table-column>
        </template>
      </a-table>
    </a-card>

    <a-card :title="t('Server')">
      <a-descriptions :column="1">
        <a-descriptions-item :label="t('Version')">{{ version }}</a-descriptions-item>
        <a-descriptions-item :label="t('Server public key')">
          <span class="mono">{{ serverKey }}</span>
          <a-button size="mini" type="text" :aria-label="t('Copy')" @click="copy(serverKey)"><icon-copy /></a-button>
        </a-descriptions-item>
      </a-descriptions>
    </a-card>
  </a-space>
</template>

<style scoped>
.code { background: var(--color-fill-2); padding: 12px; border-radius: 4px; white-space: pre-wrap; word-break: break-all; margin: 0; }
</style>
