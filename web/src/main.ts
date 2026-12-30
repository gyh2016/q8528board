import { createApp } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import App from './App.vue'
import { APP_ROUTES } from './modules/registry'
import './style.css'

const router = createRouter({
  history: createWebHistory(),
  routes: APP_ROUTES,
})

createApp(App).use(router).mount('#app')
