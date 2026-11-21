<script setup lang="ts">
definePageMeta({ middleware: 'auth' })

const { user, logout } = useAuth()

// 必须在 await 之前调用：setup 里 await 之后 Vue 会恢复组件实例上下文，
// 但把取数放在最前面永远不会有意外。
const { month, loading, loadError, navigate, goToday, addEvent, deleteEvent } = await useCalendar()

// 主页的订阅卡片：只要最新 10 条，失败时卡片内降级，不影响整页
const { items: latestItems, loading: latestLoading, loadError: latestError } = await useRssLatest()

// 主页是模块网格；日历之外的能力先占位，接入时替换成真正的组件
const placeholders = [
  { id: 'notes', title: '笔记' },
  { id: 'tasks', title: '待办' },
] as const

async function signOut(): Promise<void> {
  await logout()
  await navigateTo('/login')
}
</script>

<template>
  <div class="page">
    <header class="top">
      <div>
        <h1>Mars</h1>
        <p class="subtle">{{ user?.email ?? '未登录' }}</p>
      </div>
      <button type="button" class="logout" @click="signOut">登出</button>
    </header>

    <main class="modules">
      <MarsCalendar
        class="wide"
        :month="month"
        :loading="loading"
        :error="loadError"
        :navigate="navigate"
        :go-today="goToday"
        :add-event="addEvent"
        :delete-event="deleteEvent"
      />

      <MarsRssLatest :items="latestItems" :loading="latestLoading" :error="latestError" />

      <section v-for="item in placeholders" :key="item.id" class="placeholder">
        <h2>{{ item.title }}</h2>
        <p>占位：下一个能力挂在这里</p>
      </section>
    </main>
  </div>
</template>

<style scoped>
.page {
  min-height: 100dvh;
  padding: 28px 4vw 48px;
  background: #0f1115;
  color: #e6e8ee;
  font-family: ui-sans-serif, system-ui, -apple-system, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
}
.top {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 20px;
  flex-wrap: wrap;
}
h1 { margin: 0; font-size: 22px; }
.subtle { margin: 4px 0 0; color: #8b93a7; font-size: 13px; }
.logout {
  padding: 8px 14px;
  font: inherit;
  font-size: 13px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: transparent;
  color: inherit;
  cursor: pointer;
}
.logout:hover { border-color: #4c7dff; }

.modules {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(340px, 1fr));
  gap: 16px;
  align-items: start;
}
.wide { grid-column: 1 / -1; }

.placeholder {
  padding: 20px;
  border: 1px dashed #2d3341;
  border-radius: 14px;
  background: #12151c;
}
.placeholder h2 { margin: 0 0 6px; font-size: 16px; }
.placeholder p { margin: 0; color: #8b93a7; font-size: 12px; }
</style>
