<script setup lang="ts">
import type { LedgerBudgetActivity, LedgerBudgetCategory, LedgerMovementKind } from '~/utils/ledger'
import { ledgerError, ledgerForeignDebts, ledgerMoney, ledgerMonthLabel } from '~/utils/ledger'
import { computeApplyPlanPreview } from '~/utils/ledger-budget'

definePageMeta({ middleware: 'auth' })
useHead({ title: '预算 · Mars' })

const api = useLedger()
const route = useRoute()
const month = computed(() => (typeof route.query.month === 'string' ? route.query.month : undefined))
const selectedId = computed(() => (typeof route.query.categoryId === 'string' ? route.query.categoryId : ''))
const budgetRequest = useAsyncData('ledger:budget', (_app, { signal }) => api.budget(month.value, signal), { watch: [month] })
const activityRequest = useAsyncData(
  'ledger:budget-activity',
  async (_app, { signal }) => ({
    activity: selectedId.value ? await api.budgetActivity(selectedId.value, month.value ?? '', undefined, signal) : null,
  }),
  { watch: [month, selectedId] },
)
const [
  { data, pending, error, refresh },
  { data: activity, pending: activityPending, error: activityError, refresh: refreshActivity },
] = await Promise.all([budgetRequest, activityRequest])

const budget = shallowRef(data.value)
watch(data, (value) => { if (value) budget.value = value })
const draft = ref<{ kind: LedgerMovementKind; categoryId?: string }>()
const applyDialog = ref<{ open: boolean; categoryId?: string }>({ open: false })
const more = shallowRef<{ entries: LedgerBudgetActivity['entries']; nextCursor: string | null }>()
const morePending = ref(false)
const moreError = ref('')
const shownActivity = computed(() =>
  activity.value?.activity?.category.id === selectedId.value && activity.value.activity.month === budget.value?.month
    ? activity.value.activity
    : undefined,
)
const nextCursor = computed(() => (more.value ? more.value.nextCursor : shownActivity.value?.nextCursor))
const activityEntries = computed(() => [...(shownActivity.value?.entries ?? []), ...(more.value?.entries ?? [])])
const canAdjust = computed(() => budget.value?.canEdit && !pending.value && !error.value && Boolean(budget.value.categories.length))
const overspendingCount = computed(() => budget.value?.categories.filter(c => c.availableMinor < 0).length ?? 0)
const foreignDebts = computed(() => ledgerForeignDebts(budget.value?.foreignDebtMinor))
const plannedCategoryCount = computed(() => budget.value?.categories.filter(c => c.plannedMinor !== null).length ?? 0)
const topUpPreview = computed(() => (budget.value ? computeApplyPlanPreview(budget.value, 'top_up') : null))

watch([activity, month, selectedId], () => {
  more.value = undefined
  moreError.value = ''
})

function changeMonth(event: Event): void {
  const value = (event.target as HTMLInputElement).value
  void navigateTo({ path: '/ledger/budget', query: { month: value || undefined } })
}

function categoryLink(categoryId?: string) {
  return { path: '/ledger/budget', query: { month: month.value, categoryId }, hash: categoryId ? '#budget-activity' : '' }
}

function rowTopUpGap(row: LedgerBudgetCategory): number {
  if (row.archived || row.plannedMinor === null) return 0
  return Math.max(0, row.plannedMinor - (row.carryoverMinor + row.netAssignedMinor))
}

function adjustCategory(row: LedgerBudgetCategory): void {
  let kind: LedgerMovementKind = row.archived ? 'return' : 'allocate'
  if (row.availableMinor < 0) {
    kind = (budget.value?.unassignedMinor ?? 0) >= 0 ? 'cover_overspending' : 'move'
  }
  draft.value = { kind, categoryId: row.categoryId }
}

