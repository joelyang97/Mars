<script setup lang="ts">
import type { RssItem } from '~/composables/useRss'
import { formatRelativeTime } from '~/composables/useRss'

const props = defineProps<{
  items: RssItem[]
  loading: boolean
  error: string
}>()

const hasItems = computed<boolean>(() => props.items.length > 0)

// 外链只放行 http/https：feed 的 link 来自第三方内容，不能直接塞进 href
function isSafeExternalLink(link: string): boolean {
  return /^https?:\/\//i.test(link)
}
</script>

<template>
  <section class="card">
    <header class="head">
      <div class="title-block">
        <p class="mars-kicker">02 / Reading</p>
        <div class="title-line">
          <h2>最新订阅</h2>
          <p class="sub">所有源混合 · 按发布时间</p>
        </div>
      </div>
      <NuxtLink class="more" to="/rss">全部 ↗</NuxtLink>
    </header>

    <p v-if="props.error" class="error" role="alert">{{ props.error }}</p>

    <p v-if="props.loading && !hasItems" class="state">加载中…</p>

    <div v-else-if="!hasItems" class="empty">
      <p>还没有订阅内容。</p>
      <NuxtLink class="cta" to="/rss/feeds">去添加订阅源</NuxtLink>
    </div>

    <ul v-else class="list">
      <li v-for="(item, index) in props.items" :key="item.id" class="row">
        <span class="row-index">{{ String(index + 1).padStart(2, '0') }}</span>
        <div class="row-content">
          <a
            v-if="isSafeExternalLink(item.link)"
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
        </div>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.card {
  display: flex;
  flex-direction: column;
  gap: 0.95rem;
  padding: clamp(16px, 1.8vw, 26px);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--paper-raised);
  box-shadow: var(--shadow-soft);
}

.head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 1rem;
  padding-bottom: 0.95rem;
  border-bottom: 1px solid var(--line);
}

.mars-kicker {
  margin-bottom: 0.35rem;
}

.title-line {
  display: flex;
  align-items: baseline;
  gap: 0.65rem;
  flex-wrap: wrap;
}

h2 {
  margin: 0;
  font-family: var(--font-display);
  font-size: clamp(1.5rem, 2vw, 1.85rem);
  font-weight: 400;
  letter-spacing: -0.03em;
  line-height: 1;
}

.sub {
  margin: 0;
  color: var(--muted);
  font-size: 0.63rem;
}

.more {
  padding-bottom: 0.08rem;
  border-bottom: 1px solid transparent;
  color: var(--muted);
  font-size: 0.67rem;
  text-decoration: none;
  white-space: nowrap;
  transition:
    color 160ms ease,
    border-color 160ms ease;
}

.more:hover {
  border-bottom-color: var(--accent);
  color: var(--accent);
}

.list {
  display: flex;
  flex-direction: column;
  gap: 0;
  margin: 0;
  padding: 0;
  list-style: none;
}

.row {
  display: grid;
  grid-template-columns: 1.5rem minmax(0, 1fr);
  gap: 0.55rem;
  padding: 0.78rem 0;
  border-bottom: 1px solid var(--line);
}

.row:last-child {
  padding-bottom: 0;
  border-bottom: 0;
}

.row-index {
  padding-top: 0.1rem;
  color: var(--accent);
  font-family: var(--font-mono);
  font-size: 0.55rem;
  letter-spacing: 0.04em;
}

.row-content {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
  min-width: 0;
}

.title {
  display: -webkit-box;
  overflow: hidden;
  color: var(--ink);
  font-size: 0.79rem;
  line-height: 1.5;
  text-decoration: none;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
}

a.title:hover {
  color: var(--accent);
}

.meta {
  display: flex;
  align-items: center;
  gap: 0.35rem;
  margin: 0;
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.54rem;
  letter-spacing: 0.02em;
}

.feed {
  overflow: hidden;
  color: var(--ink-soft);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dot {
  color: var(--line-strong);
}

.state,
.empty p {
  margin: 0;
  color: var(--muted);
  font-size: 0.7rem;
}

.empty {
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
}

.cta {
  align-self: flex-start;
  padding-bottom: 0.08rem;
  border-bottom: 1px solid var(--accent);
  color: var(--accent);
  font-size: 0.68rem;
  text-decoration: none;
}

.cta:hover {
  color: var(--accent-deep);
}

.error {
  margin: 0;
  color: var(--danger);
  font-size: 0.7rem;
  line-height: 1.55;
}
</style>
