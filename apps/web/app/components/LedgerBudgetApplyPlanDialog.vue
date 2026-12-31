<script setup lang="ts">
import type { LedgerBudget } from '~/utils/ledger'
import type { LedgerBudgetApplyMode } from '~/utils/ledger-budget'
import { ledgerError, ledgerMoney, ledgerMonthLabel } from '~/utils/ledger'
import { computeApplyPlanPreview } from '~/utils/ledger-budget'

const props = defineProps<{
  budget: LedgerBudget
  categoryId?: string
  refreshBudget: () => Promise<void>
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const api = useLedger()

const mode = ref<LedgerBudgetApplyMode>('top_up')
const busy = ref(false)
const errorMessage = ref('')
let lastAttempt: { payload: string; id: string } | undefined

const filterIds = computed(() => (props.categoryId ? [props.categoryId] : undefined))
const targetCategory = computed(() =>
  props.categoryId ? props.budget.categories.find(c => c.categoryId === props.categoryId) : undefined,
)
const preview = computed(() => computeApplyPlanPreview(props.budget, mode.value, filterIds.value))
const title = computed(() =>
  targetCategory.value
    ? `按计划拨款 · ${targetCategory.value.name}（${ledgerMonthLabel(props.budget.month)}）`
    : `按计划一键拨款（${ledgerMonthLabel(props.budget.month)}）`,
)

watch(mode, () => {
  errorMessage.value = ''
})

async function submit(): Promise<void> {
  if (busy.value || !preview.value.items.length || preview.value.shortfallMinor > 0) return
  const payload = JSON.stringify({
    month: props.budget.month,
    mode: mode.value,
    categoryIds: filterIds.value ?? [],
  })
  if (lastAttempt?.payload !== payload) {
    lastAttempt = { payload, id: crypto.randomUUID() }
  }
  busy.value = true
  errorMessage.value = ''
  try {
    await api.applyBudgetPlan({
      operationId: lastAttempt.id,
      month: props.budget.month,
      mode: mode.value,
      categoryIds: filterIds.value,
    })
    emit('saved')
  } catch (error: unknown) {
    const { code } = parseApiError(error)
    if (
      code === 'ledger_budget_conflict'
      || code === 'ledger_budget_insufficient_funds'
      || code === 'ledger_operation_conflict'
    ) {
      await props.refreshBudget()
    }
    errorMessage.value = ledgerError(error, '按计划拨款失败，请稍后重试。')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <LedgerDialog :title="title" :busy="busy" @close="emit('close')">
    <div class="apply-stack">
      <div class="apply-mode-switch">
        <button
          type="button"
          class="apply-mode-option"
          :class="{ active: mode === 'top_up' }"
          :disabled="busy"
          @click="mode = 'top_up'"
        >
          <strong>补齐至计划（含结转）</strong>
          <small>差额 = 计划额 − (上月结转 + 本月已分配)</small>
        </button>
        <button
          type="button"
          class="apply-mode-option"
          :class="{ active: mode === 'full_plan' }"
          :disabled="busy"
          @click="mode = 'full_plan'"
        >
          <strong>按计划全额拨入（不含结转）</strong>
          <small>差额 = 计划额 − 本月已分配（适合攒钱分类）</small>
        </button>
      </div>

      <table class="apply-preview-table">
        <thead>
          <tr>
            <th>分类</th>
            <th>本月计划</th>
            <th>上月结转</th>
            <th>已净分配</th>
            <th>本次拨款</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!preview.items.length">
            <td colspan="5" class="apply-empty">所选分类均已满足当前口径的计划额，无需拨款。</td>
          </tr>
          <tr v-for="item in preview.items" :key="item.category.categoryId">
            <td><strong>{{ item.category.name }}</strong></td>
            <td>{{ ledgerMoney(item.category.plannedMinor ?? 0) }}</td>
            <td>{{ ledgerMoney(item.category.carryoverMinor) }}</td>
            <td>{{ ledgerMoney(item.category.netAssignedMinor) }}</td>
            <td class="ledger-income"><strong>+{{ ledgerMoney(item.needMinor) }}</strong></td>
          </tr>
        </tbody>
      </table>

      <p v-if="preview.shortfallMinor > 0" class="apply-alert apply-alert-danger" role="alert">
        待分配资金不足：本次按计划拨款需要 <strong>{{ ledgerMoney(preview.totalIncreaseMinor) }}</strong>，
        当前待分配 <strong>{{ ledgerMoney(Math.max(0, budget.unassignedMinor)) }}</strong>，
        还差 <strong>{{ ledgerMoney(preview.shortfallMinor) }}</strong>。请改为逐项拨款或先调低计划。
      </p>
      <p v-else-if="preview.items.length" class="apply-alert apply-alert-info">
        本次合计拨款 <strong>{{ ledgerMoney(preview.totalNeedMinor) }}</strong>（{{ preview.items.length }} 个分类），
        拨款后剩余待分配 <strong>{{ ledgerMoney(budget.unassignedMinor - preview.totalIncreaseMinor) }}</strong>。
      </p>

      <p v-if="errorMessage" class="ledger-error" role="alert">{{ errorMessage }}</p>

      <div class="ledger-actions">
        <button class="ledger-button" type="button" :disabled="busy" @click="emit('close')">取消</button>
        <button
          class="ledger-button ledger-button-primary"
          type="button"
          :disabled="busy || !preview.items.length || preview.shortfallMinor > 0"
          @click="submit"
        >
          {{ busy ? '拨款中…' : '确认一键拨款' }}
        </button>
      </div>
    </div>
  </LedgerDialog>
</template>

<style scoped>
.apply-stack { display: grid; gap: 0.9rem; }
.apply-mode-switch { display: grid; grid-template-columns: 1fr 1fr; gap: 0.5rem; }
.apply-mode-option {
  padding: 0.65rem 0.75rem;
  border: 1px solid var(--line-strong);
  border-radius: 9px;
  background: var(--paper);
  cursor: pointer;
  text-align: left;
  font: inherit;
}
.apply-mode-option.active {
  border-color: var(--accent-deep);
  background: var(--accent-soft);
}
.apply-mode-option strong { display: block; font-size: 0.88rem; color: var(--ink); }
.apply-mode-option small { display: block; margin-top: 0.15rem; font-size: 0.76rem; color: var(--ink-soft); }
.apply-preview-table { width: 100%; border-collapse: collapse; font-size: 0.86rem; }
.apply-preview-table th, .apply-preview-table td {
  padding: 0.5rem 0.45rem;
  border-bottom: 1px solid var(--line);
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.apply-preview-table th:first-child, .apply-preview-table td:first-child { text-align: left; }
.apply-preview-table th { color: var(--ink-soft); font-weight: 600; font-size: 0.78rem; }
.apply-empty { text-align: center !important; color: var(--ink-soft); padding: 1rem !important; }
.apply-alert { margin: 0; padding: 0.65rem 0.85rem; border-radius: 8px; font-size: 0.86rem; }
.apply-alert-danger { background: #f9ebe9; color: var(--danger); border: 1px solid #e6bdb9; }
.apply-alert-info { background: var(--paper); color: var(--ink-soft); border: 1px solid var(--line); }
@media (max-width: 560px) {
  .apply-mode-switch { grid-template-columns: 1fr; }
}
</style>
