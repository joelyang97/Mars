<script setup lang="ts">
import type { RecurrenceType, TodoItem, TodoKind, TodoRecurrence, TodoTag } from '~/utils/todo'
import {
  buildCreateTodoPayload,
  buildRecurrencePreviewPayload,
  formatRecurrenceSummary,
  isLunarRecurrence,
  LUNAR_DAY_LABELS,
  LUNAR_MONTH_LABELS,
  shanghaiTodayISO,
  TODO_TAG_COLORS,
} from '~/utils/todo'

const props = defineProps<{
  open: boolean
  tags: TodoTag[]
  editingItem?: TodoItem | null
  initialDate?: string
  initialKind?: TodoKind
}>()

const emit = defineEmits<{
  close: []
  saved: []
  tagsChanged: []
}>()

const api = useTodoApi()

const kind = ref<TodoKind>('once')
const title = ref('')
const note = ref('')
const dueDate = ref('')
const selectedTagIds = ref<string[]>([])

const calendarSystem = ref<'solar' | 'lunar'>('solar')
const recType = ref<RecurrenceType>('monthly_last_day')
const interval = ref(1)
const weekdays = ref<number[]>([1])
const solarMonth = ref(1)
const solarDay = ref(1)
const lunarMonth = ref(1)
const lunarDay = ref(1)
const startDate = ref('')
const endDate = ref('')

const saving = ref(false)
const formError = ref('')

// Inline quick tag creation
const showNewTag = ref(false)
const newTagName = ref('')
const newTagColor = ref<string>(TODO_TAG_COLORS[0])
const creatingTag = ref(false)

const WEEKDAY_OPTIONS = [
  { value: 1, label: '一' },
  { value: 2, label: '二' },
  { value: 3, label: '三' },
  { value: 4, label: '四' },
  { value: 5, label: '五' },
  { value: 6, label: '六' },
  { value: 0, label: '日' },
]

const isEditing = computed(() => Boolean(props.editingItem))

watch(
  () => props.open,
  (opened) => {
    if (!opened) return
    formError.value = ''
    showNewTag.value = false
    newTagName.value = ''
    const today = shanghaiTodayISO()

    if (props.editingItem) {
      const it = props.editingItem
      kind.value = it.kind
      title.value = it.title
      note.value = it.note
      dueDate.value = it.dueDate ?? ''
      selectedTagIds.value = it.tags.map((t) => t.id)
      startDate.value = it.startDate ?? today
      endDate.value = it.endDate ?? ''
      if (it.kind === 'recurring' && it.recurrence) {
        recType.value = it.recurrence.type
        calendarSystem.value = isLunarRecurrence(it.recurrence.type) ? 'lunar' : 'solar'
        interval.value = it.recurrence.interval ?? 1
        weekdays.value = it.recurrence.weekdays?.length ? [...it.recurrence.weekdays] : [1]
        solarMonth.value = it.recurrence.month ?? 1
        solarDay.value = it.recurrence.dayOfMonth ?? 1
        lunarMonth.value = it.recurrence.lunarMonth ?? 1
        lunarDay.value = it.recurrence.lunarDay ?? 1
      } else {
        calendarSystem.value = 'solar'
        recType.value = 'monthly_last_day'
      }
      return
    }

    kind.value = props.initialKind ?? 'once'
    title.value = ''
    note.value = ''
    dueDate.value = props.initialDate ?? ''
    selectedTagIds.value = []
    calendarSystem.value = 'solar'
    recType.value = 'monthly_last_day'
    interval.value = 1
    weekdays.value = [1]
    solarMonth.value = 1
    solarDay.value = 1
    lunarMonth.value = 1
    lunarDay.value = 1
    startDate.value = props.initialDate || today
    endDate.value = ''
  },
)

function switchCalendarSystem(sys: 'solar' | 'lunar'): void {
  calendarSystem.value = sys
  if (sys === 'solar' && isLunarRecurrence(recType.value)) {
    recType.value = 'monthly_last_day'
  } else if (sys === 'lunar' && !isLunarRecurrence(recType.value)) {
    recType.value = 'lunar_yearly_last_day'
  }
}

function toggleTag(id: string): void {
  if (selectedTagIds.value.includes(id)) {
    selectedTagIds.value = selectedTagIds.value.filter((x) => x !== id)
  } else {
    selectedTagIds.value = [...selectedTagIds.value, id]
  }
}

function toggleWeekday(day: number): void {
  if (weekdays.value.includes(day)) {
    if (weekdays.value.length <= 1) return
    weekdays.value = weekdays.value.filter((x) => x !== day)
  } else {
    weekdays.value = [...weekdays.value, day].sort((a, b) => a - b)
  }
}

