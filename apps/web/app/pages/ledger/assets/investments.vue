<script setup lang="ts">
import type {
  AssetCurrency,
  InvestmentAccountDetail,
  InvestmentAssetClass,
  LinkableTransaction,
} from '~/utils/ledger-assets'
import {
  assetCurrencies,
  buildLinkableTransactionQuery,
  formatAssetMoney,
  formatSignedAssetMoney,
  investmentAssetClasses,
  parseAssetMinor,
} from '~/utils/ledger-assets'
import { ledgerError } from '~/utils/ledger'

definePageMeta({ middleware: 'auth' })
useHead({ title: '投资资产 · Mars' })

const api = useLedgerAssets()
const ledgerApi = useLedger()
const { hidden } = useAssetPrivacy()

const { data, pending, error, refresh } = await useAsyncData('ledger:assets:investments', async (_app, { signal }) => {
  const [inv, accounts] = await Promise.all([
    api.investments(undefined, signal),
    ledgerApi.accounts(signal),
  ])
  return { inv, bankAccounts: accounts.accounts.filter(a => !a.archived && a.kind !== 'credit') }
})

const inv = computed(() => data.value?.inv ?? null)
const bankAccounts = computed(() => data.value?.bankAccounts ?? [])

const refreshMsg = ref('')
const refreshBusy = ref(false)
async function refreshQuotes(): Promise<void> {
  refreshBusy.value = true
  refreshMsg.value = ''
  try {
    const res = await api.refreshInvestmentQuotes()
    refreshMsg.value = res.message
  } catch (err: unknown) {
    refreshMsg.value = ledgerError(err, '刷新行情失败')
  } finally {
    refreshBusy.value = false
  }
}

// --- Create Investment Account ---
const showCreateDialog = ref(false)
const createBusy = ref(false)
const createErr = ref('')
const accForm = reactive({
  name: '',
  institution: '',
  mode: 'detailed' as 'simple' | 'detailed',
  currency: 'CNY' as AssetCurrency,
  openingDate: '',
  openingCash: '0',
  liquidWithin30d: false,
})

function openCreateAccount(): void {
  accForm.name = ''
  accForm.institution = ''
  accForm.mode = 'detailed'
  accForm.currency = 'CNY'
  accForm.openingDate = inv.value?.book.today ?? ''
  accForm.openingCash = '0'
  accForm.liquidWithin30d = false
  createErr.value = ''
  showCreateDialog.value = true
}

async function submitAccount(): Promise<void> {
  const cash = parseAssetMinor(accForm.openingCash, accForm.currency)
  if (cash === null || cash < 0) {
    createErr.value = '请输入有效的期初现金'
    return
  }
  createBusy.value = true
  createErr.value = ''
  try {
    await api.createInvestmentAccount({
      name: accForm.name.trim(),
      institution: accForm.institution.trim(),
      mode: accForm.mode,
      currency: accForm.currency,
      openingDate: accForm.openingDate,
      openingCashMinor: accForm.mode === 'detailed' ? cash : 0,
      liquidWithin30d: accForm.liquidWithin30d,
    })
    showCreateDialog.value = false
    await refresh()
  } catch (err: unknown) {
    createErr.value = ledgerError(err, '创建投资账户失败')
  } finally {
    createBusy.value = false
  }
}

// --- Account Detail ---
const activeDetail = ref<InvestmentAccountDetail | null>(null)
const detailBusy = ref(false)
const detailErr = ref('')

const valForm = reactive({ date: '', value: '', includedTransferIds: [] as string[], note: '' })
const trForm = reactive({ direction: 'in' as 'in' | 'out', date: '', amount: '', bankAccountId: '', transactionId: '', note: '' })
const linkableTxs = ref<LinkableTransaction[]>([])
let linkSeq = 0

async function loadLinkableTxs(currency: AssetCurrency, date: string): Promise<void> {
  const seq = ++linkSeq
  const query = buildLinkableTransactionQuery({ currency, date })
  if (!query) {
    linkableTxs.value = []
    trForm.transactionId = ''
    return
  }
  try {
    const res = await api.linkableTransactions(query)
    if (seq !== linkSeq) return
    linkableTxs.value = res.transactions
    if (trForm.transactionId && !res.transactions.some(t => t.id === trForm.transactionId)) {
      trForm.transactionId = ''
    }
  } catch {
    if (seq !== linkSeq) return
    linkableTxs.value = []
    trForm.transactionId = ''
  }
}

