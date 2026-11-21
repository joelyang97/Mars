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
  await props.goToday()
}
</script>

<template>
  <section class="card">
    <header class="head">
      <div>
        <h2>日历</h2>
        <p class="sub">农历 · 节气 · 节假日</p>
      </div>
      <div class="nav">
        <button type="button" class="icon" aria-label="上一月" @click="shift(-1)">‹</button>
        <span class="view">{{ viewLabel }}</span>
        <button type="button" class="icon" aria-label="下一月" @click="shift(1)">›</button>
        <button type="button" class="today" @click="toToday">今天</button>
      </div>
    </header>

    <p v-if="props.error" class="error" role="alert">{{ props.error }}</p>

    <p v-if="!props.month" class="state">{{ props.loading ? '加载中…' : '暂无数据' }}</p>

    <div v-else class="body" :class="{ busy: props.loading }">
      <div>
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
            @click="select(day)"
          >
            <span class="top">
              <span class="num">{{ dayNumber(day.date) }}</span>
              <span v-if="day.holiday" class="mark" :class="day.holiday">
                {{ day.holiday === 'holiday' ? '休' : '班' }}
              </span>
            </span>
            <span :class="lunarClass(day)">{{ day.lunarLabel }}</span>
            <span v-if="day.jieQi" class="jieqi">{{ day.jieQi }}</span>
            <span v-if="day.events.length" class="day-events">
              <span v-for="item in day.events.slice(0, 2)" :key="item.id" class="day-event">{{ item.title }}</span>
              <span v-if="day.events.length > 2" class="day-event more">+{{ day.events.length - 2 }}</span>
            </span>
          </button>
        </div>

        <p v-if="holidayFallback" class="notice">节假日数据暂不可用，当前只显示公历与农历。</p>
      </div>

      <aside class="detail">
        <template v-if="selectedDay">
          <h3>{{ selectedDay.date }}</h3>
          <p class="detail-sub">
            {{ weekdayLabel(selectedDay.date) }} · {{ selectedDay.lunarLabel }}<template v-if="selectedDay.jieQi"> · {{ selectedDay.jieQi }}</template>
          </p>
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
                :disabled="deletingId === event.id"
                @click="removeEvent(event)"
              >
                {{ deletingId === event.id ? '删除中…' : '删除' }}
              </button>
            </li>
          </ul>
          <p v-else class="empty">这一天还没有事件</p>

          <form class="form" @submit.prevent="submit">
            <input v-model="title" type="text" maxlength="100" placeholder="事件标题" :disabled="submitting">
            <input v-model="note" type="text" maxlength="500" placeholder="备注（可选）" :disabled="submitting">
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
.card {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 20px;
  border: 1px solid #262a35;
  border-radius: 14px;
  background: #151922;
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
h2 { margin: 0; font-size: 18px; }
.sub { margin: 2px 0 0; color: #8b93a7; font-size: 12px; }
.nav { display: flex; align-items: center; gap: 8px; }
.icon {
  width: 30px;
  height: 30px;
  font: inherit;
  font-size: 16px;
  line-height: 1;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: #0f131b;
  color: #cbd2e0;
  cursor: pointer;
}
.icon:hover { border-color: #4c7dff; color: #fff; }
.view { min-width: 96px; text-align: center; font-size: 14px; }
.today {
  padding: 6px 12px;
  font: inherit;
  font-size: 13px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: transparent;
  color: #cbd2e0;
  cursor: pointer;
}
.today:hover { border-color: #4c7dff; color: #fff; }

.body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 280px;
  gap: 16px;
}
.body.busy { opacity: .55; transition: opacity .15s ease; }
@media (max-width: 900px) {
  .body { grid-template-columns: minmax(0, 1fr); }
}

.weekdays {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 4px;
  margin-bottom: 4px;
}
.weekdays span { padding: 4px 0; text-align: center; font-size: 12px; color: #8b93a7; }

.grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  grid-auto-rows: 1fr;
  gap: 4px;
}
.day {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  min-height: 66px;
  padding: 6px;
  font: inherit;
  text-align: left;
  border: 1px solid transparent;
  border-radius: 8px;
  background: #0f131b;
  color: #d7dceb;
  cursor: pointer;
}
.day:hover { border-color: #2d3341; }
.day.is-out { opacity: .42; }
.day.is-weekend .num { color: #a9b6d6; }
.day.is-today { border-color: #4c7dff; background: #17203a; }
.day.is-today .num { color: #fff; font-weight: 700; }
.day.is-selected { box-shadow: inset 0 0 0 1px #4c7dff; }
.top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px;
  width: 100%;
}
.num { font-size: 14px; font-weight: 600; }
.mark { padding: 1px 3px; border-radius: 4px; font-size: 10px; line-height: 1; }
.mark.holiday { color: #ff7a7a; background: #2a1618; border: 1px solid #6d2a2a; }
.mark.workday { color: #7fd6a4; background: #12241b; border: 1px solid #23543a; }
.lunar { font-size: 11px; color: #8b93a7; }
.lunar-first { color: #cbd2e0; font-weight: 600; }
.jieqi { font-size: 11px; color: #ffb86b; }
.day-events { display: flex; flex-direction: column; gap: 1px; width: 100%; margin-top: 1px; }
.day-event {
  font-size: 10px;
  line-height: 1.35;
  color: #9fb0d0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 100%;
}
.day-event.more { color: #6f7d99; }

.detail {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-content: start;
  padding: 14px;
  border: 1px solid #262a35;
  border-radius: 12px;
  background: #0f131b;
}
.detail h3 { margin: 0; font-size: 15px; }
.detail-sub { margin: 0; color: #8b93a7; font-size: 12px; }
.badge {
  align-self: flex-start;
  margin: 0;
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
}
.badge.holiday { color: #ff7a7a; background: #2a1618; }
.badge.workday { color: #7fd6a4; background: #12241b; }
.events {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 180px;
  margin: 0;
  padding: 0;
  overflow: auto;
  list-style: none;
}
.events li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  border-radius: 8px;
  background: #151922;
}
.event-main { display: flex; flex-direction: column; min-width: 0; }
.event-title { font-size: 13px; word-break: break-word; }
.event-note { font-size: 11px; color: #8b93a7; word-break: break-word; }
.del {
  flex: none;
  padding: 3px 8px;
  font: inherit;
  font-size: 12px;
  border: 1px solid #2d3341;
  border-radius: 6px;
  background: transparent;
  color: #ff9a9a;
  cursor: pointer;
}
.del:disabled { opacity: .5; cursor: default; }
.form { display: flex; flex-direction: column; gap: 6px; margin-top: 4px; }
.form input {
  padding: 8px 10px;
  font: inherit;
  font-size: 13px;
  border: 1px solid #2d3341;
  border-radius: 8px;
  background: #101620;
  color: #e6e8ee;
}
.form input:focus { outline: 2px solid #4c7dff; outline-offset: 1px; }
.form button {
  padding: 8px 10px;
  font: inherit;
  font-size: 13px;
  border: 0;
  border-radius: 8px;
  background: #4c7dff;
  color: #fff;
  cursor: pointer;
}
.form button:disabled { opacity: .6; cursor: default; }
.empty { margin: 0; color: #8b93a7; font-size: 12px; }
.notice { margin: 6px 0 0; color: #8b93a7; font-size: 12px; }
.state { margin: 0; color: #8b93a7; font-size: 13px; }
.error { margin: 0; color: #ff7a7a; font-size: 13px; }
</style>