function toIntOrZero(value: unknown): number {
  if (typeof value === 'number' && Number.isFinite(value)) return Math.trunc(value)
  if (typeof value === 'string' && value.trim() !== '') {
    const n = Number(value)
    if (Number.isFinite(n)) return Math.trunc(n)
  }
  return 0
}

const currentRecurrence = computed<TodoRecurrence>(() => {
  switch (recType.value) {
    case 'daily':
      return { type: 'daily', interval: toIntOrZero(interval.value) }
    case 'weekly':
      return { type: 'weekly', weekdays: [...weekdays.value] }
    case 'monthly_day':
      return { type: 'monthly_day', dayOfMonth: toIntOrZero(solarDay.value) }
    case 'monthly_last_day':
      return { type: 'monthly_last_day' }
    case 'yearly':
      return {
        type: 'yearly',
        month: toIntOrZero(solarMonth.value),
        dayOfMonth: toIntOrZero(solarDay.value),
      }
    case 'lunar_monthly_day':
      return { type: 'lunar_monthly_day', lunarDay: toIntOrZero(lunarDay.value) }
    case 'lunar_monthly_last_day':
      return { type: 'lunar_monthly_last_day' }
    case 'lunar_yearly':
      return {
        type: 'lunar_yearly',
        lunarMonth: toIntOrZero(lunarMonth.value),
        lunarDay: toIntOrZero(lunarDay.value),
      }
    case 'lunar_yearly_last_day':
      return { type: 'lunar_yearly_last_day' }
  }
})

const summaryText = computed(() => formatRecurrenceSummary(currentRecurrence.value))
const previewDates = ref<string[]>([])
const previewError = ref('')
const previewLoading = ref(false)
let previewTimer: ReturnType<typeof setTimeout> | null = null
let previewSeq = 0

function clearPreviewTimer(): void {
  if (previewTimer !== null) {
    clearTimeout(previewTimer)
    previewTimer = null
  }
}

function schedulePreview(): void {
  clearPreviewTimer()
  const seq = ++previewSeq
  if (!props.open || kind.value !== 'recurring') {
    previewDates.value = []
    previewError.value = ''
    previewLoading.value = false
    return
  }

  const payload = buildRecurrencePreviewPayload({
    recurrence: currentRecurrence.value,
    startDate: startDate.value || shanghaiTodayISO(),
    endDate: endDate.value || null,
    editingStartDate: props.editingItem?.startDate ?? null,
    editingActiveFrom: props.editingItem?.activeFrom ?? null,
    count: 4,
  })

  previewTimer = setTimeout(async () => {
    previewTimer = null
    if (seq !== previewSeq) return
    previewLoading.value = true
    try {
      const res = await api.previewRecurrence(payload)
      if (seq !== previewSeq) return
      previewDates.value = res.dates
      previewError.value = ''
    } catch (err: unknown) {
      if (seq !== previewSeq) return
      previewDates.value = []
      previewError.value = todoErrorMessage(err, '周期规则预览失败，请检查规则设置')
    } finally {
      if (seq === previewSeq) {
        previewLoading.value = false
      }
    }
  }, 180)
}

watch(
  [() => props.open, kind, currentRecurrence, startDate, endDate],
  () => {
    schedulePreview()
  },
)

onBeforeUnmount(() => {
  previewSeq++
  clearPreviewTimer()
})

async function createInlineTag(): Promise<void> {
  const name = newTagName.value.trim()
  if (!name || creatingTag.value) return
  creatingTag.value = true
  formError.value = ''
  try {
    const tag = await api.createTag(name, newTagColor.value)
    selectedTagIds.value = [...selectedTagIds.value, tag.id]
    newTagName.value = ''
    showNewTag.value = false
    emit('tagsChanged')
  } catch (err: unknown) {
    formError.value = todoErrorMessage(err, '创建标签失败')
  } finally {
    creatingTag.value = false
  }
}

