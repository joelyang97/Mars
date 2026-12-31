<script setup lang="ts">
import type { LedgerBudgetPlanItemInput } from '~/utils/ledger-budget'
import { ledgerError, ledgerMoney, ledgerMonthLabel } from '~/utils/ledger'
import {
  addBudgetMonths,
  buildYearOptions,
  formatPlanMinorInput,
  parseOptionalPlanMinor,
  splitAnnualBudgetMinor,
} from '~/utils/ledger-budget'

definePageMeta({ middleware: 'auth' })
useHead({ title: '预算计划 · Mars' })

const api = useLedger()
const route = useRoute()

const viewMode = computed<'month' | 'year'>(() => (route.query.mode === 'year' ? 'year' : 'month'))
const queryMonth = computed(() => (typeof route.query.month === 'string' && route.query.month ? route.query.month : undefined))
const queryYear = computed(() => {
  const raw = typeof route.query.year === 'string' ? Number(route.query.year) : 0
  return Number.isInteger(raw) && raw >= 1970 ? raw : undefined
})

const monthReq = useAsyncData(
  'ledger:budget-plan',
  (_app, { signal }) => (viewMode.value === 'month' ? api.budgetPlan(queryMonth.value, signal) : Promise.resolve(null)),
  { watch: [viewMode, queryMonth] },
)
const yearReq = useAsyncData(
  'ledger:budget-year-plan',
  (_app, { signal }) => (viewMode.value === 'year' ? api.budgetYearPlan(queryYear.value, signal) : Promise.resolve(null)),
  { watch: [viewMode, queryYear] },
)
await Promise.all([monthReq, yearReq])

const monthPlan = computed(() => monthReq.data.value)
const yearPlan = computed(() => yearReq.data.value)
const pending = computed(() => (viewMode.value === 'month' ? monthReq.pending.value : yearReq.pending.value))
const loadError = computed(() => (viewMode.value === 'month' ? monthReq.error.value : yearReq.error.value))

// 单月表单草稿（categoryId -> string）
const monthDraft = ref<Record<string, string>>({})
// 年度矩阵草稿（categoryId -> 12 个月 string）
const yearDraft = ref<Record<string, string[]>>({})
// 年度均摊输入框（categoryId -> string）
const annualInput = ref<Record<string, string>>({})

const saving = ref(false)
const actionError = ref('')
const actionNotice = ref('')
const dirty = ref(false)

// 模板弹窗
const templateOpen = ref(false)
const templateOnlyEmpty = ref(false)
const templateDraft = ref<Record<string, string>>({})

watch(monthPlan, (plan) => {
  if (!plan) return
  const next: Record<string, string> = {}
  for (const c of plan.categories) {
    next[c.categoryId] = formatPlanMinorInput(c.plannedMinor)
  }
  monthDraft.value = next
  dirty.value = false
  actionError.value = ''
}, { immediate: true })

watch(yearPlan, (plan) => {
  if (!plan) return
  const next: Record<string, string[]> = {}
  const totals: Record<string, string> = {}
  for (const c of plan.categories) {
    next[c.categoryId] = c.monthlyPlannedMinor.map(formatPlanMinorInput)
    totals[c.categoryId] = c.monthlyPlannedMinor.some(v => v !== null) ? formatPlanMinorInput(c.annualPlannedMinor) : ''
  }
  yearDraft.value = next
  annualInput.value = totals
  dirty.value = false
  actionError.value = ''
}, { immediate: true })

const monthDraftSummary = computed(() => {
  const plan = monthPlan.value
  if (!plan) return { total: 0, count: 0 }
  let total = 0
  let count = 0
  for (const c of plan.categories) {
    const parsed = parseOptionalPlanMinor(monthDraft.value[c.categoryId] ?? '')
    if (parsed.ok && parsed.value !== null) {
      total += parsed.value
      count++
    }
  }
  return { total, count }
})

