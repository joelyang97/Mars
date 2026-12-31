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

export interface RecurrencePreviewPayload {
  recurrence: TodoRecurrence
  startDate?: string | null
  activeFrom?: string | null
  endDate?: string | null
  count?: number
}

export interface RecurrencePreviewResult {
  dates: string[]
  recurrenceSummary: string
}

export interface RecurrencePreviewDraft {
  recurrence: TodoRecurrence
  startDate?: string | null
  endDate?: string | null
  editingStartDate?: string | null
  editingActiveFrom?: string | null
  count?: number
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

export function buildRecurrencePreviewPayload(draft: RecurrencePreviewDraft): RecurrencePreviewPayload {
  const startDate = draft.startDate?.trim() || null
  const endDate = draft.endDate?.trim() || null
  const editingStartDate = draft.editingStartDate?.trim() || null
  const editingActiveFrom = draft.editingActiveFrom?.trim() || null
  const activeFrom =
    editingStartDate && editingActiveFrom && startDate === editingStartDate
      ? editingActiveFrom
      : null

  return {
    recurrence: draft.recurrence,
    startDate,
    activeFrom,
    endDate,
    count: draft.count ?? 4,
  }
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

export function toIntOrZero(value: unknown): number {
  if (typeof value === 'number' && Number.isFinite(value)) return Math.trunc(value)
  if (typeof value === 'string' && value.trim() !== '') {
    const n = Number(value)
    if (Number.isFinite(n)) return Math.trunc(n)
  }
  return 0
}

export function shanghaiTodayISO(): string {
  const shifted = new Date(Date.now() + 8 * 60 * 60 * 1000)
  return formatUtcDate(shifted)
}