async function loadMore(): Promise<void> {
  const current = shownActivity.value
  const cursor = nextCursor.value
  if (!current || !cursor || morePending.value || activityPending.value) return
  morePending.value = true
  moreError.value = ''
  try {
    const page = await api.budgetActivity(current.category.id, current.month, cursor)
    if (shownActivity.value === current && !activityPending.value) {
      more.value = { entries: [...(more.value?.entries ?? []), ...page.entries], nextCursor: page.nextCursor }
    }
  } catch (failure: unknown) {
    if (shownActivity.value === current) moreError.value = ledgerError(failure, '无法加载更多明细，请重试。')
  } finally {
    morePending.value = false
  }
}

async function refreshBudget(): Promise<void> {
  await Promise.all([refresh(), refreshActivity()])
}

async function saved(): Promise<void> {
  draft.value = undefined
  applyDialog.value = { open: false }
  await refreshBudget()
}
</script>

<template>
  <LedgerShell title="预算">
    <template #action>
      <div v-if="canAdjust" class="budget-head-actions">
        <button
          v-if="budget?.hasPlan"
          class="ledger-button ledger-button-primary"
          type="button"
          @click="applyDialog = { open: true }"
        >
          按计划一键拨款
        </button>
        <button
          class="ledger-button"
          :class="{ 'ledger-button-primary': !budget?.hasPlan }"
          type="button"
          @click="draft = { kind: 'allocate' }"
        >
          调整预算
        </button>
      </div>
    </template>

    <LedgerBudgetNav />

    <div class="ledger-stack" :aria-busy="pending">
      <div class="ledger-section-head">
        <label class="ledger-field budget-month">
          月份
          <input type="month" :value="month ?? budget?.month" :max="budget?.book.currentMonth" @change="changeMonth">
        </label>
        <div v-if="budget && !budget.canEdit" class="budget-month-status">
          <span class="ledger-muted">截至 {{ budget.asOfDate }} · 只读</span>
          <NuxtLink :to="{ path: '/ledger/budget', query: { categoryId: selectedId || undefined } }">回到本月</NuxtLink>
        </div>
      </div>

      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取预算，请稍后重试。') }}</p>
        <button class="ledger-button" type="button" @click="refreshBudget()">重新读取</button>
        <NuxtLink v-if="month" class="ledger-button" to="/ledger/budget">回到本月</NuxtLink>
      </div>
      <p v-if="pending" class="ledger-muted" role="status">正在读取预算…</p>

      <template v-if="budget && !error">
        <dl class="ledger-summary">
          <div>
            <dt>{{ budget.unassignedMinor < 0 ? '资金缺口' : '待分配' }}</dt>
            <dd :class="budget.unassignedMinor < 0 ? 'ledger-expense' : 'ledger-income'">{{ ledgerMoney(Math.abs(budget.unassignedMinor)) }}</dd>
          </div>
          <div><dt>预算资金</dt><dd>{{ ledgerMoney(budget.budgetFundsMinor) }}</dd></div>
          <div>
            <dt>本月计划总额</dt>
            <dd>{{ budget.hasPlan ? ledgerMoney(budget.plannedTotalMinor) : '未设置' }}</dd>
            <small class="ledger-muted">
              <template v-if="budget.hasPlan">已设置 {{ plannedCategoryCount }} 个分类</template>
              <NuxtLink v-else to="/ledger/budget/plan">前往制定计划</NuxtLink>
            </small>
          </div>
        </dl>

        <div v-if="canAdjust && topUpPreview && topUpPreview.items.length" class="budget-plan-banner">
          <span>
            本月尚有 <strong>{{ topUpPreview.items.length }} 个分类</strong>未达计划额（补齐至计划需
            <strong>{{ ledgerMoney(topUpPreview.totalNeedMinor) }}</strong>）。
          </span>
          <button class="ledger-button ledger-button-primary budget-banner-btn" type="button" @click="applyDialog = { open: true }">
            预览并一键拨款
          </button>
        </div>

        <p v-if="foreignDebts.length" class="ledger-empty">
          外币待还 {{ foreignDebts.map(item => ledgerMoney(item.amount, item.currency)).join(' · ') }}。实际还款时按人民币扣款金额扣减预算资金。
        </p>
        <p v-if="budget.unassignedMinor < 0" class="ledger-empty">资金出现缺口。可退回分类中的剩余预算。</p>
        <p v-if="!budget.book.initialized" class="ledger-empty">
          先在账户页录入现金类账户的余额和信用账户的欠款。 <NuxtLink to="/ledger/accounts">管理账户</NuxtLink>
        </p>
        <section v-else class="ledger-stack" aria-labelledby="budget-categories">
          <div class="ledger-section-head">
            <h2 id="budget-categories">{{ ledgerMonthLabel(budget.month) }}分类预算</h2>
            <span v-if="overspendingCount" class="ledger-expense">{{ overspendingCount }} 个分类超支</span>
          </div>
          <p v-if="!budget.categories.length" class="ledger-empty">这个月没有可显示的支出分类。 <NuxtLink to="/ledger/accounts">管理分类</NuxtLink></p>
          <ul v-else class="ledger-list budget-categories">
            <li v-for="row in budget.categories" :key="row.categoryId" class="budget-row" :class="{ 'budget-selected': selectedId === row.categoryId }">
              <div class="budget-row-title">
                <NuxtLink :to="categoryLink(row.categoryId)" :aria-label="`查看${row.name}预算明细`">{{ row.name }}</NuxtLink>
                <small v-if="row.archived" class="ledger-muted">已归档</small>
                <small v-else-if="row.availableMinor < 0" class="ledger-expense">超支 {{ ledgerMoney(-row.availableMinor) }}</small>
                <small v-else-if="rowTopUpGap(row) > 0" class="budget-gap-hint">距计划差 {{ ledgerMoney(rowTopUpGap(row)) }}</small>
              </div>
              <dl class="budget-figures">
                <div><dt>本月计划</dt><dd>{{ row.plannedMinor === null ? '—' : ledgerMoney(row.plannedMinor) }}</dd></div>
                <div><dt>上月结转</dt><dd>{{ ledgerMoney(row.carryoverMinor) }}</dd></div>
                <div><dt>本月净分配</dt><dd>{{ ledgerMoney(row.netAssignedMinor) }}</dd></div>
                <div><dt>本月净扣减</dt><dd>{{ ledgerMoney(row.netUsedMinor) }}</dd></div>
                <div><dt>可用</dt><dd class="ledger-amount" :class="{ 'ledger-expense': row.availableMinor < 0 }">{{ ledgerMoney(row.availableMinor) }}</dd></div>
              </dl>
              <div v-if="canAdjust" class="budget-row-actions">
                <button
                  v-if="rowTopUpGap(row) > 0"
                  class="ledger-button budget-btn-sm"
                  type="button"
                  @click="applyDialog = { open: true, categoryId: row.categoryId }"
                >
                  按计划补齐
                </button>
                <button
                  v-if="!row.archived || row.availableMinor !== 0"
                  class="ledger-button budget-btn-sm"
                  type="button"
                  :aria-label="`调整${row.name}预算`"
                  @click="adjustCategory(row)"
                >
                  {{ row.availableMinor < 0 && budget.unassignedMinor >= 0 ? '补超支' : row.archived && row.availableMinor > 0 ? '退回' : '调整' }}
                </button>
              </div>
            </li>
          </ul>
        </section>

        <section v-if="selectedId" class="ledger-stack" aria-labelledby="budget-activity" :aria-busy="activityPending">
          <div class="ledger-section-head">
            <h2 id="budget-activity">{{ shownActivity ? `${shownActivity.category.name} · 预算明细` : '预算明细' }}</h2>
            <NuxtLink :to="categoryLink()">收起明细</NuxtLink>
          </div>
          <p v-if="activityError" class="ledger-error" role="alert">{{ ledgerError(activityError, '无法读取分类明细。') }}</p>
          <p v-else-if="activityPending" class="ledger-muted" role="status">正在读取分类明细…</p>
          <template v-if="shownActivity">
            <div class="ledger-section-head">
              <span class="ledger-muted">本月净扣减 <strong class="ledger-amount">{{ ledgerMoney(shownActivity.netUsedMinor) }}</strong></span>
              <NuxtLink :to="{ path: '/ledger', query: { month: budget.month, categoryId: selectedId } }">查看该分类流水</NuxtLink>
            </div>
            <p v-if="!activityEntries.length" class="ledger-empty">这个月没有扣减或恢复预算的流水。</p>
            <ul v-else class="ledger-list budget-categories">
              <li v-for="entry in activityEntries" :key="entry.transactionId">
                <NuxtLink class="ledger-row budget-transaction" :to="{ path: '/ledger', query: { month: budget.month, categoryId: selectedId, transactionId: entry.transactionId } }">
                  <span><strong>{{ entry.kind === 'refund' ? '退款' : '支出' }} {{ ledgerMoney(entry.amountMinor) }}</strong><small>{{ entry.date }}</small></span>
                  <strong class="ledger-amount" :class="entry.budgetUsedMinor < 0 ? 'ledger-income' : 'ledger-expense'">
                    {{ entry.budgetUsedMinor < 0 ? '恢复' : '扣减' }} {{ ledgerMoney(Math.abs(entry.budgetUsedMinor)) }}
                  </strong>
                </NuxtLink>
              </li>
            </ul>
            <p v-if="moreError" class="ledger-error" role="alert">{{ moreError }}</p>
            <button v-if="nextCursor" class="ledger-button budget-more" type="button" :disabled="morePending || activityPending" @click="loadMore">
              {{ morePending ? '加载中…' : '加载更多' }}
            </button>
          </template>
        </section>
      </template>
    </div>

    <LedgerBudgetMovementDialog
      v-if="draft && budget"
      :budget="budget"
      :initial-kind="draft.kind"
      :category-id="draft.categoryId"
      :refresh-budget="refreshBudget"
      @close="draft = undefined"
      @saved="saved"
    />
    <LedgerBudgetApplyPlanDialog
      v-if="applyDialog.open && budget"
      :budget="budget"
      :category-id="applyDialog.categoryId"
      :refresh-budget="refreshBudget"
      @close="applyDialog = { open: false }"
      @saved="saved"
    />
  </LedgerShell>