const yearDraftSummary = computed(() => {
  const plan = yearPlan.value
  if (!plan) return { monthTotals: Array<number>(12).fill(0), grandTotal: 0 }
  const monthTotals = Array<number>(12).fill(0)
  for (const c of plan.categories) {
    const row = yearDraft.value[c.categoryId] ?? []
    for (let i = 0; i < 12; i++) {
      const parsed = parseOptionalPlanMinor(row[i] ?? '')
      if (parsed.ok && parsed.value !== null) {
        monthTotals[i] = (monthTotals[i] ?? 0) + parsed.value
      }
    }
  }
  const grandTotal = monthTotals.reduce((a, b) => a + b, 0)
  return { monthTotals, grandTotal }
})

const yearOptions = computed(() =>
  buildYearOptions(yearPlan.value?.book.currentMonth ?? monthPlan.value?.book.currentMonth, 2, 5),
)

const canSaveCurrentView = computed(() => {
  if (saving.value || pending.value) return false
  if (viewMode.value === 'month') return Boolean(monthPlan.value?.canEdit)
  return Boolean(yearPlan.value?.months.some(m => m.canEdit))
})

function switchMode(mode: 'month' | 'year'): void {
  actionNotice.value = ''
  actionError.value = ''
  void navigateTo({ path: '/ledger/budget/plan', query: mode === 'year' ? { mode: 'year', year: queryYear.value } : { month: queryMonth.value } })
}

function changeMonth(event: Event): void {
  const value = (event.target as HTMLInputElement).value
  void navigateTo({ path: '/ledger/budget/plan', query: { month: value || undefined } })
}

function changeYear(event: Event): void {
  const value = Number((event.target as HTMLSelectElement).value)
  void navigateTo({ path: '/ledger/budget/plan', query: { mode: 'year', year: value || undefined } })
}

async function copyFrom(sourceType: 'plan' | 'actual_expense', deltaMonths: number): Promise<void> {
  const plan = monthPlan.value
  if (!plan || !plan.canEdit || saving.value) return
  const sourceMonth = addBudgetMonths(plan.month, deltaMonths)
  saving.value = true
  actionError.value = ''
  actionNotice.value = ''
  try {
    const res = await api.copyBudgetPlans({
      mode: 'from_month',
      sourceMonth,
      sourceType,
      targetMonth: plan.month,
    })
    await monthReq.refresh()
    actionNotice.value = `已从 ${ledgerMonthLabel(sourceMonth)} 填充 ${res.updatedCount} 个分类计划。`
  } catch (error: unknown) {
    actionError.value = ledgerError(error, '复制预算计划失败，请稍后重试。')
  } finally {
    saving.value = false
  }
}

function splitAnnualRow(categoryId: string): void {
  const plan = yearPlan.value
  if (!plan) return
  const raw = annualInput.value[categoryId] ?? ''
  const parsed = parseOptionalPlanMinor(raw)
  if (!parsed.ok) {
    actionError.value = '年度均摊金额须为非负数字（最多两位小数）或留空。'
    return
  }
  actionError.value = ''
  const editableIndexes = plan.months
    .map((m, i) => (m.canEdit ? i : -1))
    .filter(i => i >= 0)
  if (!editableIndexes.length) return
  const row = [...(yearDraft.value[categoryId] ?? Array<string>(12).fill(''))]
  if (parsed.value === null) {
    for (const idx of editableIndexes) row[idx] = ''
  } else {
    const parts = splitAnnualBudgetMinor(parsed.value, editableIndexes.length)
    editableIndexes.forEach((monthIdx, partIdx) => {
      row[monthIdx] = formatPlanMinorInput(parts[partIdx] ?? 0)
    })
  }
  yearDraft.value = { ...yearDraft.value, [categoryId]: row }
  // 回算真实 12 个月合计（含已锁定历史月份），避免与底部汇总不一致
  let sum = 0
  let hasAny = false
  for (const cell of row) {
    const p = parseOptionalPlanMinor(cell)
    if (p.ok && p.value !== null) {
      sum += p.value
      hasAny = true
    }
  }
  annualInput.value = { ...annualInput.value, [categoryId]: hasAny ? formatPlanMinorInput(sum) : '' }
  dirty.value = true
}

