<script setup lang="ts">
import { ledgerCurrencies, ledgerCurrency, ledgerError, ledgerMoney, ledgerMonthLabel } from '~/utils/ledger'

definePageMeta({ middleware: 'auth' })
useHead({ title: '统计 · Mars' })

const route = useRoute()
const api = useLedger()
const month = computed(() => typeof route.query.month === 'string' ? route.query.month : undefined)
const currency = computed(() => ledgerCurrency(route.query.currency))
const { data: report, pending, error, refresh } = await useAsyncData(
  'ledger:reports', (_app, { signal }) => api.reports(month.value, currency.value, signal), { watch: [month, currency] },
)
const current = computed(() => report.value?.month === (month.value ?? report.value?.book.currentMonth)
  && report.value?.currency === currency.value ? report.value : undefined)
const chartMonths = computed(() => (current.value?.trend ?? []).map(point => ({
  ...point,
  label: `${ledgerMonthLabel(point.month)}，收入 ${ledgerMoney(point.incomeMinor, currency.value)}，净支出 ${ledgerMoney(point.netExpenseMinor, currency.value)}，收支结余 ${ledgerMoney(point.netIncomeMinor, currency.value)}`,
})))
const scale = computed(() => {
  let top = 0
  let bottom = 0
  for (const point of current.value?.trend ?? []) {
    top = Math.max(top, point.incomeMinor, point.netExpenseMinor)
    bottom = Math.min(bottom, point.netExpenseMinor)
  }
  const range = top - bottom
  return { zero: range ? (-bottom / range) * 100 : 0, range }
})

function barStyle(amount: number) {
  const { zero, range } = scale.value
  const height = (Math.abs(amount) / range) * 100
  return { height: `${height}%`, bottom: `${amount < 0 ? zero - height : zero}%` }
}

function changeMonth(event: Event): void {
  const value = (event.target as HTMLInputElement).value
  void navigateTo({ path: '/ledger/reports', query: { month: value || undefined, currency: currency.value } })
}

function changeCurrency(event: Event): void {
  const value = ledgerCurrency((event.target as HTMLSelectElement).value)
  void navigateTo({ path: '/ledger/reports', query: { month: month.value, currency: value } })
}
</script>

<template>
  <LedgerShell title="统计">
    <div class="ledger-stack" :aria-busy="pending">
      <div class="ledger-section-head">
        <label class="ledger-field report-month">
          月份
          <input type="month" :value="month ?? report?.month" :max="report?.book.currentMonth" @change="changeMonth">
        </label>
        <label class="ledger-field report-month">
          币种
          <select :value="currency" @change="changeCurrency">
            <option v-for="(label, code) in ledgerCurrencies" :key="code" :value="code">{{ label }}（{{ code }}）</option>
          </select>
        </label>
        <NuxtLink v-if="month && month !== report?.book.currentMonth" :to="{ path: '/ledger/reports', query: { currency } }">回到本月</NuxtLink>
      </div>

      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取统计，请稍后重试。') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重新读取</button>
      </div>
      <p v-else-if="pending" class="ledger-muted" role="status">正在读取统计…</p>

      <template v-else-if="current">
        <section class="ledger-stack" aria-labelledby="report-summary-heading">
          <div class="ledger-section-head"><h2 id="report-summary-heading">{{ ledgerMonthLabel(current.month) }} · {{ ledgerCurrencies[current.currency] }}收支</h2></div>
          <dl class="ledger-summary">
            <div><dt>收入</dt><dd class="ledger-income">{{ ledgerMoney(current.summary.incomeMinor, current.currency) }}</dd></div>
            <div><dt>净支出</dt><dd :class="current.summary.netExpenseMinor < 0 ? 'ledger-income' : 'ledger-expense'">{{ ledgerMoney(current.summary.netExpenseMinor, current.currency) }}</dd></div>
            <div><dt>收支结余</dt><dd>{{ ledgerMoney(current.summary.netIncomeMinor, current.currency) }}</dd></div>
          </dl>
        </section>

        <p v-if="!current.book.initialized" class="ledger-empty">
          还没有记账数据。<NuxtLink to="/ledger">前往流水记一笔</NuxtLink>
        </p>
        <template v-else>
          <section class="ledger-stack" aria-labelledby="report-trend-heading">
            <div class="ledger-section-head">
              <h2 id="report-trend-heading">月度趋势</h2>
              <div v-if="scale.range" class="report-legend">
                <span class="report-legend-income">收入</span>
                <span class="report-legend-expense">净支出</span>
              </div>
            </div>
            <div v-if="scale.range" class="report-chart" :style="{ '--report-zero': `${scale.zero}%` }">
              <ul class="report-months" :style="{ '--report-months': chartMonths.length }">
                <li v-for="point in chartMonths" :key="point.month">
                  <NuxtLink :to="{ path: '/ledger/reports', query: { month: point.month, currency } }"
                    class="report-month-link" :class="{ 'report-month-current': point.month === current.month }"
                    :aria-current-value="point.month === current.month ? 'date' : 'false'"
                    :aria-label="point.label" :title="point.label">
                    <span class="report-bars" aria-hidden="true">
                      <span class="report-bar report-bar-income" :style="barStyle(point.incomeMinor)" />
                      <span class="report-bar report-bar-expense" :style="barStyle(point.netExpenseMinor)" />
                    </span>
                    <span class="report-month-label">{{ Number(point.month.slice(5)) }}月</span>
                  </NuxtLink>
                </li>
              </ul>
            </div>
            <p v-else class="ledger-empty report-empty">趋势范围内各月的收入和净支出均为零。</p>
          </section>

          <section class="ledger-stack" aria-labelledby="report-category-heading">
            <div class="ledger-section-head"><h2 id="report-category-heading">净支出分类排行</h2></div>
            <p v-if="!current.expenseCategories.length" class="ledger-empty report-empty">这个月没有支出或退款。</p>
            <ol v-else class="ledger-list report-categories">
              <li v-for="category in current.expenseCategories" :key="category.categoryId">
                <NuxtLink class="ledger-row report-category"
                  :to="{ path: '/ledger', query: { month: current.month, currency, categoryId: category.categoryId, reportMonth: current.month } }">
                  <strong>{{ category.name }}</strong>
                  <strong class="ledger-amount" :class="{ 'ledger-income': category.netExpenseMinor < 0 }">
                    {{ ledgerMoney(category.netExpenseMinor, current.currency) }}
                  </strong>
                </NuxtLink>
              </li>
            </ol>
          </section>
        </template>
      </template>
    </div>
  </LedgerShell>
