<script setup>
import { useRoute, useRouter } from 'vue-router'
import { useAuth } from './auth.js'
import { arcoLocale, locale, setLocale, t } from './i18n.js'

const route = useRoute()
const router = useRouter()
const auth = useAuth()

const nav = [
  { to: '/', label: 'Machines', icon: 'icon-desktop', match: (p) => p === '/' || p.startsWith('/machines') },
  { to: '/commands', label: 'Commands', icon: 'icon-code', match: (p) => p.startsWith('/commands') },
  { to: '/alerts', label: 'Alerts', icon: 'icon-notification', match: (p) => p.startsWith('/alerts') },
  { to: '/settings', label: 'Settings', icon: 'icon-settings', match: (p) => p.startsWith('/settings') },
]

async function logout() {
  await auth.logout()
  router.push('/login')
}
</script>

<template>
  <a-config-provider :locale="arcoLocale">
  <router-view v-if="route.meta.public" />
  <div v-else class="shell">
    <aside class="side">
      <div class="brand">
        <svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true">
          <circle cx="5" cy="11" r="3" fill="rgb(var(--primary-6))" />
          <circle cx="17" cy="5" r="2.5" fill="currentColor" opacity=".55" />
          <circle cx="17" cy="17" r="2.5" fill="currentColor" opacity=".55" />
          <path d="M7.5 10 15 5.8M7.5 12 15 16.2" stroke="currentColor" stroke-width="1.4" opacity=".45" />
        </svg>
        <span>Fleetd</span>
      </div>
      <nav>
        <router-link v-for="n in nav" :key="n.to" :to="n.to" class="nav-item" :class="{ active: n.match(route.path) }">
          <component :is="n.icon" />
          <span>{{ t(n.label) }}</span>
        </router-link>
      </nav>
      <a-radio-group class="lang" type="button" size="mini" :model-value="locale" @change="setLocale">
        <a-radio value="en">EN</a-radio>
        <a-radio value="zh">中文</a-radio>
      </a-radio-group>
      <div class="side-foot">
        <span class="user"><icon-user /> {{ auth.username }}</span>
        <a-button size="mini" type="text" @click="logout">{{ t('Sign out') }}</a-button>
      </div>
    </aside>
    <main class="main">
      <router-view />
    </main>
  </div>
  </a-config-provider>
</template>

<style scoped>
.shell { display: flex; min-height: 100vh; }
.side {
  position: sticky; top: 0; height: 100vh; width: 208px; flex: none; box-sizing: border-box;
  display: flex; flex-direction: column; padding: 16px 12px;
  background: #fff; border-right: 1px solid var(--color-border-2); color: var(--color-text-1);
}
.brand { display: flex; align-items: center; gap: 10px; padding: 4px 8px 20px; font-size: 16px; font-weight: 600; }
nav { display: flex; flex-direction: column; gap: 2px; }
.nav-item {
  display: flex; align-items: center; gap: 10px; padding: 8px 10px; border-radius: 6px;
  color: var(--color-text-2); text-decoration: none; transition: background-color 150ms, color 150ms;
}
.nav-item:hover { background: var(--color-fill-1); color: var(--color-text-1); }
.nav-item.active { background: rgb(var(--primary-1)); color: rgb(var(--primary-7)); font-weight: 500; }
.lang { margin: auto 8px 12px; align-self: flex-start; }
.side-foot { display: flex; align-items: center; justify-content: space-between; padding: 12px 8px 0; border-top: 1px solid var(--color-border-1); }
.user { display: inline-flex; align-items: center; gap: 6px; color: var(--color-text-3); font-size: 13px; }
.main { flex: 1; min-width: 0; padding: 28px 32px 48px; }
.main > :deep(*) { max-width: 1280px; margin-left: auto; margin-right: auto; }

@media (max-width: 768px) {
  .shell { flex-direction: column; }
  .side { position: static; height: auto; width: 100%; flex-direction: row; align-items: center; padding: 8px 12px; border-right: none; border-bottom: 1px solid var(--color-border-2); }
  .brand { padding: 0 12px 0 0; }
  nav { flex-direction: row; overflow-x: auto; }
  .nav-item span { display: none; }
  .lang { margin: 0 8px 0 auto; }
  .side-foot { margin: 0; border: none; padding: 0; }
  .user { display: none; }
  .main { padding: 16px; }
}
</style>
