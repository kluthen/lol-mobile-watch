import { createApp } from 'vue'
import App from './App.vue'
import { loadConfig } from './config.js'
import './style.css'

loadConfig().finally(() => createApp(App).mount('#app'))
