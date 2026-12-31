<script setup lang="ts">
import type { TodoBoard, TodoEntry, TodoKind, TodoTag } from '~/utils/todo'
import { groupEntriesByDate } from '~/utils/todo'

definePageMeta({ middleware: 'auth' })

const { user, logout } = useAuth()
const todoApi = useTodoApi()

const signOutError = ref('')
const busyKey = ref('')
const skippingOverdue = ref(false)
const dialogOpen = ref(false)
const dialogInitialDate = ref('')
const dialogInitialKind = ref<TodoKind>('once')

const [
  { month, loading, loadError, navigate, goToday },
  { items: latestItems, loading: latestLoading, loadError: latestError },
  boardData,
  tagsData,
] = await Promise.all([
  useCalendar(),
  useRssLatest(),
  useAsyncData<{ board: TodoBoard | null; error: string }>(
    'home:todo:board',
    async () => {
      try {
        return { board: await todoApi.fetchBoard({ upcomingDays: 7 }), error: '' }
      } catch (err: unknown) {
        return { board: null, error: todoErrorMessage(err, '待办加载失败') }
      }
    },
    { default: () => ({ board: null, error: '' }) },
  ),
  useAsyncData<TodoTag[]>(
    'home:todo:tags',
    async () => {
      try {
        return await todoApi.fetchTags()
      } catch {
        return []
      }
    },
    { default: () => [] },
  ),
])

const calRange = computed(() => {
  const days = month.value?.days ?? []
  if (!days.length) return { from: '', to: '' }
  return { from: days[0]?.date ?? '', to: days[days.length - 1]?.date ?? '' }
})

const occData = await useAsyncData<TodoEntry[]>(
  computed(() => `home:todo:occ:${calRange.value.from}:${calRange.value.to}`),
  async () => {
    if (!calRange.value.from || !calRange.value.to) return []
    try {
      return await todoApi.fetchOccurrences(calRange.value.from, calRange.value.to)
    } catch {
      return []
    }
  },
  { default: () => [] },
)

const entriesByDate = computed(() => groupEntriesByDate(occData.data.value))

async function refreshTodos(): Promise<void> {
  await Promise.all([boardData.refresh(), occData.refresh()])
}

async function refreshTags(): Promise<void> {
  await tagsData.refresh()
}

async function handleToggle(entry: TodoEntry): Promise<void> {
  if (busyKey.value) return
  busyKey.value = entry.entryKey
  try {
    await todoApi.toggleEntryComplete(entry)
    await refreshTodos()
  } finally {
    busyKey.value = ''
  }
}

async function handleSkipEntry(entry: TodoEntry): Promise<void> {
  if (busyKey.value || !entry.scheduledDate) return
  busyKey.value = entry.entryKey
  try {
    await todoApi.skipOccurrence(entry.itemId, entry.scheduledDate)
    await refreshTodos()
  } finally {
    busyKey.value = ''
  }
}

async function handleRescheduleEntry(entry: TodoEntry, effectiveDate: string): Promise<void> {
  if (busyKey.value || !entry.scheduledDate) return
  busyKey.value = entry.entryKey
  try {
    await todoApi.rescheduleOccurrence(entry.itemId, entry.scheduledDate, effectiveDate)
    await refreshTodos()
  } finally {
    busyKey.value = ''
  }
}

async function handleQuickAdd(input: { date: string; title: string; note: string }): Promise<void> {
  await todoApi.createItem({
    kind: 'once',
    title: input.title,
    note: input.note,
    dueDate: input.date,
    tagIds: [],
  })
  await refreshTodos()
}

async function handleSkipOverdue(): Promise<void> {
  if (skippingOverdue.value) return
  skippingOverdue.value = true
  try {
    await todoApi.skipAllOverdue()
    await refreshTodos()
  } finally {
    skippingOverdue.value = false
  }
}

function openNewDialog(date = '', kind: TodoKind = 'once'): void {
  dialogInitialDate.value = date
  dialogInitialKind.value = kind
  dialogOpen.value = true
}

