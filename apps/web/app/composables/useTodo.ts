import type {
  CreateTodoPayload,
  RecurrencePreviewPayload,
  RecurrencePreviewResult,
  TodoBoard,
  TodoEntry,
  TodoHistoryItem,
  TodoItem,
  TodoRecurrence,
  TodoRecurringRule,
  TodoTag,
} from '~/utils/todo'

export function todoErrorMessage(error: unknown, fallback: string): string {
  return formatApiErrorMessage(error, fallback, {
    passthroughCodes: ['validation_failed', 'conflict'],
    overrides: { not_found: '待办或标签不存在，可能已被删除' },
  })
}

export interface UpdateTodoPayload {
  title?: string
  note?: string
  dueDate?: string | null
  clearDueDate?: boolean
  tagIds?: string[]
  isActive?: boolean
  startDate?: string | null
  endDate?: string | null
  clearEndDate?: boolean
  recurrence?: TodoRecurrence
}

export function useTodoApi() {
  const authorizedFetch = useAuthorizedFetch()

  async function fetchTags(): Promise<TodoTag[]> {
    const res = await authorizedFetch<{ tags: TodoTag[] }>('/api/todo/tags')
    return res.tags
  }

  async function createTag(name: string, color: string): Promise<TodoTag> {
    const res = await authorizedFetch<{ tag: TodoTag }>('/api/todo/tags', {
      method: 'POST',
      body: { name, color },
    })
    return res.tag
  }

  async function updateTag(id: string, name: string, color: string): Promise<TodoTag> {
    const res = await authorizedFetch<{ tag: TodoTag }>(`/api/todo/tags/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: { name, color },
    })
    return res.tag
  }

  async function deleteTag(id: string): Promise<void> {
    await authorizedFetch(`/api/todo/tags/${encodeURIComponent(id)}`, { method: 'DELETE' })
  }

  async function fetchBoard(params: { upcomingDays?: number; tagId?: string; q?: string } = {}): Promise<TodoBoard> {
    const query: Record<string, string | number> = {}
    if (params.upcomingDays) query.upcomingDays = params.upcomingDays
    if (params.tagId) query.tagId = params.tagId
    if (params.q?.trim()) query.q = params.q.trim()
    return authorizedFetch<TodoBoard>('/api/todo/board', { query })
  }

  async function fetchOccurrences(from: string, to: string): Promise<TodoEntry[]> {
    const res = await authorizedFetch<{ entries: TodoEntry[] }>('/api/todo/occurrences', {
      query: { from, to },
    })
    return res.entries
  }

  async function fetchRecurring(): Promise<TodoRecurringRule[]> {
    const res = await authorizedFetch<{ rules: TodoRecurringRule[] }>('/api/todo/recurring')
    return res.rules
  }

  async function fetchHistory(params: { tagId?: string; limit?: number; offset?: number } = {}): Promise<{ items: TodoHistoryItem[]; total: number }> {
    const query: Record<string, string | number> = {}
    if (params.tagId) query.tagId = params.tagId
    if (params.limit) query.limit = params.limit
    if (params.offset) query.offset = params.offset
    return authorizedFetch<{ items: TodoHistoryItem[]; total: number }>('/api/todo/history', { query })
  }

  async function createItem(payload: CreateTodoPayload): Promise<TodoItem> {
    const res = await authorizedFetch<{ item: TodoItem }>('/api/todo/items', {
      method: 'POST',
      body: payload,
    })
    return res.item
  }

  async function updateItem(id: string, payload: UpdateTodoPayload): Promise<TodoItem> {
    const res = await authorizedFetch<{ item: TodoItem }>(`/api/todo/items/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: payload,
    })
    return res.item
  }

  async function deleteItem(id: string): Promise<void> {
    await authorizedFetch(`/api/todo/items/${encodeURIComponent(id)}`, { method: 'DELETE' })
  }

  async function toggleEntryComplete(entry: Pick<TodoEntry, 'kind' | 'itemId' | 'scheduledDate' | 'status'>): Promise<void> {
    const encodedId = encodeURIComponent(entry.itemId)
    if (entry.kind === 'once') {
      const action = entry.status === 'completed' ? 'uncomplete' : 'complete'
      await authorizedFetch(`/api/todo/items/${encodedId}/${action}`, { method: 'POST' })
      return
    }
    if (!entry.scheduledDate) return
    const encodedDate = encodeURIComponent(entry.scheduledDate)
    const action = entry.status === 'completed' || entry.status === 'skipped' ? 'uncomplete' : 'complete'
    await authorizedFetch(`/api/todo/items/${encodedId}/occurrences/${encodedDate}/${action}`, { method: 'POST' })
  }

  async function skipOccurrence(itemId: string, scheduledDate: string): Promise<void> {
    await authorizedFetch(
      `/api/todo/items/${encodeURIComponent(itemId)}/occurrences/${encodeURIComponent(scheduledDate)}/skip`,
      { method: 'POST' },
    )
  }

  async function rescheduleOccurrence(itemId: string, scheduledDate: string, effectiveDate: string): Promise<void> {
    await authorizedFetch(
      `/api/todo/items/${encodeURIComponent(itemId)}/occurrences/${encodeURIComponent(scheduledDate)}/reschedule`,
      { method: 'POST', body: { effectiveDate } },
    )
  }

  async function skipAllOverdue(itemId?: string): Promise<number> {
    const res = await authorizedFetch<{ skippedCount: number }>('/api/todo/overdue/skip-all', {
      method: 'POST',
      body: itemId ? { itemId } : {},
    })
    return res.skippedCount
  }

  async function previewRecurrence(payload: RecurrencePreviewPayload): Promise<RecurrencePreviewResult> {
    return authorizedFetch<RecurrencePreviewResult>('/api/todo/recurrence/preview', {
      method: 'POST',
      body: payload,
    })
  }

  return {
    fetchTags,
    createTag,
    updateTag,
    deleteTag,
    fetchBoard,
    fetchOccurrences,
    fetchRecurring,
    fetchHistory,
    createItem,
    updateItem,
    deleteItem,
    toggleEntryComplete,
    skipOccurrence,
    rescheduleOccurrence,
    skipAllOverdue,
    previewRecurrence,
  }
}
