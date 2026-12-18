<script setup lang="ts">
import type { CalendarDay, CalendarEvent, CalendarEventInput, CalendarMonth } from '~/composables/useCalendar'

const props = defineProps<{
  month: CalendarMonth | null
  loading: boolean
  error: string
  navigate: (delta: number) => Promise<void>
  goToday: () => Promise<void>
  addEvent: (input: CalendarEventInput) => Promise<void>
  deleteEvent: (id: string) => Promise<void>
}>()

const WEEKDAYS = ['日', '一', '二', '三', '四', '五', '六'] as const
const WEEKDAY_NAMES = ['星期日', '星期一', '星期二', '星期三', '星期四', '星期五', '星期六'] as const

// 模板里不直接用 props.month.xxx，避免依赖模板中的空值收窄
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

// 星期一律用 UTC 算，避免服务端与客户端时区不同渲染出不同结果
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

// 日历格子内部是 "21 / 初三 / 节气" 这类碎片文本，屏幕阅读器拼不出日期，
// 所以每个格子单独给一个完整可读名。
function dayAriaLabel(day: CalendarDay): string {
  const parts = [`${day.date} ${weekdayLabel(day.date)}`]
  if (day.jieQi) {
    parts.push(day.jieQi)
    if (day.lunarLabel && day.lunarLabel !== day.jieQi) parts.push(`农历${day.lunarLabel}`)
  } else if (day.lunarLabel) {
    parts.push(`农历${day.lunarLabel}`)
  }
  if (day.holiday) parts.push(day.holiday === 'holiday' ? '休息日' : '调休上班')
  parts.push(`${day.events.length} 个事件`)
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
  // 农历初一后端返回的是月份名（「正月」「闰六月」），一律以「月」结尾；
  // 其余日子是「九月十六」这类月+日，两者后缀不同，据此加粗与节气/普通日区分。
  return day.lunarLabel.endsWith('月') ? 'lunar lunar-first' : 'lunar'
}

// 选中的这一天要一直存在于当前月里：换月或刷新后回落到今天
watch(
  () => props.month,
  (m) => {
    if (!m) return
    if (m.days.some(day => day.date === selectedDate.value)) return
    // 切到别的月份时 today 不在 42 格里，必须再退到本月 1 号，否则详情面板整块空白
    const todayCell = m.days.find(day => day.date === m.today)
    selectedDate.value = todayCell?.date ?? m.days.find(day => day.inMonth)?.date ?? ''
  },
  { immediate: true },
)

const selectedDay = computed<CalendarDay | null>(
  () => props.month?.days.find(day => day.date === selectedDate.value) ?? null,
)

const title = ref('')
const note = ref('')
const submitting = ref(false)
const deletingId = ref('')
const formError = ref('')

const canSubmit = computed<boolean>(
  () => title.value.trim().length > 0 && selectedDate.value.length > 0 && !submitting.value,
)

function select(day: CalendarDay): void {
  selectedDate.value = day.date
  formError.value = ''
}

async function submit(): Promise<void> {
  if (!canSubmit.value) return
  const input: CalendarEventInput = {
    date: selectedDate.value,
    title: title.value.trim(),
    note: note.value.trim(),
  }
  submitting.value = true
  formError.value = ''
  try {
    await props.addEvent(input)
    title.value = ''
    note.value = ''
  } catch (error: unknown) {
    formError.value = calendarErrorMessage(error, '新增事件失败，请稍后重试')
  } finally {
    submitting.value = false
  }
}

async function removeEvent(event: CalendarEvent): Promise<void> {
  if (deletingId.value) return
  formError.value = ''
  deletingId.value = event.id
  try {
    await props.deleteEvent(event.id)
  } catch (error: unknown) {
    formError.value = calendarErrorMessage(error, '删除事件失败，请稍后重试')
  } finally {
    deletingId.value = ''
  }
}

async function shift(delta: number): Promise<void> {
  formError.value = ''
  await props.navigate(delta)
}

