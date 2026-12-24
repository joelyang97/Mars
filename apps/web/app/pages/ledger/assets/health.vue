<script setup lang="ts">
import type { HealthMetric } from '~/utils/ledger-assets'
import { formatAssetMoney } from '~/utils/ledger-assets'
import { ledgerError } from '~/utils/ledger'

definePageMeta({ middleware: 'auth' })
useHead({ title: '财务健康 · Mars' })

const api = useLedgerAssets()
const { hidden } = useAssetPrivacy()

const selectedDate = ref('')
const showAllNine = ref(false)
const expandedKey = ref('')

const { data, pending, error, refresh } = await useAsyncData(
  'ledger:assets:health',
  async (_app, { signal }) => {
    const res = await api.health(selectedDate.value || undefined, signal)
    if (!selectedDate.value && res.asOfDate) {
      selectedDate.value = res.asOfDate
    }
    return res
  },
  { watch: [selectedDate] },
)

const coreMetrics = computed(() => (data.value?.metrics ?? []).filter(m => m.core))
const detailMetrics = computed(() => (data.value?.metrics ?? []).filter(m => !m.core))
const visibleMetrics = computed(() => showAllNine.value ? (data.value?.metrics ?? []) : coreMetrics.value)

function displayMetricValue(m: HealthMetric): string {
  if (hidden.value && m.status !== 'unavailable') return '••••'
  return m.displayValue
}

function statusText(status: HealthMetric['status']): string {
  if (status === 'healthy') return '健康'
  if (status === 'watch') return '关注'
  if (status === 'warning') return '偏紧'
  return '暂不可用'
}
</script>

<template>
  <AssetsShell title="财务健康">
    <template #action>
      <button class="ledger-button" type="button" @click="showAllNine = !showAllNine">
        {{ showAllNine ? '仅看首屏 4 项' : '查看全部 9 项' }}
      </button>
    </template>

    <div class="ledger-stack" :aria-busy="pending">
      <div class="health-bar">
        <label class="ledger-field" style="max-width: 14rem;">
          评估日期
          <input v-model="selectedDate" type="date" :max="data?.book.today">
        </label>
        <p v-if="data" class="ledger-muted" style="margin: 0;">
          近三个完整月窗口：{{ data.windowStart }} 至 {{ data.windowEnd }}
          <template v-if="data.prepaymentMinor > 0">
            · 期间一次性提前还款 {{ formatAssetMoney(data.prepaymentMinor, 'CNY', hidden) }}（已从常规月供收入比中单列）
          </template>
        </p>
      </div>

      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取财务健康分析') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重试</button>
      </div>

      <template v-if="data">
        <p v-for="(w, idx) in data.warnings" :key="idx" class="ledger-error" role="status">{{ w }}</p>

        <div class="health-grid">
          <article
            v-for="m in visibleMetrics"
            :key="m.key"
            class="health-card"
            :class="`health-status-${m.status}`"
          >
            <div class="health-card-head">
              <h3>{{ m.title }}</h3>
              <span class="health-badge">{{ statusText(m.status) }}</span>
            </div>
            <p class="health-value">{{ displayMetricValue(m) }}</p>
            <p v-if="m.unavailableReason" class="ledger-muted health-note">{{ m.unavailableReason }}</p>
            <p v-else class="ledger-muted health-note">{{ hidden ? '已开启金额隐私保护' : m.explanation }}</p>

            <button
              class="health-toggle"
              type="button"
              @click="expandedKey = expandedKey === m.key ? '' : m.key"
            >
              {{ expandedKey === m.key ? '收起公式与口径' : '查看公式与口径' }}
            </button>

            <div v-if="expandedKey === m.key" class="health-formula">
              <p><strong>计算公式：</strong>{{ m.formula }}</p>
              <p><strong>日期范围：</strong>{{ m.dateRange }}</p>
            </div>
          </article>
        </div>

        <section v-if="showAllNine && data.assetBreakdown.length" class="health-card">
          <h3>各类资产占比构成（{{ data.asOfDate }}）</h3>
          <ul class="ledger-list">
            <li v-for="item in data.assetBreakdown" :key="item.key" class="ledger-row">
              <div>
                <strong>{{ item.label }}</strong>
                <div class="health-share-track">
                  <div class="health-share-fill" :style="{ width: `${Math.min(100, item.sharePct)}%` }" />
                </div>
              </div>
              <div style="text-align: right;">
                <strong class="ledger-amount">{{ formatAssetMoney(item.amountMinor, 'CNY', hidden) }}</strong>
                <small class="ledger-muted" style="display: block;">{{ hidden ? '••%' : `${item.sharePct}%` }}</small>
              </div>
            </li>
          </ul>
        </section>

        <div v-if="!showAllNine && detailMetrics.length" class="health-more">
          <button class="ledger-button ledger-button-primary" type="button" @click="showAllNine = true">
            查看全部 9 项指标（含流动资产占比、储蓄率、净资产增长率、投资收益率、资产构成）
          </button>
        </div>
      </template>
    </div>
  </AssetsShell>
</template>

<style scoped>
.health-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  justify-content: space-between;
  gap: 0.75rem;
}

.health-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.9rem;
}

.health-card {
  display: grid;
  gap: 0.45rem;
  padding: 1rem 1.15rem;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.health-card-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 0.5rem;
}

.health-card-head h3 {
  margin: 0;
  font-size: 1rem;
}

.health-badge {
  padding: 0.12rem 0.5rem;
  border-radius: 999px;
  background: var(--paper-deep);
  font-size: 0.76rem;
  font-weight: 600;
}

.health-status-healthy .health-badge {
  background: #dcfce7;
  color: #166534;
}

.health-status-watch .health-badge {
  background: #fef3c7;
  color: #92400e;
}

.health-status-warning .health-badge {
  background: #fee2e2;
  color: #991b1b;
}

.health-value {
  margin: 0.15rem 0;
  font-size: clamp(1.35rem, 3.5vw, 1.9rem);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}

.health-note {
  margin: 0;
  font-size: 0.86rem;
}

.health-toggle {
  justify-self: start;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--accent-deep);
  font-size: 0.84rem;
  font-weight: 600;
  cursor: pointer;
  text-decoration: underline;
}

.health-formula {
  padding: 0.6rem 0.75rem;
  border-radius: 6px;
  background: var(--paper);
  font-size: 0.84rem;
}

.health-formula p {
  margin: 0.2rem 0;
}

.health-share-track {
  width: 140px;
  height: 6px;
  margin-top: 0.25rem;
  border-radius: 999px;
  background: var(--paper-deep);
  overflow: hidden;
}

.health-share-fill {
  height: 100%;
  background: var(--accent-deep);
}

.health-more {
  display: flex;
  justify-content: center;
  padding-top: 0.5rem;
}

@media (max-width: 640px) {
  .health-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