async function submit(): Promise<void> {
  if (!title.value.trim() || saving.value) return
  saving.value = true
  formError.value = ''
  try {
    if (props.editingItem) {
      const it = props.editingItem
      if (it.kind === 'once') {
        await api.updateItem(it.id, {
          title: title.value.trim(),
          note: note.value.trim(),
          dueDate: dueDate.value.trim() || null,
          clearDueDate: !dueDate.value.trim(),
          tagIds: selectedTagIds.value,
        })
      } else {
        await api.updateItem(it.id, {
          title: title.value.trim(),
          note: note.value.trim(),
          tagIds: selectedTagIds.value,
          startDate: startDate.value.trim() || it.startDate,
          endDate: endDate.value.trim() || null,
          clearEndDate: !endDate.value.trim(),
          recurrence: currentRecurrence.value,
        })
      }
    } else {
      const payload = buildCreateTodoPayload({
        kind: kind.value,
        title: title.value,
        note: note.value,
        dueDate: dueDate.value || null,
        tagIds: selectedTagIds.value,
        startDate: startDate.value || shanghaiTodayISO(),
        endDate: endDate.value || null,
        recurrence: kind.value === 'recurring' ? currentRecurrence.value : undefined,
      })
      await api.createItem(payload)
    }
    emit('saved')
    emit('close')
  } catch (err: unknown) {
    formError.value = todoErrorMessage(err, '保存待办失败，请稍后重试')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="modal-backdrop" role="dialog" aria-modal="true" @click.self="emit('close')">
      <section class="modal-card">
        <header class="modal-head">
          <h2>{{ isEditing ? '编辑待办' : '新建待办' }}</h2>
          <button type="button" class="close-btn" aria-label="关闭" @click="emit('close')">×</button>
        </header>

        <form class="modal-body" @submit.prevent="submit">
          <div class="field">
            <label for="todo-title">标题</label>
            <input
              id="todo-title"
              v-model="title"
              type="text"
              maxlength="100"
              placeholder="例如：月底对账与下月预算"
              required
            >
          </div>

          <div class="field">
            <label for="todo-note">备注（可选）</label>
            <textarea
              id="todo-note"
              v-model="note"
              rows="2"
              maxlength="500"
              placeholder="补充说明或检查清单…"
            />
          </div>

          <div class="field">
            <label>标签（可多选）</label>
            <div class="tag-picker">
              <button
                v-for="tag in tags"
                :key="tag.id"
                type="button"
                class="tag-opt"
                :class="{ selected: selectedTagIds.includes(tag.id) }"
                @click="toggleTag(tag.id)"
              >
                <span class="dot" :style="{ background: tag.color || '#2f7f96' }"></span>
                {{ tag.name }}
              </button>
              <button type="button" class="tag-opt add-tag" @click="showNewTag = !showNewTag">
                + 新建标签
              </button>
            </div>
            <div v-if="showNewTag" class="inline-tag-form">
              <input
                v-model="newTagName"
                type="text"
                maxlength="24"
                placeholder="标签名（如：财务）"
              >
              <div class="color-dots">
                <button
                  v-for="c in TODO_TAG_COLORS"
                  :key="c"
                  type="button"
                  class="color-dot"
                  :class="{ active: newTagColor === c }"
                  :style="{ background: c }"
                  @click="newTagColor = c"
                />
              </div>
              <button type="button" class="mini-btn" :disabled="!newTagName.trim() || creatingTag" @click="createInlineTag">
                添加
              </button>
            </div>
          </div>

          <div v-if="!isEditing" class="field">
            <label>类型</label>
            <div class="seg">
              <button type="button" :class="{ active: kind === 'once' }" @click="kind = 'once'">单次待办</button>
              <button type="button" :class="{ active: kind === 'recurring' }" @click="kind = 'recurring'">周期重复</button>
            </div>
          </div>

          <div v-if="kind === 'once'" class="field">
            <label for="todo-due">截止日期（可选，留空为无日期待办）</label>
            <input id="todo-due" v-model="dueDate" type="date" min="2000-01-01" max="2100-12-31">
          </div>

          <div v-else class="rec-box">
            <div class="row-2">
              <div class="field">
                <label>历法</label>
                <div class="radio-row">
                  <button
                    type="button"
                    class="radio-card"
                    :class="{ active: calendarSystem === 'solar' }"
                    @click="switchCalendarSystem('solar')"
                  >公历</button>
                  <button
                    type="button"
                    class="radio-card"
                    :class="{ 'lunar-active': calendarSystem === 'lunar' }"
                    @click="switchCalendarSystem('lunar')"
                  >农历</button>
                </div>
              </div>

              <div class="field">
                <label for="todo-rec-type">频率</label>
                <select id="todo-rec-type" v-model="recType">
                  <template v-if="calendarSystem === 'solar'">
                    <option value="daily">每 N 天</option>
                    <option value="weekly">每周指定星期</option>
                    <option value="monthly_last_day">每月最后一天</option>
                    <option value="monthly_day">每月指定几号</option>
                    <option value="yearly">每年指定月日</option>
                  </template>
                  <template v-else>
                    <option value="lunar_monthly_day">农历每月指定日</option>
                    <option value="lunar_monthly_last_day">农历每月最后一天</option>
                    <option value="lunar_yearly">农历每年指定月日</option>
                    <option value="lunar_yearly_last_day">农历除夕（腊月最后一天）</option>
                  </template>
                </select>
              </div>
            </div>

            <div v-if="recType === 'daily'" class="field">
              <label for="rec-interval">间隔天数（1 = 每天）</label>
              <input id="rec-interval" v-model.number="interval" type="number" min="1" max="365">
            </div>

            <div v-else-if="recType === 'weekly'" class="field">
              <label>重复星期（可多选）</label>
              <div class="weekday-pills">
                <button
                  v-for="w in WEEKDAY_OPTIONS"
                  :key="w.value"
                  type="button"
                  class="wd-pill"
                  :class="{ active: weekdays.includes(w.value) }"
                  @click="toggleWeekday(w.value)"
                >周{{ w.label }}</button>
              </div>
            </div>

            <div v-else-if="recType === 'monthly_day'" class="field">
              <label for="rec-sday">每月几号（小月自动回退到月末）</label>
              <input id="rec-sday" v-model.number="solarDay" type="number" min="1" max="31">
            </div>

            <div v-else-if="recType === 'yearly'" class="row-2">
              <div class="field">
                <label for="rec-smonth">月份</label>
                <input id="rec-smonth" v-model.number="solarMonth" type="number" min="1" max="12">
              </div>
              <div class="field">
                <label for="rec-yday">日期（平年 2/29 回退 2/28）</label>
                <input id="rec-yday" v-model.number="solarDay" type="number" min="1" max="31">
              </div>
            </div>

            <div v-else-if="recType === 'lunar_monthly_day'" class="field">
              <label for="rec-lday">农历日（小月三十自动回退廿九，含闰月）</label>
              <select id="rec-lday" v-model.number="lunarDay">
                <option v-for="(label, idx) in LUNAR_DAY_LABELS" :key="label" :value="idx + 1">
                  {{ label }}
                </option>
              </select>
            </div>

            <div v-else-if="recType === 'lunar_yearly'" class="row-2">
              <div class="field">
                <label for="rec-lmonth">农历月份（仅平月触发）</label>
                <select id="rec-lmonth" v-model.number="lunarMonth">
                  <option v-for="(label, idx) in LUNAR_MONTH_LABELS" :key="label" :value="idx + 1">
                    {{ label }}
                  </option>
                </select>
              </div>
              <div class="field">
                <label for="rec-lyday">农历日</label>
                <select id="rec-lyday" v-model.number="lunarDay">
                  <option v-for="(label, idx) in LUNAR_DAY_LABELS" :key="label" :value="idx + 1">
                    {{ label }}
                  </option>
                </select>
              </div>
            </div>

            <div class="row-2">
              <div class="field">
                <label for="rec-start">开始日期（公历）</label>
                <input id="rec-start" v-model="startDate" type="date" min="2000-01-01" max="2100-12-31" required>
              </div>
              <div class="field">
                <label for="rec-end">结束日期（可选，留空永不结束）</label>
                <input id="rec-end" v-model="endDate" type="date" min="2000-01-01" max="2100-12-31">
              </div>
            </div>

            <div class="preview-box">
              <strong>规则预览：</strong>{{ summaryText }}
              <p v-if="previewError" class="preview-error" role="alert">{{ previewError }}</p>
              <div v-else-if="previewDates.length" class="preview-dates">
                <span v-for="d in previewDates" :key="d">{{ d }}</span>
              </div>
              <p v-else-if="previewLoading" class="preview-hint">正在计算触发日期…</p>
              <p v-else class="preview-hint">当前起止范围内无触发日期</p>
            </div>
          </div>

          <p v-if="formError" class="error" role="alert">{{ formError }}</p>

          <footer class="modal-foot">
            <button type="button" class="btn-cancel" @click="emit('close')">取消</button>
            <button type="submit" class="btn-save" :disabled="!title.trim() || saving">
              {{ saving ? '保存中…' : (isEditing ? '保存修改' : (kind === 'recurring' ? '保存周期待办' : '创建待办')) }}
            </button>
          </footer>
        </form>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  background: rgba(29, 42, 48, 0.36);
}

.modal-card {
  width: min(100%, 540px);
  max-height: 92dvh;
  overflow: auto;
  background: var(--paper-raised);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  box-shadow: 0 18px 44px rgba(29, 42, 48, 0.18);
}

.modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 20px;
  border-bottom: 1px solid var(--line);
}