async function toToday(): Promise<void> {
  formError.value = ''
  const today = days.value.find(day => day.isToday)
  if (today) select(today)
  await props.goToday()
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
            <span v-if="day.events.length" class="day-events">
              <span class="day-event">{{ day.events[0]?.title }}</span>
              <span v-if="day.events.length > 1" class="more">+{{ day.events.length - 1 }}</span>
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

          <ul v-if="selectedDay.events.length" class="events">
            <li v-for="event in selectedDay.events" :key="event.id">
              <span class="event-main">
                <span class="event-title">{{ event.title }}</span>
                <span v-if="event.note" class="event-note">{{ event.note }}</span>
              </span>
              <button
                type="button"
                class="del"
                :aria-label="'删除事件 ' + event.title"
                :disabled="deletingId === event.id"
                @click="removeEvent(event)"
              >
                {{ deletingId === event.id ? '…' : '×' }}
              </button>
            </li>
          </ul>
          <p v-else class="empty">这一天还没有事件</p>

          <form class="form" @submit.prevent="submit">
            <input
              v-model="title"
              type="text"
              maxlength="100"
              placeholder="事件标题"
              aria-label="事件标题"
              :disabled="submitting"
            >
            <input
              v-model="note"
              type="text"
              maxlength="500"
              placeholder="备注（可选）"
              aria-label="事件备注（可选）"
              :disabled="submitting"
            >
            <button type="submit" :disabled="!canSubmit">{{ submitting ? '保存中…' : '新增事件' }}</button>
          </form>

          <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        </template>
        <p v-else class="empty">选择一天查看事件</p>
      </aside>
    </div>
  </section>
</template>

<style scoped>
.calendar {
  align-self: start;
}

.nav {
  display: flex;
  align-items: center;
  gap: 0.4rem;
}

.icon {
  width: 32px;
  height: 32px;
  font: inherit;
  font-size: 1.4rem;
  line-height: 1;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--ink-soft);
  cursor: pointer;
  transition:
    border-color 160ms ease,
    color 160ms ease,
    background-color 160ms ease;
}

.icon:hover:not(:disabled) {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.icon:disabled {
  opacity: 0.4;
  cursor: default;
}

.view {
  min-width: 7rem;
  font-size: 1rem;
  font-weight: 600;
  text-align: center;
}

.today {
  margin-left: 0.25rem;
  padding: 4px 14px;
  font: inherit;
  font-size: 0.875rem;
  font-weight: 600;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--ink-soft);
  cursor: pointer;
  transition:
    border-color 160ms ease,
    color 160ms ease,
    background-color 160ms ease;
}

.today:hover {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) clamp(184px, 29%, 220px);
  gap: 10px;
}

.body.busy {
  opacity: 0.55;
  transition: opacity 160ms ease;
}

.calendar-main {
  min-width: 0;
}

.weekdays {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  background: var(--paper);
  border: 1px solid var(--line);
  border-bottom: none;
  border-radius: var(--radius-sm) var(--radius-sm) 0 0;
}

.weekdays span {
  padding: 5px 0;
  font-size: 0.8125rem;
  text-align: center;
}

.grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  grid-auto-rows: 1fr;
  gap: 1px;
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: 0 0 var(--radius-sm) var(--radius-sm);
  background: var(--line);
}

.day {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  min-width: 0;
  min-height: 54px;
  padding: 4px clamp(3px, 0.45vw, 7px);
  font: inherit;
  text-align: left;
  border: 0;
  border-radius: 0;
  background: var(--paper-raised);
  color: var(--ink);
  cursor: pointer;
  transition:
    background-color 150ms ease,
    box-shadow 150ms ease;
}

.day:hover {
  background: #f8fbfc;
}

.day.is-out {
  background: var(--paper);
  color: var(--muted);
}

.day.is-out .num {
  color: var(--muted);
}

.day.is-weekend:not(.is-out) .num {
  color: #6a8793;
}

.day.is-today {
  box-shadow: inset 0 0 0 1px var(--accent);
}

.day.is-today .num {
  color: var(--accent);
  font-weight: 700;
}

.day.is-selected {
  background: var(--accent-soft);
  box-shadow: inset 0 0 0 1px var(--accent);
}

.day.is-selected .num {
  color: var(--accent-deep);
}

.day:focus-visible {
  position: relative;
  z-index: 2;
  outline-offset: -2px;
}

.top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.25rem;
  width: 100%;
}

.num {
  color: var(--ink);
  font-family: var(--font-mono);
  font-size: 0.875rem;
  font-weight: 600;
  letter-spacing: -0.03em;
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
}

.mark {
  padding: 0 2px;
  border-radius: 2px;
  font-size: 0.625rem;
  line-height: 1.25;
}

