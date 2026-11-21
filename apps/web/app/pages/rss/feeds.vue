<script setup lang="ts">
import type { RssRefreshResult } from '~/composables/useRss'
import { feedLabel, formatRelativeTime, rssErrorMessage } from '~/composables/useRss'

definePageMeta({ middleware: 'auth' })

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
  if (submitting.value) return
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
  if (busyFeedId.value) return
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
  if (busyFeedId.value) return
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
  if (refreshingAll.value) return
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
    <header class="top">
      <div>
        <h1>订阅源管理</h1>
        <p class="subtle">添加 RSS 地址后点刷新抓取内容</p>
      </div>
      <nav class="actions">
        <NuxtLink class="btn" to="/">‹ 主页</NuxtLink>
        <NuxtLink class="btn" to="/rss">‹ 订阅</NuxtLink>
      </nav>
    </header>

    <section class="card">
      <form class="add" @submit.prevent="submit">
        <input
          v-model="url"
          type="url"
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

    <section class="card">
      <header class="bar">
        <p class="count">共 {{ feeds.length }} 个源</p>
        <button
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

      <ul v-else class="list">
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

          <div class="ops">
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
      </ul>
    </section>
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
.actions { display: flex; gap: 8px; }
.btn {
  padding: 8px 14px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  color: #cbd2e0;
  font-size: 13px;
  text-decoration: none;
}
.btn:hover { border-color: #4c7dff; color: #fff; }

.card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-bottom: 16px;
  padding: 20px;
  border: 1px solid #262a35;
  border-radius: 14px;
  background: #151922;
}
.add { display: flex; gap: 10px; flex-wrap: wrap; }
.add input {
  flex: 1 1 320px;
  min-width: 0;
  padding: 9px 12px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: #0f131b;
  color: inherit;
  font: inherit;
  font-size: 14px;
}
.add input:focus { outline: 2px solid #4c7dff; outline-offset: 1px; }
.add button {
  padding: 9px 16px;
  border: 0;
  border-radius: 8px;
  background: #4c7dff;
  color: #fff;
  font: inherit;
  font-size: 14px;
  cursor: pointer;
}
.add button:disabled { opacity: .6; cursor: default; }

.bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.count { margin: 0; color: #8b93a7; font-size: 13px; }
.refresh-all {
  padding: 7px 14px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: transparent;
  color: #cbd2e0;
  font: inherit;
  font-size: 13px;
  cursor: pointer;
}
.refresh-all:hover:not(:disabled) { border-color: #4c7dff; color: #fff; }
.refresh-all:disabled { opacity: .55; cursor: default; }

.summary { margin: 0; color: #7fd6a4; font-size: 13px; }
.failures {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
  font-size: 12px;
}
.fail-name { color: #ffb86b; margin-right: 8px; }
.fail-reason { color: #ff7a7a; }

.list { display: flex; flex-direction: column; gap: 12px; margin: 0; padding: 0; list-style: none; }
.row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 12px;
  border: 1px solid #262a35;
  border-radius: 12px;
  background: #0f131b;
  flex-wrap: wrap;
}
.info { display: flex; flex-direction: column; gap: 3px; min-width: 0; flex: 1 1 320px; }
.name { margin: 0; font-size: 15px; color: #e6e8ee; }
.link {
  margin: 0;
  color: #6f7d99;
  font-size: 12px;
  word-break: break-all;
}
.meta { display: flex; align-items: center; gap: 6px; margin: 0; color: #8b93a7; font-size: 12px; }
.dot { color: #3a4152; }
.feed-error { margin: 2px 0 0; color: #ff7a7a; font-size: 12px; word-break: break-all; }
.ops { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.op {
  padding: 6px 12px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: transparent;
  color: #cbd2e0;
  font: inherit;
  font-size: 12px;
  cursor: pointer;
}
.op:hover:not(:disabled) { border-color: #4c7dff; color: #fff; }
.op:disabled { opacity: .55; cursor: default; }
.op.danger { border-color: #6d2a2a; color: #ff7a7a; }
.op.danger:hover:not(:disabled) { border-color: #ff7a7a; }

.state { margin: 0; color: #8b93a7; font-size: 13px; }
.error { margin: 0; color: #ff7a7a; font-size: 13px; }
</style>
