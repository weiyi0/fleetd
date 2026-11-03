<script setup>
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Message } from '@arco-design/web-vue'
import { useAuth } from '../auth.js'
import { locale, setLocale, t } from '../i18n.js'

const form = reactive({ username: '', password: '', totp: '' })
const loading = ref(false)
const auth = useAuth()
const route = useRoute()
const router = useRouter()

async function submit() {
  loading.value = true
  try {
    await auth.login(form)
    const next = route.query.next
    router.replace(typeof next === 'string' && next.startsWith('/') && !next.startsWith('//') ? next : '/')
  } catch (e) {
    Message.error(e.message)
    form.totp = ''
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login">
    <div class="box">
      <div class="brand">
        <svg width="28" height="28" viewBox="0 0 22 22" aria-hidden="true">
          <circle cx="5" cy="11" r="3" fill="rgb(var(--primary-6))" />
          <circle cx="17" cy="5" r="2.5" fill="currentColor" opacity=".55" />
          <circle cx="17" cy="17" r="2.5" fill="currentColor" opacity=".55" />
          <path d="M7.5 10 15 5.8M7.5 12 15 16.2" stroke="currentColor" stroke-width="1.4" opacity=".45" />
        </svg>
        <h1>{{ t('Sign in to Fleetd') }}</h1>
      </div>
      <a-form :model="form" layout="vertical" @submit-success="submit">
        <a-form-item field="username" :label="t('Username')" :rules="[{ required: true, message: t('Enter your username') }]">
          <a-input v-model="form.username" autocomplete="username" size="large" />
        </a-form-item>
        <a-form-item field="password" :label="t('Password')" :rules="[{ required: true, message: t('Enter your password') }]">
          <a-input-password v-model="form.password" autocomplete="current-password" size="large" />
        </a-form-item>
        <a-form-item field="totp" :label="t('Two-factor code')" :extra="t('Leave empty if two-factor is not enabled')" :rules="[{ match: /^\d{6}$/, message: t('Enter the 6-digit code') }]">
          <a-input v-model="form.totp" autocomplete="one-time-code" inputmode="numeric" :max-length="6" size="large" />
        </a-form-item>
        <a-button type="primary" html-type="submit" long size="large" :loading="loading">{{ t('Sign in') }}</a-button>
      </a-form>
      <a-radio-group class="lang" type="button" size="mini" :model-value="locale" @change="setLocale">
        <a-radio value="en">EN</a-radio>
        <a-radio value="zh">中文</a-radio>
      </a-radio-group>
    </div>
  </div>
</template>

<style scoped>
.login { min-height: 100vh; display: flex; align-items: center; justify-content: center; padding: 24px; box-sizing: border-box; }
.box { width: 100%; max-width: 360px; }
.brand { display: flex; align-items: center; gap: 12px; margin-bottom: 28px; }
.lang { margin-top: 24px; }
.brand h1 { margin: 0; font-size: 22px; font-weight: 600; }
</style>