function updateMatrixCell(categoryId: string, monthIndex: number, value: string): void {
  const row = [...(yearDraft.value[categoryId] ?? Array<string>(12).fill(''))]
  row[monthIndex] = value
  yearDraft.value = { ...yearDraft.value, [categoryId]: row }
  let sum = 0
  let hasAny = false
  for (const cell of row) {
    const p = parseOptionalPlanMinor(cell)
    if (p.ok && p.value !== null) {
      sum += p.value
      hasAny = true
    }
  }
  annualInput.value = { ...annualInput.value, [categoryId]: hasAny ? formatPlanMinorInput(sum) : '' }
  dirty.value = true
}

async function saveCurrentView(): Promise<void> {
  if (!canSaveCurrentView.value) return
  actionError.value = ''
  actionNotice.value = ''
  const items: LedgerBudgetPlanItemInput[] = []

  if (viewMode.value === 'month' && monthPlan.value) {
    for (const c of monthPlan.value.categories) {
      if (c.archived) continue
      const parsed = parseOptionalPlanMinor(monthDraft.value[c.categoryId] ?? '')
      if (!parsed.ok) {
        actionError.value = `「${c.name}」的计划金额格式无效，请输入 0 或正数（最多两位小数）或留空。`
        return
      }
      items.push({ month: monthPlan.value.month, categoryId: c.categoryId, amountMinor: parsed.value })
    }
  } else if (viewMode.value === 'year' && yearPlan.value) {
    for (const c of yearPlan.value.categories) {
      if (c.archived) continue
      const row = yearDraft.value[c.categoryId] ?? []
      for (let i = 0; i < 12; i++) {
        const mInfo = yearPlan.value.months[i]
        if (!mInfo?.canEdit) continue
        const parsed = parseOptionalPlanMinor(row[i] ?? '')
        if (!parsed.ok) {
          actionError.value = `「${c.name}」在 ${i + 1} 月的计划金额格式无效。`
          return
        }
        items.push({ month: mInfo.month, categoryId: c.categoryId, amountMinor: parsed.value })
      }
    }
  }

  if (!items.length) return
  saving.value = true
  try {
    const res = await api.upsertBudgetPlans(items)
    if (viewMode.value === 'month') await monthReq.refresh()
    else await yearReq.refresh()
    dirty.value = false
    actionNotice.value = `已保存预算计划（更新 ${res.updatedCount} 项，清空 ${res.clearedCount} 项）。`
  } catch (error: unknown) {
    actionError.value = ledgerError(error, '保存预算计划失败，请稍后重试。')
  } finally {
    saving.value = false
  }
}

function openTemplateDialog(): void {
  const plan = yearPlan.value
  if (!plan) return
  const next: Record<string, string> = {}
  for (const c of plan.categories) {
    if (c.archived) continue
    const firstNonEmpty = (yearDraft.value[c.categoryId] ?? []).find(v => v.trim() !== '') ?? ''
    next[c.categoryId] = firstNonEmpty
  }
  templateDraft.value = next
  templateOnlyEmpty.value = false
  templateOpen.value = true
}

