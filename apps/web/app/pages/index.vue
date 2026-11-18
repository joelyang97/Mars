<script setup lang="ts">
definePageMeta({ middleware: 'auth' })

const { user, logout } = useAuth()

async function signOut() {
  await logout()
  await navigateTo('/login')
}
</script>

<template>
  <main class="page">
    <h1>Mars</h1>
    <p>已登录：{{ user?.email }}</p>
    <p class="muted">这里是受保护页面的占位。下一个能力直接挂在这个路由组下。</p>
    <button @click="signOut">登出</button>
  </main>
</template>

<style scoped>
.page {
  min-height: 100dvh;
  display: grid;
  align-content: center;
  justify-items: start;
  gap: 10px;
  padding: 0 8vw;
  background: #0f1115;
  color: #e6e8ee;
  font-family: ui-sans-serif, system-ui, -apple-system, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
}
h1 { margin: 0 0 6px; }
.muted { color: #8b93a7; font-size: 14px; }
button {
  margin-top: 12px;
  padding: 8px 14px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: transparent;
  color: inherit;
  cursor: pointer;
}
</style>
