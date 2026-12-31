<script setup lang="ts">
import type { RssRefreshResult } from '~/composables/useRss'
import { feedLabel, formatRelativeTime, rssErrorMessage, useRelativeNow } from '~/composables/useRss'

definePageMeta({ middleware: 'auth' })

const { user } = useAuth()
const canManage = computed<boolean>(() => user.value?.role === 'owner')

// 与查看页的默认 key 分开，管理页自己的缓存才不会在页面跳转时被复用
const { feeds, loading, loadError, createFeed, deleteFeed, refreshFeed, refreshAll } =
  await useRssFeeds('rss:feeds:manage')

const url = ref('')
const submitting = ref(false)
const formError = ref('')
const deletingFeedId = ref('')
const refreshingFeedId = ref('')
const pendingDeleteId = ref('')
const refreshingAll = ref(false)
const feedActionPending = computed(() => Boolean(deletingFeedId.value || refreshingFeedId.value || refreshingAll.value))
const lastResults = ref<RssRefreshResult[]>([])
const now = useRelativeNow()

const addedTotal = computed<number>(() => lastResults.value.reduce((sum, r) => sum + r.added, 0))
const failedResults = computed<RssRefreshResult[]>(() => lastResults.value.filter((r) => r.error !== ''))

function feedName(id: string): string {
  const feed = feeds.value.find((item) => item.id === id)
  return feed ? feedLabel(feed) : id
}

function fetchedLabel(iso: string | null): string {
  return iso ? formatRelativeTime(iso, now.value) : '从未抓取'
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
  if (!canManage.value || feedActionPending.value) return
  deletingFeedId.value = id
  formError.value = ''
  try {
    await deleteFeed(id)
    pendingDeleteId.value = ''
  } catch (error: unknown) {
    formError.value = rssErrorMessage(error, '删除失败，请稍后重试')
  } finally {
    deletingFeedId.value = ''
  }
}

async function refreshOne(id: string): Promise<void> {
  if (!canManage.value || feedActionPending.value) return
  refreshingFeedId.value = id
  formError.value = ''
  try {
    lastResults.value = [await refreshFeed(id)]
  } catch (error: unknown) {
    formError.value = rssErrorMessage(error, '刷新失败，请稍后重试')
  } finally {
    refreshingFeedId.value = ''
  }
}

async function refreshAllNow(): Promise<void> {
  if (!canManage.value || feedActionPending.value) return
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
  <div class="mars-page">
    <div class="mars-shell">
      <MarsTopbar>
        <nav class="mars-topbar-nav" aria-label="页面导航">
          <NuxtLink class="mars-topbar-link" to="/rss">订阅列表</NuxtLink>
        </nav>
      </MarsTopbar>

      <section class="mars-hero">
        <h1>订阅源</h1>
        <div v-if="canManage" class="hero-actions">
          <button
            type="button"
            class="btn-outline"
            :disabled="feedActionPending || feeds.length === 0"
            @click="refreshAllNow"
          >
            {{ refreshingAll ? '刷新中…' : '全量刷新' }}
          </button>
        </div>
      </section>

      <p v-if="!canManage" class="readonly-note" role="status">
        当前账号为 editor，只能查看订阅源；新增、删除与刷新需要 owner 权限。
      </p>

      <section v-if="canManage" class="add-card">
        <form class="add" @submit.prevent="submit">
          <input
            v-model="url"
            type="url"
            aria-label="RSS 或 Atom 地址"
            placeholder="https://example.com/feed.xml"
            :disabled="submitting"
            maxlength="2048"
          >
          <button type="submit" class="btn-primary" :disabled="submitting">
            {{ submitting ? '添加中…' : '+ 添加订阅源' }}
          </button>
        </form>
        <p v-if="formError" class="error-banner" role="alert">{{ formError }}</p>
      </section>

      <p v-if="loadError" class="error-banner" role="alert">{{ loadError }}</p>

      <p v-if="lastResults.length > 0" class="summary-banner">
        刷新完成：新增 {{ addedTotal }} 条<template v-if="failedResults.length > 0">，{{ failedResults.length }} 个源失败</template>
      </p>
      <ul v-if="failedResults.length > 0" class="failures">
        <li v-for="item in failedResults" :key="item.feedId">
          <span class="fail-name">{{ feedName(item.feedId) }}</span>
          <span class="fail-reason">{{ item.error }}</span>
        </li>
      </ul>

      <section class="section-card">
        <div class="section-head">
          <div class="section-title">已订阅源 <span class="badge-cnt">{{ feeds.length }}</span></div>
        </div>

        <p v-if="loading && feeds.length === 0" class="section-empty">加载中…</p>

        <p v-else-if="feeds.length === 0" class="section-empty">还没有订阅源，在上面填一个 RSS 地址开始。</p>

        <ol v-else class="feed-list">
          <li v-for="feed in feeds" :key="feed.id" class="row">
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
                class="act-btn"
                :disabled="feedActionPending"
                @click="refreshOne(feed.id)"
              >
                {{ refreshingFeedId === feed.id ? '刷新中…' : '刷新' }}
              </button>

              <template v-if="pendingDeleteId === feed.id">
                <button
                  type="button"
                  class="act-btn danger"
                  :disabled="feedActionPending"
                  @click="confirmDelete(feed.id)"
                >{{ deletingFeedId === feed.id ? '删除中…' : '确认删除' }}</button>
                <button type="button" class="act-btn" :disabled="Boolean(deletingFeedId)" @click="cancelDelete">取消</button>
              </template>
              <button
                v-else
                type="button"
                class="act-btn danger"
                :disabled="feedActionPending"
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
.hero-actions {
  display: flex;
  gap: 10px;
}

.btn-primary {
  padding: 8px 16px;
  border: 1px solid var(--accent);
  border-radius: var(--radius-sm);
  background: var(--accent);
  color: #fff;
  font-size: 0.88rem;
  font-weight: 600;
  cursor: pointer;
}

.btn-primary:hover:not(:disabled) {
  border-color: var(--accent-deep);
  background: var(--accent-deep);
}

.btn-primary:disabled,
.btn-outline:disabled,
.act-btn:disabled {
  opacity: 0.55;
  cursor: default;
}

.btn-outline {
  padding: 8px 14px;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
  background: var(--paper-raised);
  color: var(--ink-soft);
  font-size: 0.88rem;
  font-weight: 600;
  cursor: pointer;
}

.btn-outline:hover:not(:disabled) {
  border-color: var(--accent);
  color: var(--accent-deep);
}

.readonly-note {
  margin: 0 0 16px;
  padding: 12px 16px;
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--paper-raised);
  color: var(--ink-soft);
  font-size: 0.84rem;
}

