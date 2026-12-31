<script setup lang="ts">
import type { TodoBoard, TodoEntry, TodoHistoryItem, TodoItem, TodoRecurringRule, TodoTag } from '~/utils/todo'

definePageMeta({ middleware: 'auth' })

const api = useTodoApi()

type ViewTab = 'board' | 'recurring' | 'history'
const activeTab = ref<ViewTab>('board')
const filterTagId = ref('')
const searchQuery = ref('')
const historyLimit = ref(50)

watch(filterTagId, () => {
  historyLimit.value = 50
})

const dialogOpen = ref(false)
const editingItem = ref<TodoItem | null>(null)
const tagManagerOpen = ref(false)

const rescheduleKey = ref('')
const rescheduleDate = ref('')
const busyKey = ref('')
const actionError = ref('')

const [tagsData, boardData, recurringData, historyData] = await Promise.all([
  useAsyncData<TodoTag[]>('todo:tags', () => api.fetchTags(), { default: () => [] }),
  useAsyncData<TodoBoard | null>(
    computed(() => `todo:board:${filterTagId.value}:${searchQuery.value.trim()}`),
    () => api.fetchBoard({ upcomingDays: 30, tagId: filterTagId.value, q: searchQuery.value }),
    { default: () => null },
  ),
  useAsyncData<TodoRecurringRule[]>('todo:recurring', () => api.fetchRecurring(), { default: () => [] }),
  useAsyncData<{ items: TodoHistoryItem[]; total: number }>(
    computed(() => `todo:history:${filterTagId.value}:${historyLimit.value}`),
    () => api.fetchHistory({ tagId: filterTagId.value, limit: historyLimit.value, offset: 0 }),
    { default: () => ({ items: [], total: 0 }) },
  ),
])

const tags = computed(() => tagsData.data.value)
const board = computed(() => boardData.data.value)
const rules = computed(() => recurringData.data.value)
const history = computed(() => historyData.data.value)

const totalPending = computed(() => {
  const b = board.value
  if (!b) return 0
  return b.overdue.length + b.todayItems.length + b.upcoming.length + b.undated.length
})

const hasOverdueRecurring = computed(() =>
  (board.value?.overdue ?? []).some((e) => e.kind === 'recurring'),
)

async function refreshAll(): Promise<void> {
  await Promise.all([boardData.refresh(), recurringData.refresh(), historyData.refresh(), tagsData.refresh()])
}

function openCreate(): void {
  editingItem.value = null
  dialogOpen.value = true
}

function openEditRule(rule: TodoRecurringRule): void {
  editingItem.value = rule.item
  dialogOpen.value = true
}

function openEditEntry(entry: TodoEntry): void {
  if (entry.kind === 'recurring') {
    const found = rules.value.find((r) => r.item.id === entry.itemId)
    if (found) {
      editingItem.value = found.item
      dialogOpen.value = true
      return
    }
  }
  editingItem.value = {
    id: entry.itemId,
    kind: entry.kind,
    title: entry.title,
    note: entry.note,
    dueDate: entry.effectiveDate,
    status: entry.status,
    completedAt: entry.completedAt,
    isActive: true,
    startDate: null,
    activeFrom: null,
    endDate: null,
    recurrence: null,
    recurrenceSummary: entry.recurrenceSummary,
    tags: entry.tags,
  }
  dialogOpen.value = true
}

async function toggleEntry(entry: TodoEntry | TodoHistoryItem): Promise<void> {
  if (busyKey.value) return
  busyKey.value = entry.entryKey
  actionError.value = ''
  try {
    await api.toggleEntryComplete(entry)
    await refreshAll()
  } catch (err: unknown) {
    actionError.value = todoErrorMessage(err, '更新状态失败')
  } finally {
    busyKey.value = ''
  }
}

async function skipEntry(entry: TodoEntry): Promise<void> {
  if (busyKey.value || !entry.scheduledDate) return
  busyKey.value = entry.entryKey
  actionError.value = ''
  try {
    await api.skipOccurrence(entry.itemId, entry.scheduledDate)
    await refreshAll()
  } catch (err: unknown) {
    actionError.value = todoErrorMessage(err, '跳过本期失败')
  } finally {
    busyKey.value = ''
  }
}

