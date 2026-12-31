<script setup lang="ts">
import type {
  AssetCurrency,
  LinkableTransaction,
  PhysicalAssetCategory,
  PhysicalAssetDetail,
} from '~/utils/ledger-assets'
import {
  assetCurrencies,
  buildLinkableTransactionQuery,
  formatAssetMoney,
  formatSignedAssetMoney,
  parseAssetMinor,
  physicalAssetCategories,
} from '~/utils/ledger-assets'
import { ledgerError } from '~/utils/ledger'

definePageMeta({ middleware: 'auth' })
useHead({ title: '实物资产 · Mars' })

const api = useLedgerAssets()
const ledgerApi = useLedger()
const { hidden } = useAssetPrivacy()

const { data, pending, error, refresh } = await useAsyncData('ledger:assets:physical', async (_app, { signal }) => {
  const [physical, debts, accounts] = await Promise.all([
    api.physicalAssets(undefined, signal),
    api.debts(undefined, signal),
    ledgerApi.accounts(signal),
  ])
  return {
    physical,
    loans: debts.loans,
    bankAccounts: accounts.accounts.filter(a => !a.archived && a.kind !== 'credit'),
  }
})

const physical = computed(() => data.value?.physical ?? null)
const loans = computed(() => data.value?.loans ?? [])
const bankAccounts = computed(() => data.value?.bankAccounts ?? [])

// --- Create Physical Asset ---
const showCreate = ref(false)
const createBusy = ref(false)
const createErr = ref('')
const form = reactive({
  name: '',
  category: 'property' as PhysicalAssetCategory,
  currency: 'CNY' as AssetCurrency,
  acquisitionMode: 'opening' as 'opening' | 'purchase',
  acquiredDate: '',
  ownershipPct: 100,
  valuationMode: 'manual' as 'manual' | 'depreciation',
  initialValue: '',
  downPayment: '',
  residualValue: '0',
  depreciationMonths: 60,
  linkedLoanId: '',
  purchaseAccountId: '',
  purchaseTxId: '',
  note: '',
})
const linkableTxs = ref<LinkableTransaction[]>([])
let linkSeq = 0

async function loadLinkableTxs(currency: AssetCurrency, date: string): Promise<void> {
  const seq = ++linkSeq
  const query = buildLinkableTransactionQuery({ kind: 'expense', currency, date })
  if (!query) {
    linkableTxs.value = []
    form.purchaseTxId = ''
    return
  }
  try {
    const res = await api.linkableTransactions(query)
    if (seq !== linkSeq) return
    linkableTxs.value = res.transactions
    if (form.purchaseTxId && !res.transactions.some(t => t.id === form.purchaseTxId)) {
      form.purchaseTxId = ''
    }
  } catch {
    if (seq !== linkSeq) return
    linkableTxs.value = []
    form.purchaseTxId = ''
  }
}

watch([() => form.acquiredDate, () => form.currency], ([date, currency]) => {
  if (!showCreate.value) return
  form.purchaseTxId = ''
  void loadLinkableTxs(currency, date)
})

async function openCreate(): Promise<void> {
  form.name = ''
  form.category = 'property'
  form.currency = 'CNY'
  form.acquisitionMode = 'opening'
  form.acquiredDate = physical.value?.book.today ?? ''
  form.ownershipPct = 100
  form.valuationMode = 'manual'
  form.initialValue = ''
  form.downPayment = ''
  form.residualValue = '0'
  form.depreciationMonths = 60
  form.linkedLoanId = ''
  form.purchaseAccountId = bankAccounts.value[0]?.id ?? ''
  form.purchaseTxId = ''
  form.note = ''
  createErr.value = ''
  showCreate.value = true
  await loadLinkableTxs(form.currency, form.acquiredDate)
}

async function submitCreate(): Promise<void> {
  const initVal = parseAssetMinor(form.initialValue, form.currency)
  const resVal = parseAssetMinor(form.residualValue || '0', form.currency)
  const downPay = form.acquisitionMode === 'purchase' && form.downPayment.trim()
    ? parseAssetMinor(form.downPayment, form.currency)
    : undefined
  if (initVal === null || initVal < 0 || resVal === null || resVal < 0 || downPay === null) {
    createErr.value = '请输入有效的估值、残值与自付金额'
    return
  }
  const linkedTx = linkableTxs.value.find(t => t.id === form.purchaseTxId)
  createBusy.value = true
  createErr.value = ''
  try {
    await api.createPhysicalAsset({
      name: form.name.trim(),
      category: form.category,
      currency: form.currency,
      acquisitionMode: form.acquisitionMode,
      acquiredDate: form.acquiredDate,
      ownershipRatioBps: Math.round(Number(form.ownershipPct) * 100),
      valuationMode: form.valuationMode,
      initialValueMinor: initVal,
      downPaymentMinor: downPay,
      residualValueMinor: form.valuationMode === 'depreciation' ? resVal : 0,
      depreciationMonths: form.valuationMode === 'depreciation' ? Number(form.depreciationMonths) : 0,
      linkedLoanId: form.linkedLoanId || null,
      purchaseAccountId: form.acquisitionMode === 'purchase' ? (linkedTx ? linkedTx.accountId : form.purchaseAccountId) : '',
      purchaseTxId: form.acquisitionMode === 'purchase' ? linkedTx?.id : undefined,
      purchaseTxVersion: form.acquisitionMode === 'purchase' ? linkedTx?.version : undefined,
      note: form.note.trim(),
    })
    showCreate.value = false
    await refresh()
  } catch (err: unknown) {
    createErr.value = ledgerError(err, '创建实物资产失败')
  } finally {
    createBusy.value = false
  }
}

