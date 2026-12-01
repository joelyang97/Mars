<script setup lang="ts">
import type { LedgerBudget, LedgerMovementInput, LedgerMovementKind } from '~/utils/ledger'
import { ledgerError, ledgerMinorInput, ledgerMoney, parseLedgerMinor } from '~/utils/ledger'

const props = defineProps<{
  budget: LedgerBudget
  initialKind: LedgerMovementKind
  categoryId?: string
  refreshBudget: () => Promise<void>
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const api = useLedger()
const labels: Record<LedgerMovementKind, string> = {
  allocate: '拨款', move: '分类间挪款', return: '退回待分配', cover_overspending: '覆盖超支',
}
const kind = ref(props.initialKind)
const month = props.budget.month
const fromId = ref(props.initialKind === 'return' ? props.categoryId ?? '' : '')
const toId = ref(props.initialKind !== 'return' ? props.categoryId ?? '' : '')
const amount = ref('')
const busy = ref(false)
const errorMessage = ref('')
let lastAttempt: { payload: string; id: string } | undefined

const hasSource = computed(() => kind.value === 'move' || kind.value === 'return')
const hasTarget = computed(() => kind.value !== 'return')
const selectedSource = computed(() => props.budget.categories.find(c => c.categoryId === fromId.value))
const selectedTarget = computed(() => props.budget.categories.find(c => c.categoryId === toId.value))
const targetShortfall = computed(() => Math.max(0, -(selectedTarget.value?.availableMinor ?? 0)))
const targets = computed(() => props.budget.categories.filter(c => c.categoryId === toId.value || (
  c.categoryId !== (hasSource.value ? fromId.value : '')
  && (c.availableMinor < 0 || (!c.archived && kind.value !== 'cover_overspending'))
)))
const sources = computed(() => props.budget.categories.filter(c => c.availableMinor > 0 || c.categoryId === fromId.value))

function useShortfall(): void {
  amount.value = targetShortfall.value > 0 ? ledgerMinorInput(targetShortfall.value) : ''
}

watch(toId, () => {
  if (kind.value === 'cover_overspending') useShortfall()
}, { immediate: true })
watch(kind, () => {
  fromId.value = ''
  toId.value = ''
  amount.value = ''
  errorMessage.value = ''
})

async function save(): Promise<void> {
  if (busy.value) return
  const minor = parseLedgerMinor(amount.value)
  if (minor === null || minor <= 0) {
    errorMessage.value = '请输入大于零的金额，最多两位小数。'
    return
  }
  const input: LedgerMovementInput = {
    month, kind: kind.value, amountMinor: minor,
    fromCategoryId: hasSource.value ? fromId.value : null,
    toCategoryId: hasTarget.value ? toId.value : null,
  }
  const payload = JSON.stringify(input)
  if (lastAttempt?.payload !== payload) lastAttempt = { payload, id: crypto.randomUUID() }
  busy.value = true
  errorMessage.value = ''
  try {
    await api.createBudgetMovement(input, lastAttempt.id)
    emit('saved')
  } catch (error: unknown) {
    const { code } = parseApiError(error)
    if (code === 'ledger_budget_conflict' || code === 'ledger_operation_conflict' || code === 'ledger_amount_out_of_range') {
      await props.refreshBudget()
    }
    errorMessage.value = ledgerError(error, '预算调整失败，请用相同内容重试。')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <LedgerDialog title="调整预算" :busy="busy" @close="emit('close')">
    <form class="ledger-form-grid" @submit.prevent="save">
      <label class="ledger-field ledger-span">
        操作
        <select v-model="kind" :disabled="busy">
          <option v-for="(label, key) in labels" :key="key" :value="key">{{ label }}</option>
        </select>
      </label>
      <label v-if="hasSource" class="ledger-field ledger-span">
        来源分类
        <select v-model="fromId" required :disabled="busy">
          <option value="" disabled>选择来源分类</option>
          <option v-for="c in sources" :key="c.categoryId" :value="c.categoryId">{{ c.name }} · 可用 {{ ledgerMoney(c.availableMinor) }}</option>
        </select>
      </label>
      <label v-if="hasTarget" class="ledger-field ledger-span">
        目标分类
        <select v-model="toId" required :disabled="busy">
          <option value="" disabled>选择目标分类</option>
          <option v-for="c in targets" :key="c.categoryId" :value="c.categoryId">{{ c.name }} · 可用 {{ ledgerMoney(c.availableMinor) }}</option>
        </select>
      </label>
      <label class="ledger-field ledger-span">
        金额（元）
        <input v-model="amount" type="text" inputmode="decimal" placeholder="0.00" required :disabled="busy" :readonly="kind === 'cover_overspending'">
      </label>
      <p v-if="!hasSource || selectedSource" class="ledger-muted ledger-span movement-balance">
        <template v-if="hasSource && selectedSource">来源可用 {{ ledgerMoney(selectedSource.availableMinor) }}</template>
        <template v-else-if="budget.unassignedMinor < 0">资金缺口 {{ ledgerMoney(-budget.unassignedMinor) }}</template>
        <template v-else>待分配 {{ ledgerMoney(budget.unassignedMinor) }}</template>
      </p>
      <button v-if="kind === 'cover_overspending' && targetShortfall > 0 && targetShortfall !== parseLedgerMinor(amount)"
        class="ledger-button ledger-span" type="button" :disabled="busy" @click="useShortfall">
        使用最新超支额 {{ ledgerMoney(targetShortfall) }}
      </button>
      <p v-if="errorMessage" class="ledger-error ledger-span" role="alert">{{ errorMessage }}</p>
      <div class="ledger-actions ledger-span">
        <button class="ledger-button" type="button" :disabled="busy" @click="emit('close')">取消</button>
        <button class="ledger-button ledger-button-primary" type="submit"
          :disabled="busy || (hasSource && !fromId) || (hasTarget && !toId) || (hasSource && hasTarget && fromId === toId)">
          {{ busy ? '提交中…' : '确认调整' }}
        </button>
      </div>
    </form>
  </LedgerDialog>
</template>

<style scoped>
.movement-balance { margin: 0; }
</style>
