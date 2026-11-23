export interface WorldClockZone {
  id: string
  timezone: string
}

export interface ClockReading {
  date: string
  time: string
  display: string
  timestamp: string
  hour: number
  minute: number
  second: number
}

export const COMMON_TIMEZONES = [
  'Asia/Shanghai',
  'Asia/Hong_Kong',
  'Asia/Taipei',
  'Asia/Tokyo',
  'Asia/Seoul',
  'Asia/Singapore',
  'Asia/Bangkok',
  'Asia/Kolkata',
  'Asia/Dubai',
  'Europe/London',
  'Europe/Paris',
  'Europe/Berlin',
  'Europe/Moscow',
  'America/New_York',
  'America/Chicago',
  'America/Denver',
  'America/Los_Angeles',
  'America/Sao_Paulo',
  'Australia/Sydney',
  'Australia/Perth',
  'Pacific/Auckland',
  'Africa/Cairo',
  'Africa/Johannesburg',
  'UTC',
] as const

const CITY_NAMES: Record<string, string> = {
  'Asia/Shanghai': '上海',
  'Asia/Hong_Kong': '香港',
  'Asia/Taipei': '台北',
  'Asia/Tokyo': '东京',
  'Asia/Seoul': '首尔',
  'Asia/Singapore': '新加坡',
  'Asia/Bangkok': '曼谷',
  'Asia/Kolkata': '新德里',
  'Asia/Dubai': '迪拜',
  'Europe/London': '伦敦',
  'Europe/Paris': '巴黎',
  'Europe/Berlin': '柏林',
  'Europe/Moscow': '莫斯科',
  'America/New_York': '纽约',
  'America/Chicago': '芝加哥',
  'America/Denver': '丹佛',
  'America/Los_Angeles': '洛杉矶',
  'America/Sao_Paulo': '圣保罗',
  'Australia/Sydney': '悉尼',
  'Australia/Perth': '珀斯',
  'Pacific/Auckland': '奥克兰',
  'Africa/Cairo': '开罗',
  'Africa/Johannesburg': '约翰内斯堡',
  UTC: '协调世界时',
}

const ERROR_MESSAGES: Record<string, string> = {
  validation_failed: '参数不合法',
  invalid_credentials: '邮箱或密码错误',
  unauthorized: '登录已过期，请重新登录',
  forbidden: '没有权限执行该操作',
  not_found: '时区不存在，可能已被移除',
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

export function worldClockErrorMessage(error: unknown, fallback: string): string {
  const { code, message } = apiError(error)
  if (!code) return fallback
  if ((code === 'validation_failed' || code === 'conflict') && message) return message
  return ERROR_MESSAGES[code] ?? fallback
}

export function timeZoneCity(timezone: string): string {
  if (CITY_NAMES[timezone]) return CITY_NAMES[timezone]
  const segments = timezone.split('/').filter(Boolean)
  const city = segments[segments.length - 1] ?? timezone
  return city.replace(/_/g, ' ')
}

export function timeZoneOptionLabel(timezone: string): string {
  return timeZoneCity(timezone) + ' · ' + timezone
}

export function supportedTimezones(): string[] {
  const intl = Intl as typeof Intl & { supportedValuesOf?: (key: string) => string[] }
  if (typeof intl.supportedValuesOf !== 'function') return []
  try {
    return intl.supportedValuesOf.call(Intl, 'timeZone')
  } catch {
    return []
  }
}

const formatterCache = new Map<string, Intl.DateTimeFormat>()

function clockFormatter(timezone: string): Intl.DateTimeFormat {
  const cached = formatterCache.get(timezone)
  if (cached) return cached
  const formatter = new Intl.DateTimeFormat('en-US', {
    timeZone: timezone,
    calendar: 'gregory',
    numberingSystem: 'latn',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  })
  formatterCache.set(timezone, formatter)
  return formatter
}

/**
 * 用 Intl 而不是自己加减 UTC 偏移：夏令时切换当天，固定偏移会算错一小时。
 * 返回格式按产品约定：YYYY-MM-DD HH-mm-ss。
 */
export function readClock(at: Date, timezone: string): ClockReading | null {
  try {
    const values: Record<string, string> = {}
    for (const part of clockFormatter(timezone).formatToParts(at)) {
      if (part.type !== 'literal') values[part.type] = part.value
    }
    const year = (values.year ?? '').padStart(4, '0')
    const month = (values.month ?? '').padStart(2, '0')
    const day = (values.day ?? '').padStart(2, '0')
    const hour = Number(values.hour)
    const minute = Number(values.minute)
    const second = Number(values.second)
    if (!year || !month || !day || !Number.isFinite(hour) || !Number.isFinite(minute) || !Number.isFinite(second)) {
      return null
    }
    const date = year + '-' + month + '-' + day
    const time = [hour, minute, second].map(value => String(value).padStart(2, '0')).join('-')
    return {
      date,
      time,
      display: date + ' ' + time,
      timestamp: date + 'T' + time.replace(/-/g, ':'),
      hour,
      minute,
      second,
    }
  } catch {
    return null
  }
}

export function timeZoneOffsetLabel(timezone: string, at: Date): string {
  try {
    const formatter = new Intl.DateTimeFormat('en-US', {
      timeZone: timezone,
      timeZoneName: 'shortOffset',
    })
    const name = formatter.formatToParts(at).find(part => part.type === 'timeZoneName')?.value ?? ''
    return name.replace(/^GMT/, 'UTC')
  } catch {
    return ''
  }
}

interface ZonesSnapshot {
  zones: WorldClockZone[]
  error: string
}

export async function useWorldClock() {
  const authorizedFetch = useAuthorizedFetch()

  const asyncData = useAsyncData<ZonesSnapshot>(
    'world-clock:zones',
    async () => {
      try {
        const data = await authorizedFetch<{ zones: WorldClockZone[] }>('/api/world-clock/zones')
        return { zones: data.zones, error: '' }
      } catch (error: unknown) {
        return { zones: [], error: worldClockErrorMessage(error, '世界时钟加载失败，请稍后重试') }
      }
    },
    { default: (): ZonesSnapshot => ({ zones: [], error: '' }) },
  )

  // 首屏 SSR 的关键：等数据落定再渲染，客户端水合直接复用 payload。
  await asyncData

  const zones = computed<WorldClockZone[]>(() => asyncData.data.value.zones)
  const loadError = computed<string>(() => asyncData.data.value.error)
  const loading = computed<boolean>(() => asyncData.pending.value === true)

  async function reload(): Promise<void> {
    await asyncData.refresh()
  }

  async function addZone(timezone: string): Promise<void> {
    await authorizedFetch<{ zone: WorldClockZone }>('/api/world-clock/zones', {
      method: 'POST',
      body: { timezone },
    })
    await reload()
  }

  async function deleteZone(id: string): Promise<void> {
    await authorizedFetch('/api/world-clock/zones/' + encodeURIComponent(id), { method: 'DELETE' })
    await reload()
  }

  return { zones, loading, loadError, reload, addZone, deleteZone }
}