.add-card {
  padding: 12px 16px;
  margin-bottom: 16px;
  background: var(--paper-raised);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
}

.add {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.add input {
  flex: 1 1 260px;
  min-width: 0;
  padding: 7px 12px;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: var(--paper);
  color: var(--ink);
  font: inherit;
  font-size: 0.88rem;
}

.add input:focus {
  border-color: var(--accent);
  outline: 0;
}

.error-banner {
  margin: 10px 0 0;
  padding: 10px 14px;
  border-radius: var(--radius-sm);
  background: #f9ebe9;
  color: var(--danger);
  font-size: 0.84rem;
}

.add-card + .error-banner {
  margin: 0 0 14px;
}

.summary-banner {
  margin: 0 0 14px;
  padding: 10px 14px;
  border-radius: var(--radius-sm);
  background: #e7f3ec;
  color: var(--success);
  font-size: 0.84rem;
  font-weight: 500;
}

.failures {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 0 0 14px;
  padding: 10px 14px;
  border-left: 3px solid var(--warning);
  border-radius: var(--radius-sm);
  background: var(--paper-raised);
  list-style: none;
  font-size: 0.82rem;
}

.fail-name {
  margin-right: 8px;
  color: var(--warning);
  font-weight: 600;
}

.fail-reason {
  color: var(--danger);
}

.section-card {
  background: var(--paper-raised);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  overflow: hidden;
}

.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 18px;
  background: var(--paper);
  border-bottom: 1px solid var(--line);
}

.section-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-weight: 700;
  font-size: 0.92rem;
}

.badge-cnt {
  font-family: var(--font-mono);
  font-size: 0.76rem;
  padding: 1px 8px;
  border-radius: 999px;
  background: var(--paper-raised);
  border: 1px solid var(--line);
  color: var(--ink-soft);
}

.section-empty {
  margin: 0;
  padding: 16px 18px;
  color: var(--muted);
  font-size: 0.85rem;
}

.feed-list {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}

.row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 13px 18px;
  border-bottom: 1px solid var(--line);
}

.row:last-child {
  border-bottom: 0;
}

.info {
  flex: 1;
  min-width: 220px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.name {
  margin: 0;
  color: var(--ink);
  font-size: 0.95rem;
  font-weight: 600;
}

.link {
  margin: 0;
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.78rem;
  word-break: break-all;
}

.meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin: 0;
  color: var(--ink-soft);
  font-size: 0.78rem;
}

.dot {
  color: var(--line-strong);
}

.feed-error {
  margin: 2px 0 0;
  color: var(--danger);
  font-size: 0.8rem;
  word-break: break-all;
}

.ops {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
}

.act-btn {
  padding: 4px 10px;
  border: 1px solid var(--line-strong);
  border-radius: 6px;
  background: var(--paper-raised);
  color: var(--ink-soft);
  font-size: 0.78rem;
  font-weight: 600;
  cursor: pointer;
}

.act-btn:hover:not(:disabled) {
  border-color: var(--accent);
  color: var(--accent-deep);
}

.act-btn.danger {
  border-color: #dfb4af;
  color: var(--danger);
}

.act-btn.danger:hover:not(:disabled) {
  border-color: var(--danger);
  background: #f9ebe9;
}

@media (max-width: 560px) {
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
