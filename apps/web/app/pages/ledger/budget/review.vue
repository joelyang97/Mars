<script setup lang="ts">
import type { LedgerBudgetReviewBaseline, LedgerBudgetReviewScope } from '~/utils/ledger-budget'
import { ledgerError, ledgerMoney, ledgerMonthLabel } from '~/utils/ledger'
import { formatBpsPercent } from '~/utils/ledger-budget'

definePageMeta({ middleware: 'auth' })
useHead({ title: '预算复盘 · Mars' })

const api = useLedger()
const route = useRoute()

const scope = computed<LedgerBudgetReviewScope>(() => (route.query.scope === 'month' ? 'month' : 'year'))
const baseline = computed<LedgerBudgetReviewBaseline>(() => (route.query.baseline === 'envelope' ? 'envelope' : 'plan'))
const queryMonth = computed(() => (typeof route.query.month === 'string' && route.query.month ? route.query.month : undefined))
const queryYear = computed(() => {
  const raw = typeof route.query.year === 'string' ? Number(route.query.year) : 0
  return Number.isInteger(raw) && raw >= 1970 ? raw : undefined
})

const { data: review, pending, error, refresh } = await useAsyncData(
  'ledger:budget-review',
  (_app, { signal }) => api.budgetReview({
    scope: scope.value,
    month: scope.value === 'month' ? queryMonth.value : undefined,
    year: scope.value === 'year' ? queryYear.value : undefined,
    baseline: baseline.value,
  }, signal),
  { watch: [scope, baseline, queryMonth, queryYear] },
)

const baselineLabel = computed(() => (baseline.value === 'plan' ? '计划额' : '信封可用额'))
const yearOptions = computed(() => {
  const currentMonth = review.value?.book.currentMonth ?? '2026-01'
  const baseYear = Number(currentMonth.slice(0, 4))
  const list: number[] = []
  for (let y = baseYear - 4; y <= baseYear + 1; y++) {
    if (y >= 1970) list.push(y)
  }
  return list
})

const trendMax = computed(() => {
  let m = 0
  for (const pt of review.value?.monthlyTrend ?? []) {
    const base = baseline.value === 'plan' ? (pt.plannedMinor ?? 0) : (pt.envelopeBudgetMinor ?? 0)
    m = Math.max(m, base, Math.max(0, pt.actualMinor ?? 0))
  }
  return m
})

const carryMax = computed(() => {
  let m = 0
  for (const pt of review.value?.monthlyTrend ?? []) {
    m = Math.max(m, pt.endingCarryoverMinor ?? 0)
  }
  return m
})

const activeMonthCount = computed(() => (review.value?.monthlyTrend ?? []).filter(pt => !pt.isFuture).length)

function barHeight(value: number | null | undefined, maxVal: number): string {
  if (!value || value <= 0 || maxVal <= 0) return '0%'
  return `${Math.max(3, Math.round((value / maxVal) * 100))}%`
}

function updateQuery(patch: Record<string, string | number | undefined>): void {
  void navigateTo({
    path: '/ledger/budget/review',
    query: {
      scope: scope.value,
      baseline: baseline.value,
      month: queryMonth.value,
      year: queryYear.value,
      ...patch,
    },
  })
}

function drillToMonth(month: string): void {
  updateQuery({ scope: 'month', month, year: undefined })
}
</script>