async function applyTemplateToYear(): Promise<void> {
  const plan = yearPlan.value
  if (!plan || saving.value) return
  const entries: { categoryId: string; amountMinor: number | null }[] = []
  for (const c of plan.categories) {
    if (c.archived) continue
    const parsed = parseOptionalPlanMinor(templateDraft.value[c.categoryId] ?? '')
    if (!parsed.ok) {
      actionError.value = `模板中「${c.name}」的金额无效。`
      return
    }
    if (parsed.value !== null) {
      entries.push({ categoryId: c.categoryId, amountMinor: parsed.value })
    }
  }
  if (!entries.length) {
    actionError.value = '请至少为一个分类填写模板金额。'
    return
  }
  saving.value = true
  actionError.value = ''
  actionNotice.value = ''
  try {
    const res = await api.copyBudgetPlans({
      mode: 'apply_template',
      targetYear: plan.year,
      onlyEmptyMonths: templateOnlyEmpty.value,
      entries,
    })
    templateOpen.value = false
    await yearReq.refresh()
    actionNotice.value = `已将月度模板应用到 ${res.affectedMonths.length} 个可编辑月份（更新 ${res.updatedCount} 项）。`
  } catch (error: unknown) {
    actionError.value = ledgerError(error, '模板铺设失败，请稍后重试。')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <LedgerShell title="预算计划">
    <template #action>
      <button
        v-if="canSaveCurrentView"
        class="ledger-button ledger-button-primary"
        type="button"
        :disabled="saving"
        @click="saveCurrentView"
      >
        {{ saving ? '保存中…' : dirty ? '保存计划 *' : '保存计划' }}
      </button>
    </template>

    <LedgerBudgetNav />

    <div class="ledger-stack" :aria-busy="pending">
      <div class="plan-toolbar">
        <div class="plan-toolbar-left">
          <div class="plan-seg" role="tablist">
            <button type="button" :class="{ active: viewMode === 'month' }" @click="switchMode('month')">单月计划</button>
            <button type="button" :class="{ active: viewMode === 'year' }" @click="switchMode('year')">年度计划（12个月）</button>
          </div>
          <label v-if="viewMode === 'month'" class="ledger-field plan-picker">
            目标月份
            <input
              type="month"
              :value="monthPlan?.month ?? queryMonth"
              :max="monthPlan?.maxPlanMonth"
              @change="changeMonth"
            >
          </label>
          <label v-else class="ledger-field plan-picker">
            目标年份
            <select :value="yearPlan?.year ?? queryYear" @change="changeYear">
              <option v-for="y in yearOptions" :key="y" :value="y">{{ y }}年</option>
            </select>
          </label>
        </div>
        <span class="ledger-muted plan-hint">留空 = 未设置计划；输入 0 = 明确计划零消费</span>
      </div>

      <p v-if="actionError" class="ledger-error" role="alert">{{ actionError }}</p>
      <p v-if="actionNotice" class="plan-notice" role="status">{{ actionNotice }}</p>
      <div v-if="loadError" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(loadError, '无法读取预算计划，请稍后重试。') }}</p>
      </div>
      <p v-else-if="pending" class="ledger-muted" role="status">正在读取预算计划…</p>

      <!-- 单月计划 -->
      <template v-else-if="viewMode === 'month' && monthPlan">
        <dl class="ledger-summary">
          <div>
            <dt>{{ ledgerMonthLabel(monthPlan.month) }}计划总额</dt>
            <dd>{{ ledgerMoney(monthDraftSummary.total) }}</dd>
            <small class="ledger-muted">已设置 {{ monthDraftSummary.count }} / {{ monthPlan.categories.length }} 个支出分类</small>
          </div>
          <div>
            <dt>近 {{ monthPlan.reference.recentMonths }} 月平均收支（参考）</dt>
            <dd>支 {{ ledgerMoney(monthPlan.reference.avgNetExpenseMinor) }}</dd>
            <small class="ledger-muted">月均收入 {{ ledgerMoney(monthPlan.reference.avgIncomeMinor) }}</small>
          </div>
          <div>
            <dt>去年同月参考</dt>
            <dd>
              {{ monthPlan.reference.lastYearNetExpenseMinor !== undefined && monthPlan.reference.lastYearNetExpenseMinor !== null
                ? `支 ${ledgerMoney(monthPlan.reference.lastYearNetExpenseMinor)}`
                : '暂无记录' }}
            </dd>
            <small class="ledger-muted">
              <template v-if="monthPlan.reference.sameMonthLastYear && monthPlan.reference.lastYearIncomeMinor !== undefined && monthPlan.reference.lastYearIncomeMinor !== null">
                {{ ledgerMonthLabel(monthPlan.reference.sameMonthLastYear) }} · 收入 {{ ledgerMoney(monthPlan.reference.lastYearIncomeMinor) }}
              </template>
              <template v-else-if="monthPlan.reference.sameMonthLastYear">{{ ledgerMonthLabel(monthPlan.reference.sameMonthLastYear) }}</template>
              <template v-else>—</template>
            </small>
          </div>
        </dl>

        <div v-if="!monthPlan.canEdit" class="ledger-empty">
          {{ ledgerMonthLabel(monthPlan.month) }} 为历史已结束月份，预算计划已锁定只读。
        </div>
        <div v-else class="plan-quick-bar">
          <span class="ledger-muted">快捷填充（直接写入目标月计划）</span>
          <div class="plan-quick-actions">
            <button class="ledger-button plan-btn-sm" type="button" :disabled="saving" @click="copyFrom('plan', -1)">复制上月计划</button>
            <button
              v-if="addBudgetMonths(monthPlan.month, -1) <= monthPlan.book.currentMonth"
              class="ledger-button plan-btn-sm"
              type="button"
              :disabled="saving"
              @click="copyFrom('actual_expense', -1)"
            >
              按上月实际支出填充
            </button>
            <button class="ledger-button plan-btn-sm" type="button" :disabled="saving" @click="copyFrom('plan', -12)">复制去年同月计划</button>
          </div>
        </div>

        <p v-if="!monthPlan.categories.length" class="ledger-empty">
          还没有可用的支出分类。<NuxtLink to="/ledger/accounts">管理分类</NuxtLink>
        </p>
        <div v-else class="plan-table-wrap">
          <table class="plan-table">
            <thead>
              <tr>
                <th>支出分类</th>
                <th class="num">上月计划</th>
                <th class="num">上月实际净支出</th>
                <th class="num">{{ ledgerMonthLabel(monthPlan.month) }}计划（元）</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in monthPlan.categories" :key="c.categoryId">
                <td>
                  <strong>{{ c.name }}</strong>
                  <small v-if="c.archived" class="ledger-muted"> 已归档</small>
                </td>
                <td class="num">{{ c.lastMonthPlannedMinor === null ? '—' : ledgerMoney(c.lastMonthPlannedMinor) }}</td>
                <td class="num">{{ c.lastMonthActualMinor === null ? '—' : ledgerMoney(c.lastMonthActualMinor) }}</td>
                <td class="num">
                  <input
                    v-model="monthDraft[c.categoryId]"
                    class="money-input"
                    type="text"
                    inputmode="decimal"
                    placeholder="未设置"
                    :disabled="!monthPlan.canEdit || c.archived || saving"
                    @input="dirty = true"
                  >
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>

      <!-- 年度计划（12 个月矩阵） -->
      <template v-else-if="viewMode === 'year' && yearPlan">
        <dl class="ledger-summary">
          <div>
            <dt>{{ yearPlan.year }}年全年总计划</dt>
            <dd>{{ ledgerMoney(yearDraftSummary.grandTotal) }}</dd>
            <small class="ledger-muted">月均 {{ ledgerMoney(Math.round(yearDraftSummary.grandTotal / 12)) }}</small>
          </div>
          <div>
            <dt>近 {{ yearPlan.reference.recentMonths }} 月支出折年（参考）</dt>
            <dd>{{ ledgerMoney(yearPlan.reference.avgNetExpenseMinor * 12) }}</dd>
            <small class="ledger-muted">月均净支出 {{ ledgerMoney(yearPlan.reference.avgNetExpenseMinor) }}</small>
          </div>
          <div>
            <dt>快捷年度规划</dt>
            <dd class="plan-year-action-dd">
              <button
                class="ledger-button plan-btn-sm"
                type="button"
                :disabled="!canSaveCurrentView"
                @click="openTemplateDialog"
              >
                用月度模板一键铺满全年
              </button>
            </dd>
            <small class="ledger-muted">也可在下表「全年均摊」列输入总额按回车均摊</small>
          </div>
        </dl>

        <p v-if="!yearPlan.categories.length" class="ledger-empty">
          还没有可用的支出分类。<NuxtLink to="/ledger/accounts">管理分类</NuxtLink>
        </p>
        <div v-else class="matrix-wrap">
          <table class="matrix-table">
            <thead>
              <tr>
                <th>分类</th>
                <th>全年均摊</th>
                <th v-for="(m, idx) in yearPlan.months" :key="m.month">{{ idx + 1 }}月</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in yearPlan.categories" :key="c.categoryId">
                <td>
                  <strong>{{ c.name }}</strong>
                  <small v-if="c.archived" class="ledger-muted"> 已归档</small>
                </td>
                <td>
                  <input
                    v-model="annualInput[c.categoryId]"
                    class="annual-split-input"
                    type="text"
                    inputmode="decimal"
                    placeholder="均摊"
                    :disabled="c.archived || !canSaveCurrentView"
                    @change="splitAnnualRow(c.categoryId)"
                  >
                </td>
                <td v-for="(m, idx) in yearPlan.months" :key="m.month">
                  <input
                    class="cell-input"
                    :class="{ locked: !m.canEdit }"
                    type="text"
                    inputmode="decimal"
                    placeholder="—"
                    :value="yearDraft[c.categoryId]?.[idx] ?? ''"
                    :disabled="!m.canEdit || c.archived || saving"
                    @input="updateMatrixCell(c.categoryId, idx, ($event.target as HTMLInputElement).value)"
                  >
                </td>
              </tr>
            </tbody>
            <tfoot>
              <tr>
                <td>月度合计</td>
                <td>{{ ledgerMoney(yearDraftSummary.grandTotal) }}</td>
                <td v-for="(tot, idx) in yearDraftSummary.monthTotals" :key="idx">{{ ledgerMoney(tot) }}</td>
              </tr>
            </tfoot>
          </table>
        </div>
      </template>
    </div>

    <LedgerDialog v-if="templateOpen && yearPlan" :title="`月度模板铺设到 ${yearPlan.year} 年`" :busy="saving" @close="templateOpen = false">
      <div class="ledger-stack">
        <p class="ledger-muted" style="margin:0;">填入月度基准额，一键应用到 {{ yearPlan.year }} 年所有可编辑月份，之后仍可在矩阵中微调单月。</p>
        <div v-for="c in yearPlan.categories.filter(x => !x.archived)" :key="c.categoryId" class="template-row">
          <strong>{{ c.name }}</strong>
          <input v-model="templateDraft[c.categoryId]" class="money-input" type="text" inputmode="decimal" placeholder="留空跳过" :disabled="saving">
        </div>
        <label class="template-check">
          <input v-model="templateOnlyEmpty" type="checkbox" :disabled="saving">
          仅填充尚未设置计划的空白月份（保留已微调月份）
        </label>
        <div class="ledger-actions">
          <button class="ledger-button" type="button" :disabled="saving" @click="templateOpen = false">取消</button>
          <button class="ledger-button ledger-button-primary" type="button" :disabled="saving" @click="applyTemplateToYear">
            {{ saving ? '应用中…' : '应用到全年' }}
          </button>
        </div>
      </div>
    </LedgerDialog>
  </LedgerShell>