.mark.holiday {
  border: 1px solid #b9d6de;
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.mark.workday {
  border: 1px solid #bddacb;
  background: #e7f3ec;
  color: var(--success);
}

.lunar,
.jieqi {
  max-width: 100%;
  overflow: hidden;
  color: var(--ink-soft);
  font-size: 0.6875rem;
  line-height: 1.3;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lunar-first {
  font-weight: 600;
}

.jieqi {
  color: var(--warning);
}

.day-events {
  display: flex;
  gap: 2px;
  width: 100%;
  color: var(--accent-deep);
  font-size: 0.6875rem;
  line-height: 1.25;
}

.day-event {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.more {
  flex: none;
}

.detail {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
  padding: 12px;
  border-radius: var(--radius-sm);
  background: var(--paper);
}

.selected-date {
  display: flex;
  align-items: center;
  gap: 0.9rem;
  padding-bottom: 0.8rem;
  border-bottom: 1px solid var(--line);
}

.selected-number {
  min-width: 1.5ch;
  font-family: var(--font-display);
  font-size: 2rem;
  font-weight: 600;
  letter-spacing: -0.06em;
  line-height: 0.78;
  text-align: center;
}

.selected-copy {
  min-width: 0;
}

.selected-copy h3 {
  margin: 0;
  font-size: 0.9375rem;
  font-weight: 600;
}

.detail-sub {
  margin: 0.2rem 0 0;
  color: var(--ink-soft);
  font-size: 0.8125rem;
  line-height: 1.5;
}

.badge {
  align-self: flex-start;
  margin: 0;
  padding: 0.08rem 0.35rem;
  border-radius: 2px;
  font-size: 0.75rem;
}

.badge.holiday {
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.badge.workday {
  background: #e7f3ec;
  color: var(--success);
}

.events {
  display: flex;
  flex-direction: column;
  max-height: 122px;
  margin: 0;
  padding: 0;
  overflow: auto;
  list-style: none;
}

.events li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.6rem;
  padding: 4px 0;
}

.events li::before {
  content: '';
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--accent);
}

.event-main {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.event-title {
  color: var(--ink);
  font-size: 0.8125rem;
  line-height: 1.45;
  word-break: break-word;
}

.event-note {
  color: var(--ink-soft);
  font-size: 0.75rem;
  line-height: 1.5;
  word-break: break-word;
}

.del {
  flex: none;
  width: 30px;
  height: 30px;
  padding: 0;
  font-size: 1.125rem;
  border: 0;
  background: transparent;
  color: var(--ink-soft);
  cursor: pointer;
}

.del:hover {
  color: var(--danger);
}

.del:disabled {
  opacity: 0.5;
  cursor: default;
}

.form {
  display: flex;
  flex-direction: column;
  gap: 0.45rem;
  margin-top: 0.25rem;
}

.form input {
  width: 100%;
  padding: 6px 9px;
  font: inherit;
  font-size: 0.8125rem;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: var(--paper-raised);
  color: var(--ink);
}

.form input::placeholder {
  color: #8a99a1;
}

.form input:focus {
  border-color: var(--accent);
  outline: 0;
}

.form button {
  padding: 7px;
  font: inherit;
  font-size: 0.8125rem;
  font-weight: 600;
  border: 1px solid var(--accent);
  border-radius: var(--radius-sm);
  background: var(--accent);
  color: var(--paper-raised);
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease;
}

.form button:hover:not(:disabled) {
  border-color: var(--accent-deep);
  background: var(--accent-deep);
}

.form button:disabled {
  opacity: 0.7;
  cursor: default;
}

.empty {
  margin: 0;
  color: var(--muted);
  font-size: 0.8125rem;
}

.notice {
  margin: 0.55rem 0 0;
  color: var(--muted);
  font-size: 0.75rem;
}

.state {
  margin: 0;
  color: var(--muted);
  font-size: 0.8125rem;
}

.error {
  margin: 0;
  color: var(--danger);
  font-size: 0.8125rem;
  line-height: 1.55;
}

@media (max-width: 767px) {
  .body {
    grid-template-columns: minmax(0, 1fr);
  }

  .events {
    max-height: 190px;
  }
}

@media (max-width: 480px) {
  .nav {
    width: 100%;
    gap: 2px;
  }

  .view {
    flex: 1;
  }

  .day {
    padding: 5px 2px;
  }

  .top {
    gap: 0;
  }

  .num {
    font-size: 0.8125rem;
  }

  .mark {
    padding: 0;
    border: 0;
  }
}
</style>