watch(() => trForm.date, (date) => {
  if (!activeDetail.value) return
  trForm.transactionId = ''
  void loadLinkableTxs(activeDetail.value.account.currency, date)
})

watch(() => trForm.direction, () => {
  trForm.transactionId = ''
})
const holdForm = reactive({
  assetClass: 'mutual_fund' as InvestmentAssetClass,
  symbol: '',
  name: '',
  market: '',
  shareClass: '',
  currency: 'CNY' as AssetCurrency,
  unit: '份',
})
const tradeForm = reactive({
  holdingId: '',
  kind: 'buy' as 'buy' | 'sell' | 'dividend' | 'split',
  date: '',
  quantity: '',
  price: '',
  amount: '',
  fee: '0',
  note: '',
})
const quoteForm = reactive({ holdingId: '', date: '', price: '' })

async function openDetail(id: string): Promise<void> {
  detailErr.value = ''
  detailBusy.value = true
  try {
    activeDetail.value = await api.investmentDetail(id)
    const today = activeDetail.value.book.today
    valForm.date = today
    valForm.value = ''
    valForm.includedTransferIds = []
    valForm.note = ''

    trForm.direction = 'in'
    trForm.date = today
    trForm.amount = ''
    trForm.bankAccountId = bankAccounts.value[0]?.id ?? ''
    trForm.transactionId = ''
    trForm.note = ''
    await loadLinkableTxs(activeDetail.value.account.currency, trForm.date)

    holdForm.currency = activeDetail.value.account.currency
    holdForm.name = ''
    holdForm.symbol = ''
    holdForm.market = ''
    holdForm.shareClass = ''

    tradeForm.holdingId = activeDetail.value.holdings[0]?.id ?? ''
    tradeForm.date = today
    tradeForm.quantity = ''
    tradeForm.price = ''
    tradeForm.amount = ''
    tradeForm.fee = '0'
    tradeForm.note = ''

    quoteForm.holdingId = activeDetail.value.holdings[0]?.id ?? ''
    quoteForm.date = today
    quoteForm.price = ''
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '读取投资账户详情失败')
  } finally {
    detailBusy.value = false
  }
}

const sameDayTransfers = computed(() => {
  if (!activeDetail.value) return []
  return activeDetail.value.transfers.filter(t => t.date === valForm.date)
})

async function submitValuation(): Promise<void> {
  if (!activeDetail.value) return
  const minor = parseAssetMinor(valForm.value, activeDetail.value.account.currency)
  if (minor === null || minor < 0) {
    detailErr.value = '请输入有效的当前总市值'
    return
  }
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeDetail.value = await api.addInvestmentValuation(activeDetail.value.account.id, {
      valuationDate: valForm.date,
      valueMinor: minor,
      includedTransferIds: valForm.includedTransferIds,
      note: valForm.note.trim(),
    })
    valForm.value = ''
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '更新市值失败')
  } finally {
    detailBusy.value = false
  }
}

async function submitTransfer(): Promise<void> {
  if (!activeDetail.value) return
  const minor = parseAssetMinor(trForm.amount, activeDetail.value.account.currency)
  if (minor === null || minor <= 0) {
    detailErr.value = '请输入大于零的转账金额'
    return
  }
  detailBusy.value = true
  detailErr.value = ''
  const linkedTx = linkableTxs.value.find(t => t.id === trForm.transactionId)
  try {
    activeDetail.value = await api.addInvestmentTransfer(activeDetail.value.account.id, {
      direction: trForm.direction,
      date: trForm.date,
      amountMinor: minor,
      bankAccountId: linkedTx ? linkedTx.accountId : trForm.bankAccountId,
      transactionId: linkedTx?.id,
      transactionVersion: linkedTx?.version,
      note: trForm.note.trim(),
    })
    trForm.amount = ''
    trForm.transactionId = ''
    linkableTxs.value = []
    try {
      await loadLinkableTxs(activeDetail.value.account.currency, trForm.date)
      await refresh()
    } catch {
      detailErr.value = '投资转账已保存。重新打开详情可刷新可关联流水。'
    }
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '记录投资转账失败')
  } finally {
    detailBusy.value = false
  }
}

