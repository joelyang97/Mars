<script setup lang="ts">
import type { RssItem } from '~/composables/useRss'
import { formatRelativeTime } from '~/composables/useRss'

const props = defineProps<{
  items: RssItem[]
  loading: boolean
  error: string
}>()

const hasItems = computed<boolean>(() => props.items.length > 0)
</script>

<template>
  <section class="card">
    <header class="head">
      <div>
        <h2>最新订阅</h2>
        <p class="sub">所有源混合 · 按发布时间</p>
      </div>
      <NuxtLink class="more" to="/rss">全部 ›</NuxtLink>
    </header>

    <p v-if="props.error" class="error" role="alert">{{ props.error }}</p>

    <p v-if="props.loading && !hasItems" class="state">加载中…</p>

    <div v-else-if="!hasItems" class="empty">
      <p>还没有订阅内容。</p>
      <NuxtLink class="cta" to="/rss/feeds">去添加订阅源</NuxtLink>
    </div>

    <ul v-else class="list">
      <li v-for="item in props.items" :key="item.id" class="row">
        <a
          v-if="item.link"
          class="title"
          :href="item.link"
          target="_blank"
          rel="noopener noreferrer"
        >{{ item.title }}</a>
        <span v-else class="title">{{ item.title }}</span>
        <p class="meta">
          <span class="feed">{{ item.feedTitle }}</span>
          <span class="dot">·</span>
          <span>{{ formatRelativeTime(item.publishedAt) }}</span>
        </p>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 20px;
  border: 1px solid #262a35;
  border-radius: 14px;
  background: #151922;
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
h2 { margin: 0; font-size: 18px; }
.sub { margin: 2px 0 0; color: #8b93a7; font-size: 12px; }
.more {
  color: #8b93a7;
  font-size: 13px;
  text-decoration: none;
  white-space: nowrap;
}
.more:hover { color: #4c7dff; }

.list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.row {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-bottom: 8px;
  border-bottom: 1px solid #20242f;
}
.row:last-child { padding-bottom: 0; border-bottom: none; }
.title {
  color: #e6e8ee;
  font-size: 14px;
  line-height: 1.4;
  text-decoration: none;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
a.title:hover { color: #4c7dff; }
.meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  color: #8b93a7;
  font-size: 12px;
}
.feed { color: #aab2c5; }
.dot { color: #3a4152; }

.state, .empty p { margin: 0; color: #8b93a7; font-size: 13px; }
.empty { display: flex; flex-direction: column; gap: 8px; }
.cta {
  align-self: flex-start;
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