</template>

<style scoped>
.budget-head-actions { display: flex; gap: 0.5rem; flex-wrap: wrap; }
.budget-month { width: min(12rem, 100%); }
.budget-month-status { display: flex; flex-wrap: wrap; gap: 0.75rem; }
.budget-plan-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  flex-wrap: wrap;
  padding: 0.75rem 1rem;
  border-radius: 10px;
  background: var(--accent-soft);
  border: 1px solid #bddae3;
  color: var(--accent-deep);
  font-size: 0.88rem;
}
.budget-banner-btn { min-height: 34px; padding: 0.3rem 0.75rem; font-size: 0.85rem; }
.budget-categories {
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}
.budget-row {
  display: grid;
  grid-template-columns: minmax(120px, 1.15fr) minmax(0, 4.35fr) 10.5rem;
  gap: 0.75rem;
  align-items: center;
  padding: 0.75rem clamp(0.75rem, 2vw, 1.25rem);
}
.budget-selected { background: var(--accent-soft); }
.budget-row-title {
  display: grid;
  min-width: 0;
  overflow-wrap: anywhere;
  font-weight: 650;
}
.budget-row-title a { color: var(--accent-deep); }
.budget-gap-hint { color: #8a6a37; font-weight: 500; }
.budget-row-actions {
  display: flex;
  gap: 0.4rem;
  justify-content: flex-end;
  white-space: nowrap;
}
.budget-btn-sm { min-height: 34px; padding: 0.25rem 0.65rem; font-size: 0.85rem; }
.budget-figures {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 0.5rem;
  margin: 0;
}
.budget-figures dt { font-size: 0.8rem; color: var(--ink-soft); }
.budget-figures dd { margin: 0; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
.budget-transaction { color: inherit; text-decoration: none; }
.budget-transaction:hover { background: var(--accent-soft); }
.budget-more { justify-self: center; }
@media (max-width: 760px) {
  .budget-row { grid-template-columns: minmax(0, 1fr) auto; }
  .budget-figures { grid-row: 2; grid-column: 1 / -1; grid-template-columns: repeat(3, minmax(0, 1fr)); }
}
@media (max-width: 360px) {
  .budget-figures { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