function startReschedule(entry: TodoEntry): void {
  rescheduleKey.value = entry.entryKey
  rescheduleDate.value = entry.effectiveDate ?? ''
}

async function confirmReschedule(entry: TodoEntry): Promise<void> {
  if (!entry.scheduledDate || !rescheduleDate.value || busyKey.value) return
  busyKey.value = entry.entryKey
  actionError.value = ''
  try {
    await api.rescheduleOccurrence(entry.itemId, entry.scheduledDate, rescheduleDate.value)
    rescheduleKey.value = ''
    await refreshAll()
  } catch (err: unknown) {
    actionError.value = todoErrorMessage(err, '单期改期失败')
  } finally {
    busyKey.value = ''
  }
}

async function skipAllOverdue(itemId?: string): Promise<void> {
  if (busyKey.value) return
  busyKey.value = itemId ? `skip:${itemId}` : 'skip:all'
  actionError.value = ''
  try {
    await api.skipAllOverdue(itemId)
    await refreshAll()
  } catch (err: unknown) {
    actionError.value = todoErrorMessage(err, '跳过逾期失败')
  } finally {
    busyKey.value = ''
  }
}

async function toggleRuleActive(rule: TodoRecurringRule): Promise<void> {
  if (busyKey.value) return
  busyKey.value = rule.item.id
  actionError.value = ''
  try {
    await api.updateItem(rule.item.id, { isActive: !rule.item.isActive })
    await refreshAll()
  } catch (err: unknown) {
    actionError.value = todoErrorMessage(err, '切换周期状态失败')
  } finally {
    busyKey.value = ''
  }
}

async function deleteItem(id: string, title: string): Promise<void> {
  if (busyKey.value) return
  if (import.meta.client && !window.confirm(`确定彻底删除「${title}」及其全部记录吗？`)) return
  busyKey.value = id
  actionError.value = ''
  try {
    await api.deleteItem(id)
    await refreshAll()
  } catch (err: unknown) {
    actionError.value = todoErrorMessage(err, '删除待办失败')
  } finally {
    busyKey.value = ''
  }
}

function formatCompletedTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso.slice(0, 10)
  return d.toLocaleString('zh-CN', { hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
}
</script>

<template>
  <div class="page">
    <div class="mars-shell">
      <header class="topbar">
        <div class="identity">
          <NuxtLink class="mars-brand" to="/" aria-label="MARS 主页">MARS</NuxtLink>
          <span class="topbar-rule" aria-hidden="true"></span>
        </div>
        <nav class="actions" aria-label="页面导航">
          <NuxtLink class="nav-btn" to="/">主页 ↗</NuxtLink>
        </nav>
      </header>

      <section class="hero">
        <h1>待办</h1>
        <div class="hero-actions">
          <button type="button" class="btn-outline" @click="tagManagerOpen = true">标签管理</button>
          <button type="button" class="btn-primary" @click="openCreate">+ 新建待办</button>
        </div>
      </section>

      <div class="tabs" role="tablist">
        <button type="button" class="tab" :class="{ active: activeTab === 'board' }" @click="activeTab = 'board'">
          待办 <span class="cnt">{{ totalPending }}</span>
        </button>
        <button type="button" class="tab" :class="{ active: activeTab === 'recurring' }" @click="activeTab = 'recurring'">
          周期管理 <span class="cnt">{{ rules.length }}</span>
        </button>
        <button type="button" class="tab" :class="{ active: activeTab === 'history' }" @click="activeTab = 'history'">
          已完成 <span class="cnt">{{ history.total }}</span>
        </button>
      </div>

      <p v-if="actionError" class="error-banner" role="alert">{{ actionError }}</p>

      <!-- Filter bar for board & history -->
      <div v-if="activeTab !== 'recurring'" class="filter-bar">
        <div class="tag-pills">
          <button type="button" class="pill" :class="{ active: filterTagId === '' }" @click="filterTagId = ''">
            全部标签
          </button>
          <button
            v-for="tag in tags"
            :key="tag.id"
            type="button"
            class="pill"
            :class="{ active: filterTagId === tag.id }"
            @click="filterTagId = tag.id"
          >
            <i :style="{ background: tag.color || '#2f7f96' }"></i>{{ tag.name }}
          </button>
        </div>
        <input
          v-if="activeTab === 'board'"
          v-model="searchQuery"
          type="search"
          class="search-input"
          placeholder="搜索标题或备注…"
        >
      </div>

      <!-- TAB 1: Board -->
      <div v-if="activeTab === 'board'" class="sections">
        <template v-if="board">
          <!-- Overdue -->
          <section v-if="board.overdue.length" class="section-card overdue">
            <div class="section-head">
              <div class="section-title">已逾期 <span class="badge-cnt">{{ board.overdue.length }}</span></div>
              <button
                v-if="hasOverdueRecurring"
                type="button"
                class="btn-danger-ghost"
                :disabled="busyKey === 'skip:all'"
                @click="skipAllOverdue()"
              >一键跳过全部逾期</button>
            </div>
            <div v-for="entry in board.overdue" :key="entry.entryKey" class="todo-row is-overdue">
              <button type="button" class="chk overdue" :disabled="busyKey === entry.entryKey" @click="toggleEntry(entry)" />
              <div class="row-main">
                <div class="row-title">{{ entry.title }}</div>
                <p v-if="entry.note" class="row-note">{{ entry.note }}</p>
                <div class="row-meta">
                  <span v-if="entry.recurrenceSummary" class="rec-chip" :class="{ lunar: entry.recurrenceSummary.startsWith('农历') }">
                    ↻ {{ entry.recurrenceSummary }}
                  </span>
                  <span v-if="entry.isRescheduled" class="resched-chip">单期改期（原 {{ entry.scheduledDate?.slice(5) }}）</span>
                  <span v-for="t in entry.tags" :key="t.id" class="tag-chip"><i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}</span>
                </div>
              </div>
              <div class="row-right">
                <span class="due-pill overdue">{{ entry.effectiveDate }}</span>
                <template v-if="entry.kind === 'recurring'">
                  <button type="button" class="act-btn" @click="startReschedule(entry)">改期</button>
                  <button type="button" class="act-btn" @click="skipEntry(entry)">跳过</button>
                </template>
                <button type="button" class="act-btn" @click="openEditEntry(entry)">编辑</button>
                <button v-if="entry.kind === 'once'" type="button" class="act-btn danger" @click="deleteItem(entry.itemId, entry.title)">删除</button>
              </div>
              <div v-if="rescheduleKey === entry.entryKey" class="resched-bar">
                <input v-model="rescheduleDate" type="date" min="2000-01-01" max="2100-12-31">
                <button type="button" class="act-btn accent" @click="confirmReschedule(entry)">确认改期</button>
                <button type="button" class="act-btn" @click="rescheduleKey = ''">取消</button>
              </div>
            </div>
          </section>

          <!-- Today -->
          <section class="section-card">
            <div class="section-head">
              <div class="section-title">今天 · {{ board.today }} <span class="badge-cnt">{{ board.todayItems.length }}</span></div>
            </div>
            <p v-if="!board.todayItems.length" class="section-empty">今天没有未完成待办</p>
            <div v-for="entry in board.todayItems" :key="entry.entryKey" class="todo-row">
              <button type="button" class="chk" :disabled="busyKey === entry.entryKey" @click="toggleEntry(entry)" />
              <div class="row-main">
                <div class="row-title">{{ entry.title }}</div>
                <p v-if="entry.note" class="row-note">{{ entry.note }}</p>
                <div class="row-meta">
                  <span v-if="entry.recurrenceSummary" class="rec-chip" :class="{ lunar: entry.recurrenceSummary.startsWith('农历') }">
                    ↻ {{ entry.recurrenceSummary }}
                  </span>
                  <span v-if="entry.isRescheduled" class="resched-chip">单期改期（原 {{ entry.scheduledDate?.slice(5) }}）</span>
                  <span v-for="t in entry.tags" :key="t.id" class="tag-chip"><i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}</span>
                </div>
              </div>
              <div class="row-right">
                <span class="due-pill today">今天</span>
                <template v-if="entry.kind === 'recurring'">
                  <button type="button" class="act-btn" @click="startReschedule(entry)">改期</button>
                  <button type="button" class="act-btn" @click="skipEntry(entry)">跳过</button>
                </template>
                <button type="button" class="act-btn" @click="openEditEntry(entry)">编辑</button>
                <button v-if="entry.kind === 'once'" type="button" class="act-btn danger" @click="deleteItem(entry.itemId, entry.title)">删除</button>
              </div>
              <div v-if="rescheduleKey === entry.entryKey" class="resched-bar">
                <input v-model="rescheduleDate" type="date" min="2000-01-01" max="2100-12-31">
                <button type="button" class="act-btn accent" @click="confirmReschedule(entry)">确认改期</button>
                <button type="button" class="act-btn" @click="rescheduleKey = ''">取消</button>
              </div>
            </div>
          </section>

          <!-- Upcoming -->
          <section class="section-card">
            <div class="section-head">
              <div class="section-title">即将到来 · 未来 30 天 <span class="badge-cnt">{{ board.upcoming.length }}</span></div>
            </div>
            <p v-if="!board.upcoming.length" class="section-empty">未来 30 天暂无待办</p>
            <div v-for="entry in board.upcoming" :key="entry.entryKey" class="todo-row">
              <button type="button" class="chk" :disabled="busyKey === entry.entryKey" @click="toggleEntry(entry)" />
              <div class="row-main">
                <div class="row-title">{{ entry.title }}</div>
                <p v-if="entry.note" class="row-note">{{ entry.note }}</p>
                <div class="row-meta">
                  <span v-if="entry.recurrenceSummary" class="rec-chip" :class="{ lunar: entry.recurrenceSummary.startsWith('农历') }">
                    ↻ {{ entry.recurrenceSummary }}
                  </span>
                  <span v-if="entry.isRescheduled" class="resched-chip">单期改期（原 {{ entry.scheduledDate?.slice(5) }}）</span>
                  <span v-for="t in entry.tags" :key="t.id" class="tag-chip"><i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}</span>
                </div>
              </div>
              <div class="row-right">
                <span class="due-pill">{{ entry.effectiveDate }}</span>
                <template v-if="entry.kind === 'recurring'">
                  <button type="button" class="act-btn" @click="startReschedule(entry)">改期</button>
                  <button type="button" class="act-btn" @click="skipEntry(entry)">跳过</button>
                </template>
                <button type="button" class="act-btn" @click="openEditEntry(entry)">编辑</button>
                <button v-if="entry.kind === 'once'" type="button" class="act-btn danger" @click="deleteItem(entry.itemId, entry.title)">删除</button>
              </div>
              <div v-if="rescheduleKey === entry.entryKey" class="resched-bar">
                <input v-model="rescheduleDate" type="date" min="2000-01-01" max="2100-12-31">
                <button type="button" class="act-btn accent" @click="confirmReschedule(entry)">确认改期</button>
                <button type="button" class="act-btn" @click="rescheduleKey = ''">取消</button>
              </div>
            </div>
          </section>

          <!-- Undated -->
          <section class="section-card">
            <div class="section-head">
              <div class="section-title">无日期 <span class="badge-cnt">{{ board.undated.length }}</span></div>
            </div>
            <p v-if="!board.undated.length" class="section-empty">没有无日期待办</p>
            <div v-for="entry in board.undated" :key="entry.entryKey" class="todo-row">
              <button type="button" class="chk" :disabled="busyKey === entry.entryKey" @click="toggleEntry(entry)" />
              <div class="row-main">
                <div class="row-title">{{ entry.title }}</div>
                <p v-if="entry.note" class="row-note">{{ entry.note }}</p>
                <div v-if="entry.tags.length" class="row-meta">
                  <span v-for="t in entry.tags" :key="t.id" class="tag-chip"><i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}</span>
                </div>
              </div>
              <div class="row-right">
                <button type="button" class="act-btn" @click="openEditEntry(entry)">编辑</button>
                <button type="button" class="act-btn danger" @click="deleteItem(entry.itemId, entry.title)">删除</button>
              </div>
            </div>
          </section>
        </template>
      </div>

      <!-- TAB 2: Recurring Rules -->
      <div v-else-if="activeTab === 'recurring'" class="rule-list">
        <p v-if="!rules.length" class="empty-card">还没有周期任务，点击右上角「+ 新建待办」配置你的第一条周期规则。</p>
        <article v-for="rule in rules" :key="rule.item.id" class="rule-card" :class="{ paused: !rule.item.isActive, 'has-overdue': rule.overdueCount > 0 }">
          <div class="rule-main">
            <div class="rule-top">
              <span class="rule-title">{{ rule.item.title }}</span>
              <span class="status-pill" :class="rule.item.isActive ? 'active' : 'paused'">
                {{ rule.item.isActive ? '启用中' : '已暂停（历史保留）' }}
              </span>
              <span v-if="rule.overdueCount > 0" class="status-pill overdue">{{ rule.overdueCount }} 期逾期</span>
            </div>
            <div class="rule-desc">
              <span class="rec-chip" :class="{ lunar: rule.recurrenceSummary.startsWith('农历') }">↻ {{ rule.recurrenceSummary }}</span>
              <span v-if="rule.nextDate">下次触发：<strong class="mono">{{ rule.nextDate }}</strong></span>
              <span>起止：<span class="mono">{{ rule.item.startDate }}</span> 起 · {{ rule.item.endDate ? `至 ${rule.item.endDate}` : '永不结束' }}</span>
              <span v-for="t in rule.item.tags" :key="t.id" class="tag-chip"><i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}</span>
            </div>
          </div>
          <div class="rule-actions">
            <button
              v-if="rule.overdueCount > 0"
              type="button"
              class="act-btn danger"
              :disabled="busyKey === `skip:${rule.item.id}`"
              @click="skipAllOverdue(rule.item.id)"
            >跳过逾期</button>
            <button type="button" class="act-btn" :class="{ accent: !rule.item.isActive }" :disabled="busyKey === rule.item.id" @click="toggleRuleActive(rule)">
              {{ rule.item.isActive ? '暂停' : '重新启用' }}
            </button>
            <button type="button" class="act-btn" @click="openEditRule(rule)">编辑</button>
            <button type="button" class="act-btn danger" @click="deleteItem(rule.item.id, rule.item.title)">删除</button>
          </div>
        </article>
      </div>

      <!-- TAB 3: History -->
      <div v-else class="section-card">
        <div class="section-head">
          <div class="section-title">已完成与已跳过记录 <span class="badge-cnt">{{ history.total }}</span></div>
        </div>
        <p v-if="!history.items.length" class="section-empty">暂无历史记录</p>
        <div v-for="item in history.items" :key="item.entryKey" class="todo-row">
          <span class="status-pill" :class="item.status === 'skipped' ? 'paused' : 'active'">
            {{ item.status === 'skipped' ? '已跳过' : '已完成' }}
          </span>
          <div class="row-main">
            <div class="row-title done">{{ item.title }}</div>
            <div class="row-meta">
              <span v-if="item.effectiveDate" class="mono">日期 {{ item.effectiveDate }}</span>
              <span v-if="item.recurrenceSummary" class="rec-chip">↻ {{ item.recurrenceSummary }}</span>
              <span v-for="t in item.tags" :key="t.id" class="tag-chip"><i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}</span>
            </div>
          </div>
          <div class="row-right">
            <span class="hist-time">{{ formatCompletedTime(item.completedAt) }}</span>
            <button type="button" class="act-btn" :disabled="busyKey === item.entryKey" @click="toggleEntry(item)">恢复未完成</button>
          </div>
        </div>
        <div v-if="history.items.length < history.total" class="load-more">
          <button type="button" class="act-btn" @click="historyLimit += 50">
            加载更多（已显示 {{ history.items.length }} / {{ history.total }}）
          </button>
        </div>
      </div>
    </div>

    <TodoItemDialog
      :open="dialogOpen"
      :tags="tags"
      :editing-item="editingItem"
      @close="dialogOpen = false"
      @saved="refreshAll"
      @tags-changed="tagsData.refresh()"
    />

    <TodoTagManagerDialog
      :open="tagManagerOpen"
      :tags="tags"
      @close="tagManagerOpen = false"
      @changed="refreshAll"
    />
  </div>
