<script setup lang="ts">
import type { RssFeed } from '~/composables/useRss'
import { feedLabel, formatRelativeTime, useRelativeNow } from '~/composables/useRss'

definePageMeta({ middleware: 'auth' })

// 只把「请求参数」放在本地，显示内容一律取服务端返回的值
const filterFeedId = ref('')

const now = useRelativeNow()
const [{ feeds }, { items, total, loading, loadError }] = await Promise.all([
  useRssFeeds(),
  useRssItems({ key: 'rss:list', limit: 50, filter: filterFeedId }),
])

function optionLabel(feed: RssFeed): string {
  const name = feedLabel(feed)
  return feed.itemCount > 0 ? name + '（' + feed.itemCount + '）' : name
}

// 订阅源列表变了（或加载失败）之后，选中的源可能已经不存在，
// 那时必须退回「全部源」，否则会带着一个扫不到的 feedId 一直查下去。
watch(feeds, (list) => {
  if (!filterFeedId.value) return
  if (!list.some(feed => feed.id === filterFeedId.value)) {
    filterFeedId.value = ''
  }
})
</script>

<template>
  <div class="mars-page">
    <div class="mars-shell">
      <MarsTopbar>
        <nav class="mars-topbar-nav" aria-label="页面导航">
          <NuxtLink class="mars-topbar-link" to="/rss/feeds">管理订阅源</NuxtLink>
        </nav>
      </MarsTopbar>

      <section class="mars-hero">
        <h1>订阅</h1>
      </section>

      <div class="filter-bar">
        <label class="filter">
          <span class="filter-label">订阅源</span>
          <select v-model="filterFeedId" class="filter-select">
            <option value="">全部源</option>
            <option v-for="feed in feeds" :key="feed.id" :value="feed.id">
              {{ optionLabel(feed) }}
            </option>
          </select>
        </label>
        <span class="badge-cnt">共 {{ total }} 条</span>
      </div>

      <p v-if="loadError" class="error-banner" role="alert">{{ loadError }}</p>

      <section v-else class="section-card">
        <div class="section-head">
          <div class="section-title">最新文章 <span class="badge-cnt">{{ items.length }}</span></div>
        </div>

        <p v-if="loading && items.length === 0" class="section-empty">加载中…</p>

        <div v-else-if="items.length === 0" class="empty">
          <p class="empty-title">这里还没有内容。</p>
          <p class="hint">先到「管理订阅源」添加一个 RSS 地址，添加后点刷新即可抓取。</p>
          <NuxtLink class="btn-primary" to="/rss/feeds">去添加订阅源 ↗</NuxtLink>
        </div>

        <ol v-else class="reading-list">
          <li v-for="item in items" :key="item.id" class="row">
            <div class="row-main">
              <a
                v-if="isSafeExternalLink(item.link)"
                class="title"
                :href="item.link"
                target="_blank"
                rel="noopener noreferrer"
              >{{ item.title }} ↗</a>
              <span v-else class="title">{{ item.title }}</span>
              <p v-if="item.summary" class="summary">{{ item.summary }}</p>
              <div class="meta">
                <span class="feed-chip">{{ item.feedTitle }}</span>
                <span class="dot">·</span>
                <span>{{ formatRelativeTime(item.publishedAt, now) }}</span>
              </div>
            </div>
          </li>
        </ol>
      </section>
    </div>
  </div>
</template>

<style scoped>
.filter-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 12px 16px;
  margin-bottom: 16px;
  background: var(--paper-raised);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
}

.filter {
  display: flex;
  align-items: center;
  gap: 10px;
}

.filter-label {
  font-size: 0.86rem;
  font-weight: 600;
  color: var(--ink-soft);
}

.filter-select {
  min-width: 11rem;
  padding: 6px 12px;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: var(--paper);
  color: var(--ink);
  font: inherit;
  font-size: 0.85rem;
  cursor: pointer;
}

.filter-select:focus {
  border-color: var(--accent);
  outline: 0;
}

.error-banner {
  padding: 10px 14px;
  border-radius: var(--radius-sm);
  background: #f9ebe9;
  color: var(--danger);
  margin: 0 0 14px;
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

.reading-list {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}

.row {
  padding: 13px 18px;
  border-bottom: 1px solid var(--line);
}

.row:last-child {
  border-bottom: 0;
}

.row-main {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.title {
  color: var(--ink);
  font-size: 0.95rem;
  font-weight: 600;
  line-height: 1.45;
  text-decoration: none;
}

a.title:hover {
  color: var(--accent-deep);
}

.summary {
  margin: 0;
  color: var(--ink-soft);
  font-size: 0.84rem;
  line-height: 1.6;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  margin-top: 2px;
  color: var(--muted);
  font-size: 0.78rem;
}

.feed-chip {
  padding: 1px 7px;
  border-radius: 5px;
  background: var(--paper);
  border: 1px solid var(--line);
  color: var(--ink-soft);
}

.dot {
  color: var(--line-strong);
}

.empty {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  padding: 24px 18px;
}

.empty-title {
  margin: 0;
  color: var(--ink);
  font-size: 0.95rem;
  font-weight: 600;
}

.hint {
  margin: 0;
  color: var(--ink-soft);
  font-size: 0.84rem;
}

.btn-primary {
  display: inline-flex;
  align-items: center;
  margin-top: 4px;
  padding: 8px 16px;
  border: 1px solid var(--accent);
  border-radius: var(--radius-sm);
  background: var(--accent);
  color: #fff;
  font-size: 0.85rem;
  font-weight: 600;
  text-decoration: none;
}

.btn-primary:hover {
  border-color: var(--accent-deep);
  background: var(--accent-deep);
}
</style>