</template>

<style scoped>
.report-month {
  width: min(12rem, 100%);
}

.report-chart,
.report-categories {
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.report-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem;
  color: var(--ink-soft);
  font-size: 0.85rem;
}

.report-legend span {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
}

.report-legend span::before {
  width: 0.65rem;
  height: 0.65rem;
  border-radius: 2px;
  content: '';
}

.report-legend-income::before,
.report-bar-income {
  background: var(--success);
}

.report-legend-expense::before,
.report-bar-expense {
  background: var(--danger);
}

.report-months {
  display: grid;
  grid-template-columns: repeat(var(--report-months), minmax(0, 1fr));
  margin: 0;
  padding: 0.75rem;
  list-style: none;
}

.report-month-link {
  display: grid;
  padding-top: 0.5rem;
  border-radius: 8px;
  color: var(--ink-soft);
  text-align: center;
  text-decoration: none;
}

.report-month-current,
.report-month-link:hover {
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.report-month-link:focus-visible {
  outline-offset: -2px;
}

.report-bars {
  position: relative;
  display: block;
  height: clamp(7.5rem, 20vw, 10rem);
}

.report-bars::after {
  position: absolute;
  right: 0;
  bottom: var(--report-zero);
  left: 0;
  border-bottom: 1px solid var(--line-strong);
  content: '';
}

.report-bar {
  position: absolute;
  width: min(23%, 1.75rem);
  border-radius: 2px;
}

.report-bar-income {
  right: calc(50% + 2px);
}

.report-bar-expense {
  left: calc(50% + 2px);
}

.report-month-label {
  padding: 0.55rem 0;
  font-size: 0.83rem;
  font-variant-numeric: tabular-nums;
}

.report-month-current .report-month-label {
  font-weight: 700;
}

.report-category {
  grid-template-columns: minmax(0, 1fr) minmax(0, auto) 0.35rem;
  color: inherit;
  text-decoration: none;
}

.report-category:hover,
.report-category:focus-visible {
  background: var(--accent-soft);
}

.report-category strong:last-child {
  text-align: right;
}

.report-category::after {
  width: 0.35rem;
  height: 0.35rem;
  transform: rotate(45deg);
  border-top: 1px solid var(--ink-soft);
  border-right: 1px solid var(--ink-soft);
  content: '';
}

.report-empty {
  margin: 0;
}
</style>
