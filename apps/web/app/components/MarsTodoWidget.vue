<script setup lang="ts">
import type { TodoBoard, TodoEntry } from '~/utils/todo'

const props = defineProps<{
  board: TodoBoard | null
  loading: boolean
  error: string
  busyKey: string
  skippingOverdue: boolean
}>()

const emit = defineEmits<{
  toggle: [entry: TodoEntry]
  skipOverdue: []
  openNew: []
}>()

const overdue = computed(() => props.board?.overdue ?? [])
const todayItems = computed(() => props.board?.todayItems ?? [])
const upcoming = computed(() => props.board?.upcoming ?? [])
const hasOverdueRecurring = computed(() => overdue.value.some((e) => e.kind === 'recurring'))
const isEmpty = computed(() => !overdue.value.length && !todayItems.value.length && !upcoming.value.length)

function shortDate(iso: string | null): string {
  return iso ? iso.slice(5) : ''
}
</script>

<template>
  <section class="dashboard-panel todo-widget">
    <header class="dashboard-heading">
      <h2>待办</h2>
      <div class="head-actions">
        <button type="button" class="btn-new" @click="emit('openNew')">+ 新建</button>
        <NuxtLink class="link-all" to="/todo">全部待办 ↗</NuxtLink>
      </div>
    </header>

    <p v-if="props.error" class="error" role="alert">{{ props.error }}</p>
    <p v-else-if="!props.board && props.loading" class="state">加载中…</p>
    <p v-else-if="isEmpty" class="state">近期没有未完成待办。</p>

    <div v-else class="groups">
      <div v-if="overdue.length" class="group">
        <div class="group-label overdue">
          <span>已逾期 · {{ overdue.length }}</span>
          <button
            v-if="hasOverdueRecurring"
            type="button"
            class="skip-mini"
            :disabled="props.skippingOverdue"
            @click="emit('skipOverdue')"
          >
            {{ props.skippingOverdue ? '处理中…' : '跳过全部逾期' }}
          </button>
        </div>
        <div
          v-for="entry in overdue"
          :key="entry.entryKey"
          class="row is-overdue"
        >
          <button
            type="button"
            class="chk overdue"
            :aria-label="'完成 ' + entry.title"
            :disabled="props.busyKey === entry.entryKey"
            @click="emit('toggle', entry)"
          />
          <div class="main">
            <div class="top">
              <span class="title">{{ entry.title }}</span>
              <span class="date overdue">{{ shortDate(entry.effectiveDate) }}</span>
            </div>
            <div v-if="entry.recurrenceSummary || entry.tags.length" class="sub">
              <span v-if="entry.recurrenceSummary" class="rec-chip">↻ {{ entry.recurrenceSummary }}</span>
              <span v-for="t in entry.tags" :key="t.id" class="tag-dot">
                <i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}
              </span>
            </div>
          </div>
        </div>
      </div>

      <div v-if="todayItems.length" class="group">
        <div class="group-label">
          <span>今天 · {{ props.board?.today.slice(5) }}</span>
          <span>{{ todayItems.length }} 项</span>
        </div>
        <div v-for="entry in todayItems" :key="entry.entryKey" class="row">
          <button
            type="button"
            class="chk"
            :aria-label="'完成 ' + entry.title"
            :disabled="props.busyKey === entry.entryKey"
            @click="emit('toggle', entry)"
          />
          <div class="main">
            <div class="top">
              <span class="title">{{ entry.title }}</span>
              <span class="date">今天</span>
            </div>
            <div v-if="entry.recurrenceSummary || entry.tags.length" class="sub">
              <span v-if="entry.recurrenceSummary" class="rec-chip">↻ {{ entry.recurrenceSummary }}</span>
              <span v-for="t in entry.tags" :key="t.id" class="tag-dot">
                <i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}
              </span>
            </div>
          </div>
        </div>
      </div>

      <div v-if="upcoming.length" class="group">
        <div class="group-label">
          <span>未来 7 天</span>
          <span>{{ upcoming.length }} 项</span>
        </div>
        <div v-for="entry in upcoming" :key="entry.entryKey" class="row">
          <button
            type="button"
            class="chk"
            :aria-label="'完成 ' + entry.title"
            :disabled="props.busyKey === entry.entryKey"
            @click="emit('toggle', entry)"
          />
          <div class="main">
            <div class="top">
              <span class="title">{{ entry.title }}</span>
              <span class="date">{{ shortDate(entry.effectiveDate) }}</span>
            </div>
            <div v-if="entry.recurrenceSummary || entry.tags.length" class="sub">
              <span v-if="entry.recurrenceSummary" class="rec-chip">↻ {{ entry.recurrenceSummary }}</span>
              <span v-for="t in entry.tags" :key="t.id" class="tag-dot">
                <i :style="{ background: t.color || '#2f7f96' }"></i>{{ t.name }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.head-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.btn-new {
  padding: 4px 10px;
  border: 1px solid var(--accent);
  border-radius: var(--radius-sm);
  background: var(--accent);
  color: #fff;
  font-size: 0.8rem;
  font-weight: 600;
  cursor: pointer;
}

.btn-new:hover {
  background: var(--accent-deep);
}

.link-all {
  font-size: 0.82rem;
  font-weight: 600;
  color: var(--accent-deep);
  text-decoration: none;
}

.groups {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.group-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
  padding-bottom: 4px;
  border-bottom: 1px solid var(--line);
  font-size: 0.75rem;
  font-weight: 700;
  color: var(--ink-soft);
}

.group-label.overdue {
  color: var(--danger);
  border-bottom-color: #ebd0cd;
}

.skip-mini {
  border: 0;
  padding: 0;
  background: transparent;
  color: var(--danger);
  font-size: 0.74rem;
  font-weight: 600;
  text-decoration: underline;
  cursor: pointer;
}

.row {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 7px 6px;
  border-radius: 8px;
}

.row:hover {
  background: var(--paper);
}

.row.is-overdue {
  background: #f9ebe9;
}

.chk {
  flex: none;
  width: 16px;
  height: 16px;
  margin-top: 2px;
  padding: 0;
  border: 1.5px solid var(--line-strong);
  border-radius: 4px;
  background: #fff;
  cursor: pointer;
}

.chk.overdue {
  border-color: var(--danger);
}

.chk:hover {
  border-color: var(--accent);
}

.main {
  flex: 1;
  min-width: 0;
}

.top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.title {
  font-size: 0.86rem;
  font-weight: 600;
  color: var(--ink);
  word-break: break-word;
}

.date {
  flex: none;
  font-family: var(--font-mono);
  font-size: 0.74rem;
  color: var(--muted);
}

.date.overdue {
  color: var(--danger);
  font-weight: 600;
}

.sub {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin-top: 3px;
}

.rec-chip {
  padding: 0 5px;
  border-radius: 4px;
  background: var(--accent-soft);
  color: var(--accent-deep);
  font-size: 0.7rem;
}

.tag-dot {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 0 5px;
  border: 1px solid var(--line);
  border-radius: 4px;
  background: var(--paper);
  font-size: 0.68rem;
  color: var(--ink-soft);
}

.tag-dot i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  display: inline-block;
}

.state {
  margin: 0;
  color: var(--muted);
  font-size: 0.82rem;
}

.error {
  margin: 0;
  color: var(--danger);
  font-size: 0.82rem;
}
</style>
