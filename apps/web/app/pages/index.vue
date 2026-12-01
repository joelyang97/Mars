<script setup lang="ts">
definePageMeta({ middleware: 'auth' })

const { user, logout } = useAuth()

// 必须在 await 之前调用：setup 里 await 之后 Vue 会恢复组件实例上下文，
// 但把取数放在最前面永远不会有意外。
const { month, loading, loadError, navigate, goToday, addEvent, deleteEvent } = await useCalendar()

// 主页的订阅卡片：只要最新 10 条，失败时卡片内降级，不影响整页
const { items: latestItems, loading: latestLoading, loadError: latestError } = await useRssLatest()

const signOutError = ref('')

async function signOut(): Promise<void> {
  signOutError.value = ''
  try {
    await logout()
    await navigateTo('/login')
  } catch {
    signOutError.value = '退出失败，请检查网络后重试。'
  }
}
</script>

<template>
  <div class="page">
    <div class="mars-shell">
      <header class="topbar">
        <div class="identity">
          <span class="brand">MARS</span>
          <span class="topbar-rule" aria-hidden="true"></span>
        </div>

        <nav class="topnav" aria-label="主要功能">
          <NuxtLink class="topnav-link" to="/ledger">记账</NuxtLink>
          <NuxtLink class="topnav-link" to="/rss">订阅</NuxtLink>
          <a class="topnav-link" href="#world-clock">世界时钟</a>
        </nav>

        <div class="account">
          <span class="account-state">
            <span class="status-dot" aria-hidden="true"></span>
            Signed in
          </span>
          <span class="email">{{ user?.email ?? '未登录' }}</span>
          <button type="button" class="logout" @click="signOut">退出 ↗</button>
        </div>
      </header>

      <p v-if="signOutError" class="signout-error" role="alert">{{ signOutError }}</p>

      <main class="board">
        <MarsCalendar
          :month="month"
          :loading="loading"
          :error="loadError"
          :navigate="navigate"
          :go-today="goToday"
          :add-event="addEvent"
          :delete-event="deleteEvent"
        />

        <MarsRssLatest :items="latestItems" :loading="latestLoading" :error="latestError" />

        <MarsWorldClock />
      </main>
    </div>
  </div>
</template>

<style scoped>
.page {
  min-height: 100dvh;
  padding: clamp(20px, 3.8vw, 52px) clamp(16px, 4vw, 56px) 36px;
}

.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  padding-bottom: 1.1rem;
  border-bottom: 1px solid var(--line);
  flex-wrap: wrap;
}

.identity,
.topnav,
.account {
  display: flex;
  align-items: center;
  gap: 0.9rem;
}

.topnav {
  gap: 1rem;
  margin-left: auto;
}

.topnav-link {
  padding: 0.35rem 0;
  border-bottom: 1px solid transparent;
  color: var(--ink-soft);
  font-size: 0.7rem;
  font-weight: 600;
  text-decoration: none;
  transition:
    color 160ms ease,
    border-color 160ms ease;
}

.topnav-link:hover {
  border-bottom-color: var(--accent);
  color: var(--accent);
}

.brand {
  font-family: var(--font-brand);
  font-size: 1.52rem;
  letter-spacing: 0.2em;
  line-height: 1;
}

.topbar-rule {
  width: 3.5rem;
  height: 1px;
  background: var(--line-strong);
}

.account {
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 0.7rem 1.1rem;
}

.account-state,
.email {
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.62rem;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

.account-state {
  display: inline-flex;
  align-items: center;
  gap: 0.42rem;
}

.status-dot {
  width: 0.38rem;
  height: 0.38rem;
  border-radius: 50%;
  background: var(--success);
  box-shadow: 0 0 0 3px rgba(47, 118, 87, 0.12);
}

.email {
  max-width: 18rem;
  overflow: hidden;
  text-overflow: ellipsis;
  text-transform: none;
  white-space: nowrap;
}

.logout {
  padding: 0.35rem 0;
  border: 0;
  border-bottom: 1px solid transparent;
  border-radius: 0;
  background: transparent;
  color: var(--ink-soft);
  font-size: 0.72rem;
  font-weight: 600;
  cursor: pointer;
}

.logout:hover {
  border-bottom-color: var(--accent);
  color: var(--accent);
}

.signout-error {
  margin: 0.7rem 0 0;
  color: var(--danger);
  font-size: 0.72rem;
}

/* 日历 : 订阅摘要 ≈ 7 : 3；minmax(0, …) 防止长标题把列撑破 */
.board {
  display: grid;
  grid-template-columns: minmax(0, 1.75fr) minmax(280px, 0.75fr);
  gap: clamp(14px, 1.6vw, 22px);
  align-items: start;
  padding-top: clamp(1.4rem, 3vw, 2.4rem);
}

/* 窄屏放不下 3:1，退回单列，日历在上、订阅在下 */
@media (max-width: 1100px) {
  .board {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 560px) {
  .page {
    padding-inline: 14px;
  }

  .topbar-rule,
  .account-state {
    display: none;
  }

  .topnav {
    order: 3;
    width: 100%;
    margin-left: 0;
    padding-top: 0.4rem;
    border-top: 1px solid var(--line);
  }

}
</style>
