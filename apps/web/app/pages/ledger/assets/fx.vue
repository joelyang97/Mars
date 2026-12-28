<script setup lang="ts">
import type { AssetCurrency } from '~/utils/ledger-assets'
import { assetCurrencies, formatFXSourceLabel } from '~/utils/ledger-assets'
import { ledgerError } from '~/utils/ledger'

definePageMeta({ middleware: 'auth' })
useHead({ title: '汇率管理 · Mars' })

const api = useLedgerAssets()
const { data, pending, error, refresh } = await useAsyncData('ledger:assets:fx', (_app, { signal }) => api.fxRates(undefined, signal))

const busy = ref(false)
const statusMsg = ref('')
const warnMsgs = ref<string[]>([])
const errMsg = ref('')

const overrideForm = reactive({
  currency: 'USD' as AssetCurrency,
  rateDate: '',
  rate: '',
})

watchEffect(() => {
  if (!overrideForm.rateDate && data.value?.book.today) {
    overrideForm.rateDate = data.value.book.today
  }
})

async function refreshAutoFX(): Promise<void> {
  busy.value = true
  statusMsg.value = ''
  warnMsgs.value = []
  errMsg.value = ''
  try {
    const res = await api.refreshFX()
    statusMsg.value = `已从${res.source}更新 ${res.updatedCount} 个币种（报价日 ${res.rateDate}）`
    if (res.rejected?.length) {
      errMsg.value = res.rejected.map(item => item.reason).join('；')
    }
    const nonRejectedWarnings = (res.warnings ?? []).filter(
      msg => !res.rejected?.some(item => item.reason === msg),
    )
    warnMsgs.value = nonRejectedWarnings
    await refresh()
  } catch (err: unknown) {
    errMsg.value = ledgerError(err, '刷新自动汇率失败，可改为手动录入。')
  } finally {
    busy.value = false
  }
}

async function saveOverride(): Promise<void> {
  if (!overrideForm.rate.trim()) {
    errMsg.value = '请输入大于零的手动汇率'
    return
  }
  busy.value = true
  statusMsg.value = ''
  warnMsgs.value = []
  errMsg.value = ''
  try {
    await api.setFXOverride({
      currency: overrideForm.currency,
      rateDate: overrideForm.rateDate,
      rate: overrideForm.rate.trim(),
    })
    statusMsg.value = `已保存 ${overrideForm.currency}（${overrideForm.rateDate}）手动汇率`
    overrideForm.rate = ''
    await refresh()
  } catch (err: unknown) {
    errMsg.value = ledgerError(err, '保存手动汇率失败')
  } finally {
    busy.value = false
  }
}

async function clearManual(currency: AssetCurrency, rateDate: string): Promise<void> {
  busy.value = true
  statusMsg.value = ''
  warnMsgs.value = []
  errMsg.value = ''
  try {
    await api.setFXOverride({ currency, rateDate, rate: '' })
    statusMsg.value = `已撤销 ${currency}（${rateDate}）手动修正，恢复自动报价`
    await refresh()
  } catch (err: unknown) {
    errMsg.value = ledgerError(err, '撤销手动修正失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AssetsShell title="汇率管理">
    <template #action>
      <button class="ledger-button ledger-button-primary" type="button" :disabled="busy" @click="refreshAutoFX">
        {{ busy ? '更新中…' : '刷新自动汇率' }}
      </button>
    </template>

    <div class="ledger-stack" :aria-busy="pending">
      <p v-if="statusMsg" class="ledger-income" role="status">{{ statusMsg }}</p>
      <p v-for="msg in warnMsgs" :key="msg" class="ledger-muted" role="status">{{ msg }}</p>
      <p v-if="errMsg" class="ledger-error" role="alert">{{ errMsg }}</p>
      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取汇率数据') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重试</button>
      </div>

      <template v-if="data">
        <section class="fx-card">
          <h2>当前估值汇率（每 1 单位外币折合人民币 · 最多沿用 7 个自然日）</h2>
          <div class="fx-grid">
            <div v-for="s in data.summaries" :key="s.currency" class="fx-tile">
              <div class="fx-tile-head">
                <strong>{{ assetCurrencies[s.currency] }} ({{ s.currency }})</strong>
                <span v-if="s.missing" class="ledger-expense">缺少报价</span>
                <span v-else-if="s.expired" class="ledger-expense">已过期（{{ s.staleDays }} 天）</span>
                <span v-else-if="s.staleDays > 0" class="ledger-muted">沿用 {{ s.staleDays }} 天</span>
                <span v-else class="ledger-income">当日有效</span>
              </div>
              <p class="ledger-amount fx-rate-val">{{ s.effectiveRate || '—' }}</p>
              <small class="ledger-muted">
                <template v-if="!s.missing">
                  日期 {{ s.rateDate }} · 来源 {{ formatFXSourceLabel(s.source) }}
                </template>
                <template v-else>暂未计入总净资产</template>
              </small>
            </div>
          </div>
        </section>

        <section class="fx-card">
          <h2>手动录入或修正汇率（同日优先使用手动值，不覆盖原始自动报价）</h2>
          <form class="ledger-form-grid" @submit.prevent="saveOverride">
            <label class="ledger-field">
              币种
              <select v-model="overrideForm.currency">
                <option value="USD">美元 (USD)</option>
                <option value="EUR">欧元 (EUR)</option>
                <option value="JPY">日元 (JPY)</option>
                <option value="HKD">港币 (HKD)</option>
              </select>
            </label>
            <label class="ledger-field">
              汇率日期
              <input v-model="overrideForm.rateDate" type="date" :max="data.book.today" required>
            </label>
            <label class="ledger-field ledger-span">
              每 1 单位外币折合人民币（如美元 7.20、日元 0.048）
              <input v-model="overrideForm.rate" type="text" inputmode="decimal" required placeholder="7.20">
            </label>
            <div class="ledger-actions ledger-span">
              <button class="ledger-button ledger-button-primary" type="submit" :disabled="busy">保存手动汇率</button>
            </div>
          </form>
        </section>

        <section class="fx-card">
          <h2>历史汇率记录（{{ data.history.length }}）</h2>
          <p v-if="!data.history.length" class="ledger-muted">暂无历史汇率记录。</p>
          <ul v-else class="ledger-list">
            <li v-for="h in data.history" :key="h.id" class="ledger-row">
              <div>
                <strong>{{ h.rateDate }} · {{ h.currency }}</strong>
                <small class="ledger-muted" style="display: block;">
                  生效 {{ h.effectiveRate }}（{{ formatFXSourceLabel(h.source, true) }}）
                  <template v-if="h.autoRate"> · 自动 {{ h.autoRate }}</template>
                  <template v-if="h.manualRate"> · 手动 {{ h.manualRate }}</template>
                </small>
              </div>
              <button v-if="h.manualRate" class="ledger-button" type="button" :disabled="busy" @click="clearManual(h.currency, h.rateDate)">
                撤销手动修正
              </button>
            </li>
          </ul>
        </section>
      </template>
    </div>
  </AssetsShell>
</template>

<style scoped>
.fx-card {
  display: grid;
  gap: 0.85rem;
  padding: 1rem 1.15rem;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.fx-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr));
  gap: 0.75rem;
}

.fx-tile {
  padding: 0.85rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
}

.fx-tile-head {
  display: flex;
  justify-content: space-between;
  gap: 0.5rem;
  font-size: 0.88rem;
}

.fx-rate-val {
  margin: 0.35rem 0 0.15rem;
  font-size: 1.45rem;
}
</style>