// --- Detail, Revaluation & Disposal ---
const activeDetail = ref<PhysicalAssetDetail | null>(null)
const detailBusy = ref(false)
const detailErr = ref('')

const revalForm = reactive({ date: '', value: '', note: '' })
const disposeForm = reactive({
  kind: 'sold' as 'sold' | 'scrapped' | 'gifted' | 'lost',
  date: '',
  proceeds: '0',
  fee: '0',
  accountId: '',
  note: '',
})

async function openDetail(id: string): Promise<void> {
  detailErr.value = ''
  detailBusy.value = true
  try {
    activeDetail.value = await api.physicalDetail(id)
    const today = activeDetail.value.book.today
    revalForm.date = today
    revalForm.value = ''
    revalForm.note = ''

    disposeForm.kind = 'sold'
    disposeForm.date = today
    disposeForm.proceeds = ''
    disposeForm.fee = '0'
    disposeForm.accountId = bankAccounts.value[0]?.id ?? ''
    disposeForm.note = ''
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '读取实物资产详情失败')
  } finally {
    detailBusy.value = false
  }
}

async function submitReval(): Promise<void> {
  if (!activeDetail.value) return
  const val = parseAssetMinor(revalForm.value, activeDetail.value.asset.currency)
  if (val === null || val < 0) {
    detailErr.value = '请输入有效的最新估值'
    return
  }
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeDetail.value = await api.addPhysicalValuation(activeDetail.value.asset.id, {
      valuationDate: revalForm.date,
      valueMinor: val,
      note: revalForm.note.trim(),
    })
    revalForm.value = ''
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '更新估值失败')
  } finally {
    detailBusy.value = false
  }
}

async function submitDispose(): Promise<void> {
  if (!activeDetail.value) return
  const ccy = activeDetail.value.asset.currency
  const proceeds = parseAssetMinor(disposeForm.proceeds || '0', ccy) ?? 0
  const fee = parseAssetMinor(disposeForm.fee || '0', ccy) ?? 0
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeDetail.value = await api.disposePhysicalAsset(activeDetail.value.asset.id, {
      kind: disposeForm.kind,
      date: disposeForm.date,
      proceedsMinor: proceeds,
      feeMinor: fee,
      accountId: proceeds > 0 ? disposeForm.accountId : '',
      note: disposeForm.note.trim(),
    })
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '处置实物资产失败')
  } finally {
    detailBusy.value = false
  }
}

async function undoDispose(): Promise<void> {
  if (!activeDetail.value) return
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeDetail.value = await api.undoPhysicalDisposal(activeDetail.value.asset.id)
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '撤销处置失败')
  } finally {
    detailBusy.value = false
  }
}
</script>

