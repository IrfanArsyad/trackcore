import { createApp } from 'vue'
import { createPinia } from 'pinia'
import '@fontsource-variable/inter'
import './styles/main.css'
import App from './app/App.vue'
import { makeRouter } from './app/router'
import { i18n } from './shared/i18n'
import { registerServiceWorker } from './shared/push/serviceWorker'

const app = createApp(App)
app.use(createPinia())
app.use(i18n)
app.use(makeRouter())
app.mount('#app')
void registerServiceWorker()
