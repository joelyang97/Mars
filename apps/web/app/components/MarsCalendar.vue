<script setup lang="ts">
import type { CalendarDay, CalendarMonth } from '~/composables/useCalendar'
import type { TodoEntry } from '~/utils/todo'

const props = defineProps<{
  month: CalendarMonth | null
  loading: boolean
  error: string
  entriesByDate: Record<string, TodoEntry[]>
  busyKey: string
  navigate: (delta: number) => Promise<void>
  goToday: () => Promise<void>
  quickAdd: (input: { date: string; title: string; note: string }) => Promise<void>
  toggleEntry: (entry: TodoEntry) => Promise<void>
  skipEntry: (entry: TodoEntry) => Promise<void>
  rescheduleEntry: (entry: TodoEntry, effectiveDate: string) => Promise<void>
}>()

const emit = defineEmits<{
  openRecurring: [date: string]
}>()

const WEEKDAYS = ['日', '一', '二', '三', '四', '五', '六'] as const
const WEEKDAY_NAMES = ['星期日', '星期一', '星期二', '星期三', '星期四', '星期五', '星期六'] as const

const days = computed<CalendarDay[]>(() => props.month?.days ?? [])
const holidayFallback = computed<boolean>(
  () => props.month !== null && !props.month.hasHolidayData,
)

const selectedDate = ref('')

const viewLabel = computed<string>(() => {
  const m = props.month
  return m ? `${m.year} 年 ${m.month} 月` : '加载中'
})
const atMinMonth = computed<boolean>(() => props.month !== null && props.month.year <= 2000 && props.month.month <= 1)
const atMaxMonth = computed<boolean>(() => props.month !== null && props.month.year >= 2100 && props.month.month >= 12)

function entriesFor(date: string): TodoEntry[] {
  return props.entriesByDate[date] ?? []
}

function weekdayIndex(iso: string): number {
  const [year, month, day] = iso.split('-').map(Number)
  if (!year || !month || !day) return -1
  return new Date(Date.UTC(year, month - 1, day)).getUTCDay()
}

function weekdayLabel(iso: string): string {
  return WEEKDAY_NAMES[weekdayIndex(iso)] ?? ''
}

function dayNumber(iso: string): string {
  return String(Number(iso.slice(8, 10)))
}

function dayAriaLabel(day: CalendarDay): string {
  const parts = [`${day.date} ${weekdayLabel(day.date)}`]
  if (day.jieQi) {
    parts.push(day.jieQi)
    if (day.lunarLabel && day.lunarLabel !== day.jieQi) parts.push(`农历${day.lunarLabel}`)
  } else if (day.lunarLabel) {
    parts.push(`农历${day.lunarLabel}`)
  }
  if (day.holiday) parts.push(day.holiday === 'holiday' ? '休息日' : '调休上班')
  parts.push(`${entriesFor(day.date).length} 个待办`)
  return parts.join('，')
}

function dayClass(day: CalendarDay): Record<string, boolean> {
  const weekday = weekdayIndex(day.date)
  return {
    'is-out': !day.inMonth,
    'is-today': day.isToday,
    'is-selected': day.date === selectedDate.value,
    'is-weekend': weekday === 0 || weekday === 6,
  }
}

function lunarClass(day: CalendarDay): string {
  return day.lunarLabel.endsWith('月') ? 'lunar lunar-first' : 'lunar'
}

watch(
  () => props.month,
  (m) => {
    if (!m) return
    if (m.days.some((day) => day.date === selectedDate.value)) return
    const todayCell = m.days.find((day) => day.date === m.today)
    selectedDate.value = todayCell?.date ?? m.days.find((day) => day.inMonth)?.date ?? ''
  },
  { immediate: true },
)

const selectedDay = computed<CalendarDay | null>(
  () => props.month?.days.find((day) => day.date === selectedDate.value) ?? null,
)
const selectedEntries = computed<TodoEntry[]>(() =>
  selectedDay.value ? entriesFor(selectedDay.value.date) : [],
)

