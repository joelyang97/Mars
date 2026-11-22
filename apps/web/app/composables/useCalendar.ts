export interface CalendarEvent {
  id: string
  date: string
  title: string
  note: string
}

export type CalendarHoliday = '' | 'holiday' | 'workday'

export interface CalendarDay {
  date: string
  inMonth: boolean
  isToday: boolean
  lunarLabel: string
  jieQi: string
  holiday: CalendarHoliday
  events: CalendarEvent[]
}

export interface CalendarMonth {
  year: number
  month: number
  today: string
  hasHolidayData: boolean
  days: CalendarDay[]
}

export interface CalendarEventInput {
  date: string
  title: string
  note: string
}

// code 取自 services/api/internal/errs/errs.go 的 8 个常量，是稳定契约；
// message 只用于展示、不参与控制流，缺失时退回本地文案。
const ERROR_MESSAGES: Record<string, string> = {
  validation_failed: '参数不合法',
  invalid_credentials: '邮箱或密码错误',
  unauthorized: '登录已过期，请重新登录',
  forbidden: '没有权限执行该操作',
  not_found: '事件不存在，可能已被删除',
  conflict: '操作冲突，请刷新后重试',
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

export function calendarErrorMessage(error: unknown, fallback: string): string {
  const { code, message } = apiError(error)
  if (!code) return fallback
  // 参数类错误后端 message 已经写明哪一项不合法，直接展示给用户
  if (code === 'validation_failed' && message) return message
  return ERROR_MESSAGES[code] ?? fallback
}

function monthKey(year: number, month: number): string {
  return `${year}-${String(month).padStart(2, '0')}`
}

function parseMonthKey(key: string): { year: number; month: number } {
  const [year, month] = key.split('-')
  return { year: Number(year), month: Number(month) }
}

function shiftMonth(year: number, month: number, delta: number): { year: number; month: number } {
  const index = year * 12 + (month - 1) + delta
  return { year: Math.floor(index / 12), month: (index % 12) + 1 }
}

const SHANGHAI_OFFSET_MS = 8 * 60 * 60 * 1000

// SSR 与浏览器可能在不同时区、不同时钟下渲染。站点按 Asia/Shanghai
// 运行，初始锚点直接用 UTC+8 计算，避免跨月边界出现水合不一致。
function shanghaiMonth(): { year: number; month: number } {
  const shifted = new Date(Date.now() + SHANGHAI_OFFSET_MS)
  return { year: shifted.getUTCFullYear(), month: shifted.getUTCMonth() + 1 }
}

interface MonthSnapshot {
  month: CalendarMonth | null
  error: string
}

export async function useCalendar() {
  // SSR 必须用 useRequestFetch 才会带上浏览器发来的 Cookie，否则服务端渲染成未登录。
  // 它同时负责 401 的会话失效跳转，日历本身不需要再判断一次。
  const authorizedFetch = useAuthorizedFetch()

  // 只把「请求参数」放在本地；页面显示的年份/月份一律取服务端返回的值，
  // 这样服务端与客户端时钟在跨月边界上不一致时也不会渲染出不同月份。
  const initial = shanghaiMonth()
  const anchor = ref(monthKey(initial.year, initial.month))

  // key 带上月份：切换月份后 payload 缓存必须与请求参数一一对应，
  // 否则跨页返回时会先渲染出上一次的月份再跳。
  const asyncData = useAsyncData<MonthSnapshot>(
    computed(() => 'calendar:month:' + anchor.value),
    async () => {
      const { year, month } = parseMonthKey(anchor.value)
      try {
        const data = await authorizedFetch<CalendarMonth>('/api/calendar/month', {
          query: { year, month },
        })
        return { month: data, error: '' }
      } catch (error: unknown) {
        // 加载失败降级成错误文案而不是抛到 Nuxt 错误页，日历只是主页上的一张卡片
        return { month: null, error: calendarErrorMessage(error, '日历加载失败，请稍后重试') }
      }
    },
    { default: (): MonthSnapshot => ({ month: null, error: '' }) },
  )

  // 首屏 SSR 的关键：等数据落定再渲染，客户端水合直接复用 payload，不再闪一下
  await asyncData

  const month = computed<CalendarMonth | null>(() => asyncData.data.value.month)
  const loadError = computed<string>(() => asyncData.data.value.error)
  const loading = computed<boolean>(() => asyncData.pending.value === true)

  const view = computed<{ year: number; month: number }>(
    () => month.value ?? parseMonthKey(anchor.value),
  )

  async function reload(): Promise<void> {
    await asyncData.refresh()
  }

  async function navigate(delta: number): Promise<void> {
    const next = shiftMonth(view.value.year, view.value.month, delta)
    anchor.value = monthKey(next.year, next.month)
    await reload()
  }

  async function goToday(): Promise<void> {
    const today = month.value?.today ?? ''
    // 服务端给的 today 形如 2026-11-21，前 7 位正好是月份锚点
    const fallback = shanghaiMonth()
    anchor.value = today ? today.slice(0, 7) : monthKey(fallback.year, fallback.month)
    await reload()
  }

  // 写接口只由用户点击触发；统一走 authorizedFetch，会话过期时也会回到登录页。
  async function addEvent(input: CalendarEventInput): Promise<void> {
    await authorizedFetch<{ event: CalendarEvent }>('/api/calendar/events', { method: 'POST', body: input })
    await reload()
  }

  async function deleteEvent(id: string): Promise<void> {
    await authorizedFetch(`/api/calendar/events/${encodeURIComponent(id)}`, { method: 'DELETE' })
    await reload()
  }

  return { month, loading, loadError, view, navigate, goToday, addEvent, deleteEvent, reload }
}
