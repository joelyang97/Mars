<script setup lang="ts">
import type { RssFeed } from '~/composables/useRss'
import { feedLabel, formatRelativeTime } from '~/composables/useRss'

definePageMeta({ middleware: 'auth' })

// 只把「请求参数」放在本地，显示内容一律取服务端返回的值
const filterFeedId = ref('')

// 必须在 await 之前把两个 composable 都调用掉
const { feeds } = await useRssFeeds()
const { items, total, loading, loadError } = await useRssItems({
  key: 'rss:list',
  limit: 50,
  filter: filterFeedId,
})

function optionLabel(feed: RssFeed): string {
  const name = feedLabel(feed)
  return feed.itemCount > 0 ? name + '（' + feed.itemCount + '）' : name
}
</script>

<template>
  <div class="page">
    <header class="top">
      <div>
        <h1>订阅</h1>
        <p class="subtle">最近 50 条 · 按发布时间倒序</p>
      </div>
      <nav class="actions">
        <NuxtLink class="btn" to="/">‹ 主页</NuxtLink>
        <NuxtLink class="btn" to="/rss/feeds">管理订阅源</NuxtLink>
      </nav>
    </header>

    <section class="card">
      <div class="bar">
        <label class="filter">
          <span>来源</span>
          <select v-model="filterFeedId">
            <option value="">全部源</option>
            <option v-for="feed in feeds" :key="feed.id" :value="feed.id">
              {{ optionLabel(feed) }}
            </option>
          </select>
        </label>
        <p class="count">共 {{ total }} 条</p>
      </div>

      <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>

      <p v-if="loading && items.length === 0" class="state">加载中…</p>

      <div v-else-if="items.length === 0" class="empty">
        <p>这里还没有内容。</p>
        <p class="hint">先到「管理订阅源」添加一个 RSS 地址，添加后点刷新即可抓取。</p>
        <NuxtLink class="cta" to="/rss/feeds">去添加订阅源</NuxtLink>
      </div>

      <ul v-else class="list">
        <li v-for="item in items" :key="item.id" class="row">
          <a
            v-if="item.link"
            class="title"
            :href="item.link"
            target="_blank"
            rel="noopener noreferrer"
          >{{ item.title }}</a>
          <span v-else class="title">{{ item.title }}</span>
          <p v-if="item.summary" class="summary">{{ item.summary }}</p>
          <p class="meta">
            <span class="feed">{{ item.feedTitle }}</span>
            <span class="dot">·</span>
            <span>{{ formatRelativeTime(item.publishedAt) }}</span>
          </p>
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
  gap: 14px;
  padding: 20px;
  border: 1px solid #262a35;
  border-radius: 14px;
  background: #151922;
}
.bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.filter { display: flex; align-items: center; gap: 8px; font-size: 13px; color: #8b93a7; }
select {
  padding: 6px 10px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: #0f131b;
  color: #e6e8ee;
  font: inherit;
  font-size: 13px;
}
select:focus { outline: 2px solid #4c7dff; outline-offset: 1px; }
.count { margin: 0; color: #8b93a7; font-size: 12px; }

.list { display: flex; flex-direction: column; gap: 14px; margin: 0; padding: 0; list-style: none; }
.row {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-bottom: 12px;
  border-bottom: 1px solid #20242f;
}
.row:last-child { padding-bottom: 0; border-bottom: none; }
.title {
  color: #e6e8ee;
  font-size: 15px;
  line-height: 1.45;
  text-decoration: none;
}
a.title:hover { color: #4c7dff; }
.summary {
  margin: 0;
  color: #aab2c5;
  font-size: 13px;
  line-height: 1.55;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.meta { display: flex; align-items: center; gap: 6px; margin: 0; color: #8b93a7; font-size: 12px; }
.feed { color: #aab2c5; }
.dot { color: #3a4152; }

.state, .empty p { margin: 0; color: #8b93a7; font-size: 13px; }
.empty { display: flex; flex-direction: column; gap: 8px; }
.hint { color: #6f7d99; font-size: 12px; }
.cta {
  align-self: flex-start;
  margin-top: 4px;
  padding: 6px 12px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  color: #cbd2e0;
  font-size: 13px;
  text-decoration: none;
}
.cta:hover { border-color: #4c7dff; color: #fff; }
.error { margin: 0; color: #ff7a7a; font-size: 13px; }
</style>
