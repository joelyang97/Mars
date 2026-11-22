<script setup lang="ts">
import type { RssRefreshResult } from '~/composables/useRss'
import { feedLabel, formatRelativeTime, rssErrorMessage } from '~/composables/useRss'

definePageMeta({ middleware: 'auth' })

const { user } = useAuth()
const canManage = computed<boolean>(() => user.value?.role === 'owner')

// 与查看页的默认 key 分开，管理页自己的缓存才不会在页面跳转时被复用
const { feeds, loading, loadError, createFeed, deleteFeed, refreshFeed, refreshAll } =
  await useRssFeeds('rss:feeds:manage')

const url = ref('')
const submitting = ref(false)
const formError = ref('')
const busyFeedId = ref('')
const pendingDeleteId = ref('')
const refreshingAll = ref(false)
const lastResults = ref<RssRefreshResult[]>([])

const addedTotal = computed<number>(() => lastResults.value.reduce((sum, r) => sum + r.added, 0))
const failedResults = computed<RssRefreshResult[]>(() => lastResults.value.filter((r) => r.error !== ''))

function feedName(id: string): string {
  const feed = feeds.value.find((item) => item.id === id)
  return feed ? feedLabel(feed) : id
}

function fetchedLabel(iso: string | null): string {
  return iso ? formatRelativeTime(iso) : '从未抓取'
}

async function submit(): Promise<void> {
  if (!canManage.value || submitting.value) return
  const value = url.value.trim()
  if (!value) {
    formError.value = '请填写订阅源地址'
    return
  }
  formError.value = ''
  submitting.value = true
  try {
    await createFeed(value)
    url.value = ''
  } catch (error: unknown) {
    formError.value = rssErrorMessage(error, '添加失败，请稍后重试')
  } finally {
    submitting.value = false
  }
}

function askDelete(id: string): void {
  formError.value = ''
  pendingDeleteId.value = id
}

function cancelDelete(): void {
  pendingDeleteId.value = ''
}

async function confirmDelete(id: string): Promise<void> {
  if (!canManage.value || busyFeedId.value) return
  busyFeedId.value = id
  formError.value = ''
  try {
    await deleteFeed(id)
    pendingDeleteId.value = ''
  } catch (error: unknown) {
    formError.value = rssErrorMessage(error, '删除失败，请稍后重试')
  } finally {
    busyFeedId.value = ''
  }
}

async function refreshOne(id: string): Promise<void> {
  if (!canManage.value || busyFeedId.value) return
  busyFeedId.value = id
  formError.value = ''
  try {
    lastResults.value = [await refreshFeed(id)]
  } catch (error: unknown) {
    formError.value = rssErrorMessage(error, '刷新失败，请稍后重试')
  } finally {
    busyFeedId.value = ''
  }
}