const title = ref('')
const note = ref('')
const submitting = ref(false)
const formError = ref('')
const rescheduleKey = ref('')
const rescheduleDate = ref('')

function startReschedule(entry: TodoEntry): void {
  rescheduleKey.value = entry.entryKey
  rescheduleDate.value = entry.effectiveDate ?? selectedDate.value
}

async function confirmReschedule(entry: TodoEntry): Promise<void> {
  if (!rescheduleDate.value) return
  formError.value = ''
  try {
    await props.rescheduleEntry(entry, rescheduleDate.value)
    rescheduleKey.value = ''
  } catch (error: unknown) {
    formError.value = todoErrorMessage(error, '单期改期失败')
  }
}

const canSubmit = computed<boolean>(
  () => title.value.trim().length > 0 && selectedDate.value.length > 0 && !submitting.value,
)

function select(day: CalendarDay): void {
  selectedDate.value = day.date
  formError.value = ''
}

async function submit(): Promise<void> {
  if (!canSubmit.value) return
  submitting.value = true
  formError.value = ''
  try {
    await props.quickAdd({
      date: selectedDate.value,
      title: title.value.trim(),
      note: note.value.trim(),
    })
    title.value = ''
    note.value = ''
  } catch (error: unknown) {
    formError.value = todoErrorMessage(error, '新增待办失败，请稍后重试')
  } finally {
    submitting.value = false
  }
}

async function shift(delta: number): Promise<void> {
  formError.value = ''
  await props.navigate(delta)
}

async function toToday(): Promise<void> {
  formError.value = ''
  const today = days.value.find((day) => day.isToday)
  if (today) select(today)
  await props.goToday()
}

function isOverdue(entry: TodoEntry): boolean {
  const today = props.month?.today ?? ''
  return Boolean(today && entry.status === 'pending' && entry.effectiveDate && entry.effectiveDate < today)
}
</script>