<template>
  <AssetsShell title="实物资产">
    <template #action>
      <button class="ledger-button ledger-button-primary" type="button" @click="openCreate">＋ 新增实物资产</button>
    </template>

    <div class="ledger-stack" :aria-busy="pending">
      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取实物资产') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重试</button>
      </div>

      <template v-if="physical">
        <dl class="ledger-summary ledger-summary-two">
          <div>
            <dt>当前持有实物总估值（按本人份额折合人民币）</dt>
            <dd>{{ formatAssetMoney(physical.totalOwnedCnyMinor, 'CNY', hidden) }}</dd>
          </div>
          <div>
            <dt>持有中 / 已处置</dt>
            <dd>{{ physical.activeAssets.length }} 项 / {{ physical.disposedAssets.length }} 项</dd>
          </div>
        </dl>

        <section class="phys-card">
          <h2>当前持有（{{ physical.activeAssets.length }}）</h2>
          <p v-if="!physical.activeAssets.length" class="ledger-muted">暂无实物资产。可添加住房、车辆、电子设备等，每项可独立选择「手动估值」或「自动折旧」。</p>
          <ul v-else class="ledger-list">
            <li v-for="pa in physical.activeAssets" :key="pa.id" class="ledger-row">
              <div>
                <strong>{{ pa.name }}</strong>
                <small class="ledger-muted" style="display: block;">
                  {{ physicalAssetCategories[pa.category] }}
                  · {{ pa.valuationSource === 'depreciation' ? '折旧估算' : '手动估值' }}（{{ pa.valuationDate }}）
                  <template v-if="pa.ownershipRatioBps < 10000"> · 持有 {{ (pa.ownershipRatioBps / 100).toFixed(0) }}%</template>
                  <template v-if="pa.linkedLoanName">
                    · 关联 {{ pa.linkedLoanName }}（卡片净值 {{ formatAssetMoney(pa.netEquityMinor, pa.currency, hidden) }}，资产负债表不重复抵扣）
                  </template>
                </small>
              </div>
              <div class="phys-row-end">
                <strong class="ledger-amount">{{ formatAssetMoney(pa.ownedValueMinor, pa.currency, hidden) }}</strong>
                <button class="ledger-button" type="button" @click="openDetail(pa.id)">估值 / 处置</button>
              </div>
            </li>
          </ul>
        </section>

        <section v-if="physical.disposedAssets.length" class="phys-card">
          <h2>已处置历史（{{ physical.disposedAssets.length }}）</h2>
          <ul class="ledger-list">
            <li v-for="pa in physical.disposedAssets" :key="pa.id" class="ledger-row">
              <div>
                <strong>{{ pa.name }}</strong>
                <small class="ledger-muted" style="display: block;">
                  处置日 {{ pa.disposalDate }} · 收款 {{ formatAssetMoney(pa.disposalProceedsMinor ?? 0, pa.currency, hidden) }}
                  · 处置损益 {{ formatSignedAssetMoney(pa.disposalGainLossMinor ?? 0, pa.currency, hidden) }}
                </small>
              </div>
              <button class="ledger-button" type="button" @click="openDetail(pa.id)">查看 / 撤销</button>
            </li>
          </ul>
        </section>
      </template>
    </div>

    <!-- Create Dialog -->
    <LedgerDialog v-if="showCreate" title="新增实物资产" :busy="createBusy" @close="showCreate = false">
      <form class="ledger-form-grid" @submit.prevent="submitCreate">
        <label class="ledger-field">
          资产名称
          <input v-model="form.name" type="text" required placeholder="例如：自住房、家用汽车">
        </label>
        <label class="ledger-field">
          分类
          <select v-model="form.category">
            <option v-for="(label, k) in physicalAssetCategories" :key="k" :value="k">{{ label }}</option>
          </select>
        </label>
        <label class="ledger-field">
          取得方式
          <select v-model="form.acquisitionMode">
            <option value="opening">补录已有资产（范围调整，不扣银行卡）</option>
            <option value="purchase">本次购入（可选扣款账户）</option>
          </select>
        </label>
        <label class="ledger-field">
          归属/购入日期
          <input v-model="form.acquiredDate" type="date" required>
        </label>
        <label class="ledger-field">
          初始估值
          <input v-model="form.initialValue" type="text" inputmode="decimal" required>
        </label>
        <label class="ledger-field">
          本人持有比例 (%)
          <input v-model.number="form.ownershipPct" type="number" min="1" max="100" required>
        </label>
        <label class="ledger-field">
          估值方式
          <select v-model="form.valuationMode">
            <option value="manual">手动估值</option>
            <option value="depreciation">自动直线折旧</option>
          </select>
        </label>
        <label class="ledger-field">
          关联贷款（仅用于卡片净值展示）
          <select v-model="form.linkedLoanId">
            <option value="">不关联</option>
            <option v-for="l in loans" :key="l.id" :value="l.id">{{ l.name }}</option>
          </select>
        </label>
        <template v-if="form.valuationMode === 'depreciation'">
          <label class="ledger-field">
            预计残值
            <input v-model="form.residualValue" type="text" inputmode="decimal" required>
          </label>
          <label class="ledger-field">
            折旧总月数
            <input v-model.number="form.depreciationMonths" type="number" min="1" max="600" required>
          </label>
        </template>
        <template v-if="form.acquisitionMode === 'purchase'">
          <label class="ledger-field">
            实际自付金额（首付，留空按本人份额全额）
            <input v-model="form.downPayment" type="text" inputmode="decimal" placeholder="例如贷款买车只填首付">
          </label>
          <label class="ledger-field">
            付款账户（可选）
            <select v-model="form.purchaseAccountId">
              <option value="">不关联付款账户</option>
              <option v-for="b in bankAccounts" :key="b.id" :value="b.id">{{ b.name }}</option>
            </select>
          </label>
          <label class="ledger-field ledger-span">
            关联已有银行扣款流水（可选，避免重复扣款）
            <select v-model="form.purchaseTxId">
              <option value="">不关联已有流水（按上方账户新建）</option>
              <option v-for="tx in linkableTxs" :key="tx.id" :value="tx.id">
                {{ tx.date }} · {{ tx.accountName }} · {{ formatAssetMoney(tx.amountMinor, tx.currency, hidden) }} {{ tx.note ? `(${tx.note})` : '' }}
              </option>
            </select>
          </label>
        </template>
        <p v-if="createErr" class="ledger-error ledger-span" role="alert">{{ createErr }}</p>
        <div class="ledger-actions ledger-span">
          <button class="ledger-button" type="button" @click="showCreate = false">取消</button>
          <button class="ledger-button ledger-button-primary" type="submit" :disabled="createBusy">保存实物资产</button>
        </div>
      </form>
    </LedgerDialog>

    <!-- Detail Dialog -->
    <LedgerDialog v-if="activeDetail" :title="activeDetail.asset.name" :busy="detailBusy" @close="activeDetail = null">
      <div class="ledger-stack">
        <p class="ledger-muted">
          当前本人份额估值：<strong class="ledger-amount">{{ formatAssetMoney(activeDetail.asset.ownedValueMinor, activeDetail.asset.currency, hidden) }}</strong>
          · 方式：{{ activeDetail.asset.valuationSource === 'depreciation' ? '自动折旧' : '手动估值' }}
        </p>
        <p v-if="detailErr" class="ledger-error" role="alert">{{ detailErr }}</p>

        <template v-if="!activeDetail.asset.disposalKind">
          <form class="ledger-form-grid phys-subbox" @submit.prevent="submitReval">
            <strong class="ledger-span">更新估值 / 校正折旧基准</strong>
            <label class="ledger-field">
              估值日期
              <input v-model="revalForm.date" type="date" required>
            </label>
            <label class="ledger-field">
              最新完整估值
              <input v-model="revalForm.value" type="text" inputmode="decimal" required>
            </label>
            <label class="ledger-field ledger-span">
              说明
              <input v-model="revalForm.note" type="text" placeholder="例如：二手市场参考价">
            </label>
            <div class="ledger-actions ledger-span">
              <button class="ledger-button ledger-button-primary" type="submit" :disabled="detailBusy">保存估值</button>
            </div>
          </form>

          <form class="ledger-form-grid phys-subbox" @submit.prevent="submitDispose">
            <strong class="ledger-span">结束持有 / 处置资产（确认后停止后续折旧，关联贷款保持独立）</strong>
            <label class="ledger-field">
              处置方式
              <select v-model="disposeForm.kind">
                <option value="sold">出售</option>
                <option value="scrapped">报废</option>
                <option value="gifted">赠与</option>
                <option value="lost">丢失</option>
              </select>
            </label>
            <label class="ledger-field">
              处置日期
              <input v-model="disposeForm.date" type="date" required>
            </label>
            <label class="ledger-field">
              实际收款（无收款填 0）
              <input v-model="disposeForm.proceeds" type="text" inputmode="decimal">
            </label>
            <label class="ledger-field">
              直接费用
              <input v-model="disposeForm.fee" type="text" inputmode="decimal">
            </label>
            <label class="ledger-field ledger-span">
              收款账户（有收款时可选）
              <select v-model="disposeForm.accountId">
                <option value="">不生成银行入账</option>
                <option v-for="b in bankAccounts" :key="b.id" :value="b.id">{{ b.name }}</option>
              </select>
            </label>
            <div class="ledger-actions ledger-span">
              <button class="ledger-button ledger-button-danger" type="submit" :disabled="detailBusy">确认处置</button>
            </div>
          </form>
        </template>
        <div v-else class="phys-subbox">
          <p>该资产已于 <strong>{{ activeDetail.asset.disposalDate }}</strong> 处置（{{ activeDetail.asset.disposalKind }}）。</p>
          <button class="ledger-button" type="button" :disabled="detailBusy" @click="undoDispose">撤销处置并恢复持有</button>
        </div>

        <div v-if="activeDetail.valuations.length">
          <h3>历史估值记录</h3>
          <ul class="ledger-list">
            <li v-for="v in activeDetail.valuations" :key="v.id" class="ledger-row">
              <span>{{ v.valuationDate }} <small class="ledger-muted">{{ v.note }}</small></span>
              <strong class="ledger-amount">{{ formatAssetMoney(v.valueMinor, activeDetail.asset.currency, hidden) }}</strong>
            </li>
          </ul>
        </div>
      </div>
    </LedgerDialog>
  </AssetsShell>
</template>

<style scoped>
.phys-card {
  display: grid;
  gap: 0.75rem;
  padding: 1rem 1.15rem;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.phys-row-end {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 0.55rem;
}

.phys-subbox {
  padding: 0.85rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
}
</style>