</template>

<style scoped>
.page { min-height: 100dvh; padding: 16px clamp(16px, 3vw, 48px) 36px; }
.topbar { display: flex; align-items: center; justify-content: space-between; padding-bottom: 12px; border-bottom: 1px solid var(--line); }
.identity { display: flex; align-items: center; gap: 14px; }
.topbar-rule { width: 42px; height: 1px; background: var(--line-strong); }
.nav-btn { padding: 6px 14px; border: 1px solid var(--line-strong); border-radius: var(--radius-sm); background: var(--paper-raised); font-weight: 600; text-decoration: none; }

.hero { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin: 22px 0 16px; }
.hero h1 { margin: 0; font-size: 1.75rem; font-weight: 700; }
.hero-actions { display: flex; gap: 10px; }
.btn-primary { padding: 8px 16px; border: 1px solid var(--accent); border-radius: var(--radius-sm); background: var(--accent); color: #fff; font-weight: 600; cursor: pointer; }
.btn-outline { padding: 8px 14px; border: 1px solid var(--line-strong); border-radius: var(--radius-sm); background: var(--paper-raised); color: var(--ink-soft); font-weight: 600; cursor: pointer; }

.tabs { display: inline-flex; padding: 4px; border-radius: 11px; margin-bottom: 16px; background: var(--paper-deep); border: 1px solid var(--line); }
.tab { padding: 6px 16px; border: 0; border-radius: 8px; background: transparent; font-size: 0.88rem; font-weight: 600; color: var(--ink-soft); cursor: pointer; }
.tab.active { background: var(--paper-raised); color: var(--accent-deep); box-shadow: 0 1px 2px rgba(29, 42, 48, 0.06); }
.tab .cnt { margin-left: 4px; font-family: var(--font-mono); font-size: 0.76rem; color: var(--muted); }

.error-banner { padding: 10px 14px; border-radius: var(--radius-sm); background: #f9ebe9; color: var(--danger); margin: 0 0 14px; }

.filter-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; padding: 12px 16px; margin-bottom: 16px; background: var(--paper-raised); border: 1px solid var(--line); border-radius: var(--radius-md); }
.tag-pills { display: flex; flex-wrap: wrap; gap: 7px; }
.pill { display: inline-flex; align-items: center; gap: 5px; padding: 4px 11px; border-radius: 999px; border: 1px solid var(--line); background: var(--paper); color: var(--ink-soft); font-size: 0.82rem; cursor: pointer; }
.pill.active { border-color: var(--accent); background: var(--accent-soft); color: var(--accent-deep); font-weight: 600; }
.pill i { width: 7px; height: 7px; border-radius: 50%; display: inline-block; }
.search-input { width: 230px; padding: 6px 12px; border: 1px solid var(--line); border-radius: var(--radius-sm); background: var(--paper); font-size: 0.85rem; }

.sections { display: flex; flex-direction: column; gap: 16px; }
.section-card { background: var(--paper-raised); border: 1px solid var(--line); border-radius: var(--radius-md); overflow: hidden; }
.section-card.overdue { border-color: #e3c2be; }
.section-head { display: flex; align-items: center; justify-content: space-between; padding: 11px 18px; background: var(--paper); border-bottom: 1px solid var(--line); }
.section-card.overdue .section-head { background: #f9ebe9; border-bottom-color: #ebd0cd; }
.section-title { display: flex; align-items: center; gap: 8px; font-weight: 700; font-size: 0.92rem; }
.section-card.overdue .section-title { color: var(--danger); }
.badge-cnt { font-family: var(--font-mono); font-size: 0.76rem; padding: 1px 7px; border-radius: 999px; background: var(--paper-raised); border: 1px solid var(--line); color: var(--ink-soft); }
.btn-danger-ghost { padding: 4px 11px; border: 1px solid #d9a7a2; border-radius: 7px; background: #fff; color: var(--danger); font-size: 0.8rem; font-weight: 600; cursor: pointer; }
.section-empty { margin: 0; padding: 14px 18px; color: var(--muted); font-size: 0.85rem; }

.todo-row { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; padding: 12px 18px; border-bottom: 1px solid var(--line); }
.todo-row:last-child { border-bottom: 0; }
.chk { flex: none; width: 18px; height: 18px; padding: 0; border-radius: 5px; border: 1.5px solid var(--line-strong); background: #fff; cursor: pointer; }
.chk.overdue { border-color: var(--danger); }
.row-main { flex: 1; min-width: 220px; }
.row-title { font-weight: 600; font-size: 0.95rem; }
.row-title.done { color: var(--muted); text-decoration: line-through; }
.row-note { margin: 2px 0 0; font-size: 0.82rem; color: var(--ink-soft); }
.row-meta { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; margin-top: 5px; }
.rec-chip { font-size: 0.74rem; padding: 1px 7px; border-radius: 5px; background: var(--accent-soft); color: var(--accent-deep); font-weight: 500; }
.rec-chip.lunar { background: #f6efe3; color: var(--warning); }
.resched-chip { font-size: 0.72rem; padding: 1px 6px; border-radius: 5px; background: var(--paper-deep); color: var(--ink-soft); }
.tag-chip { display: inline-flex; align-items: center; gap: 4px; font-size: 0.74rem; padding: 1px 7px; border-radius: 5px; background: var(--paper); border: 1px solid var(--line); color: var(--ink-soft); }
.tag-chip i { width: 6px; height: 6px; border-radius: 50%; display: inline-block; }

.row-right { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; }
.due-pill { font-family: var(--font-mono); font-size: 0.8rem; color: var(--ink-soft); padding: 2px 8px; border-radius: 6px; background: var(--paper); }
.due-pill.overdue { background: #f9ebe9; color: var(--danger); font-weight: 600; }
.due-pill.today { background: var(--accent-soft); color: var(--accent-deep); font-weight: 600; }
.act-btn { padding: 4px 9px; border: 1px solid var(--line-strong); border-radius: 6px; background: var(--paper-raised); color: var(--ink-soft); font-size: 0.78rem; font-weight: 600; cursor: pointer; }
.act-btn.danger { border-color: #dfb4af; color: var(--danger); }
.act-btn.accent { border-color: #a9ccd6; color: var(--accent-deep); background: var(--accent-soft); }
.resched-bar { flex-basis: 100%; display: flex; align-items: center; gap: 8px; padding-top: 6px; padding-left: 30px; }
.resched-bar input { padding: 4px 8px; border: 1px solid var(--line-strong); border-radius: 6px; }

.rule-list { display: flex; flex-direction: column; gap: 12px; }
.rule-card { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 14px; padding: 16px 20px; background: var(--paper-raised); border: 1px solid var(--line); border-radius: var(--radius-md); }
.rule-card.paused { opacity: 0.72; background: #fafcfd; }
.rule-card.has-overdue { border-color: #e3c2be; }
.rule-main { flex: 1; min-width: 240px; }
.rule-top { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.rule-title { font-size: 1rem; font-weight: 700; }
.status-pill { font-size: 0.74rem; padding: 1px 8px; border-radius: 999px; font-weight: 600; }
.status-pill.active { background: #e7f3ec; color: var(--success); }
.status-pill.paused { background: var(--paper-deep); color: var(--muted); }
.status-pill.overdue { background: #f9ebe9; color: var(--danger); }
.rule-desc { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; margin-top: 6px; font-size: 0.84rem; color: var(--ink-soft); }
.mono { font-family: var(--font-mono); font-size: 0.82rem; color: var(--ink); }
.rule-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.hist-time { font-family: var(--font-mono); font-size: 0.78rem; color: var(--muted); }
.load-more { display: flex; justify-content: center; padding: 12px 18px; border-top: 1px solid var(--line); }
.empty-card { padding: 24px; text-align: center; background: var(--paper-raised); border: 1px solid var(--line); border-radius: var(--radius-md); color: var(--muted); }
</style>