</template>

<style scoped>
.plan-toolbar { display: flex; align-items: flex-end; justify-content: space-between; gap: 0.75rem; flex-wrap: wrap; }
.plan-toolbar-left { display: flex; align-items: flex-end; gap: 0.75rem; flex-wrap: wrap; }
.plan-picker { width: min(11rem, 100%); }
.plan-hint { font-size: 0.82rem; }
.plan-seg {
  display: inline-flex;
  padding: 3px;
  border-radius: 9px;
  background: var(--paper-deep, #e8eef1);
  border: 1px solid var(--line);
}
.plan-seg button {
  padding: 0.42rem 0.9rem;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ink-soft);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.plan-seg button.active {
  background: var(--paper-raised);
  color: var(--accent-deep);
  box-shadow: 0 1px 2px rgba(29, 42, 48, 0.08);
}
.plan-notice {
  margin: 0;
  padding: 0.6rem 0.85rem;
  border-radius: 8px;
  background: #e6f4ed;
  color: #2f7657;
  font-size: 0.88rem;
}
.plan-quick-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.6rem;
  flex-wrap: wrap;
  padding: 0.7rem 0.95rem;
  border-radius: 10px;
  background: var(--paper-raised);
  border: 1px solid var(--line);
}
.plan-quick-actions { display: flex; gap: 0.45rem; flex-wrap: wrap; }
.plan-btn-sm { min-height: 34px; padding: 0.25rem 0.7rem; font-size: 0.84rem; }
.plan-year-action-dd { margin-top: 0.35rem !important; font-size: 0.9rem !important; }
.plan-table-wrap, .matrix-wrap {
  overflow-x: auto;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}