<template>
  <section class="dashboard-panel calendar">
    <header class="dashboard-heading">
      <h2>日历</h2>
      <div class="nav">
        <button type="button" class="icon" aria-label="上一月" :disabled="atMinMonth" @click="shift(-1)">‹</button>
        <span class="view">{{ viewLabel }}</span>
        <button type="button" class="icon" aria-label="下一月" :disabled="atMaxMonth" @click="shift(1)">›</button>
        <button type="button" class="today" @click="toToday">今天</button>
      </div>
    </header>

    <p v-if="props.error" class="error" role="alert">{{ props.error }}</p>
    <p v-if="!props.month" class="state">{{ props.loading ? '加载中…' : '暂无数据' }}</p>

    <div v-else class="body" :class="{ busy: props.loading }">
      <div class="calendar-main">
        <div class="weekdays">
          <span v-for="w in WEEKDAYS" :key="w">{{ w }}</span>
        </div>

        <div class="grid">
          <button
            v-for="day in days"
            :key="day.date"
            type="button"
            class="day"
            :class="dayClass(day)"
            :aria-label="dayAriaLabel(day)"
            :aria-pressed="day.date === selectedDate"
            @click="select(day)"
          >
            <span class="top">
              <span class="num">{{ dayNumber(day.date) }}</span>
              <span v-if="day.holiday" class="mark" :class="day.holiday">
                {{ day.holiday === 'holiday' ? '休' : '班' }}
              </span>
            </span>
            <span v-if="day.jieQi" class="jieqi">{{ day.jieQi }}</span>
            <span v-else :class="lunarClass(day)">{{ day.lunarLabel }}</span>
            <span v-if="entriesFor(day.date).length" class="day-events">
              <span
                class="day-event"
                :class="{
                  done: entriesFor(day.date)[0]?.status === 'completed',
                  overdue: entriesFor(day.date)[0] && isOverdue(entriesFor(day.date)[0]!),
                }"
              >
                <template v-if="entriesFor(day.date)[0]?.status === 'completed'">✓ </template>
                <template v-if="entriesFor(day.date)[0]?.kind === 'recurring'">↻ </template>
                {{ entriesFor(day.date)[0]?.title }}
              </span>
              <span v-if="entriesFor(day.date).length > 1" class="more">+{{ entriesFor(day.date).length - 1 }}</span>
            </span>
          </button>
        </div>

        <p v-if="holidayFallback" class="notice">节假日数据暂不可用，当前只显示公历与农历。</p>
      </div>

      <aside class="detail">
        <template v-if="selectedDay">
          <div class="selected-date">
            <span class="selected-number">{{ dayNumber(selectedDay.date) }}</span>
            <div class="selected-copy">
              <h3 :title="selectedDay.date">
                <template v-if="!selectedDay.inMonth">{{ Number(selectedDay.date.slice(5, 7)) }} 月 · </template>
                {{ weekdayLabel(selectedDay.date) }}
              </h3>
              <p class="detail-sub">
                {{ selectedDay.lunarLabel }}<template v-if="selectedDay.jieQi && selectedDay.jieQi !== selectedDay.lunarLabel"> · {{ selectedDay.jieQi }}</template>
              </p>
            </div>
          </div>
          <p v-if="selectedDay.holiday" class="badge" :class="selectedDay.holiday">
            {{ selectedDay.holiday === 'holiday' ? '休' : '班' }}
          </p>

          <ul v-if="selectedEntries.length" class="events">
            <li v-for="entry in selectedEntries" :key="entry.entryKey" :class="{ done: entry.status === 'completed' }">
              <button
                type="button"
                class="chk"
                :class="{ checked: entry.status === 'completed' }"
                :aria-label="(entry.status === 'completed' ? '取消完成 ' : '完成 ') + entry.title"
                :disabled="props.busyKey === entry.entryKey"
                @click="props.toggleEntry(entry)"
              >
                <template v-if="entry.status === 'completed'">✓</template>
              </button>
              <span class="event-main">
                <span class="event-title">{{ entry.title }}</span>
                <span v-if="entry.note" class="event-note">{{ entry.note }}</span>
                <span v-if="entry.recurrenceSummary || entry.tags.length" class="event-meta">
                  <span v-if="entry.recurrenceSummary" class="rec-chip">↻ {{ entry.recurrenceSummary }}</span>
                  <span v-for="t in entry.tags" :key="t.id" class="tag-dot">
                    <i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}
                  </span>
                </span>
                <span v-if="entry.kind === 'recurring' && entry.status === 'pending'" class="occ-actions">
                  <button type="button" class="mini-link" :disabled="props.busyKey === entry.entryKey" @click="startReschedule(entry)">改期</button>
                  <button type="button" class="mini-link" :disabled="props.busyKey === entry.entryKey" @click="props.skipEntry(entry)">跳过本期</button>
                </span>
                <span v-if="rescheduleKey === entry.entryKey" class="occ-resched">
                  <input v-model="rescheduleDate" type="date" min="2000-01-01" max="2100-12-31">
                  <button type="button" class="mini-link accent" @click="confirmReschedule(entry)">确定</button>
                  <button type="button" class="mini-link" @click="rescheduleKey = ''">取消</button>
                </span>
              </span>
            </li>
          </ul>
          <p v-else class="empty">这一天还没有待办</p>

          <form class="form" @submit.prevent="submit">
            <input
              v-model="title"
              type="text"
              maxlength="100"
              placeholder="快速新增当天待办…"
              aria-label="待办标题"
              :disabled="submitting"
            >
            <input
              v-model="note"
              type="text"
              maxlength="500"
              placeholder="备注（可选）"
              aria-label="待办备注（可选）"
              :disabled="submitting"
            >
            <div class="form-actions">
              <button type="submit" class="btn-submit" :disabled="!canSubmit">{{ submitting ? '保存中…' : '快速新增' }}</button>
              <button type="button" class="btn-rec" @click="emit('openRecurring', selectedDay.date)">设周期</button>
            </div>
          </form>

          <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        </template>
        <p v-else class="empty">选择一天查看待办</p>
      </aside>
    </div>
  </section>
</template>

