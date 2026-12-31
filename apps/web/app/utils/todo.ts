export type TodoKind = 'once' | 'recurring'
export type TodoStatus = 'pending' | 'completed' | 'skipped'

export type RecurrenceType =
  | 'daily'
  | 'weekly'
  | 'monthly_day'
  | 'monthly_last_day'
  | 'yearly'
  | 'lunar_monthly_day'
  | 'lunar_monthly_last_day'
  | 'lunar_yearly'
  | 'lunar_yearly_last_day'

export interface TodoTag {
  id: string
  name: string
  color: string
  itemCount?: number
}

export interface TodoRecurrence {
  type: RecurrenceType
  interval?: number
  weekdays?: number[]
  month?: number
  dayOfMonth?: number
  lunarMonth?: number
  lunarDay?: number
}

export interface TodoItem {
  id: string
  kind: TodoKind
  title: string
  note: string
  dueDate: string | null
  status: TodoStatus
  completedAt: string | null
  isActive: boolean
  startDate: string | null
  activeFrom: string | null
  endDate: string | null
  recurrence: TodoRecurrence | null
  recurrenceSummary: string
  tags: TodoTag[]
}

export interface TodoEntry {
  entryKey: string
  itemId: string
  kind: TodoKind
  title: string
  note: string
  scheduledDate: string | null
  effectiveDate: string | null
  isRescheduled: boolean
  status: TodoStatus
  completedAt: string | null
  recurrenceSummary: string
  tags: TodoTag[]
}

export interface TodoBoard {
  today: string
  overdue: TodoEntry[]
  todayItems: TodoEntry[]
  upcoming: TodoEntry[]
  undated: TodoEntry[]
}

export interface TodoRecurringRule {
  item: TodoItem
  recurrenceSummary: string
  nextDate: string | null
  overdueCount: number
}

export interface TodoHistoryItem {
  entryKey: string
  itemId: string
  kind: TodoKind
  title: string
  note: string
  scheduledDate: string | null
  effectiveDate: string | null
  status: TodoStatus
  completedAt: string
  recurrenceSummary: string
  tags: TodoTag[]
}

export interface CreateTodoPayload {
  kind: TodoKind
  title: string
  note: string
  dueDate?: string | null
  tagIds: string[]
  startDate?: string | null
  endDate?: string | null
  recurrence?: TodoRecurrence
}

export interface TodoDraft {
  kind: TodoKind
  title: string
  note: string
  dueDate?: string | null
  tagIds?: string[]
  startDate?: string | null
  endDate?: string | null
  recurrence?: TodoRecurrence
}

export const TODO_TAG_COLORS = [
  '#2f7f96',
  '#2f7657',
  '#8a6a37',
  '#a8423a',
  '#616b85',
  '#7c614b',
] as const

export const LUNAR_MONTH_LABELS = [
  '正月', '二月', '三月', '四月', '五月', '六月',
  '七月', '八月', '九月', '十月', '冬月', '腊月',
] as const

export const LUNAR_DAY_LABELS = [
  '初一', '初二', '初三', '初四', '初五', '初六', '初七', '初八', '初九', '初十',
  '十一', '十二', '十三', '十四', '十五', '十六', '十七', '十八', '十九', '二十',
  '廿一', '廿二', '廿三', '廿四', '廿五', '廿六', '廿七', '廿八', '廿九', '三十',
] as const

const WEEKDAY_NAMES = ['日', '一', '二', '三', '四', '五', '六'] as const

export function formatRecurrenceSummary(rule: TodoRecurrence | null | undefined): string {
  if (!rule) return ''
  switch (rule.type) {
    case 'daily': {
      const interval = rule.interval && rule.interval > 1 ? rule.interval : 1
      return interval === 1 ? '公历 · 每天' : `公历 · 每 ${interval} 天`
    }
    case 'weekly': {
      const days = [...new Set(rule.weekdays ?? [])]
        .filter((d) => d >= 0 && d <= 6)
        .sort((a, b) => a - b)
        .map((d) => WEEKDAY_NAMES[d])
      return `公历 · 每周${days.join('、')}`
    }
    case 'monthly_day':
      return `公历 · 每月 ${rule.dayOfMonth ?? 1} 日`
    case 'monthly_last_day':
      return '公历 · 每月最后一天'
    case 'yearly':
      return `公历 · 每年 ${rule.month ?? 1} 月 ${rule.dayOfMonth ?? 1} 日`
    case 'lunar_monthly_day': {
      const d = rule.lunarDay ?? 1
      const label = LUNAR_DAY_LABELS[d - 1] ?? `${d}日`
      return `农历 · 每月${label}（含闰月）`
    }
    case 'lunar_monthly_last_day':
      return '农历 · 每月最后一天（含闰月）'
    case 'lunar_yearly': {
      const m = rule.lunarMonth ?? 1
      const d = rule.lunarDay ?? 1
      const mLabel = LUNAR_MONTH_LABELS[m - 1] ?? `${m}月`
      const dLabel = LUNAR_DAY_LABELS[d - 1] ?? `${d}日`
      return `农历 · 每年${mLabel}${dLabel}`
    }
    case 'lunar_yearly_last_day':
      return '农历 · 每年腊月最后一天（除夕）'
  }
}