.plan-table { width: 100%; border-collapse: collapse; }
.plan-table th, .plan-table td {
  padding: 0.7rem 0.9rem;
  border-bottom: 1px solid var(--line);
  text-align: left;
}
.plan-table th { font-size: 0.8rem; color: var(--ink-soft); background: #fafcfd; font-weight: 600; }
.plan-table th.num, .plan-table td.num { text-align: right; font-variant-numeric: tabular-nums; }
.plan-table tr:last-child td { border-bottom: none; }
.money-input {
  width: 130px;
  min-height: 36px;
  padding: 0.3rem 0.55rem;
  text-align: right;
  border: 1px solid var(--line-strong);
  border-radius: 7px;
  font: inherit;
  font-variant-numeric: tabular-nums;
  background: var(--paper-raised);
}
.matrix-table { width: 100%; min-width: 960px; border-collapse: collapse; font-size: 0.83rem; }
.matrix-table th, .matrix-table td {
  padding: 0.48rem 0.4rem;
  border-bottom: 1px solid var(--line);
  border-right: 1px solid #edf2f5;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.matrix-table th { background: #fafcfd; color: var(--ink-soft); font-weight: 600; }
.matrix-table th:first-child, .matrix-table td:first-child {
  position: sticky;
  left: 0;
  z-index: 2;
  background: var(--paper-raised);
  text-align: left;
  padding-left: 0.85rem;
  min-width: 105px;
  border-right: 1px solid var(--line-strong);
}
.matrix-table th:first-child { background: #fafcfd; z-index: 3; }
.matrix-table tfoot td { background: #f6f9fb; font-weight: 700; border-top: 2px solid var(--line-strong); }
.cell-input {
  width: 68px;
  padding: 0.25rem 0.35rem;
  text-align: right;
  font: inherit;
  font-size: 0.82rem;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  font-variant-numeric: tabular-nums;
}
.cell-input:hover:not(:disabled) { border-color: var(--line-strong); background: #fff; }
.cell-input:focus { border-color: var(--accent); background: #fff; outline: none; }
.cell-input.locked { color: var(--ink-soft); opacity: 0.65; }
.annual-split-input {
  width: 80px;
  padding: 0.25rem 0.35rem;
  text-align: right;
  font: inherit;
  font-weight: 650;
  border: 1px dashed var(--accent);
  border-radius: 5px;
  background: var(--accent-soft);
  color: var(--accent-deep);
  font-variant-numeric: tabular-nums;
}
.template-row { display: flex; align-items: center; justify-content: space-between; gap: 0.75rem; }
.template-check { display: flex; align-items: center; gap: 0.45rem; font-size: 0.86rem; }
</style>