async function refreshAllNow(): Promise<void> {
  if (!canManage.value || refreshingAll.value) return
  refreshingAll.value = true
  formError.value = ''
  try {
    lastResults.value = await refreshAll()
  } catch (error: unknown) {
    formError.value = rssErrorMessage(error, '全量刷新失败，请稍后重试')
  } finally {
    refreshingAll.value = false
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
          <span class="mars-kicker">Feed registry</span>
        </div>
        <nav class="actions" aria-label="页面导航">
          <NuxtLink class="btn" to="/">主页 ↗</NuxtLink>
          <NuxtLink class="btn" to="/rss">订阅列表</NuxtLink>
        </nav>
      </header>

      <section class="hero">
        <p class="mars-kicker">02.1 / Sources</p>
        <div class="hero-row">
          <h1>订阅源</h1>
          <p class="lede">添加 RSS 或 Atom 地址，建立你的阅读来源。<br>刷新之后，新的内容会进入订阅列表。</p>
        </div>
      </section>

      <p v-if="!canManage" class="readonly-note" role="status">
        当前账号为 editor，只能查看订阅源；新增、删除与刷新需要 owner 权限。
      </p>

      <section v-if="canManage" class="add-panel">
        <div class="panel-head">
          <p class="mars-kicker">Add source</p>
          <span class="panel-note">RSS / Atom</span>
        </div>

        <form class="add" @submit.prevent="submit">
          <input
            v-model="url"
            type="url"
            aria-label="RSS 或 Atom 地址"
            placeholder="https://example.com/feed.xml"
            :disabled="submitting"
            maxlength="2048"
          >
          <button type="submit" :disabled="submitting">
            {{ submitting ? '添加中…' : '添加订阅源' }}
          </button>
        </form>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
      </section>

      <section class="registry">
        <header class="registry-head">
          <div>
            <p class="mars-kicker">Library</p>
            <h2>{{ feeds.length }} <span>个源</span></h2>
          </div>
          <button
            v-if="canManage"
            type="button"
            class="refresh-all"
            :disabled="refreshingAll || feeds.length === 0"
            @click="refreshAllNow"
          >
            {{ refreshingAll ? '刷新中…' : '全量刷新' }}
          </button>
        </header>

        <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>

        <p v-if="lastResults.length > 0" class="summary">
          刷新完成：新增 {{ addedTotal }} 条<template v-if="failedResults.length > 0">，{{ failedResults.length }} 个源失败</template>
        </p>
        <ul v-if="failedResults.length > 0" class="failures">
          <li v-for="item in failedResults" :key="item.feedId">
            <span class="fail-name">{{ feedName(item.feedId) }}</span>
            <span class="fail-reason">{{ item.error }}</span>
          </li>
        </ul>

        <p v-if="loading && feeds.length === 0" class="state">加载中…</p>

        <p v-else-if="feeds.length === 0" class="state">还没有订阅源，在上面填一个 RSS 地址开始。</p>

        <ol v-else class="feed-list">
          <li v-for="(feed, index) in feeds" :key="feed.id" class="row">
            <span class="row-index">{{ String(index + 1).padStart(2, '0') }}</span>
            <div class="info">
              <p class="name">{{ feedLabel(feed) }}</p>
              <p class="link">{{ feed.url }}</p>
              <p class="meta">
                <span>{{ feed.itemCount }} 条内容</span>
                <span class="dot">·</span>
                <span>{{ fetchedLabel(feed.lastFetchedAt) }}</span>
              </p>
              <p v-if="feed.lastError" class="feed-error">{{ feed.lastError }}</p>
            </div>

            <div v-if="canManage" class="ops">
              <button
                type="button"
                class="op"
                :disabled="busyFeedId === feed.id || refreshingAll"
                @click="refreshOne(feed.id)"
              >
                {{ busyFeedId === feed.id ? '刷新中…' : '刷新' }}
              </button>

              <template v-if="pendingDeleteId === feed.id">
                <button
                  type="button"
                  class="op danger"
                  :disabled="busyFeedId === feed.id"
                  @click="confirmDelete(feed.id)"
                >确认删除</button>
                <button type="button" class="op" @click="cancelDelete">取消</button>
              </template>
              <button
                v-else
                type="button"
                class="op"
                :disabled="busyFeedId === feed.id"
                @click="askDelete(feed.id)"
              >删除</button>
            </div>
          </li>
        </ol>
      </section>
    </div>
  </div>
</template>

<style scoped>
.page {
  min-height: 100dvh;
  padding: clamp(20px, 3.8vw, 52px) clamp(16px, 4vw, 56px) 56px;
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
.actions {
  display: flex;
  align-items: center;
  gap: 0.9rem;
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

.actions {
  gap: 0.55rem;
  flex-wrap: wrap;
}

.btn {
  padding: 0.42rem 0;
  border-bottom: 1px solid transparent;
  color: var(--ink-soft);
  font-size: 0.7rem;
  font-weight: 600;
  text-decoration: none;
  transition:
    color 160ms ease,
    border-color 160ms ease;
}

.btn:hover {
  border-bottom-color: var(--accent);
  color: var(--accent);
}

.hero {
  padding: clamp(3.5rem, 8vh, 6.5rem) 0 clamp(2.5rem, 5vh, 4rem);
}

.hero-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(260px, 30rem);
  gap: clamp(2rem, 5vw, 5rem);
  align-items: end;
  margin-top: 1rem;
}

.hero h1 {
  margin: 0;
  font-family: var(--font-display);
  font-size: clamp(4rem, 8vw, 7.4rem);
  font-weight: 400;
  letter-spacing: -0.065em;
  line-height: 0.9;
}

.lede {
  margin: 0;
  color: var(--ink-soft);
  font-size: 0.9rem;
  line-height: 1.8;
}

.add-panel {
  padding: clamp(16px, 2vw, 24px);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--paper-raised);
  box-shadow: var(--shadow-soft);
}

.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  padding-bottom: 0.7rem;
  border-bottom: 1px solid var(--line);
}

.panel-note {
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.56rem;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}

.add {
  display: flex;
  align-items: flex-end;
  gap: 1rem;
  margin-top: 1rem;
  flex-wrap: wrap;
}

.add input {
  flex: 1 1 320px;
  min-width: 0;
  padding: 0.6rem 0;
  border: 0;
  border-bottom: 1px solid var(--line-strong);
  border-radius: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 0.92rem;
}

.add input::placeholder {
  color: #a69b8d;
}

.add input:focus {
  border-color: var(--accent);
  outline: 0;
}

.add button {
  min-height: 42px;
  padding: 0 1rem;
  border: 1px solid var(--ink);
  border-radius: var(--radius-sm);
  background: var(--ink);
  color: var(--paper-raised);
  font: inherit;
  font-size: 0.72rem;
  font-weight: 600;
  cursor: pointer;
  transition:
    background-color 160ms ease,
    border-color 160ms ease;
}

.add button:hover:not(:disabled) {
  border-color: var(--accent);
  background: var(--accent);
}

.add button:disabled {
  opacity: 0.5;
  cursor: default;
}

.registry {
  margin-top: clamp(3rem, 6vw, 5rem);
}

.registry-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 1rem;
  padding-bottom: 0.85rem;
  border-bottom: 1px solid var(--line-strong);
  flex-wrap: wrap;
}