.modal-head h2 {
  margin: 0;
  font-size: 1.08rem;
  font-weight: 700;
}

.close-btn {
  width: 32px;
  height: 32px;
  border: 0;
  background: transparent;
  font-size: 1.35rem;
  color: var(--ink-soft);
  cursor: pointer;
}

.modal-body {
  display: flex;
  flex-direction: column;
  gap: 13px;
  padding: 16px 20px 18px;
}

.field label {
  display: block;
  margin-bottom: 5px;
  font-size: 0.8rem;
  font-weight: 600;
  color: var(--ink-soft);
}

.field input,
.field select,
.field textarea {
  width: 100%;
  padding: 7px 10px;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
  background: var(--paper-raised);
  color: var(--ink);
  font-size: 0.875rem;
}

.field input:focus,
.field select:focus,
.field textarea:focus {
  border-color: var(--accent);
  outline: 0;
}

.seg {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 4px;
  padding: 4px;
  border-radius: 10px;
  background: var(--paper-deep);
}

.seg button {
  padding: 6px 8px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  font-size: 0.84rem;
  font-weight: 600;
  color: var(--ink-soft);
  cursor: pointer;
}

.seg button.active {
  background: var(--paper-raised);
  color: var(--accent-deep);
  box-shadow: 0 1px 2px rgba(29, 42, 48, 0.08);
}