<template>
  <LedgerShell title="预算复盘">
    <LedgerBudgetNav />

    <div class="ledger-stack" :aria-busy="pending">
      <div class="review-toolbar">
        <div class="review-toolbar-left">
          <div class="review-seg" role="tablist">
            <button type="button" :class="{ active: scope === 'year' }" @click="updateQuery({ scope: 'year', month: undefined })">年度复盘</button>
            <button type="button" :class="{ active: scope === 'month' }" @click="updateQuery({ scope: 'month', year: undefined })">单月复盘</button>
          </div>
          <label v-if="scope === 'year'" class="ledger-field review-picker">
            复盘年份
            <select :value="review?.year ?? queryYear" @change="updateQuery({ year: Number(($event.target as HTMLSelectElement).value) })">
              <option v-for="y in yearOptions" :key="y" :value="y">{{ y }}年</option>
            </select>
          </label>
          <label v-else class="ledger-field review-picker">
            复盘月份
            <input
              type="month"
              :value="review?.month ?? queryMonth"
              :max="review?.book.currentMonth"
              @change="updateQuery({ month: ($event.target as HTMLInputElement).value || undefined })"
            >
          </label>
        </div>

        <div class="review-seg" role="tablist" aria-label="复盘基线">
          <button type="button" :class="{ active: baseline === 'plan' }" @click="updateQuery({ baseline: 'plan' })">按计划额复盘</button>
          <button type="button" :class="{ active: baseline === 'envelope' }" @click="updateQuery({ baseline: 'envelope' })">按信封可用额复盘</button>
        </div>
      </div>

      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取预算复盘，请稍后重试。') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重新读取</button>
      </div>
      <p v-else-if="pending" class="ledger-muted" role="status">正在计算预算复盘…</p>

      <template v-else-if="review">
        <!-- 核心指标 -->
        <dl class="review-kpi-grid">
          <div>
            <dt>{{ scope === 'year' ? `截至 ${review.cutoffMonth} 累计${baselineLabel}` : `${ledgerMonthLabel(review.cutoffMonth)}${baselineLabel}` }}</dt>
            <dd>
              {{ baseline === 'plan'
                ? (review.summary.hasBaseline ? ledgerMoney(scope === 'year' ? review.summary.ytdPlannedMinor : review.summary.plannedTotalMinor) : '未设置')
                : ledgerMoney(review.summary.envelopeTotalMinor) }}
            </dd>
            <small class="ledger-muted">
              <template v-if="scope === 'year' && review.summary.remainingPlannedMinor > 0">
                全年总计划 {{ ledgerMoney(review.summary.plannedTotalMinor) }} · 剩余 {{ ledgerMoney(review.summary.remainingPlannedMinor) }}
              </template>
              <template v-else>
                对照{{ baseline === 'plan' ? `信封可用额 ${ledgerMoney(review.summary.envelopeTotalMinor)}` : `计划额 ${ledgerMoney(review.summary.ytdPlannedMinor)}` }}
              </template>
            </small>
          </div>
          <div>
            <dt>实际净支出</dt>
            <dd>{{ ledgerMoney(review.summary.actualTotalMinor) }}</dd>
            <small class="ledger-muted">
              <template v-if="baseline === 'plan' && review.summary.unplannedActualMinor !== 0">
                含未设计划支出 {{ ledgerMoney(review.summary.unplannedActualMinor) }}（{{ review.summary.unplannedCategoryCount }} 类）
              </template>
              <template v-else>CNY 预算净扣减口径</template>
            </small>
          </div>
          <div>
            <dt>{{ review.summary.varianceMinor >= 0 ? '累计结余' : '累计超支' }}</dt>
            <dd :class="review.summary.varianceMinor >= 0 ? 'ledger-income' : 'ledger-expense'">
              {{ review.summary.hasBaseline ? ledgerMoney(Math.abs(review.summary.varianceMinor)) : '—' }}
            </dd>
            <small class="ledger-muted">执行率 <strong>{{ formatBpsPercent(review.summary.executionRateBps) }}</strong></small>
          </div>
          <div>
            <dt>{{ scope === 'year' ? '超支月份' : '超支分类' }}</dt>
            <dd :class="(scope === 'year' ? review.summary.overspentMonthCount : review.summary.overspentCategoryCount) > 0 ? 'ledger-expense' : 'ledger-income'">
              <template v-if="scope === 'year'">{{ review.summary.overspentMonthCount }} / {{ activeMonthCount }} 个月</template>
              <template v-else>{{ review.summary.overspentCategoryCount }} 个</template>
            </dd>
            <small class="ledger-muted">
              <template v-if="scope === 'year'">超支分类 {{ review.summary.overspentCategoryCount }} 个</template>
              <template v-else>共 {{ review.categories.length }} 个支出分类</template>
            </small>
          </div>
        </dl>

        <!-- 年度 1-12 月趋势图 -->
        <section v-if="scope === 'year'" class="review-card">
          <div class="ledger-section-head">
            <h2>{{ review.year }} 年月度预算执行趋势</h2>
            <div class="review-legend">
              <span class="lg-base">{{ baselineLabel }}</span>
              <span class="lg-actual">实际（达标）</span>
              <span class="lg-over">实际（超支）</span>
              <span class="lg-future">未来月计划</span>
            </div>
          </div>
          <div v-if="trendMax > 0" class="trend-chart">
            <div v-for="pt in review.monthlyTrend" :key="pt.month" class="trend-col">
              <button
                type="button"
                class="trend-btn"
                :disabled="pt.isFuture"
                :title="`${ledgerMonthLabel(pt.month)}：${baselineLabel} ${ledgerMoney((baseline === 'plan' ? pt.plannedMinor : pt.envelopeBudgetMinor) ?? 0)}${pt.isFuture ? '（未来月）' : `，实际 ${ledgerMoney(pt.actualMinor ?? 0)}`}`"
                @click="!pt.isFuture && drillToMonth(pt.month)"
              >
                <span class="trend-bars">
                  <span
                    class="trend-bar"
                    :class="pt.isFuture ? 'bar-future' : 'bar-base'"
                    :style="{ height: barHeight(baseline === 'plan' ? pt.plannedMinor : pt.envelopeBudgetMinor, trendMax) }"
                  />
                  <span
                    v-if="!pt.isFuture"
                    class="trend-bar"
                    :class="pt.isOverspent ? 'bar-over' : 'bar-actual'"
                    :style="{ height: barHeight(pt.actualMinor, trendMax) }"
                  />
                </span>
                <span class="trend-label">{{ Number(pt.month.slice(5)) }}月</span>
              </button>
            </div>
          </div>
          <p v-else class="ledger-empty">该年份暂无预算计划或支出数据。</p>
        </section>

        <!-- 分类执行与偏差排行 -->
        <section class="review-card">
          <div class="ledger-section-head">
            <h2>分类执行与偏差排行</h2>
            <span class="ledger-muted">超支分类优先排序</span>
          </div>
          <p v-if="!review.categories.length" class="ledger-empty">统计范围内暂无分类数据。</p>
          <div v-else class="table-scroll">
            <table class="review-table">
              <thead>
                <tr>
                  <th>支出分类</th>
                  <th>{{ baselineLabel }}</th>
                  <th>{{ baseline === 'plan' ? '信封可用额' : '计划额' }}</th>
                  <th>实际净支出</th>
                  <th>结余 / 超支</th>
                  <th>执行率</th>
                  <th v-if="scope === 'year'">超支月数</th>
                  <th>状态</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in review.categories" :key="c.categoryId">
                  <td><strong>{{ c.name }}</strong><small v-if="c.archived" class="ledger-muted"> 已归档</small></td>
                  <td>
                    {{ baseline === 'plan'
                      ? (c.plannedMinor === null ? '未设置' : ledgerMoney(c.plannedMinor))
                      : ledgerMoney(c.envelopeBudgetMinor) }}
                  </td>
                  <td class="ledger-muted">
                    {{ baseline === 'plan'
                      ? ledgerMoney(c.envelopeBudgetMinor)
                      : (c.plannedMinor === null ? '未设置' : ledgerMoney(c.plannedMinor)) }}
                  </td>
                  <td>{{ ledgerMoney(c.actualMinor) }}</td>
                  <td :class="c.varianceMinor === null ? 'ledger-muted' : (c.varianceMinor < 0 ? 'ledger-expense' : 'ledger-income')">
                    {{ c.varianceMinor === null ? '—' : `${c.varianceMinor < 0 ? '-' : '+'}${ledgerMoney(Math.abs(c.varianceMinor))}` }}
                  </td>
                  <td>
                    {{ c.varianceMinor === null
                      ? '—'
                      : (c.executionRateBps === null && c.isOverspent ? '计划为 0' : formatBpsPercent(c.executionRateBps)) }}
                  </td>
                  <td v-if="scope === 'year'">{{ c.overspentMonths }} / {{ c.plannedMonths }}</td>
                  <td>
                    <span v-if="c.varianceMinor === null" class="rev-badge rev-badge-none">未设计划</span>
                    <span v-else-if="c.isOverspent" class="rev-badge rev-badge-over">超支</span>
                    <span v-else class="rev-badge rev-badge-ok">达标</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <!-- 调整/挪款次数 + 结转资金沉淀分析 -->
        <div class="review-two-col">
          <section class="review-card">
            <div class="ledger-section-head">
              <h2>预算调整与挪款分析</h2>
              <span class="rev-badge rev-badge-warn">计划外调整 {{ review.adjustments.unplannedTotalCount }} 次</span>
            </div>
            <dl class="adj-pills">
              <div class="adj-pill highlight">
                <dt>计划外调整</dt>
                <dd>{{ review.adjustments.unplannedTotalCount }} 次</dd>
                <small>{{ ledgerMoney(review.adjustments.unplannedTotalAmountMinor) }}</small>
              </div>
              <div class="adj-pill">
                <dt>分类间挪款</dt>
                <dd>{{ review.adjustments.move.count }} 次</dd>
                <small>{{ ledgerMoney(review.adjustments.move.amountMinor) }}</small>
              </div>
              <div class="adj-pill">
                <dt>覆盖超支</dt>
                <dd>{{ review.adjustments.coverOverspending.count }} 次</dd>
                <small>{{ ledgerMoney(review.adjustments.coverOverspending.amountMinor) }}</small>
              </div>
              <div class="adj-pill">
                <dt>常规拨款</dt>
                <dd>{{ review.adjustments.allocate.count }} 次</dd>
                <small>{{ ledgerMoney(review.adjustments.allocate.amountMinor) }}</small>
              </div>
            </dl>
            <p v-if="!review.adjustments.topCategories.length" class="ledger-muted">区间内没有计划外挪款、补超支或退回记录。</p>
            <div v-else class="table-scroll">
              <table class="review-table">
                <thead>
                  <tr><th>高频调整分类</th><th>挪入</th><th>被挪出</th><th>补超支</th><th>退回</th></tr>
                </thead>
                <tbody>
                  <tr v-for="c in review.adjustments.topCategories" :key="c.categoryId">
                    <td><strong>{{ c.name }}</strong></td>
                    <td>{{ c.moveInCount ? `${c.moveInCount}次` : '0' }}</td>
                    <td>{{ c.moveOutCount ? `${c.moveOutCount}次` : '0' }}</td>
                    <td>{{ c.coverOverspendingCount ? `${c.coverOverspendingCount}次` : '0' }}</td>
                    <td>{{ c.returnCount ? `${c.returnCount}次` : '0' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>

          <section class="review-card">
            <div class="ledger-section-head">
              <h2>结转资金沉淀分析</h2>
              <span class="ledger-muted">
                总沉淀 {{ ledgerMoney(review.carryover.totalEndingCarryoverMinor) }}（占比 {{ formatBpsPercent(review.carryover.carryoverShareBps) }}）
              </span>
            </div>

            <div v-if="scope === 'year' && carryMax > 0">
              <div class="ledger-muted" style="margin-bottom:0.3rem;">1–12 月期末总沉淀余额走势</div>
              <div class="spark-bars">
                <div
                  v-for="pt in review.monthlyTrend"
                  :key="pt.month"
                  class="spark-bar"
                  :class="{ future: pt.isFuture }"
                  :style="{ height: pt.isFuture ? '8px' : barHeight(pt.endingCarryoverMinor, carryMax) }"
                  :title="`${ledgerMonthLabel(pt.month)}：${pt.isFuture ? '未到来' : ledgerMoney(pt.endingCarryoverMinor ?? 0)}`"
                />
              </div>
            </div>

            <div v-if="scope === 'year' && review.carryover.stagnantCategories.length" class="stagnant-list">
              <div class="ledger-muted">长期沉淀警示（连续 ≥ 3 个月正结转且月均消耗率 &lt; 20%）</div>
              <div v-for="s in review.carryover.stagnantCategories" :key="s.categoryId" class="stagnant-item">
                <div>
                  <strong>{{ s.name }}</strong>
                  <small>连续 {{ s.stagnantStreakMonths }} 个月正结转 · 区间月均消耗率 {{ formatBpsPercent(s.avgUsageRateBps) }}</small>
                </div>
                <strong class="ledger-amount">{{ ledgerMoney(s.endingCarryoverMinor) }}</strong>
              </div>
            </div>

            <p v-if="!review.carryover.topCategories.length" class="ledger-muted">截至 {{ review.carryover.asOfMonth }} 没有正结转余额分类。</p>
            <div v-else class="table-scroll">
              <table class="review-table">
                <thead>
                  <tr><th>期末结转排行</th><th>期末结转余额</th><th>区间净扣减</th></tr>
                </thead>
                <tbody>
                  <tr v-for="c in review.carryover.topCategories" :key="c.categoryId">
                    <td><strong>{{ c.name }}</strong></td>
                    <td>{{ ledgerMoney(c.endingCarryoverMinor) }}</td>
                    <td>{{ ledgerMoney(c.netUsedMinor) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </div>
      </template>
    </div>
  </LedgerShell>
</template>

<style scoped>
.review-toolbar { display: flex; align-items: flex-end; justify-content: space-between; gap: 0.75rem; flex-wrap: wrap; }
.review-toolbar-left { display: flex; align-items: flex-end; gap: 0.75rem; flex-wrap: wrap; }
.review-picker { width: min(11rem, 100%); }
.review-seg {
  display: inline-flex;
  padding: 3px;
  border-radius: 9px;
  background: var(--paper-deep, #e8eef1);
  border: 1px solid var(--line);
}
.review-seg button {
  padding: 0.4rem 0.9rem;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--ink-soft);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.review-seg button.active {
  background: var(--paper-raised);
  color: var(--accent-deep);
  box-shadow: 0 1px 2px rgba(29, 42, 48, 0.08);
}
.review-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  margin: 0;
  border: 1px solid var(--line-strong);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
  overflow: hidden;
}
.review-kpi-grid div { padding: 0.95rem 1.05rem; min-width: 0; }
.review-kpi-grid div + div { border-left: 1px solid var(--line); }
.review-kpi-grid dt { font-size: 0.8rem; color: var(--ink-soft); }
.review-kpi-grid dd { margin: 0.2rem 0 0; font-size: 1.3rem; font-weight: 650; font-variant-numeric: tabular-nums; }
.review-card {
  background: var(--paper-raised);
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  padding: 1.05rem 1.15rem;
  display: grid;
  gap: 0.85rem;
}
.review-legend { display: flex; gap: 0.85rem; flex-wrap: wrap; font-size: 0.8rem; color: var(--ink-soft); }
.review-legend span::before {
  content: "";
  display: inline-block;
  width: 10px;
  height: 10px;
  border-radius: 2px;
  margin-right: 0.35rem;
  vertical-align: -1px;
}
.lg-base::before { background: #a8cdd9; }
.lg-actual::before { background: var(--accent-deep); }
.lg-over::before { background: var(--danger); }
.lg-future::before { background: transparent; border: 1.5px dashed #8bb5c4; }
.trend-chart {
  display: grid;
  grid-template-columns: repeat(12, minmax(0, 1fr));
  gap: 0.35rem;
  align-items: end;
  height: 180px;
  padding-top: 8px;
  border-bottom: 1px solid var(--line-strong);
}
.trend-col { height: 100%; }
.trend-btn {
  width: 100%;
  height: 100%;
  display: grid;
  grid-template-rows: 1fr auto;
  gap: 0.3rem;
  padding: 0;
  border: none;
  background: transparent;
  cursor: pointer;
}
.trend-btn:disabled { cursor: default; }
.trend-bars { display: flex; align-items: flex-end; justify-content: center; gap: 3px; height: 100%; }
.trend-bar { width: 11px; border-radius: 3px 3px 0 0; }
.bar-base { background: #a8cdd9; }
.bar-actual { background: var(--accent-deep); }
.bar-over { background: var(--danger); }
.bar-future { background: #edf5f8; border: 1.5px dashed #8bb5c4; }
.trend-label { font-size: 0.75rem; color: var(--ink-soft); text-align: center; }
.table-scroll { overflow-x: auto; }
.review-table { width: 100%; border-collapse: collapse; font-size: 0.86rem; }
.review-table th, .review-table td {
  padding: 0.58rem 0.55rem;
  border-bottom: 1px solid var(--line);
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.review-table th:first-child, .review-table td:first-child { text-align: left; }
.review-table th { color: var(--ink-soft); font-size: 0.78rem; font-weight: 600; background: #fafcfd; }
.review-table tr:last-child td { border-bottom: none; }
.rev-badge { display: inline-block; padding: 0.12rem 0.48rem; border-radius: 999px; font-size: 0.74rem; font-weight: 600; }
.rev-badge-over { background: #f9ebe9; color: var(--danger); }
.rev-badge-ok { background: #e6f4ed; color: #2f7657; }
.rev-badge-warn { background: #f7f1e3; color: #8a6a37; }
.rev-badge-none { background: var(--paper-deep, #e8eef1); color: var(--ink-soft); }
.review-two-col { display: grid; grid-template-columns: 1fr 1fr; gap: 1.1rem; }
.adj-pills { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 0.55rem; margin: 0; }
.adj-pill { padding: 0.6rem 0.7rem; border-radius: 9px; border: 1px solid var(--line); background: var(--paper); }
.adj-pill.highlight { border-color: #e3c291; background: #f7f1e3; }
.adj-pill dt { font-size: 0.75rem; color: var(--ink-soft); }
.adj-pill dd { margin: 0.15rem 0 0; font-size: 1.05rem; font-weight: 700; font-variant-numeric: tabular-nums; }
.adj-pill small { font-size: 0.74rem; color: var(--ink-soft); }
.spark-bars {
  display: grid;
  grid-template-columns: repeat(12, 1fr);
  gap: 4px;
  align-items: end;
  height: 72px;
  padding-top: 6px;
  border-bottom: 1px solid var(--line);
}
.spark-bar { background: #88b8c7; border-radius: 3px 3px 0 0; }
.spark-bar.future { background: transparent; border: 1px dashed var(--line-strong); }
.stagnant-list { display: grid; gap: 0.5rem; }
.stagnant-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  flex-wrap: wrap;
  padding: 0.65rem 0.85rem;
  border-radius: 9px;
  background: #f7f1e3;
  border: 1px solid #e6d3ad;
}
.stagnant-item small { display: block; color: #8a6a37; font-size: 0.8rem; }
@media (max-width: 820px) {
  .review-kpi-grid, .review-two-col, .adj-pills { grid-template-columns: 1fr 1fr; }
  .review-kpi-grid div + div { border-left: none; border-top: 1px solid var(--line); }
}
</style>
