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

// 订阅源列表变了（或加载失败）之后，选中的源可能已经不存在，
// 那时必须退回「全部源」，否则会带着一个扫不到的 feedId 一直查下去。
watch(feeds, (list) => {
  if (!filterFeedId.value) return
  if (!list.some(feed => feed.id === filterFeedId.value)) {
    filterFeedId.value = ''
  }
})

// 外链只放行 http/https：feed 的 link 来自第三方内容，不能直接塞进 href
function isSafeExternalLink(link: string): boolean {
  return /^https?:\/\//i.test(link)
}
</script>

<template>
  <div class="page">
    <div class="mars-shell">
      <header class="topbar">
        <div class="identity">
          <span class="brand">MARS</span>
          <span class="topbar-rule" aria-hidden="true"></span>
          <span class="mars-kicker">Reading index</span>
        </div>
        <nav class="actions" aria-label="页面导航">
          <NuxtLink class="btn" to="/">主页 ↗</NuxtLink>
          <NuxtLink class="btn" to="/rss/feeds">管理订阅源</NuxtLink>
        </nav>
      </header>

      <section class="hero">
        <p class="mars-kicker">02 / Reading</p>
        <div class="hero-row">
          <h1>订阅</h1>
          <p class="lede">最近 50 条，按发布时间倒序。<br>把值得留下的阅读，摊在一张桌面上。</p>
        </div>
      </section>

      <section class="content">
        <div class="filter-bar">
          <label class="filter">
            <span class="mars-kicker">Filter</span>
            <select v-model="filterFeedId">
              <option value="">全部源</option>
              <option v-for="feed in feeds" :key="feed.id" :value="feed.id">
                {{ optionLabel(feed) }}
              </option>
            </select>
          </label>
          <p class="count"><span>{{ total }}</span> entries</p>
        </div>

        <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>

        <p v-else-if="loading && items.length === 0" class="state">加载中…</p>

        <div v-else-if="items.length === 0" class="empty">
          <p class="empty-title">这里还没有内容。</p>
          <p class="hint">先到「管理订阅源」添加一个 RSS 地址，添加后点刷新即可抓取。</p>
          <NuxtLink class="cta" to="/rss/feeds">去添加订阅源 ↗</NuxtLink>
        </div>

        <ol v-else class="reading-list">
          <li v-for="(item, index) in items" :key="item.id" class="row">
            <span class="row-index">{{ String(index + 1).padStart(2, '0') }}</span>
            <div class="row-main">
              <a
                v-if="isSafeExternalLink(item.link)"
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
            </div>
            <span class="row-arrow" aria-hidden="true">↗</span>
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

.content {
  border-top: 1px solid var(--line-strong);
}

.filter-bar {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 1rem;
  padding: 0.9rem 0;
  border-bottom: 1px solid var(--line);
  flex-wrap: wrap;
}

.filter {
  display: flex;
  align-items: baseline;
  gap: 0.8rem;
}

select {
  min-width: 9rem;
  padding: 0.18rem 1.4rem 0.22rem 0;
  border: 0;
  border-bottom: 1px solid var(--line-strong);
  border-radius: 0;
  background-color: transparent;
  color: var(--ink);
  font: inherit;
  font-size: 0.76rem;
  cursor: pointer;
}

select:focus {
  border-color: var(--accent);
  outline: 0;
}

.count {
  display: flex;
  align-items: baseline;
  gap: 0.38rem;
  margin: 0;
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.56rem;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

.count span {
  color: var(--accent);
  font-family: var(--font-display);
  font-size: 1.45rem;
  font-weight: 400;
  letter-spacing: -0.04em;
  line-height: 1;
}

.reading-list {
  display: flex;
  flex-direction: column;
  gap: 0;
  margin: 0;
  padding: 0;
  list-style: none;
}

.row {
  display: grid;
  grid-template-columns: 2.2rem minmax(0, 1fr) 1.5rem;
  gap: clamp(0.8rem, 2vw, 1.5rem);
  align-items: start;
  padding: 1.25rem 0;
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
  padding-top: 0.36rem;
  color: var(--accent);
  font-family: var(--font-mono);
  font-size: 0.56rem;
  letter-spacing: 0.06em;
}

.row-main {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
  min-width: 0;
}

.title {
  color: var(--ink);
  font-family: var(--font-display);
  font-size: clamp(1.15rem, 1.7vw, 1.42rem);
  font-weight: 400;
  letter-spacing: -0.02em;
  line-height: 1.35;
  text-decoration: none;
}

a.title:hover {
  color: var(--accent);
}

.summary {
  margin: 0;
  color: var(--muted);
  font-size: 0.78rem;
  line-height: 1.7;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.meta {
  display: flex;
  align-items: center;
  gap: 0.42rem;
  margin: 0;
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.55rem;
  letter-spacing: 0.03em;
}

.feed {
  color: var(--ink-soft);
}

.dot {
  color: var(--line-strong);
}

.row-arrow {
  padding-top: 0.25rem;
  color: var(--muted);
  font-family: var(--font-display);
  font-size: 1.05rem;
  opacity: 0;
  transition:
    color 160ms ease,
    opacity 160ms ease,
    transform 160ms ease;
}

.row:hover .row-arrow {
  color: var(--accent);
  opacity: 1;
  transform: translate(2px, -2px);
}

.state {
  margin: 0;
  padding: 2rem 0;
  color: var(--muted);
  font-size: 0.74rem;
}

.empty {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 0.6rem;
  padding: clamp(2rem, 5vw, 4rem) 0;
}

.empty-title {
  margin: 0;
  color: var(--ink);
  font-family: var(--font-display);
  font-size: 1.5rem;
}

.hint {
  max-width: 30rem;
  margin: 0;
  color: var(--muted);
  font-size: 0.76rem;
  line-height: 1.7;
}

.cta {
  align-self: flex-start;
  margin-top: 0.5rem;
  padding-bottom: 0.1rem;
  border-bottom: 1px solid var(--accent);
  color: var(--accent);
  font-size: 0.72rem;
  text-decoration: none;
}

.cta:hover {
  color: var(--accent-deep);
}

.error {
  margin: 0;
  padding: 0.9rem 0;
  color: var(--danger);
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

  .row-arrow {
    display: none;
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

  .row:hover {
    padding-inline: 0;
    background: transparent;
  }
}
</style>