.tag-picker {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.tag-opt {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border: 1px solid var(--line);
  border-radius: 999px;
  background: var(--paper);
  color: var(--ink-soft);
  font-size: 0.8rem;
  cursor: pointer;
}

.tag-opt.selected {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
  font-weight: 600;
}

.tag-opt .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}

.inline-tag-form {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  background: var(--paper);
  border: 1px solid var(--line);
}

.inline-tag-form input {
  flex: 1;
  min-width: 120px;
  padding: 5px 8px;
}

.color-dots {
  display: flex;
  gap: 5px;
}

.color-dot {
  width: 18px;
  height: 18px;
  padding: 0;
  border: 2px solid transparent;
  border-radius: 50%;
  cursor: pointer;
}

.color-dot.active {
  border-color: var(--ink);
}

.mini-btn {
  padding: 5px 10px;
  border: 1px solid var(--accent);
  border-radius: 7px;
  background: var(--accent);
  color: #fff;
  font-size: 0.8rem;
  font-weight: 600;
  cursor: pointer;
}

.rec-box {
  display: flex;
  flex-direction: column;
  gap: 11px;
  padding: 13px 14px;
  border: 1px solid var(--line);
  border-radius: 11px;
  background: var(--paper);
}

.row-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.radio-row {
  display: flex;
  gap: 6px;
}

.radio-card {
  flex: 1;
  padding: 7px 10px;
  border: 1px solid var(--line-strong);
  border-radius: 8px;
  background: var(--paper-raised);
  color: var(--ink-soft);
  font-size: 0.82rem;
  font-weight: 600;
  cursor: pointer;
}

.radio-card.active {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.radio-card.lunar-active {
  border-color: #c5a36a;
  background: #f6efe3;
  color: var(--warning);
}

.weekday-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.wd-pill {
  padding: 5px 10px;
  border: 1px solid var(--line-strong);
  border-radius: 7px;
  background: var(--paper-raised);
  color: var(--ink-soft);
  font-size: 0.8rem;
  font-weight: 600;
  cursor: pointer;
}

.wd-pill.active {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.preview-box {
  padding: 9px 12px;
  border: 1px dashed var(--line-strong);
  border-radius: 8px;
  background: var(--paper-raised);
  font-size: 0.8rem;
  color: var(--ink-soft);
}

.preview-dates {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 6px;
  font-family: var(--font-mono);
  font-size: 0.78rem;
}

.preview-dates span {
  padding: 1px 7px;
  border-radius: 5px;
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.preview-hint {
  margin: 4px 0 0;
  font-size: 0.75rem;
  color: var(--ink-soft);
}

.preview-error {
  margin: 5px 0 0;
  font-size: 0.78rem;
  color: var(--danger);
}

.error {
  margin: 0;
  color: var(--danger);
  font-size: 0.82rem;
}

.modal-foot {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  padding-top: 8px;
  border-top: 1px solid var(--line);
}

.btn-cancel {
  padding: 7px 14px;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
  background: var(--paper-raised);
  color: var(--ink-soft);
  font-weight: 600;
  cursor: pointer;
}

.btn-save {
  padding: 7px 18px;
  border: 1px solid var(--accent);
  border-radius: var(--radius-sm);
  background: var(--accent);
  color: #fff;
  font-weight: 600;
  cursor: pointer;
}

.btn-save:disabled {
  opacity: 0.65;
  cursor: default;
}

@media (max-width: 520px) {
  .row-2 {
    grid-template-columns: 1fr;
  }
}
</style>
