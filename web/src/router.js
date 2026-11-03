import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from './auth.js'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', component: () => import('./views/Login.vue'), meta: { public: true } },
    { path: '/', component: () => import('./views/Overview.vue') },
    { path: '/machines/:id', component: () => import('./views/Machine.vue') },
    { path: '/machines/:id/terminal', component: () => import('./views/Terminal.vue') },
    { path: '/commands', component: () => import('./views/Commands.vue') },
    { path: '/alerts', component: () => import('./views/Alerts.vue') },
    { path: '/settings', component: () => import('./views/Settings.vue') },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

router.beforeEach(async (to) => {
  if (to.meta.public) return true
  const auth = useAuth()
  if (!auth.username && !(await auth.load())) return { path: '/login', query: { next: to.fullPath } }
  return true
})

export default router
