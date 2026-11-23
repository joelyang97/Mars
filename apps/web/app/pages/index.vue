<script setup lang="ts">
definePageMeta({ middleware: 'auth' })

const { user, logout } = useAuth()

// 必须在 await 之前调用：setup 里 await 之后 Vue 会恢复组件实例上下文，
// 但把取数放在最前面永远不会有意外。
const { month, loading, loadError, navigate, goToday, addEvent, deleteEvent } = await useCalendar()

// 主页的订阅卡片：只要最新 10 条，失败时卡片内降级，不影响整页
const { items: latestItems, loading: latestLoading, loadError: latestError } = await useRssLatest()

const signOutError = ref('')

// 上半区是 3:1 的左右布局（日历 | 订阅摘要）；下方网格放已入口与后续能力
const surfaces = [
  { id: 'world-clock', title: '世界时钟', description: '多个城市的此刻，一秒一秒地并排走。', to: '/world-clock' },
  { id: 'notes', title: '笔记', description: '下一个能力会在这里长出来。', to: '' },
  { id: 'tasks', title: '待办', description: '下一个能力会在这里长出来。', to: '' },
] as const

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
          <span class="mars-kicker">Personal index</span>
        </div>

        <nav class="topnav" aria-label="主要功能">
          <NuxtLink class="topnav-link" to="/rss">订阅</NuxtLink>
          <NuxtLink class="topnav-link" to="/world-clock">世界时钟</NuxtLink>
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

      <section class="hero">
        <div class="hero-copy">
          <p class="mars-kicker">Private log / 01</p>
          <h1>今天，<br><em>有什么正在发生？</em></h1>
          <p class="lede">把日历、阅读和还没命名的想法，放在同一张桌面上。</p>
        </div>

        <aside class="hero-meta" aria-label="账户信息">
          <div class="meta-row">
            <span class="meta-label">Owner</span>
            <span class="meta-value">{{ user?.displayName || user?.email || '访客' }}</span>
          </div>
          <div class="meta-row">
            <span class="meta-label">Mode</span>
            <span class="meta-value">Private / Live</span>
          </div>
          <div class="meta-row">
            <span class="meta-label">Timezone</span>
            <span class="meta-value">Asia / Shanghai</span>
          </div>
        </aside>
      </section>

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

        <section class="others">
          <header class="section-head">
            <p class="mars-kicker">03 / More surfaces</p>
            <span class="section-note">World clocks + room to grow</span>
          </header>

          <div class="placeholder-grid">
            <component
              :is="item.to ? 'NuxtLink' : 'article'"
              v-for="(item, index) in surfaces"
              :key="item.id"
              class="placeholder"
              :to="item.to || undefined"
            >
              <span class="placeholder-index">{{ String(index + 1).padStart(2, '0') }}</span>
              <div>
                <h2>{{ item.title }}</h2>
                <p>{{ item.description }}</p>
              </div>
              <span class="placeholder-mark" aria-hidden="true">↗</span>
            </component>
          </div>
        </section>
      </main>

      <footer class="footer">
        <span>MARS / PRIVATE INDEX</span>
        <span>Built slowly, on purpose.</span>
      </footer>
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
  font-family: var(--font-display);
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
  box-shadow: 0 0 0 3px rgba(47, 106, 76, 0.11);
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

.hero {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(230px, 300px);
  gap: clamp(2.5rem, 6vw, 6rem);
  align-items: end;
  padding: clamp(3.5rem, 9vh, 7.5rem) 0 clamp(3rem, 7vh, 5.5rem);
}

.hero-copy h1 {
  max-width: 62rem;
  margin: 1rem 0 1.5rem;
  font-family: var(--font-display);
  font-size: clamp(3.6rem, 7.4vw, 7.8rem);
  font-weight: 400;
  letter-spacing: -0.06em;
  line-height: 0.92;
}

.hero-copy h1 em {
  color: var(--accent);
  font-style: normal;
}

.lede {
  max-width: 33rem;
  margin: 0;
  color: var(--ink-soft);
  font-size: clamp(0.96rem, 1.15vw, 1.1rem);
  line-height: 1.8;
}

.hero-meta {
  border-top: 1px solid var(--line-strong);
}

.meta-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 1rem;
  padding: 0.72rem 0;
  border-bottom: 1px solid var(--line);
}

.meta-label {
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.59rem;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}

.meta-value {
  max-width: 12rem;
  overflow: hidden;
  color: var(--ink-soft);
  font-size: 0.72rem;
  text-align: right;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 日历 : 订阅摘要 ≈ 7 : 3；minmax(0, …) 防止长标题把列撑破 */
.board {
  display: grid;
  grid-template-columns: minmax(0, 1.75fr) minmax(280px, 0.75fr);
  gap: clamp(14px, 1.6vw, 22px);
  align-items: start;
}

/* 窄屏放不下 3:1，退回单列，日历在上、订阅在下 */
@media (max-width: 1100px) {
  .board {
    grid-template-columns: minmax(0, 1fr);
  }
}

.others {
  grid-column: 1 / -1;
  padding-top: clamp(2.2rem, 4vw, 3.8rem);
}

.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  padding-bottom: 0.9rem;
  border-bottom: 1px solid var(--line-strong);
}

.section-note {
  color: var(--muted);
  font-family: var(--font-display);
  font-size: 0.9rem;
  font-style: italic;
}

.placeholder-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr));
  gap: clamp(1.2rem, 2.5vw, 2.2rem);
}

.placeholder {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: start;
  gap: 1.2rem;
  padding: 1.35rem 0;
  border-bottom: 1px solid var(--line);
  color: inherit;
  text-decoration: none;
  transition: color 160ms ease;
}

.placeholder:hover {
  color: var(--accent);
}

.placeholder:hover .placeholder-mark {
  transform: translate(2px, -2px);
}

.placeholder-index {
  color: var(--accent);
  font-family: var(--font-display);
  font-size: 1.7rem;
  line-height: 1;
}

.placeholder h2 {
  margin: 0 0 0.32rem;
  font-family: var(--font-display);
  font-size: 1.45rem;
  font-weight: 400;
  letter-spacing: -0.02em;
}

.placeholder p {
  margin: 0;
  color: var(--muted);
  font-size: 0.76rem;
}

.placeholder-mark {
  color: var(--muted);
  font-family: var(--font-display);
  font-size: 1.25rem;
  line-height: 1.2;
  transition: transform 160ms ease;
}

.footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  margin-top: clamp(4rem, 8vw, 7rem);
  padding-top: 1rem;
  border-top: 1px solid var(--line);
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.58rem;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}

@media (max-width: 900px) {
  .hero {
    grid-template-columns: minmax(0, 1fr);
    gap: 2.5rem;
  }

  .hero-meta {
    width: min(100%, 24rem);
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

  .hero-copy h1 {
    font-size: clamp(2.4rem, 11vw, 4rem);
  }

  .footer {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
