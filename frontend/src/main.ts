import { createApp } from 'vue'
import 'vue-sonner/style.css'
import App from './App.vue'
import './style.css'

createApp(App).mount('#app')

if (window.isSecureContext && 'serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/service-worker.js', { updateViaCache: 'none' })
      .catch(error => console.warn('无法注册面板应用，仍可正常使用网页版', error))
  }, { once: true })
}
