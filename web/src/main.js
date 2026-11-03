import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ArcoVue, { Modal } from '@arco-design/web-vue'
import ArcoVueIcon from '@arco-design/web-vue/es/icon'
import '@arco-design/web-vue/dist/arco.css'
import './theme.css'
import App from './App.vue'
import router from './router.js'
import { t } from './i18n.js'

// Modal.confirm renders outside <a-config-provider>, so it would not follow the UI language on its own.
const confirm = Modal.confirm
Modal.confirm = (opts) => confirm({ okText: t('OK'), cancelText: t('Cancel'), ...opts })

const app = createApp(App).use(createPinia()).use(router).use(ArcoVue).use(ArcoVueIcon)
app.config.globalProperties.t = t
app.mount('#app')