<style scoped>
.calendar { align-self: start; }
.nav { display: flex; align-items: center; gap: 0.4rem; }
.icon {
  width: 32px; height: 32px; font: inherit; font-size: 1.4rem; line-height: 1;
  border: 1px solid transparent; border-radius: var(--radius-sm);
  background: transparent; color: var(--ink-soft); cursor: pointer;
}
.icon:hover:not(:disabled) { border-color: var(--accent); background: var(--accent-soft); color: var(--accent-deep); }
.icon:disabled { opacity: 0.4; cursor: default; }
.view { min-width: 7rem; font-size: 1rem; font-weight: 600; text-align: center; }
.today {
  margin-left: 0.25rem; padding: 4px 14px; font: inherit; font-size: 0.875rem; font-weight: 600;
  border: 1px solid var(--line-strong); border-radius: var(--radius-sm);
  background: transparent; color: var(--ink-soft); cursor: pointer;
}
.today:hover { border-color: var(--accent); background: var(--accent-soft); color: var(--accent-deep); }

.body { display: grid; grid-template-columns: minmax(0, 1fr) clamp(200px, 31%, 242px); gap: 10px; }
.body.busy { opacity: 0.55; }
.calendar-main { min-width: 0; }
.weekdays {
  display: grid; grid-template-columns: repeat(7, minmax(0, 1fr));
  background: var(--paper); border: 1px solid var(--line); border-bottom: none;
  border-radius: var(--radius-sm) var(--radius-sm) 0 0;
}
.weekdays span { padding: 5px 0; font-size: 0.8125rem; text-align: center; }
.grid {
  display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); grid-auto-rows: 1fr;
  gap: 1px; overflow: hidden; border: 1px solid var(--line);
  border-radius: 0 0 var(--radius-sm) var(--radius-sm); background: var(--line);
}
.day {
  display: flex; flex-direction: column; align-items: flex-start; min-width: 0; min-height: 58px;
  padding: 4px clamp(3px, 0.45vw, 7px); font: inherit; text-align: left;
  border: 0; border-radius: 0; background: var(--paper-raised); color: var(--ink); cursor: pointer;
}
.day:hover { background: #f8fbfc; }
.day.is-out { background: var(--paper); color: var(--muted); }
.day.is-out .num { color: var(--muted); }
.day.is-weekend:not(.is-out) .num { color: #6a8793; }
.day.is-today { box-shadow: inset 0 0 0 1px var(--accent); }
.day.is-today .num { color: var(--accent); font-weight: 700; }
.day.is-selected { background: var(--accent-soft); box-shadow: inset 0 0 0 1px var(--accent); }
.day.is-selected .num { color: var(--accent-deep); }
.top { display: flex; align-items: center; justify-content: space-between; gap: 0.25rem; width: 100%; }
.num { font-family: var(--font-mono); font-size: 0.875rem; font-weight: 600; line-height: 1.2; }
.mark { padding: 0 2px; border-radius: 2px; font-size: 0.625rem; line-height: 1.25; }
.mark.holiday { border: 1px solid #b9d6de; background: var(--accent-soft); color: var(--accent-deep); }
.mark.workday { border: 1px solid #bddacb; background: #e7f3ec; color: var(--success); }
.lunar, .jieqi { max-width: 100%; overflow: hidden; color: var(--ink-soft); font-size: 0.6875rem; line-height: 1.3; text-overflow: ellipsis; white-space: nowrap; }
.lunar-first { font-weight: 600; }
.jieqi { color: var(--warning); }
.day-events { display: flex; gap: 2px; width: 100%; color: var(--accent-deep); font-size: 0.6875rem; line-height: 1.25; }
.day-event { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.day-event.overdue { color: var(--danger); }
.day-event.done { color: var(--muted); text-decoration: line-through; }
.more { flex: none; color: var(--muted); }

.detail { display: flex; flex-direction: column; gap: 10px; min-width: 0; padding: 12px; border-radius: var(--radius-sm); background: var(--paper); }
.selected-date { display: flex; align-items: center; gap: 0.9rem; padding-bottom: 0.8rem; border-bottom: 1px solid var(--line); }
.selected-number { min-width: 1.5ch; font-family: var(--font-display); font-size: 2rem; font-weight: 600; letter-spacing: -0.06em; line-height: 0.78; text-align: center; }
.selected-copy h3 { margin: 0; font-size: 0.9375rem; font-weight: 600; }
.detail-sub { margin: 0.2rem 0 0; color: var(--ink-soft); font-size: 0.8125rem; }
.badge { align-self: flex-start; margin: 0; padding: 0.08rem 0.35rem; border-radius: 2px; font-size: 0.75rem; }
.badge.holiday { background: var(--accent-soft); color: var(--accent-deep); }
.badge.workday { background: #e7f3ec; color: var(--success); }

.events { display: flex; flex-direction: column; gap: 7px; max-height: 196px; margin: 0; padding: 0; overflow: auto; list-style: none; }
.events li { display: flex; align-items: flex-start; gap: 8px; padding: 6px 8px; border-radius: 7px; background: var(--paper-raised); border: 1px solid var(--line); }
.events li.done { opacity: 0.7; }
.events li.done .event-title { color: var(--muted); text-decoration: line-through; }
.chk {
  flex: none; width: 16px; height: 16px; margin-top: 2px; padding: 0;
  border: 1.5px solid var(--line-strong); border-radius: 4px; background: #fff;
  display: inline-flex; align-items: center; justify-content: center;
  font-size: 11px; color: #fff; cursor: pointer;
}
.chk.checked { border-color: var(--success); background: var(--success); }
.event-main { flex: 1; display: flex; flex-direction: column; min-width: 0; gap: 2px; }
.event-title { color: var(--ink); font-size: 0.8125rem; font-weight: 600; line-height: 1.35; word-break: break-word; }
.event-note { color: var(--ink-soft); font-size: 0.74rem; line-height: 1.4; word-break: break-word; }
.event-meta { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 2px; }
.rec-chip { padding: 0 5px; border-radius: 4px; background: var(--accent-soft); color: var(--accent-deep); font-size: 0.68rem; }
.tag-dot { display: inline-flex; align-items: center; gap: 3px; padding: 0 4px; border-radius: 4px; border: 1px solid var(--line); background: var(--paper); font-size: 0.66rem; color: var(--ink-soft); }
.tag-dot i { width: 5px; height: 5px; border-radius: 50%; display: inline-block; }
.occ-actions { display: flex; gap: 8px; margin-top: 3px; }
.mini-link { padding: 0; border: 0; background: transparent; color: var(--ink-soft); font-size: 0.7rem; cursor: pointer; text-decoration: underline; }
.mini-link.accent { color: var(--accent-deep); font-weight: 600; }
.occ-resched { display: flex; align-items: center; gap: 5px; margin-top: 4px; }
.occ-resched input { padding: 2px 5px; font-size: 0.72rem; border: 1px solid var(--line-strong); border-radius: 5px; }

.form { display: flex; flex-direction: column; gap: 0.45rem; margin-top: 0.25rem; }
.form input { width: 100%; padding: 6px 9px; font: inherit; font-size: 0.8125rem; border: 1px solid var(--line); border-radius: var(--radius-sm); background: var(--paper-raised); color: var(--ink); }
.form-actions { display: flex; gap: 6px; }
.btn-submit { flex: 1; padding: 7px; font: inherit; font-size: 0.8125rem; font-weight: 600; border: 1px solid var(--accent); border-radius: var(--radius-sm); background: var(--accent); color: var(--paper-raised); cursor: pointer; }
.btn-submit:disabled { opacity: 0.7; cursor: default; }
.btn-rec { padding: 7px 10px; font: inherit; font-size: 0.8rem; font-weight: 600; border: 1px solid var(--line-strong); border-radius: var(--radius-sm); background: var(--paper-raised); color: var(--accent-deep); cursor: pointer; }
.empty, .notice, .state { margin: 0; color: var(--muted); font-size: 0.8125rem; }
.notice { margin-top: 0.55rem; font-size: 0.75rem; }
.error { margin: 0; color: var(--danger); font-size: 0.8125rem; }

@media (max-width: 767px) {
  .body { grid-template-columns: minmax(0, 1fr); }
}
</style>