.registry-head h2 {
  margin: 0.25rem 0 0;
  font-family: var(--font-display);
  font-size: clamp(1.8rem, 3vw, 2.5rem);
  font-weight: 400;
  letter-spacing: -0.04em;
  line-height: 1;
}

.registry-head h2 span {
  color: var(--muted);
  font-size: 0.38em;
  letter-spacing: 0;
}

.refresh-all {
  padding: 0.45rem 0.85rem;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--ink-soft);
  font: inherit;
  font-size: 0.68rem;
  font-weight: 600;
  cursor: pointer;
  transition:
    border-color 160ms ease,
    color 160ms ease,
    background-color 160ms ease;
}

.refresh-all:hover:not(:disabled) {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.refresh-all:disabled {
  opacity: 0.5;
  cursor: default;
}

.summary {
  margin: 0.85rem 0 0;
  color: var(--success);
  font-size: 0.72rem;
  line-height: 1.6;
}

.failures {
  display: flex;
  flex-direction: column;
  gap: 0.28rem;
  margin: 0.6rem 0 0;
  padding: 0.6rem 0 0.6rem 0.8rem;
  border-left: 2px solid var(--warning);
  list-style: none;
  font-size: 0.66rem;
  line-height: 1.5;
}

.fail-name {
  margin-right: 0.55rem;
  color: var(--warning);
  font-weight: 600;
}

.fail-reason {
  color: var(--danger);
}

.feed-list {
  display: flex;
  flex-direction: column;
  gap: 0;
  margin: 0;
  padding: 0;
  list-style: none;
}

.row {
  display: grid;
  grid-template-columns: 2.2rem minmax(0, 1fr) auto;
  gap: clamp(0.8rem, 2vw, 1.5rem);
  align-items: start;
  padding: 1.15rem 0;
  border-bottom: 1px solid var(--line);
  transition:
    background-color 160ms ease,
    padding 160ms ease;
}

.row:hover {
  padding-inline: 0.6rem;
  background: rgba(250, 247, 240, 0.58);
}

.row-index {
  padding-top: 0.24rem;
  color: var(--accent);
  font-family: var(--font-mono);
  font-size: 0.56rem;
  letter-spacing: 0.06em;
}

.info {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
  min-width: 0;
}

.name {
  margin: 0;
  color: var(--ink);
  font-family: var(--font-display);
  font-size: 1.22rem;
  font-weight: 400;
  letter-spacing: -0.02em;
  line-height: 1.3;
}

.link {
  margin: 0;
  overflow: hidden;
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.56rem;
  line-height: 1.5;
  text-overflow: ellipsis;
  word-break: break-all;
}

.meta {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  margin: 0;
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.55rem;
  letter-spacing: 0.03em;
}

.dot {
  color: var(--line-strong);
}

.feed-error {
  margin: 0.15rem 0 0;
  color: var(--danger);
  font-size: 0.63rem;
  line-height: 1.5;
  word-break: break-all;
}

.ops {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  flex-wrap: wrap;
  justify-content: flex-end;
  padding-top: 0.2rem;
}

.op {
  padding: 0.32rem 0.6rem;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--ink-soft);
  font: inherit;
  font-size: 0.62rem;
  cursor: pointer;
  transition:
    border-color 160ms ease,
    color 160ms ease,
    background-color 160ms ease;
}

.op:hover:not(:disabled) {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.op:disabled {
  opacity: 0.5;
  cursor: default;
}

.op.danger {
  border-color: #dfb2aa;
  color: var(--danger);
}

.op.danger:hover:not(:disabled) {
  border-color: var(--danger);
  background: #f6e2de;
}

.state {
  margin: 0;
  padding: 2rem 0;
  color: var(--muted);
  font-size: 0.74rem;
}

.error {
  margin: 0.75rem 0 0;
  color: var(--danger);
  font-size: 0.72rem;
  line-height: 1.6;
}

.readonly-note {
  margin: 0 0 1.25rem;
  padding: 0.8rem 1rem;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: var(--paper-raised);
  color: var(--muted);
  font-size: 0.74rem;
}

@media (max-width: 760px) {
  .hero-row {
    grid-template-columns: minmax(0, 1fr);
    gap: 1.5rem;
  }

  .row {
    grid-template-columns: 1.8rem minmax(0, 1fr);
  }

  .ops {
    grid-column: 2;
    justify-content: flex-start;
    padding-top: 0;
  }

  .row:hover {
    padding-inline: 0;
    background: transparent;
  }
}

@media (max-width: 560px) {
  .page {
    padding-inline: 14px;
  }

  .topbar-rule {
    display: none;
  }

  .hero h1 {
    font-size: clamp(3.8rem, 20vw, 5rem);
  }

  .add {
    align-items: stretch;
    flex-direction: column;
  }

  .add input {
    flex: 0 0 auto;
    width: 100%;
  }

  .add button {
    width: 100%;
  }
}
</style>
