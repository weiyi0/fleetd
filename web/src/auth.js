import { defineStore } from 'pinia'
import { api } from './api.js'

export const useAuth = defineStore('auth', {
  state: () => ({ username: '', csrf: '' }),
  actions: {
    async load() {
      try {
        Object.assign(this, await api('GET', '/api/me', undefined, { quiet401: true }))
        return true
      } catch {
        return false
      }
    },
    async login(form) {
      Object.assign(this, await api('POST', '/api/login', form))
    },
    async logout() {
      await api('POST', '/api/logout').catch(() => {})
      this.$reset()
    },
  },
})