async function submitHolding(): Promise<void> {
  if (!activeDetail.value) return
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeDetail.value = await api.addInvestmentHolding(activeDetail.value.account.id, {
      assetClass: holdForm.assetClass,
      symbol: holdForm.symbol.trim(),
      name: holdForm.name.trim(),
      market: holdForm.market.trim(),
      shareClass: holdForm.shareClass.trim(),
      currency: holdForm.currency,
      unit: holdForm.unit.trim() || '份',
    })
    holdForm.name = ''
    holdForm.symbol = ''
    if (!tradeForm.holdingId && activeDetail.value.holdings[0]) {
      tradeForm.holdingId = activeDetail.value.holdings[0].id
      quoteForm.holdingId = activeDetail.value.holdings[0].id
    }
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '添加标的失败')
  } finally {
    detailBusy.value = false
  }
}

async function submitTrade(): Promise<void> {
  if (!activeDetail.value || !tradeForm.holdingId) return
  const holding = activeDetail.value.holdings.find(h => h.id === tradeForm.holdingId)
  const ccy = holding?.currency ?? activeDetail.value.account.currency
  const amt = tradeForm.kind === 'split' ? 0 : (parseAssetMinor(tradeForm.amount, ccy) ?? -1)
  const fee = parseAssetMinor(tradeForm.fee || '0', ccy) ?? 0
  if (amt < 0 || fee < 0) {
    detailErr.value = '请输入有效的交易金额和费用'
    return
  }
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeDetail.value = await api.addInvestmentTrade(tradeForm.holdingId, {
      kind: tradeForm.kind,
      date: tradeForm.date,
      quantity: tradeForm.quantity.trim() || '0',
      price: tradeForm.price.trim() || '0',
      amountMinor: amt,
      feeMinor: fee,
      note: tradeForm.note.trim(),
    })
    tradeForm.quantity = ''
    tradeForm.amount = ''
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '记录交易失败')
  } finally {
    detailBusy.value = false
  }
}

async function submitQuote(): Promise<void> {
  if (!quoteForm.holdingId) return
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeDetail.value = await api.setInvestmentQuote(quoteForm.holdingId, {
      quoteDate: quoteForm.date,
      price: quoteForm.price.trim(),
    })
    quoteForm.price = ''
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '更新报价失败')
  } finally {
    detailBusy.value = false
  }
}

function quoteStatusLabel(status: string, date: string, staleDays: number): string {
  if (status === 'missing') return '待补价'
  if (status === 'pending') return `净值待披露 · 截至 ${date}`
  if (status === 'stale') return `报价过期（沿用 ${date}，${staleDays} 天前）`
  return `报价日 ${date}`
}
</script>

