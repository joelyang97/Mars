export type CalendarHoliday = '' | 'holiday' | 'workday'

export interface CalendarDay {
  date: string
  inMonth: boolean
  isToday: boolean
  lunarLabel: string
  jieQi: string
  holiday: CalendarHoliday
}

export interface CalendarMonth {
  year: number
  month: number
  today: string
  hasHolidayData: boolean
  days: CalendarDay[]
}

const MIN_YEAR = 2000
const MAX_YEAR = 2100

export function calendarErrorMessage(error: unknown, fallback: string): string {
  return formatApiErrorMessage(error, fallback, {
    passthroughCodes: ['validation_failed'],
  })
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
  const minIndex = MIN_YEAR * 12
  const maxIndex = MAX_YEAR * 12 + 11
  const clamped = Math.min(maxIndex, Math.max(minIndex, index))
  return { year: Math.floor(clamped / 12), month: (clamped % 12) + 1 }
}

const SHANGHAI_OFFSET_MS = 8 * 60 * 60 * 1000

function shanghaiMonth(): { year: number; month: number } {
  const shifted = new Date(Date.now() + SHANGHAI_OFFSET_MS)
  return { year: shifted.getUTCFullYear(), month: shifted.getUTCMonth() + 1 }
}

interface MonthSnapshot {
  month: CalendarMonth | null
  error: string
}

export async function useCalendar() {
  const authorizedFetch = useAuthorizedFetch()

  const currentMonthKey = () => {
    const { year, month } = shanghaiMonth()
    return monthKey(year, month)
  }
  const initialKey = useState('calendar:initial-month', currentMonthKey)
  const anchor = ref(import.meta.server || useNuxtApp().isHydrating ? initialKey.value : currentMonthKey())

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
        return { month: null, error: calendarErrorMessage(error, '日历加载失败，请稍后重试') }
      }
    },
    { default: (): MonthSnapshot => ({ month: null, error: '' }) },
  )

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
    const nextKey = monthKey(next.year, next.month)
    if (nextKey === anchor.value) return
    anchor.value = nextKey
  }

  async function goToday(): Promise<void> {
    const today = month.value?.today ?? ''
    const fallback = shanghaiMonth()
    const targetKey = today ? today.slice(0, 7) : monthKey(fallback.year, fallback.month)
    if (targetKey === anchor.value) {
      await reload()
      return
    }
    anchor.value = targetKey
  }

  return { month, loading, loadError, view, navigate, goToday, reload }
}
