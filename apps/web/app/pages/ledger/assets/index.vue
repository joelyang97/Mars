<script setup lang="ts">
import type { AssetCurrency, AssetItem, NetWorthChange } from '~/utils/ledger-assets'
import {
  assetCurrencies,
  buildAssetCsv,
  formatAssetMoney,
  formatSignedAssetMoney,
} from '~/utils/ledger-assets'
import { ledgerError } from '~/utils/ledger'

definePageMeta({ middleware: 'auth' })
useHead({ title: '资产概览 · Mars' })

const api = useLedgerAssets()
const { hidden } = useAssetPrivacy()

const selectedDate = ref('')
const granularity = ref<'day' | 'month' | 'year'>('month')
const groupBy = ref<'type' | 'institution' | 'currency'>('type')
const filterCurrency = ref<'ALL' | AssetCurrency>('ALL')
const includeLiabilitiesInExport = ref(true)

const showConversions = ref(false)
const showChangeDialog = ref(false)
const showExportDialog = ref(false)
const confirmPlaintextExport = ref(false)

const changeStartDate = ref('')
const changeEndDate = ref('')
const changeLoading = ref(false)
const changeError = ref('')
const changeData = ref<NetWorthChange | null>(null)

const { data: overview, pending, error, refresh } = await useAsyncData(
  'ledger:assets:overview',
  (_app, { signal }) => api.overview(selectedDate.value || undefined, signal),
  { watch: [selectedDate] },
)

const reportDate = computed({
  get: () => selectedDate.value || overview.value?.asOfDate || '',
  set: (date: string) => {
    if (date !== (selectedDate.value || overview.value?.asOfDate || '')) selectedDate.value = date
  },
})

const trendDate = computed(() => {
  const report = overview.value
  return report?.hasAnyAccounts && !report.beforeEarliestOpening ? report.asOfDate : undefined
})
const { data: trendResult, error: trendError, refresh: refreshTrend } = useLazyAsyncData(
  'ledger:assets:trend',
  async (_app, { signal }) => ({
    trend: trendDate.value ? await api.trend(granularity.value, trendDate.value, signal) : null,
  }),
  { server: false, watch: [trendDate, granularity] },
)
const trend = computed(() => {
  const result = trendResult.value?.trend
  return result?.asOfDate === trendDate.value && result?.granularity === granularity.value ? result : null
})

const filteredItems = computed<AssetItem[]>(() => {
  const items = overview.value?.items ?? []
  return items.filter(item => filterCurrency.value === 'ALL' || item.currency === filterCurrency.value)
})

const exportItems = computed<AssetItem[]>(() => {
  return filteredItems.value.filter(item => includeLiabilitiesInExport.value || item.side === 'asset')
})

const categoryLabels: Record<string, string> = {
  cash: '现金',
  bank: '银行卡',
  wallet: '支付余额',
  credit: '信用账户',
  investment: '投资账户',
  receivable: '应收款',
  physical: '实物资产',
  loan: '长期贷款',
}

interface GroupedSection {
  key: string
  label: string
  items: AssetItem[]
  cnyTotal: number
  hasUnconverted: boolean
}

function groupItems(side: 'asset' | 'liability'): GroupedSection[] {
  const map = new Map<string, GroupedSection>()
  for (const item of filteredItems.value) {
    if (item.side !== side) continue
    let key = ''
    let label = ''
    if (groupBy.value === 'type') {
      key = item.category
      label = categoryLabels[item.category] ?? item.category
    } else if (groupBy.value === 'institution') {
      key = item.institution || '__none__'
      label = item.institution || '未指定'
    } else {
      key = item.currency
      label = `${assetCurrencies[item.currency]} (${item.currency})`
    }
    let sec = map.get(key)
    if (!sec) {
      sec = { key, label, items: [], cnyTotal: 0, hasUnconverted: false }
      map.set(key, sec)
    }
    sec.items.push(item)
    if (item.cnyMinor !== null) sec.cnyTotal += item.cnyMinor
    else sec.hasUnconverted = true
  }
  return Array.from(map.values())
}

const assetGroups = computed(() => groupItems('asset'))
const liabilityGroups = computed(() => groupItems('liability'))