<template>
  <AssetsShell title="投资">
    <template #action>
      <button class="ledger-button" type="button" :disabled="refreshBusy" @click="refreshQuotes">刷新行情</button>
      <button class="ledger-button ledger-button-primary" type="button" @click="openCreateAccount">＋ 新建投资账户</button>
    </template>

    <div class="ledger-stack" :aria-busy="pending">
      <p v-if="refreshMsg" class="ledger-muted" role="status">{{ refreshMsg }}</p>
      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取投资账户') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重试</button>
      </div>

      <template v-if="inv">
        <dl class="ledger-summary ledger-summary-two">
          <div>
            <dt>投资总市值（折合人民币）</dt>
            <dd>{{ formatAssetMoney(inv.totalMarketCnyMinor, 'CNY', hidden) }}</dd>
          </div>
          <div>
            <dt>累计收益（仅 {{ inv.detailedAccountCount }} 个详细持仓账户）</dt>
            <dd :class="inv.detailedPnlCnyMinor >= 0 ? 'ledger-income' : 'ledger-expense'">
              {{ formatSignedAssetMoney(inv.detailedPnlCnyMinor, 'CNY', hidden) }}
            </dd>
          </div>
        </dl>

        <section class="inv-card">
          <h2>投资账户（{{ inv.accounts.length }}）</h2>
          <p v-if="!inv.accounts.length" class="ledger-muted">暂无投资账户。支持按账户分别选择「简单估值」或「详细持仓」（覆盖 A 股、港股、美股、ETF、场外基金、债券、银行理财、定期存款、黄金、数字资产）。</p>
          <ul v-else class="ledger-list">
            <li v-for="acc in inv.accounts" :key="acc.id" class="ledger-row">
              <div>
                <strong>{{ acc.name }}</strong>
                <small class="ledger-muted" style="display: block;">
                  {{ acc.mode === 'detailed' ? '详细持仓' : '简单估值' }} · {{ acc.institution || '未指定机构' }} · {{ acc.currency }}
                  <template v-if="acc.missingQuoteCount > 0"> · <span class="ledger-expense">{{ acc.missingQuoteCount }} 项待补价</span></template>
                  <template v-else-if="acc.staleQuoteCount > 0"> · {{ acc.staleQuoteCount }} 项报价非当日</template>
                </small>
              </div>
              <div class="inv-row-end">
                <strong class="ledger-amount">
                  <template v-if="acc.totalValueMinor !== null">{{ formatAssetMoney(acc.totalValueMinor, acc.currency, hidden) }}</template>
                  <span v-else class="ledger-expense">待补价</span>
                </strong>
                <button class="ledger-button" type="button" @click="openDetail(acc.id)">
                  {{ acc.mode === 'detailed' ? '持仓与交易' : '更新市值' }}
                </button>
              </div>
            </li>
          </ul>
        </section>
      </template>
    </div>

    <!-- Create Investment Account Dialog -->
    <LedgerDialog v-if="showCreateDialog" title="新建投资账户" :busy="createBusy" @close="showCreateDialog = false">
      <form class="ledger-form-grid" @submit.prevent="submitAccount">
        <label class="ledger-field">
          账户名称
          <input v-model="accForm.name" type="text" required placeholder="例如：基金账户、银行理财">
        </label>
        <label class="ledger-field">
          机构/券商
          <input v-model="accForm.institution" type="text" placeholder="例如：华泰证券、招商银行">
        </label>
        <label class="ledger-field">
          估值模式
          <select v-model="accForm.mode">
            <option value="detailed">详细持仓（支持 10 类品种与收益核算）</option>
            <option value="simple">简单估值（按日期更新账户总市值）</option>
          </select>
        </label>
        <label class="ledger-field">
          主币种
          <select v-model="accForm.currency">
            <option v-for="(label, code) in assetCurrencies" :key="code" :value="code">{{ label }} ({{ code }})</option>
          </select>
        </label>
        <label class="ledger-field">
          开户/期初日期
          <input v-model="accForm.openingDate" type="date" required>
        </label>
        <label v-if="accForm.mode === 'detailed'" class="ledger-field">
          期初账户闲置现金
          <input v-model="accForm.openingCash" type="text" inputmode="decimal">
        </label>
        <label class="ledger-span" style="display: flex; align-items: center; gap: 0.5rem;">
          <input v-model="accForm.liquidWithin30d" type="checkbox">
          30 天内可按约定变现（计入财务健康「流动资产占比」，不计入日常预算）
        </label>
        <p v-if="createErr" class="ledger-error ledger-span" role="alert">{{ createErr }}</p>
        <div class="ledger-actions ledger-span">
          <button class="ledger-button" type="button" @click="showCreateDialog = false">取消</button>
          <button class="ledger-button ledger-button-primary" type="submit" :disabled="createBusy">创建账户</button>
        </div>
      </form>
    </LedgerDialog>

    <!-- Investment Account Detail Dialog -->
    <LedgerDialog v-if="activeDetail" :title="activeDetail.account.name" :busy="detailBusy" @close="activeDetail = null">
      <div class="ledger-stack">
        <p class="ledger-muted">
          模式：<strong>{{ activeDetail.account.mode === 'detailed' ? '详细持仓' : '简单估值' }}</strong>
          · 总市值：<strong class="ledger-amount">{{ activeDetail.account.totalValueMinor !== null ? formatAssetMoney(activeDetail.account.totalValueMinor, activeDetail.account.currency, hidden) : '待补价' }}</strong>
          <template v-if="activeDetail.account.mode === 'detailed'">
            · 账户闲置现金：<strong class="ledger-amount">{{ formatAssetMoney(activeDetail.account.cashMinor, activeDetail.account.currency, hidden) }}</strong>
          </template>
        </p>
        <p v-if="detailErr" class="ledger-error" role="alert">{{ detailErr }}</p>

        <!-- Transfer between Bank & Investment Account -->
        <form class="ledger-form-grid inv-subbox" @submit.prevent="submitTransfer">
          <strong class="ledger-span">资金转入 / 转回银行卡（转入扣减预算，转回银行卡按实收恢复预算，账户内买卖不占预算）</strong>
          <label class="ledger-field">
            方向
            <select v-model="trForm.direction">
              <option value="in">银行卡 → 转入投资账户</option>
              <option value="out">投资账户 → 转回银行卡</option>
            </select>
          </label>
          <label class="ledger-field">
            日期
            <input v-model="trForm.date" type="date" required>
          </label>
          <label class="ledger-field">
            金额
            <input v-model="trForm.amount" type="text" inputmode="decimal" required>
          </label>
          <label class="ledger-field">
            银行账户
            <select v-model="trForm.bankAccountId">
              <option value="">不关联银行卡</option>
              <option v-for="b in bankAccounts" :key="b.id" :value="b.id">{{ b.name }}</option>
            </select>
          </label>
          <label class="ledger-field ledger-span">
            关联已有银行流水（可选，选中后不重复生成银行扣款/入账）
            <select v-model="trForm.transactionId">
              <option value="">不关联已有流水（按上方银行账户新建）</option>
              <option
                v-for="tx in linkableTxs.filter(t => t.kind === (trForm.direction === 'in' ? 'expense' : 'income'))"
                :key="tx.id"
                :value="tx.id"
              >
                {{ tx.date }} · {{ tx.accountName }} · {{ formatAssetMoney(tx.amountMinor, tx.currency, hidden) }} {{ tx.note ? `(${tx.note})` : '' }}
              </option>
            </select>
          </label>
          <div class="ledger-actions ledger-span">
            <button class="ledger-button" type="submit" :disabled="detailBusy">记录转账</button>
          </div>
        </form>

        <!-- Simple Mode: Valuation Update & History -->
        <template v-if="activeDetail.account.mode === 'simple'">
          <form class="ledger-form-grid inv-subbox" @submit.prevent="submitValuation">
            <strong class="ledger-span">更新账户总市值</strong>
            <label class="ledger-field">
              估值日期
              <input v-model="valForm.date" type="date" required>
            </label>
            <label class="ledger-field">
              当前总市值
              <input v-model="valForm.value" type="text" inputmode="decimal" required>
            </label>
            <div v-if="sameDayTransfers.length" class="ledger-span">
              <small class="ledger-muted">勾选该估值已包含的同日转账（防止重复计入）：</small>
              <label v-for="t in sameDayTransfers" :key="t.id" style="display: flex; gap: 0.4rem; margin-top: 0.25rem;">
                <input v-model="valForm.includedTransferIds" type="checkbox" :value="t.id">
                {{ t.direction === 'in' ? '转入' : '转出' }} {{ formatAssetMoney(t.amountMinor, activeDetail.account.currency, hidden) }}
              </label>
            </div>
            <div class="ledger-actions ledger-span">
              <button class="ledger-button ledger-button-primary" type="submit" :disabled="detailBusy">保存估值</button>
            </div>
          </form>

          <div v-if="activeDetail.valuations.length">
            <h3>估值历史</h3>
            <ul class="ledger-list">
              <li v-for="v in activeDetail.valuations" :key="v.id" class="ledger-row">
                <span>{{ v.valuationDate }} <small class="ledger-muted">{{ v.note }}</small></span>
                <strong class="ledger-amount">{{ formatAssetMoney(v.valueMinor, activeDetail.account.currency, hidden) }}</strong>
              </li>
            </ul>
          </div>
        </template>

        <!-- Detailed Mode: Holdings, Trades, Quotes -->
        <template v-else>
          <div v-if="activeDetail.holdings.length">
            <h3>持仓明细（{{ activeDetail.holdings.length }}）</h3>
            <ul class="ledger-list">
              <li v-for="h in activeDetail.holdings" :key="h.id" class="ledger-row">
                <div>
                  <strong>{{ h.name }} <small class="ledger-muted">{{ h.symbol }} · {{ investmentAssetClasses[h.assetClass] }}</small></strong>
                  <small class="ledger-muted" style="display: block;">
                    持仓 {{ h.quantity }} {{ h.unit }} · 均价 {{ h.avgCost }} · {{ quoteStatusLabel(h.quoteStatus, h.quoteDate, h.quoteStaleDays) }}
                  </small>
                </div>
                <div class="inv-row-end">
                  <strong class="ledger-amount">
                    <template v-if="h.marketValueMinor !== null">{{ formatAssetMoney(h.marketValueMinor, h.currency, hidden) }}</template>
                    <span v-else class="ledger-expense">待补价</span>
                  </strong>
                  <small v-if="h.unrealizedPnlMinor !== null" :class="h.unrealizedPnlMinor >= 0 ? 'ledger-income' : 'ledger-expense'">
                    浮盈 {{ formatSignedAssetMoney(h.unrealizedPnlMinor, h.currency, hidden) }}
                  </small>
                </div>
              </li>
            </ul>
          </div>

          <form class="ledger-form-grid inv-subbox" @submit.prevent="submitHolding">
            <strong class="ledger-span">添加投资标的（支持十类品种）</strong>
            <label class="ledger-field">
              品种
              <select v-model="holdForm.assetClass">
                <option v-for="(label, key) in investmentAssetClasses" :key="key" :value="key">{{ label }}</option>
              </select>
            </label>
            <label class="ledger-field">
              标的名称
              <input v-model="holdForm.name" type="text" required placeholder="例如：沪深300ETF / 贵州茅台">
            </label>
            <label class="ledger-field">
              代码/标识
              <input v-model="holdForm.symbol" type="text" placeholder="如 510300 / AAPL / BTC">
            </label>
            <label class="ledger-field">
              计价币种（与账户币种一致）
              <input :value="`${assetCurrencies[activeDetail.account.currency]} (${activeDetail.account.currency})`" type="text" disabled>
            </label>
            <label class="ledger-field">
              市场/份额类别（可选）
              <input v-model="holdForm.market" type="text" placeholder="如 SSE / HKEX / A类">
            </label>
            <label class="ledger-field">
              单位
              <input v-model="holdForm.unit" type="text" placeholder="股 / 份 / 克">
            </label>
            <div class="ledger-actions ledger-span">
              <button class="ledger-button" type="submit" :disabled="detailBusy">添加标的</button>
            </div>
          </form>

          <form v-if="activeDetail.holdings.length" class="ledger-form-grid inv-subbox" @submit.prevent="submitTrade">
            <strong class="ledger-span">记录买入 / 卖出 / 分红 / 拆股（移动加权平均成本，超卖自动拦截）</strong>
            <label class="ledger-field">
              标的
              <select v-model="tradeForm.holdingId" required>
                <option v-for="h in activeDetail.holdings" :key="h.id" :value="h.id">{{ h.name }}</option>
              </select>
            </label>
            <label class="ledger-field">
              操作类型
              <select v-model="tradeForm.kind">
                <option value="buy">买入</option>
                <option value="sell">卖出</option>
                <option value="dividend">现金分红</option>
                <option value="split">拆股/送股（填倍数如 2）</option>
              </select>
            </label>
            <label class="ledger-field">
              日期
              <input v-model="tradeForm.date" type="date" required>
            </label>
            <label v-if="tradeForm.kind !== 'dividend'" class="ledger-field">
              {{ tradeForm.kind === 'split' ? '拆股倍数' : '数量' }}
              <input v-model="tradeForm.quantity" type="text" inputmode="decimal" required>
            </label>
            <label v-if="tradeForm.kind !== 'split'" class="ledger-field">
              成交总额 / 分红额
              <input v-model="tradeForm.amount" type="text" inputmode="decimal" required>
            </label>
            <label v-if="tradeForm.kind !== 'split'" class="ledger-field">
              手续费
              <input v-model="tradeForm.fee" type="text" inputmode="decimal">
            </label>
            <div class="ledger-actions ledger-span">
              <button class="ledger-button ledger-button-primary" type="submit" :disabled="detailBusy">保存交易</button>
            </div>
          </form>

          <form v-if="activeDetail.holdings.length" class="ledger-form-grid inv-subbox" @submit.prevent="submitQuote">
            <strong class="ledger-span">更新 / 修正持仓报价（留空价格可撤销当日手动修正）</strong>
            <label class="ledger-field">
              标的
              <select v-model="quoteForm.holdingId" required>
                <option v-for="h in activeDetail.holdings" :key="h.id" :value="h.id">{{ h.name }}</option>
              </select>
            </label>
            <label class="ledger-field">
              报价日期
              <input v-model="quoteForm.date" type="date" required>
            </label>
            <label class="ledger-field ledger-span">
              最新单价 / 单位净值
              <input v-model="quoteForm.price" type="text" inputmode="decimal" placeholder="例如 1.15">
            </label>
            <div class="ledger-actions ledger-span">
              <button class="ledger-button" type="submit" :disabled="detailBusy">保存报价</button>
            </div>
          </form>
        </template>
      </div>
    </LedgerDialog>
  </AssetsShell>
</template>

<style scoped>
.inv-card {
  display: grid;
  gap: 0.75rem;
  padding: 1rem 1.15rem;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.inv-row-end {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 0.55rem;
}

.inv-subbox {
  padding: 0.85rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
}
</style>