async function signOut(): Promise<void> {
  signOutError.value = ''
  try {
    await logout()
    await navigateTo('/login')
  } catch {
    signOutError.value = '退出失败，请检查网络后重试。'
  }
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

        <nav class="topnav" aria-label="主要功能">
          <NuxtLink class="topnav-link" to="/ledger">记账</NuxtLink>
          <NuxtLink class="topnav-link" to="/todo">待办</NuxtLink>
          <NuxtLink class="topnav-link" to="/rss">订阅</NuxtLink>
          <a class="topnav-link" href="#world-clock">世界时钟</a>
        </nav>

        <div class="account">
          <span class="status-dot" aria-hidden="true"></span>
          <span class="email" :title="user?.email">{{ user?.email ?? '未登录' }}</span>
          <button type="button" class="logout" @click="signOut">退出 ↗</button>
        </div>
      </header>

      <p v-if="signOutError" class="signout-error" role="alert">{{ signOutError }}</p>

      <main class="board">
        <MarsCalendar
          :month="month"
          :loading="loading"
          :error="loadError"
          :entries-by-date="entriesByDate"
          :busy-key="busyKey"
          :navigate="navigate"
          :go-today="goToday"
          :quick-add="handleQuickAdd"
          :toggle-entry="handleToggle"
          :skip-entry="handleSkipEntry"
          :reschedule-entry="handleRescheduleEntry"
          @open-recurring="(date) => openNewDialog(date, 'recurring')"
        />

        <div class="right-column">
          <MarsTodoWidget
            :board="boardData.data.value.board"
            :loading="boardData.pending.value"
            :error="boardData.data.value.error"
            :busy-key="busyKey"
            :skipping-overdue="skippingOverdue"
            @toggle="handleToggle"
            @skip-overdue="handleSkipOverdue"
            @open-new="openNewDialog('', 'once')"
          />
          <MarsWorldClock />
        </div>

        <MarsRssLatest :items="latestItems" :loading="latestLoading" :error="latestError" />
      </main>
    </div>

    <TodoItemDialog
      :open="dialogOpen"
      :tags="tagsData.data.value"
      :initial-date="dialogInitialDate"
      :initial-kind="dialogInitialKind"
      @close="dialogOpen = false"
      @saved="refreshTodos"
      @tags-changed="refreshTags"
    />
  </div>
</template>

<style scoped>
.page {
  min-height: 100dvh;
  padding: 16px clamp(16px, 3vw, 48px) 32px;
}

.topbar,
.identity,
.topnav,
.account {
  display: flex;
  align-items: center;
}

.topbar {
  gap: 28px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--line);
}

.identity {
  gap: 14px;
}

.topbar-rule {
  width: 42px;
  height: 1px;
  background: var(--line-strong);
}

.topnav {
  margin-left: auto;
  gap: 24px;
}

.topnav-link,
.logout {
  display: inline-flex;
  align-items: center;
  min-height: 44px;
  padding: 0 3px;
  border: 0;
  border-bottom: 2px solid transparent;
  background: transparent;
  font-size: 1rem;
  font-weight: 600;
  text-decoration: none;
  cursor: pointer;
}

.topnav-link:hover,
.logout:hover {
  border-color: var(--accent);
  color: var(--accent-deep);
}

.account {
  gap: 10px;
  min-width: 0;
  font-size: 0.875rem;
}

.account::before {
  content: '';
  height: 20px;
  margin-right: 14px;
  border-left: 1px solid var(--line-strong);
}

.status-dot {
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--success);
}

.email {
  max-width: 18rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.logout {
  flex: none;
  margin-left: 8px;
  font-size: inherit;
}

.signout-error {
  color: var(--danger);
}

.board {
  display: grid;
  grid-template-columns: minmax(0, 62fr) minmax(0, 38fr);
  gap: 20px;
  padding-top: 20px;
  align-items: start;
}

.right-column {
  display: flex;
  flex-direction: column;
  gap: 20px;
  min-width: 0;
}

@media (max-width: 1099px) {
  .board {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 767px) {
  .page {
    padding: 8px 10px 24px;
  }

  .topbar {
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0 12px;
    padding-bottom: 0;
  }

  .topbar-rule,
  .account::before {
    display: none;
  }

  .account {
    flex: 1;
    justify-content: flex-end;
    gap: 6px;
  }

  .topnav {
    order: 3;
    width: 100%;
    justify-content: space-around;
    gap: 0;
    border-top: 1px solid var(--line);
  }

  .board {
    gap: 14px;
    padding-top: 14px;
  }
}
</style>