const maxTrendAbs = computed(() => {
  const pts = trend.value?.points ?? []
  let m = 1
  for (const p of pts) {
    const val = Math.abs(p.totalNetWorthMinor ?? p.cnyNetWorthMinor)
    if (val > m) m = val
  }
  return m
})

function barHeightPct(val: number | null): number {
  if (val === null) return 0
  return Math.max(6, Math.round((Math.abs(val) / maxTrendAbs.value) * 100))
}

async function openNetWorthChange(): Promise<void> {
  if (!overview.value) return
  changeStartDate.value = overview.value.monthStartDate
  changeEndDate.value = overview.value.asOfDate
  showChangeDialog.value = true
  await loadNetWorthChange()
}

async function loadNetWorthChange(): Promise<void> {
  if (!changeStartDate.value || !changeEndDate.value) return
  changeLoading.value = true
  changeError.value = ''
  try {
    changeData.value = await api.netWorthChange(changeStartDate.value, changeEndDate.value)
  } catch (err: unknown) {
    changeError.value = ledgerError(err, '无法计算净资产变动表，请检查日期范围后重试。')
  } finally {
    changeLoading.value = false
  }
}

function openExport(): void {
  confirmPlaintextExport.value = !hidden.value
  showExportDialog.value = true
}

function triggerCsvDownload(): void {
  if (hidden.value && !confirmPlaintextExport.value) return
  const csv = buildAssetCsv(exportItems.value)
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `mars-assets-${overview.value?.asOfDate ?? 'export'}.csv`
  a.click()
  URL.revokeObjectURL(url)
  showExportDialog.value = false
}

function priorityLabel(p: 'overdue' | 'upcoming' | 'review'): string {
  if (p === 'overdue') return '逾期'
  if (p === 'upcoming') return '临近到期'
  return '待核对'
}
</script>