export function isLunarRecurrence(type: RecurrenceType): boolean {
  return type.startsWith('lunar_')
}

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

function formatUtcDate(d: Date): string {
  return `${d.getUTCFullYear()}-${pad2(d.getUTCMonth() + 1)}-${pad2(d.getUTCDate())}`
}

function parseUtcDate(iso: string): Date | null {
  const parts = iso.split('-').map(Number)
  if (parts.length !== 3) return null
  const [y, m, d] = parts
  if (!y || !m || !d) return null
  return new Date(Date.UTC(y, m - 1, d))
}

function daysInUtcMonth(year: number, month: number): number {
  return new Date(Date.UTC(year, month, 0)).getUTCDate()
}

export function previewSolarNextDates(
  rule: TodoRecurrence,
  startDate: string,
  endDate: string | null,
  count = 4,
): string[] {
  if (isLunarRecurrence(rule.type)) return []
  const start = parseUtcDate(startDate)
  if (!start) return []
  const end = endDate ? parseUtcDate(endDate) : null
  const out: string[] = []

  if (rule.type === 'daily') {
    const step = Math.max(1, Math.min(365, rule.interval ?? 1))
    const cur = new Date(start.getTime())
    while (out.length < count) {
      if (end && cur > end) break
      out.push(formatUtcDate(cur))
      cur.setUTCDate(cur.getUTCDate() + step)
    }
    return out
  }

  if (rule.type === 'weekly') {
    const set = new Set((rule.weekdays ?? []).filter((d) => d >= 0 && d <= 6))
    if (set.size === 0) return []
    const cur = new Date(start.getTime())
    for (let i = 0; i < 400 && out.length < count; i++) {
      if (end && cur > end) break
      if (set.has(cur.getUTCDay())) out.push(formatUtcDate(cur))
      cur.setUTCDate(cur.getUTCDate() + 1)
    }
    return out
  }

  if (rule.type === 'monthly_day' || rule.type === 'monthly_last_day') {
    let y = start.getUTCFullYear()
    let m = start.getUTCMonth() + 1
    for (let i = 0; i < 60 && out.length < count; i++) {
      const maxD = daysInUtcMonth(y, m)
      const d = rule.type === 'monthly_last_day' ? maxD : Math.min(maxD, Math.max(1, rule.dayOfMonth ?? 1))
      const cand = new Date(Date.UTC(y, m - 1, d))
      if (cand >= start) {
        if (end && cand > end) break
        out.push(formatUtcDate(cand))
      }
      m++
      if (m > 12) {
        m = 1
        y++
      }
    }
    return out
  }

  if (rule.type === 'yearly') {
    const targetM = Math.min(12, Math.max(1, rule.month ?? 1))
    const targetD = Math.min(31, Math.max(1, rule.dayOfMonth ?? 1))
    for (let y = start.getUTCFullYear(); y <= start.getUTCFullYear() + count + 2 && out.length < count; y++) {
      const maxD = daysInUtcMonth(y, targetM)
      const cand = new Date(Date.UTC(y, targetM - 1, Math.min(maxD, targetD)))
      if (cand >= start) {
        if (end && cand > end) break
        out.push(formatUtcDate(cand))
      }
    }
    return out
  }

  return out
}

export function buildCreateTodoPayload(draft: TodoDraft): CreateTodoPayload {
  const title = draft.title.trim()
  const note = draft.note.trim()
  const tagIds = [...new Set((draft.tagIds ?? []).filter(Boolean))]

  if (draft.kind === 'once') {
    const due = draft.dueDate?.trim() || null
    return {
      kind: 'once',
      title,
      note,
      dueDate: due,
      tagIds,
    }
  }

  return {
    kind: 'recurring',
    title,
    note,
    tagIds,
    startDate: draft.startDate?.trim() || null,
    endDate: draft.endDate?.trim() || null,
    recurrence: draft.recurrence,
  }
}

export function groupEntriesByDate<T extends { effectiveDate: string | null }>(
  entries: T[],
): Record<string, T[]> {
  const map: Record<string, T[]> = {}
  for (const e of entries) {
    if (!e.effectiveDate) continue
    const bucket = map[e.effectiveDate]
    if (bucket) {
      bucket.push(e)
    } else {
      map[e.effectiveDate] = [e]
    }
  }
  return map
}

export function shanghaiTodayISO(): string {
  const shifted = new Date(Date.now() + 8 * 60 * 60 * 1000)
  return formatUtcDate(shifted)
}
