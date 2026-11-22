import type { Ref } from 'vue'

export interface RssFeed {
  id: string
  url: string
  title: string
  lastFetchedAt: string | null
  lastError: string
  itemCount: number
}

export interface RssItem {
  id: string
  title: string
  summary: string
  link: string
  publishedAt: string
  feedId: string
  feedTitle: string
}

export interface RssRefreshResult {
  feedId: string
  added: number
  total: number
  error: string
}

export interface RssItemList {
  items: RssItem[]
  total: number
}

// code 取自后端 errs.Code，是稳定契约；message 只用于展示，不参与控制流
const RSS_ERROR_MESSAGES: Record<string, string> = {
  validation_failed: '参数不合法',
  invalid_credentials: '邮箱或密码错误',
  unauthorized: '登录已过期，请重新登录',
  forbidden: '没有权限执行该操作',
  not_found: '订阅源不存在，可能已被删除',
  conflict: '操作冲突，请稍后重试',
  too_many_requests: '操作太频繁，请稍后再试',
  internal: '服务异常，请稍后重试',
}

interface ApiError {
  code: string
  message: string
}

function apiError(error: unknown): ApiError {
  const data = (error as { data?: { error?: { code?: unknown; message?: unknown } } }).data
  return {
    code: typeof data?.error?.code === 'string' ? data.error.code : '',
    message: typeof data?.error?.message === 'string' ? data.error.message : '',
  }
}

export function rssErrorMessage(error: unknown, fallback: string): string {
  const { code, message } = apiError(error)
  if (!code) return fallback
  // validation/conflict 的具体原因由后端 message 给出（重复源、数量上限、刷新忙等），
  // 直接展示比在前端猜测更准确。
  if ((code === 'validation_failed' || code === 'conflict') && message) return message
  return RSS_ERROR_MESSAGES[code] ?? fallback
}

// 相对时间：订阅列表要的是「多久以前」，跨 30 天后退成日期
export function formatRelativeTime(iso: string, now: Date = new Date()): string {
  const at = Date.parse(iso)
  if (Number.isNaN(at)) return ''
  const diff = now.getTime() - at
  if (diff <= 0) return '刚刚'
  const minutes = Math.floor(diff / 60000)
  if (minutes < 1) return '刚刚'
  if (minutes < 60) return minutes + ' 分钟前'
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return hours + ' 小时前'
  const days = Math.floor(hours / 24)
  if (days < 30) return days + ' 天前'
  return iso.slice(0, 10)
}

export function feedLabel(feed: RssFeed): string {
  return feed.title.trim() || feed.url
}

interface FeedsSnapshot {
  feeds: RssFeed[]
  error: string
}

// key 必须全应用唯一：查看页与管理页各持一份缓存，否则两页之间跳转会复用旧数据
export async function useRssFeeds(key: string = 'rss:feeds:view') {
  // SSR 必须用 useRequestFetch 才会带上浏览器发来的 Cookie，否则服务端渲染成未登录。
  // 它同时负责 401 的会话失效跳转。
  const authorizedFetch = useAuthorizedFetch()

  const asyncData = useAsyncData<FeedsSnapshot>(
    key,
    async () => {
      try {
        const data = await authorizedFetch<{ feeds: RssFeed[] }>('/api/rss/feeds')
        return { feeds: data.feeds, error: '' }
      } catch (error: unknown) {
        return { feeds: [], error: rssErrorMessage(error, '订阅源加载失败，请稍后重试') }
      }
    },
    { default: (): FeedsSnapshot => ({ feeds: [], error: '' }) },
  )

  // 首屏 SSR 的关键：等数据落定再渲染，客户端水合直接复用 payload
  await asyncData

  const feeds = computed<RssFeed[]>(() => asyncData.data.value.feeds)
  const loadError = computed<string>(() => asyncData.data.value.error)
  const loading = computed<boolean>(() => asyncData.pending.value === true)

  async function reload(): Promise<void> {
    await asyncData.refresh()
  }

  // 写操作只由用户点击触发；统一走 authorizedFetch，会话过期时也会回到登录页。
  async function createFeed(url: string): Promise<void> {
    await authorizedFetch<{ feed: RssFeed }>('/api/rss/feeds', { method: 'POST', body: { url } })
    await reload()
  }

  async function deleteFeed(id: string): Promise<void> {
    await authorizedFetch('/api/rss/feeds/' + encodeURIComponent(id), { method: 'DELETE' })
    await reload()
  }

  async function refreshFeed(id: string): Promise<RssRefreshResult> {
    const res = await authorizedFetch<{ result: RssRefreshResult }>(
      '/api/rss/feeds/' + encodeURIComponent(id) + '/refresh',
      { method: 'POST' },
    )
    await reload()
    return res.result
  }

  async function refreshAll(): Promise<RssRefreshResult[]> {
    const res = await authorizedFetch<{ results: RssRefreshResult[] }>('/api/rss/refresh', { method: 'POST' })
    await reload()
    return res.results
  }

  return { feeds, loading, loadError, reload, createFeed, deleteFeed, refreshFeed, refreshAll }
}

export interface UseRssItemsOptions {
  // 每个使用点一个唯一 key：主页卡片与 /rss 列表各自缓存，互不覆盖
  key: string
  limit: number
  filter?: Ref<string>
}

interface ItemsSnapshot {
  items: RssItem[]
  total: number
  error: string
}

export async function useRssItems(options: UseRssItemsOptions) {
  const authorizedFetch = useAuthorizedFetch()

  const asyncData = useAsyncData<ItemsSnapshot>(
    options.key,
    async () => {
      const query: Record<string, string | number> = { limit: options.limit }
      const feedId = options.filter ? options.filter.value : ''
      if (feedId) query.feedId = feedId
      try {
        const data = await authorizedFetch<RssItemList>('/api/rss/items', { query })
        return { items: data.items, total: data.total, error: '' }
      } catch (error: unknown) {
        return { items: [], total: 0, error: rssErrorMessage(error, '订阅内容加载失败，请稍后重试') }
      }
    },
    {
      default: (): ItemsSnapshot => ({ items: [], total: 0, error: '' }),
      watch: options.filter ? [options.filter] : [],
    },
  )

  await asyncData

  const items = computed<RssItem[]>(() => asyncData.data.value.items)
  const total = computed<number>(() => asyncData.data.value.total)
  const loadError = computed<string>(() => asyncData.data.value.error)
  const loading = computed<boolean>(() => asyncData.pending.value === true)

  async function reload(): Promise<void> {
    await asyncData.refresh()
  }

  return { items, total, loading, loadError, reload }
}

// 主页卡片只要最新 10 条，单独一个 key，不和列表页共用缓存
export async function useRssLatest() {
  return useRssItems({ key: 'rss:latest', limit: 10 })
}
