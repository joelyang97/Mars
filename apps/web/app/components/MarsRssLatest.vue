<script setup lang="ts">
import type { RssItem } from '~/composables/useRss'
import { formatRelativeTime, useRelativeNow } from '~/composables/useRss'

const props = defineProps<{
  items: RssItem[]
  loading: boolean
  error: string
}>()

const hasItems = computed<boolean>(() => props.items.length > 0)
const now = useRelativeNow()
</script>

<template>
  <section class="dashboard-panel latest">
    <header class="dashboard-heading">
      <h2>最新订阅</h2>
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
        <div class="row-content" :title="item.title">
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
            <span>{{ formatRelativeTime(item.publishedAt, now) }}</span>
          </p>
        </div>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.latest {
  grid-column: 1 / -1;
}

.more,
.cta {
  font-size: 0.875rem;
  color: var(--accent-deep);
  text-decoration: none;
}

.more:hover,
.cta:hover,
a.title:hover {
  color: var(--accent-deep);
  text-decoration: underline;
}

.list {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  margin: 0;
  padding: 0;
  list-style: none;
}

.row,
.row-content,
.meta {
  display: flex;
  align-items: center;
  min-width: 0;
}

.row {
  gap: 14px;
  padding: 8px 0;
  border-bottom: 1px solid var(--line);
}

.row:last-child {
  border-bottom: none;
}

.row-index {
  color: var(--accent-deep);
  font-family: var(--font-mono);
  font-size: 0.8125rem;
}

.row-content {
  flex: 1;
  justify-content: space-between;
  gap: 12px;
}

.title,
.feed {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.title {
  max-width: 100%;
  font-size: 0.9375rem;
  text-decoration: none;
}

.meta {
  flex: none;
  max-width: 44%;
  gap: 8px;
  margin: 0;
  color: var(--ink-soft);
  font-size: 0.8125rem;
  white-space: nowrap;
}

.state,
.empty p,
.error {
  margin: 0;
  font-size: 0.875rem;
  color: var(--ink-soft);
}

.error {
  color: var(--danger);
}

@media (min-width: 768px) {
  .list {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    grid-template-rows: repeat(5, auto);
    grid-auto-flow: column;
    column-gap: 48px;
  }

  .row:nth-child(5) {
    border-bottom: none;
  }

  .list:has(.row:nth-child(6)) {
    background: linear-gradient(var(--line), var(--line)) center / 1px 100% no-repeat;
  }
}

@media (max-width: 1099px) {
  .row-content {
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
  }

  .meta {
    max-width: 100%;
  }
}
</style>
