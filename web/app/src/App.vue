<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import api from './api'
import { enforceSingleRole, installSessionSync } from './lib/session'
import UserPortal from './pages/UserPortal.vue'
import AdminPortal from './pages/AdminPortal.vue'

const health = ref('checking')
const currentPath = ref(window.location.pathname)
let removeSessionSync = null

const isAdminRoute = computed(() => currentPath.value === '/admin' || currentPath.value.startsWith('/admin/'))

async function checkHealth() {
  try {
    const { data } = await api.get('/api/v1/health/ready')
    health.value = data.code === 200 ? 'ready' : 'not-ready'
  } catch {
    health.value = 'not-ready'
  }
}

function handlePopState() {
  currentPath.value = window.location.pathname
}

onMounted(() => {
  enforceSingleRole(isAdminRoute.value ? 'admin' : 'user')
  removeSessionSync = installSessionSync()
  window.addEventListener('popstate', handlePopState)
  checkHealth()
})

onBeforeUnmount(() => {
  removeSessionSync?.()
  window.removeEventListener('popstate', handlePopState)
})
</script>

<template>
  <main class="shell">
    <header class="topbar">
      <a class="brand" href="/">
        <span class="brand-mark">FS</span>
        <span>
          <strong>FlashSale</strong>
          <small>High-Concurrency Platform</small>
        </span>
      </a>
      <nav class="topnav" aria-label="主导航">
        <a href="/" :class="{ active: !isAdminRoute }">用户端</a>
        <a href="/admin" :class="{ active: isAdminRoute }">管理后台</a>
      </nav>
      <span class="status" :class="health">API {{ health }}</span>
    </header>

    <AdminPortal v-if="isAdminRoute" />
    <UserPortal v-else />

    <footer class="footer">
      JWT → Redis → Command Outbox → RabbitMQ → MySQL → Event Outbox → Kafka
    </footer>
  </main>
</template>