<template>
  <AssetsShell title="资产">
    <template #action>
      <button class="ledger-button" type="button" :disabled="!overview" @click="openExport">导出 CSV</button>
    </template>

    <div class="ledger-stack" :aria-busy="pending">
      <div class="assets-toolbar">
        <label class="ledger-field assets-date-field">
          报表日期
          <input
            v-model="reportDate"
            type="date"
            :max="overview?.book.today"
          >
        </label>
        <label class="ledger-field">
          币种筛选
          <select v-model="filterCurrency">
            <option value="ALL">全部币种</option>
            <option v-for="(label, code) in assetCurrencies" :key="code" :value="code">{{ label }} ({{ code }})</option>
          </select>
        </label>
        <label class="ledger-field">
          明细分组
          <select v-model="groupBy">
            <option value="type">按账户/资产类型</option>
            <option value="institution">按所属机构</option>
            <option value="currency">按币种</option>
          </select>
        </label>
      </div>

      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取资产概览，请稍后重试。') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重新读取</button>
      </div>

      <p v-if="pending && !overview" class="ledger-muted" role="status">正在加载资产概览…</p>

      <template v-if="overview">
        <div v-if="!overview.hasAnyAccounts" class="ledger-empty">
          <p>当前账本还没有资产或账户记录。</p>
          <div class="ledger-actions" style="justify-content: center; margin-top: 0.75rem;">
            <NuxtLink class="ledger-button ledger-button-primary" to="/ledger/accounts">添加第一个账户</NuxtLink>
          </div>
        </div>

        <div v-else-if="overview.beforeEarliestOpening" class="ledger-empty">
          <p>所选日期（{{ overview.asOfDate }}）早于最早账户期初日期（{{ overview.earliestOpeningDate }}），请改选日期。</p>
          <button class="ledger-button" type="button" @click="reportDate = overview.book.today">回到今天</button>
        </div>

        <template v-else>
          <!-- Primary Net Worth Hero -->
          <section class="assets-hero">
            <div class="assets-hero-main">
              <div class="assets-hero-title">
                <span>{{ overview.partialTotal ? '已折算净资产（部分汇总）' : '总净资产（折合人民币）' }}</span>
                <span v-if="overview.staleCount > 0" class="assets-badge assets-badge-warn">含 {{ overview.staleCount }} 项非当日报价/汇率</span>
                <span v-if="overview.unconvertedCount > 0" class="assets-badge assets-badge-danger">{{ overview.unconvertedCount }} 项外币未折算</span>
                <span v-if="overview.missingValuationCount > 0" class="assets-badge assets-badge-danger">{{ overview.missingValuationCount }} 项待补价</span>
              </div>
              <p class="assets-hero-amount" :class="{ 'ledger-expense': overview.totalNetWorthMinor < 0 }">
                {{ formatAssetMoney(overview.totalNetWorthMinor, 'CNY', hidden) }}
              </p>
              <div class="assets-hero-sub">
                <span>人民币净资产：<strong>{{ formatAssetMoney(overview.cnyNetWorthMinor, 'CNY', hidden) }}</strong></span>
                <button class="assets-link-btn" type="button" @click="openNetWorthChange">
                  本月变动：
                  <strong v-if="overview.monthDeltaMinor !== null" :class="overview.monthDeltaMinor >= 0 ? 'ledger-income' : 'ledger-expense'">
                    {{ formatSignedAssetMoney(overview.monthDeltaMinor, 'CNY', hidden) }}
                  </strong>
                  <strong v-else>查看变动表</strong>
                </button>
                <button v-if="overview.conversions.length > 1" class="assets-link-btn" type="button" @click="showConversions = !showConversions">
                  {{ showConversions ? '收起折算明细' : '查看折算明细' }}
                </button>
              </div>
            </div>
            <dl class="ledger-summary ledger-summary-two assets-hero-summary">
              <div>
                <dt>总资产</dt>
                <dd>{{ formatAssetMoney(overview.totalAssetsMinor, 'CNY', hidden) }}</dd>
              </div>
              <div>
                <dt>总负债</dt>
                <dd class="ledger-expense">{{ formatAssetMoney(overview.totalLiabilitiesMinor, 'CNY', hidden) }}</dd>
              </div>
            </dl>
          </section>

          <!-- FX Conversion Breakdown -->
          <section v-if="showConversions" class="assets-card">
            <div class="ledger-section-head">
              <h2>多币种折算明细（{{ overview.asOfDate }}）</h2>
              <NuxtLink class="ledger-button" to="/ledger/assets/fx">汇率管理</NuxtLink>
            </div>
            <div class="assets-table-wrap">
              <table class="assets-table">
                <thead>
                  <tr>
                    <th>币种</th>
                    <th>原币资产</th>
                    <th>原币负债</th>
                    <th>原币净额</th>
                    <th>汇率与日期</th>
                    <th>折合人民币</th>
                    <th>状态</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="row in overview.conversions" :key="row.currency">
                    <td><strong>{{ assetCurrencies[row.currency] }}</strong> ({{ row.currency }})</td>
                    <td class="ledger-amount">{{ formatAssetMoney(row.assetOriginalMinor, row.currency, hidden) }}</td>
                    <td class="ledger-amount ledger-expense">{{ formatAssetMoney(row.liabilityOriginalMinor, row.currency, hidden) }}</td>
                    <td class="ledger-amount">{{ formatAssetMoney(row.netOriginalMinor, row.currency, hidden) }}</td>
                    <td>
                      <template v-if="row.effectiveRate">{{ row.effectiveRate }} <small class="ledger-muted">({{ row.rateDate }})</small></template>
                      <template v-else>—</template>
                    </td>
                    <td class="ledger-amount">
                      <template v-if="row.netCnyMinor !== null">{{ formatAssetMoney(row.netCnyMinor, 'CNY', hidden) }}</template>
                      <span v-else class="ledger-expense">未折算</span>
                    </td>
                    <td>{{ row.statusReason || '正常' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>

          <!-- Category Breakdown Grid -->
          <section class="assets-cat-grid" aria-label="资产与负债分类汇总">
            <div class="assets-mini-card">
              <span>资金账户</span>
              <strong class="ledger-amount">{{ formatAssetMoney(overview.cashAssetsMinor, 'CNY', hidden) }}</strong>
            </div>
            <NuxtLink to="/ledger/assets/investments" class="assets-mini-card">
              <span>投资资产</span>
              <strong class="ledger-amount">{{ formatAssetMoney(overview.investmentAssetsMinor, 'CNY', hidden) }}</strong>
            </NuxtLink>
            <NuxtLink to="/ledger/assets/debts" class="assets-mini-card">
              <span>应收款</span>
              <strong class="ledger-amount">{{ formatAssetMoney(overview.receivableAssetsMinor, 'CNY', hidden) }}</strong>
            </NuxtLink>
            <NuxtLink to="/ledger/assets/physical" class="assets-mini-card">
              <span>实物资产</span>
              <strong class="ledger-amount">{{ formatAssetMoney(overview.physicalAssetsMinor, 'CNY', hidden) }}</strong>
            </NuxtLink>
            <div class="assets-mini-card">
              <span>短期负债 / 负余额</span>
              <strong class="ledger-amount ledger-expense">{{ formatAssetMoney(overview.shortTermDebtMinor, 'CNY', hidden) }}</strong>
            </div>
            <NuxtLink to="/ledger/assets/debts" class="assets-mini-card">
              <span>长期贷款</span>
              <strong class="ledger-amount ledger-expense">{{ formatAssetMoney(overview.loanDebtMinor, 'CNY', hidden) }}</strong>
            </NuxtLink>
          </section>

          <!-- Todos -->
          <section v-if="overview.todos.length" class="assets-card">
            <div class="ledger-section-head">
              <h2>待办与异常提醒（{{ overview.todos.length }}）</h2>
            </div>
            <ul class="ledger-list">
              <li v-for="todo in overview.todos" :key="todo.id" class="ledger-row">
                <div class="assets-row-main">
                  <div class="assets-row-title">
                    <span class="assets-badge" :class="todo.priority === 'overdue' ? 'assets-badge-danger' : todo.priority === 'upcoming' ? 'assets-badge-warn' : ''">
                      {{ priorityLabel(todo.priority) }}
                    </span>
                    <strong>{{ todo.title }}</strong>
                  </div>
                  <small class="ledger-muted">{{ todo.detail }}</small>
                </div>
                <div class="assets-row-end">
                  <strong v-if="todo.amountMinor !== undefined" class="ledger-amount">
                    {{ formatAssetMoney(todo.amountMinor, todo.currency ?? 'CNY', hidden) }}
                  </strong>
                  <NuxtLink class="ledger-button" :to="todo.targetPath">处理</NuxtLink>
                </div>
              </li>
            </ul>
          </section>

          <!-- Net Worth Trend -->
          <section class="assets-card">
            <div class="ledger-section-head">
              <h2>净资产趋势</h2>
              <div class="ledger-actions">
                <button
                  v-for="g in ([['day', '按日'], ['month', '按月'], ['year', '按年']] as const)"
                  :key="g[0]"
                  type="button"
                  class="ledger-button"
                  :class="{ 'ledger-button-primary': granularity === g[0] }"
                  @click="granularity = g[0]"
                >
                  {{ g[1] }}
                </button>
              </div>
            </div>
            <div v-if="trendError" role="alert">
              <p class="ledger-error">{{ ledgerError(trendError, '无法读取净资产趋势，请稍后重试。') }}</p>
              <button class="ledger-button" type="button" @click="refreshTrend()">重试趋势</button>
            </div>
            <p v-else-if="!trend" class="ledger-muted" role="status">正在加载净资产趋势…</p>
            <div v-if="trend" class="assets-trend-bars" role="list" aria-label="净资产趋势柱状图">
              <button
                v-for="pt in trend.points"
                :key="pt.date"
                type="button"
                class="assets-trend-col"
                :class="{ 'assets-trend-active': pt.date === overview.asOfDate }"
                @click="reportDate = pt.date"
              >
                <span class="assets-trend-bar-wrap">
                  <span
                    v-if="pt.totalNetWorthMinor !== null"
                    class="assets-trend-bar"
                    :class="{ 'assets-trend-bar-neg': pt.totalNetWorthMinor < 0, 'assets-trend-bar-stale': pt.hasStaleFx || pt.hasStaleQuote }"
                    :style="{ height: `${barHeightPct(pt.totalNetWorthMinor)}%` }"
                  />
                  <span v-else class="assets-trend-gap" title="汇率过期，总净资产留空">缺汇率</span>
                </span>
                <small>{{ pt.label }}</small>
              </button>
            </div>
            <ul v-if="trend" class="assets-trend-list">
              <li v-for="pt in trend.points" :key="`list-${pt.date}`">
                <button type="button" class="assets-link-btn" @click="reportDate = pt.date">{{ pt.date }}</button>
                <span class="ledger-amount">
                  <template v-if="pt.totalNetWorthMinor !== null">{{ formatAssetMoney(pt.totalNetWorthMinor, 'CNY', hidden) }}</template>
                  <template v-else>未折算（人民币 {{ formatAssetMoney(pt.cnyNetWorthMinor, 'CNY', hidden) }}）</template>
                </span>
              </li>
            </ul>
          </section>

          <!-- Assets & Liabilities Breakdown -->
          <div class="assets-columns">
            <section class="assets-card">
              <div class="ledger-section-head">
                <h2>资产明细</h2>
                <strong class="ledger-amount">{{ formatAssetMoney(overview.totalAssetsMinor, 'CNY', hidden) }}</strong>
              </div>
              <p v-if="!assetGroups.length" class="ledger-muted">当前筛选下无资产项。</p>
              <div v-for="grp in assetGroups" :key="grp.key" class="assets-group">
                <div class="assets-group-head">
                  <strong>{{ grp.label }}</strong>
                  <span class="ledger-amount">
                    {{ formatAssetMoney(grp.cnyTotal, 'CNY', hidden) }}
                    <small v-if="grp.hasUnconverted" class="ledger-muted">（含未折算）</small>
                  </span>
                </div>
                <ul class="ledger-list">
                  <li v-for="item in grp.items" :key="`${item.sourceType}-${item.id}`" class="ledger-row">
                    <div class="assets-row-main">
                      <NuxtLink v-if="item.accountId" :to="{ path: '/ledger', query: { accountId: item.accountId } }" class="assets-item-name">
                        {{ item.name }}
                      </NuxtLink>
                      <strong v-else class="assets-item-name">{{ item.name }}</strong>
                      <small class="ledger-muted">
                        {{ item.subLabel || categoryLabels[item.category] }}
                        · {{ item.institution || '未指定' }}
                        <template v-if="item.statusReason"> · {{ item.statusReason }}</template>
                      </small>
                    </div>
                    <div class="assets-row-end">
                      <strong class="ledger-amount">
                        <template v-if="item.missingValue">待补价</template>
                        <template v-else>{{ formatAssetMoney(item.originalMinor, item.currency, hidden) }}</template>
                      </strong>
                      <small v-if="item.currency !== 'CNY' && item.cnyMinor !== null" class="ledger-muted">
                        ≈ {{ formatAssetMoney(item.cnyMinor, 'CNY', hidden) }}
                      </small>
                      <small v-else-if="item.unconverted" class="ledger-expense">未折算</small>
                    </div>
                  </li>
                </ul>
              </div>
            </section>

            <section class="assets-card">
              <div class="ledger-section-head">
                <h2>负债明细</h2>
                <strong class="ledger-amount ledger-expense">{{ formatAssetMoney(overview.totalLiabilitiesMinor, 'CNY', hidden) }}</strong>
              </div>
              <p v-if="!liabilityGroups.length" class="ledger-muted">当前筛选下无负债项。</p>
              <div v-for="grp in liabilityGroups" :key="grp.key" class="assets-group">
                <div class="assets-group-head">
                  <strong>{{ grp.label }}</strong>
                  <span class="ledger-amount ledger-expense">
                    {{ formatAssetMoney(grp.cnyTotal, 'CNY', hidden) }}
                    <small v-if="grp.hasUnconverted" class="ledger-muted">（含未折算）</small>
                  </span>
                </div>
                <ul class="ledger-list">
                  <li v-for="item in grp.items" :key="`${item.sourceType}-${item.id}`" class="ledger-row">
                    <div class="assets-row-main">
                      <NuxtLink v-if="item.accountId" :to="{ path: '/ledger', query: { accountId: item.accountId } }" class="assets-item-name">
                        {{ item.name }}
                      </NuxtLink>
                      <strong v-else class="assets-item-name">{{ item.name }}</strong>
                      <small class="ledger-muted">
                        {{ item.subLabel || categoryLabels[item.category] }}
                        · {{ item.institution || '未指定' }}
                        <template v-if="item.statusReason"> · {{ item.statusReason }}</template>
                      </small>
                    </div>
                    <div class="assets-row-end">
                      <strong class="ledger-amount ledger-expense">
                        {{ formatAssetMoney(item.originalMinor, item.currency, hidden) }}
                      </strong>
                      <small v-if="item.currency !== 'CNY' && item.cnyMinor !== null" class="ledger-muted">
                        ≈ {{ formatAssetMoney(item.cnyMinor, 'CNY', hidden) }}
                      </small>
                      <small v-else-if="item.unconverted" class="ledger-expense">未折算</small>
                    </div>
                  </li>
                </ul>
              </div>
            </section>
          </div>
        </template>
      </template>
    </div>

    <!-- Net Worth Change Statement Dialog -->
    <LedgerDialog v-if="showChangeDialog" title="净资产变动表" :busy="changeLoading" @close="showChangeDialog = false">
      <div class="ledger-stack">
        <form class="ledger-form-grid" @submit.prevent="loadNetWorthChange">
          <label class="ledger-field">
            起始日（日末）
            <input v-model="changeStartDate" type="date" required :max="overview?.book.today">
          </label>
          <label class="ledger-field">
            结束日（日末）
            <input v-model="changeEndDate" type="date" required :max="overview?.book.today">
          </label>
          <div class="ledger-actions ledger-span">
            <button class="ledger-button ledger-button-primary" type="submit" :disabled="changeLoading">
              {{ changeLoading ? '计算中…' : '更新对比' }}
            </button>
          </div>
        </form>
        <p v-if="changeError" class="ledger-error" role="alert">{{ changeError }}</p>
        <template v-if="changeData">
          <p v-if="!changeData.complete" class="ledger-error">
            {{ changeData.missingReasons.join('；') }}
          </p>
          <ul class="ledger-list">
            <li class="ledger-row">
              <strong>期初净资产（{{ changeData.startDate }}）</strong>
              <strong class="ledger-amount">{{ formatAssetMoney(changeData.startNetWorthMinor, 'CNY', hidden) }}</strong>
            </li>
            <li v-for="row in changeData.items" :key="row.key" class="ledger-row">
              <div>
                <strong>{{ row.label }}</strong>
                <small class="ledger-muted" style="display: block;">{{ row.detail }}</small>
              </div>
              <strong class="ledger-amount" :class="row.amountMinor >= 0 ? 'ledger-income' : 'ledger-expense'">
                {{ formatSignedAssetMoney(row.amountMinor, 'CNY', hidden) }}
              </strong>
            </li>
            <li class="ledger-row">
              <strong>本期净增长 <template v-if="changeData.complete && changeData.growthRatePct !== null">({{ hidden ? '••%' : `${changeData.growthRatePct}%` }})</template></strong>
              <strong v-if="changeData.complete && changeData.netChangeMinor !== null" class="ledger-amount" :class="changeData.netChangeMinor >= 0 ? 'ledger-income' : 'ledger-expense'">
                {{ formatSignedAssetMoney(changeData.netChangeMinor, 'CNY', hidden) }}
              </strong>
              <strong v-else class="ledger-muted">估值不完整，暂停计算</strong>
            </li>
            <li class="ledger-row">
              <strong>期末净资产（{{ changeData.endDate }}）</strong>
              <strong class="ledger-amount">{{ formatAssetMoney(changeData.endNetWorthMinor, 'CNY', hidden) }}</strong>
            </li>
          </ul>
        </template>
      </div>
    </LedgerDialog>

    <!-- CSV Export Dialog -->
    <LedgerDialog v-if="showExportDialog && overview" title="导出资产明细 CSV" :busy="false" @close="showExportDialog = false">
      <div class="ledger-stack">
        <p class="ledger-muted">
          报表日期：<strong>{{ overview.asOfDate }}</strong> · 币种筛选：<strong>{{ filterCurrency === 'ALL' ? '全部' : filterCurrency }}</strong>
        </p>
        <label class="assets-checkbox">
          <input v-model="includeLiabilitiesInExport" type="checkbox">
          包含负债明细
        </label>
        <p>
          预计导出 <strong>{{ exportItems.length }}</strong> 条记录，其中未折算或待补价
          <strong>{{ exportItems.filter(i => i.unconverted || i.missingValue).length }}</strong> 条（缺值将留空并注明原因）。
        </p>
        <label v-if="hidden" class="assets-checkbox ledger-error">
          <input v-model="confirmPlaintextExport" type="checkbox">
          当前已开启金额隐私隐藏，确认导出包含明文金额的 CSV 文件
        </label>
        <div class="ledger-actions">
          <button class="ledger-button" type="button" @click="showExportDialog = false">取消</button>
          <button
            class="ledger-button ledger-button-primary"
            type="button"
            :disabled="hidden && !confirmPlaintextExport"
            @click="triggerCsvDownload"
          >
            下载 CSV
          </button>
        </div>
      </div>
    </LedgerDialog>
  </AssetsShell>
</template>

<style scoped>
.assets-toolbar {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0.75rem;
}

.assets-hero {
  display: grid;
  gap: 1rem;
  padding: 1.25rem;
  border: 1px solid var(--line-strong);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.assets-hero-title {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
  color: var(--ink-soft);
  font-size: 0.9rem;
}

.assets-hero-amount {
  margin: 0.35rem 0;
  font-size: clamp(1.65rem, 5vw, 2.5rem);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}

.assets-hero-sub {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem 1.25rem;
  font-size: 0.9rem;
}

.assets-link-btn {
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--accent-deep);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
  text-decoration: underline;
}

.assets-badge {
  display: inline-block;
  padding: 0.12rem 0.5rem;
  border-radius: 999px;
  background: var(--paper-deep);
  color: var(--ink-soft);
  font-size: 0.76rem;
  font-weight: 600;
}

.assets-badge-warn {
  background: #fef3c7;
  color: #92400e;
}

.assets-badge-danger {
  background: #fee2e2;
  color: #991b1b;
}

.assets-cat-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0.75rem;
}

.assets-mini-card {
  display: grid;
  gap: 0.25rem;
  padding: 0.85rem 1rem;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
  color: var(--ink);
  text-decoration: none;
}

.assets-mini-card span {
  color: var(--ink-soft);
  font-size: 0.84rem;
}

.assets-card {
  display: grid;
  gap: 0.85rem;
  padding: 1rem 1.15rem;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.assets-columns {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1rem;
  align-items: start;
}

.assets-group {
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow: hidden;
}

.assets-group-head {
  display: flex;
  justify-content: space-between;
  gap: 0.5rem;
  padding: 0.5rem 0.85rem;
  background: var(--paper-deep);
  border-bottom: 1px solid var(--line);
  font-size: 0.9rem;
}

.assets-row-main {
  min-width: 0;
  flex: 1 1 12rem;
}

.assets-row-title {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.4rem;
}

.assets-item-name {
  display: block;
  overflow-wrap: anywhere;
  color: var(--ink);
  font-weight: 600;
  text-decoration: none;
}

a.assets-item-name:hover {
  color: var(--accent-deep);
  text-decoration: underline;
}

.assets-row-end {
  display: grid;
  justify-items: end;
  gap: 0.15rem;
  text-align: right;
}

.assets-trend-bars {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(2.4rem, 1fr));
  gap: 0.45rem;
  align-items: end;
  min-height: 150px;
  padding-top: 0.5rem;
}

.assets-trend-col {
  display: grid;
  justify-items: center;
  gap: 0.35rem;
  padding: 0.25rem;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  cursor: pointer;
}

.assets-trend-active {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.assets-trend-bar-wrap {
  display: flex;
  align-items: flex-end;
  justify-content: center;
  width: 100%;
  height: 110px;
}

.assets-trend-bar {
  width: 65%;
  max-width: 28px;
  border-radius: 4px 4px 0 0;
  background: var(--accent-deep);
}

.assets-trend-bar-neg {
  background: var(--danger);
}

.assets-trend-bar-stale {
  opacity: 0.65;
  border: 1px dashed var(--ink);
}

.assets-trend-gap {
  font-size: 0.72rem;
  color: var(--danger);
}

.assets-trend-list {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(11rem, 1fr));
  gap: 0.35rem 1rem;
  margin: 0;
  padding: 0.5rem 0 0;
  border-top: 1px solid var(--line);
  list-style: none;
  font-size: 0.85rem;
}

.assets-trend-list li {
  display: flex;
  justify-content: space-between;
  gap: 0.5rem;
}

.assets-table-wrap {
  overflow-x: auto;
}

.assets-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.88rem;
}

.assets-table th,
.assets-table td {
  padding: 0.5rem 0.6rem;
  border-bottom: 1px solid var(--line);
  text-align: left;
  white-space: nowrap;
}

.assets-checkbox {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  cursor: pointer;
}

@media (max-width: 720px) {
  .assets-toolbar,
  .assets-columns {
    grid-template-columns: minmax(0, 1fr);
  }

  .assets-cat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 420px) {
  .assets-cat-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
