<script setup lang="ts">
import type {
  AssetCurrency,
  LinkableTransaction,
  LoanDetail,
  ReceivableDetail,
  ReceivableKind,
} from '~/utils/ledger-assets'
import {
  assetCurrencies,
  buildLinkableTransactionQuery,
  formatAssetMoney,
  parseAssetMinor,
  receivableKinds,
} from '~/utils/ledger-assets'
import { ledgerError, ledgerMinorInput } from '~/utils/ledger'

definePageMeta({ middleware: 'auth' })
useHead({ title: '应收与负债 · Mars' })

const api = useLedgerAssets()
const ledgerApi = useLedger()
const { hidden } = useAssetPrivacy()

const { data, pending, error, refresh } = await useAsyncData('ledger:assets:debts', async (_app, { signal }) => {
  const [debts, accounts, categories] = await Promise.all([
    api.debts(undefined, signal),
    ledgerApi.accounts(signal),
    ledgerApi.categories(signal),
  ])
  return { debts, accounts: accounts.accounts, categories: categories.categories }
})

const debts = computed(() => data.value?.debts ?? null)
const normalAccounts = computed(() => (data.value?.accounts ?? []).filter(a => !a.archived && a.kind !== 'credit'))
const expenseCategories = computed(() => (data.value?.categories ?? []).filter(c => !c.archived && c.kind === 'expense'))

const recFilter = ref<'all' | 'open' | 'overdue' | ReceivableKind>('all')
const filteredReceivables = computed(() => {
  const list = debts.value?.receivables ?? []
  return list.filter(r => {
    if (recFilter.value === 'all') return true
    if (recFilter.value === 'open') return r.status !== 'settled'
    if (recFilter.value === 'overdue') return r.status === 'overdue'
    return r.kind === recFilter.value
  })
})

// --- Create Loan Dialog ---
const showLoanDialog = ref(false)
const loanBusy = ref(false)
const loanErr = ref('')
const loanForm = reactive({
  name: '',
  institution: '',
  currency: 'CNY' as AssetCurrency,
  mode: 'auto' as 'auto' | 'manual',
  repaymentMethod: 'equal_installment' as 'equal_installment' | 'equal_principal',
  startDate: '',
  principal: '',
  annualRate: '3.00',
  totalPeriods: 180,
  nextDueDate: '',
  categoryId: '',
})

function openCreateLoan(): void {
  loanForm.name = ''
  loanForm.institution = ''
  loanForm.currency = 'CNY'
  loanForm.mode = 'auto'
  loanForm.repaymentMethod = 'equal_installment'
  loanForm.startDate = debts.value?.book.today ?? ''
  loanForm.principal = ''
  loanForm.annualRate = '3.00'
  loanForm.totalPeriods = 180
  loanForm.nextDueDate = debts.value?.book.today ?? ''
  loanForm.categoryId = expenseCategories.value[0]?.id ?? ''
  loanErr.value = ''
  showLoanDialog.value = true
}

async function submitLoan(): Promise<void> {
  const minor = parseAssetMinor(loanForm.principal, loanForm.currency)
  if (minor === null || minor <= 0) {
    loanErr.value = '请输入大于零的贷款剩余本金'
    return
  }
  loanBusy.value = true
  loanErr.value = ''
  try {
    await api.createLoan({
      name: loanForm.name.trim(),
      institution: loanForm.institution.trim(),
      currency: loanForm.currency,
      mode: loanForm.mode,
      repaymentMethod: loanForm.repaymentMethod,
      startDate: loanForm.startDate,
      initialPrincipalMinor: minor,
      annualRate: loanForm.annualRate.trim(),
      totalPeriods: loanForm.mode === 'auto' ? Number(loanForm.totalPeriods) : 0,
      nextDueDate: loanForm.mode === 'auto' && loanForm.nextDueDate ? loanForm.nextDueDate : null,
      categoryId: loanForm.categoryId || null,
    })
    showLoanDialog.value = false
    await refresh()
  } catch (err: unknown) {
    loanErr.value = ledgerError(err, '创建贷款失败')
  } finally {
    loanBusy.value = false
  }
}

// --- Loan Detail / Repayment / Adjustment ---
const activeLoan = ref<LoanDetail | null>(null)
const detailBusy = ref(false)
const detailErr = ref('')
const linkableExpenseTxs = ref<LinkableTransaction[]>([])
const linkableIncomeTxs = ref<LinkableTransaction[]>([])
let loanLinkSeq = 0
let recCreateLinkSeq = 0
let recEvLinkSeq = 0

async function loadLoanLinkableTxs(currency: AssetCurrency, date: string): Promise<void> {
  const seq = ++loanLinkSeq
  const query = buildLinkableTransactionQuery({ kind: 'expense', currency, date })
  if (!query) {
    linkableExpenseTxs.value = []
    repayForm.transactionId = ''
    return
  }
  try {
    const res = await api.linkableTransactions(query)
    if (seq !== loanLinkSeq) return
    linkableExpenseTxs.value = res.transactions
    if (repayForm.transactionId && !res.transactions.some(t => t.id === repayForm.transactionId)) {
      repayForm.transactionId = ''
    }
  } catch {
    if (seq !== loanLinkSeq) return
    linkableExpenseTxs.value = []
    repayForm.transactionId = ''
  }
}

async function loadRecCreateLinkableTxs(currency: AssetCurrency, date: string): Promise<void> {
  const seq = ++recCreateLinkSeq
  const query = buildLinkableTransactionQuery({ kind: 'expense', currency, date })
  if (!query) {
    linkableExpenseTxs.value = []
    recForm.transactionId = ''
    return
  }
  try {
    const res = await api.linkableTransactions(query)
    if (seq !== recCreateLinkSeq) return
    linkableExpenseTxs.value = res.transactions
    if (recForm.transactionId && !res.transactions.some(t => t.id === recForm.transactionId)) {
      recForm.transactionId = ''
    }
  } catch {
    if (seq !== recCreateLinkSeq) return
    linkableExpenseTxs.value = []
    recForm.transactionId = ''
  }
}

async function loadRecEventLinkableTxs(currency: AssetCurrency, date: string): Promise<void> {
  const seq = ++recEvLinkSeq
  const query = buildLinkableTransactionQuery({ kind: 'income', currency, date })
  if (!query) {
    linkableIncomeTxs.value = []
    recEvForm.transactionId = ''
    return
  }
  try {
    const res = await api.linkableTransactions(query)
    if (seq !== recEvLinkSeq) return
    linkableIncomeTxs.value = res.transactions
    if (recEvForm.transactionId && !res.transactions.some(t => t.id === recEvForm.transactionId)) {
      recEvForm.transactionId = ''
    }
  } catch {
    if (seq !== recEvLinkSeq) return
    linkableIncomeTxs.value = []
    recEvForm.transactionId = ''
  }
}

const repayForm = reactive({
  date: '',
  periodNo: 0,
  principal: '',
  interest: '',
  accountId: '',
  categoryId: '',
  transactionId: '',
  note: '',
})

const adjustForm = reactive({
  effectiveDate: '',
  kind: 'prepayment' as 'prepayment' | 'rate_change',
  strategy: 'reduce_payment' as 'reduce_payment' | 'shorten_term',
  prepayment: '',
  newAnnualRate: '',
  accountId: '',
  note: '',
})

function syncRepayFormToNextPeriod(detail: LoanDetail): void {
  const nextSched = detail.schedule.find(s => !s.paid)
  repayForm.date = detail.book.today
  repayForm.periodNo = nextSched?.periodNo ?? 0
  // F03: Do not pre-fill plaintext amounts when privacy mode is active
  if (hidden.value) {
    repayForm.principal = ''
    repayForm.interest = ''
  } else {
    repayForm.principal = nextSched ? ledgerMinorInput(nextSched.principalMinor, detail.loan.currency) : ''
    repayForm.interest = nextSched ? ledgerMinorInput(nextSched.interestMinor, detail.loan.currency) : '0'
  }
  repayForm.transactionId = ''
  repayForm.note = ''
}

async function openLoanDetail(id: string): Promise<void> {
  detailErr.value = ''
  detailBusy.value = true
  try {
    activeLoan.value = await api.loanDetail(id)
    const today = activeLoan.value.book.today
    syncRepayFormToNextPeriod(activeLoan.value)
    repayForm.accountId = normalAccounts.value[0]?.id ?? ''
    repayForm.categoryId = activeLoan.value.loan.categoryId ?? expenseCategories.value[0]?.id ?? ''

    await loadLoanLinkableTxs(activeLoan.value.loan.currency, repayForm.date)

    adjustForm.effectiveDate = today
    adjustForm.prepayment = ''
    adjustForm.newAnnualRate = activeLoan.value.loan.annualRate
    adjustForm.accountId = normalAccounts.value[0]?.id ?? ''
    adjustForm.note = ''
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '读取贷款详情失败')
  } finally {
    detailBusy.value = false
  }
}

const repayPreview = computed(() => {
  if (!activeLoan.value) return null
  const ccy = activeLoan.value.loan.currency
  const p = parseAssetMinor(repayForm.principal, ccy) ?? 0
  const i = parseAssetMinor(repayForm.interest, ccy) ?? 0
  const total = p + i
  if (total <= 0) return null
  return {
    total,
    principal: p,
    interest: i,
    afterDebt: Math.max(0, activeLoan.value.loan.remainingPrincipalMinor - p),
  }
})

async function submitRepayment(): Promise<void> {
  if (!activeLoan.value) return
  const ccy = activeLoan.value.loan.currency
  const p = parseAssetMinor(repayForm.principal, ccy)
  const i = parseAssetMinor(repayForm.interest, ccy)
  if (p === null || i === null || p < 0 || i < 0 || p + i <= 0) {
    detailErr.value = '请输入有效的本金与利息金额'
    return
  }
  const linkedTx = linkableExpenseTxs.value.find(t => t.id === repayForm.transactionId)
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeLoan.value = await api.recordLoanRepayment(activeLoan.value.loan.id, {
      date: repayForm.date,
      periodNo: repayForm.periodNo,
      isPrepayment: false,
      principalMinor: p,
      interestMinor: i,
      accountId: linkedTx ? linkedTx.accountId : repayForm.accountId,
      categoryId: repayForm.categoryId,
      transactionId: linkedTx?.id,
      transactionVersion: linkedTx?.version,
      note: repayForm.note.trim(),
    })
    syncRepayFormToNextPeriod(activeLoan.value)
    linkableExpenseTxs.value = []
    try {
      await loadLoanLinkableTxs(activeLoan.value.loan.currency, repayForm.date)
      await refresh()
    } catch {
      detailErr.value = '还款已保存。重新打开详情可刷新可关联流水。'
    }
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '记录还款失败')
  } finally {
    detailBusy.value = false
  }
}

async function submitAdjustment(): Promise<void> {
  if (!activeLoan.value) return
  const ccy = activeLoan.value.loan.currency
  const prepay = adjustForm.kind === 'prepayment' ? (parseAssetMinor(adjustForm.prepayment, ccy) ?? 0) : 0
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeLoan.value = await api.adjustLoan(activeLoan.value.loan.id, {
      effectiveDate: adjustForm.effectiveDate,
      kind: adjustForm.kind,
      strategy: adjustForm.strategy,
      newAnnualRate: adjustForm.newAnnualRate.trim(),
      newRemainingPeriods: 0,
      prepaymentMinor: prepay,
      accountId: adjustForm.accountId,
      categoryId: activeLoan.value.loan.categoryId ?? expenseCategories.value[0]?.id ?? '',
      note: adjustForm.note.trim(),
    })
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '调整计划失败')
  } finally {
    detailBusy.value = false
  }
}

async function removeRepayment(repId: string): Promise<void> {
  if (!activeLoan.value) return
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeLoan.value = await api.deleteLoanRepayment(activeLoan.value.loan.id, repId)
    await refresh()
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '撤销还款失败')
  } finally {
    detailBusy.value = false
  }
}

// --- Create Receivable & Detail ---
const showRecDialog = ref(false)
const recBusy = ref(false)
const recErr = ref('')
const recForm = reactive({
  counterparty: '',
  kind: 'loan_out' as ReceivableKind,
  currency: 'CNY' as AssetCurrency,
  principal: '',
  startDate: '',
  dueDate: '',
  isOpening: false,
  accountId: '',
  budgetCategoryId: '',
  transactionId: '',
  note: '',
})

async function openCreateReceivable(): Promise<void> {
  recForm.counterparty = ''
  recForm.kind = 'loan_out'
  recForm.currency = 'CNY'
  recForm.principal = ''
  recForm.startDate = debts.value?.book.today ?? ''
  recForm.dueDate = ''
  recForm.isOpening = false
  recForm.accountId = normalAccounts.value[0]?.id ?? ''
  recForm.budgetCategoryId = ''
  recForm.transactionId = ''
  recForm.note = ''
  recErr.value = ''
  showRecDialog.value = true
  await loadRecCreateLinkableTxs(recForm.currency, recForm.startDate)
}

async function submitReceivable(): Promise<void> {
  const minor = parseAssetMinor(recForm.principal, recForm.currency)
  if (minor === null || minor <= 0) {
    recErr.value = '请输入大于零的应收金额'
    return
  }
  const linkedTx = linkableExpenseTxs.value.find(t => t.id === recForm.transactionId)
  recBusy.value = true
  recErr.value = ''
  try {
    await api.createReceivable({
      counterparty: recForm.counterparty.trim(),
      kind: recForm.kind,
      currency: recForm.currency,
      principalMinor: minor,
      startDate: recForm.startDate,
      dueDate: recForm.dueDate || null,
      isOpening: recForm.isOpening,
      accountId: recForm.isOpening ? '' : (linkedTx ? linkedTx.accountId : recForm.accountId),
      budgetCategoryId: recForm.isOpening ? '' : recForm.budgetCategoryId,
      transactionId: recForm.isOpening ? undefined : linkedTx?.id,
      transactionVersion: recForm.isOpening ? undefined : linkedTx?.version,
      note: recForm.note.trim(),
    })
    showRecDialog.value = false
    await refresh()
  } catch (err: unknown) {
    recErr.value = ledgerError(err, '新增应收款失败')
  } finally {
    recBusy.value = false
  }
}

const activeRec = ref<ReceivableDetail | null>(null)
const recEvForm = reactive({
  kind: 'collect' as 'collect' | 'writeoff' | 'recover',
  date: '',
  amount: '',
  accountId: '',
  lossCategoryId: '',
  transactionId: '',
  note: '',
})

async function openRecDetail(id: string): Promise<void> {
  detailErr.value = ''
  detailBusy.value = true
  try {
    activeRec.value = await api.receivableDetail(id)
    recEvForm.kind = 'collect'
    recEvForm.date = activeRec.value.book.today
    recEvForm.amount = hidden.value ? '' : ledgerMinorInput(activeRec.value.receivable.remainingMinor, activeRec.value.receivable.currency)
    recEvForm.accountId = normalAccounts.value[0]?.id ?? ''
    recEvForm.lossCategoryId = expenseCategories.value[0]?.id ?? ''
    recEvForm.transactionId = ''
    recEvForm.note = ''
    await loadRecEventLinkableTxs(activeRec.value.receivable.currency, recEvForm.date)
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '读取应收款详情失败')
  } finally {
    detailBusy.value = false
  }
}

async function submitRecEvent(): Promise<void> {
  if (!activeRec.value) return
  const minor = parseAssetMinor(recEvForm.amount, activeRec.value.receivable.currency)
  if (minor === null || minor <= 0) {
    detailErr.value = '请输入大于零的金额'
    return
  }
  const linkedTx = recEvForm.kind === 'writeoff' ? undefined : linkableIncomeTxs.value.find(t => t.id === recEvForm.transactionId)
  detailBusy.value = true
  detailErr.value = ''
  try {
    activeRec.value = await api.recordReceivableEvent(activeRec.value.receivable.id, {
      kind: recEvForm.kind,
      date: recEvForm.date,
      amountMinor: minor,
      accountId: recEvForm.kind === 'writeoff' ? '' : (linkedTx ? linkedTx.accountId : recEvForm.accountId),
      lossCategoryId: recEvForm.kind === 'writeoff' ? recEvForm.lossCategoryId : '',
      transactionId: linkedTx?.id,
      transactionVersion: linkedTx?.version,
      note: recEvForm.note.trim(),
    })
    recEvForm.transactionId = ''
    recEvForm.amount = hidden.value ? '' : ledgerMinorInput(activeRec.value.receivable.remainingMinor, activeRec.value.receivable.currency)
    linkableIncomeTxs.value = []
    try {
      await loadRecEventLinkableTxs(activeRec.value.receivable.currency, recEvForm.date)
      await refresh()
    } catch {
      detailErr.value = '应收变动已保存。重新打开详情可刷新可关联流水。'
    }
  } catch (err: unknown) {
    detailErr.value = ledgerError(err, '记录应收变动失败')
  } finally {
    detailBusy.value = false
  }
}

watch(() => repayForm.date, (date) => {
  if (!activeLoan.value) return
  repayForm.transactionId = ''
  void loadLoanLinkableTxs(activeLoan.value.loan.currency, date)
})

watch([() => recForm.startDate, () => recForm.currency], ([date, currency]) => {
  if (!showRecDialog.value) return
  recForm.transactionId = ''
  void loadRecCreateLinkableTxs(currency, date)
})

watch(() => recEvForm.date, (date) => {
  if (!activeRec.value) return
  recEvForm.transactionId = ''
  void loadRecEventLinkableTxs(activeRec.value.receivable.currency, date)
})
</script>

<template>
  <AssetsShell title="应收与负债">
    <template #action>
      <button class="ledger-button" type="button" @click="openCreateReceivable">＋ 登记应收</button>
      <button class="ledger-button ledger-button-primary" type="button" @click="openCreateLoan">＋ 新建贷款</button>
    </template>

    <div class="ledger-stack" :aria-busy="pending">
      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取应收与负债') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重试</button>
      </div>

      <template v-if="debts">
        <dl class="ledger-summary">
          <div>
            <dt>人民币贷款剩余本金</dt>
            <dd class="ledger-expense">{{ formatAssetMoney(debts.totalLoanRemainingMinor, 'CNY', hidden) }}</dd>
          </div>
          <div>
            <dt>人民币剩余应收合计</dt>
            <dd>{{ formatAssetMoney(debts.totalReceivableRemainingMinor, 'CNY', hidden) }}</dd>
          </div>
          <div>
            <dt>未结清 / 逾期应收</dt>
            <dd>{{ debts.openReceivableCount }} 笔 / <span :class="{ 'ledger-expense': debts.overdueReceivableCount > 0 }">{{ debts.overdueReceivableCount }} 笔</span></dd>
          </div>
        </dl>

        <!-- Loans -->
        <section class="debt-card">
          <div class="ledger-section-head">
            <h2>长期贷款（{{ debts.loans.length }}）</h2>
          </div>
          <p v-if="!debts.loans.length" class="ledger-muted">暂无贷款记录。可新建房贷、车贷等长期贷款并按月记录还款本息。</p>
          <ul v-else class="ledger-list">
            <li v-for="loan in debts.loans" :key="loan.id" class="ledger-row">
              <div>
                <strong>{{ loan.name }}</strong>
                <small class="ledger-muted" style="display: block;">
                  {{ loan.institution || '未指定机构' }} · {{ loan.mode === 'auto' ? `自动计划（年利率 ${loan.annualRate}%）` : '手动记录' }}
                  <template v-if="loan.needsReviewCount > 0"> · <span class="ledger-expense">{{ loan.needsReviewCount }} 笔本息待核对</span></template>
                </small>
              </div>
              <div class="debt-row-end">
                <strong class="ledger-amount ledger-expense">{{ formatAssetMoney(loan.remainingPrincipalMinor, loan.currency, hidden) }}</strong>
                <button class="ledger-button" type="button" @click="openLoanDetail(loan.id)">计划与还款</button>
              </div>
            </li>
          </ul>
        </section>

        <!-- Receivables -->
        <section class="debt-card">
          <div class="ledger-section-head">
            <h2>应收款（{{ filteredReceivables.length }}）</h2>
            <select v-model="recFilter" aria-label="筛选应收款" class="debt-filter">
              <option value="all">全部状态</option>
              <option value="open">未结清</option>
              <option value="overdue">已逾期</option>
              <option v-for="(label, k) in receivableKinds" :key="k" :value="k">{{ label }}</option>
            </select>
          </div>
          <p v-if="!filteredReceivables.length" class="ledger-muted">当前筛选下暂无应收款记录。</p>
          <ul v-else class="ledger-list">
            <li v-for="rec in filteredReceivables" :key="rec.id" class="ledger-row">
              <div>
                <strong>{{ rec.counterparty }}</strong>
                <small class="ledger-muted" style="display: block;">
                  {{ receivableKinds[rec.kind] }} · 原额 {{ formatAssetMoney(rec.principalMinor, rec.currency, hidden) }}
                  · 已收 {{ formatAssetMoney(rec.collectedMinor, rec.currency, hidden) }}
                  <template v-if="rec.status === 'overdue'"> · <span class="ledger-expense">逾期 {{ rec.overdueDays }} 天</span></template>
                  <template v-else-if="rec.status === 'settled'"> · 已结清</template>
                  <template v-else-if="rec.dueDate"> · 到期 {{ rec.dueDate }}</template>
                </small>
              </div>
              <div class="debt-row-end">
                <strong class="ledger-amount">{{ formatAssetMoney(rec.remainingMinor, rec.currency, hidden) }}</strong>
                <button class="ledger-button" type="button" @click="openRecDetail(rec.id)">详情 / 收回</button>
              </div>
            </li>
          </ul>
        </section>
      </template>
    </div>

    <!-- Create Loan Dialog -->
    <LedgerDialog v-if="showLoanDialog" title="新建贷款" :busy="loanBusy" @close="showLoanDialog = false">
      <form class="ledger-form-grid" @submit.prevent="submitLoan">
        <label class="ledger-field">
          贷款名称
          <input v-model="loanForm.name" type="text" required placeholder="例如：住房公积金贷款">
        </label>
        <label class="ledger-field">
          贷款机构
          <input v-model="loanForm.institution" type="text" placeholder="例如：工商银行">
        </label>
        <label class="ledger-field">
          还款计划模式
          <select v-model="loanForm.mode">
            <option value="auto">自动生成计划</option>
            <option value="manual">手动逐笔记录</option>
          </select>
        </label>
        <label class="ledger-field">
          币种
          <select v-model="loanForm.currency">
            <option v-for="(label, code) in assetCurrencies" :key="code" :value="code">{{ label }}</option>
          </select>
        </label>
        <label class="ledger-field">
          剩余本金
          <input v-model="loanForm.principal" type="text" inputmode="decimal" required placeholder="600000.00">
        </label>
        <label class="ledger-field">
          起算日期
          <input v-model="loanForm.startDate" type="date" required>
        </label>
        <template v-if="loanForm.mode === 'auto'">
          <label class="ledger-field">
            还款方式
            <select v-model="loanForm.repaymentMethod">
              <option value="equal_installment">等额本息</option>
              <option value="equal_principal">等额本金</option>
            </select>
          </label>
          <label class="ledger-field">
            执行年利率 (%)
            <input v-model="loanForm.annualRate" type="text" inputmode="decimal" required>
          </label>
          <label class="ledger-field">
            剩余期数（月）
            <input v-model.number="loanForm.totalPeriods" type="number" min="1" max="600" required>
          </label>
          <label class="ledger-field">
            下次还款日
            <input v-model="loanForm.nextDueDate" type="date" required>
          </label>
        </template>
        <label class="ledger-field ledger-span">
          默认贷款预算分类
          <select v-model="loanForm.categoryId">
            <option value="">不预设</option>
            <option v-for="c in expenseCategories" :key="c.id" :value="c.id">{{ c.name }}</option>
          </select>
        </label>
        <p v-if="loanErr" class="ledger-error ledger-span" role="alert">{{ loanErr }}</p>
        <div class="ledger-actions ledger-span">
          <button class="ledger-button" type="button" @click="showLoanDialog = false">取消</button>
          <button class="ledger-button ledger-button-primary" type="submit" :disabled="loanBusy">保存贷款</button>
        </div>
      </form>
    </LedgerDialog>

    <!-- Loan Detail Dialog -->
    <LedgerDialog v-if="activeLoan" :title="activeLoan.loan.name" :busy="detailBusy" @close="activeLoan = null">
      <div class="ledger-stack">
        <p class="ledger-muted">
          剩余本金：<strong class="ledger-amount ledger-expense">{{ formatAssetMoney(activeLoan.loan.remainingPrincipalMinor, activeLoan.loan.currency, hidden) }}</strong>
          · 已还 {{ activeLoan.loan.paidPeriods }} 期
        </p>
        <p v-if="detailErr" class="ledger-error" role="alert">{{ detailErr }}</p>

        <!-- Record Repayment Form -->
        <form class="ledger-form-grid debt-subbox" @submit.prevent="submitRepayment">
          <strong class="ledger-span">记录还款（本金减少负债，仅利息计入支出，整笔月供占用所选分类预算）</strong>
          <label class="ledger-field">
            还款日期
            <input v-model="repayForm.date" type="date" required>
          </label>
          <label class="ledger-field">
            期次（0 表示不对应期次）
            <input v-model.number="repayForm.periodNo" type="number" min="0">
          </label>
          <label class="ledger-field">
            归还本金
            <input v-model="repayForm.principal" type="text" inputmode="decimal" required>
          </label>
          <label class="ledger-field">
            支付利息
            <input v-model="repayForm.interest" type="text" inputmode="decimal" required>
          </label>
          <label class="ledger-field">
            扣款账户
            <select v-model="repayForm.accountId">
              <option value="">仅登记贷款记录（不扣银行卡）</option>
              <option v-for="a in normalAccounts" :key="a.id" :value="a.id">{{ a.name }}</option>
            </select>
          </label>
          <label class="ledger-field">
            贷款预算分类
            <select v-model="repayForm.categoryId">
              <option v-for="c in expenseCategories" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select>
          </label>
          <label class="ledger-field ledger-span">
            关联已导入/已有银行扣款流水（可选，选中后不重复扣款）
            <select v-model="repayForm.transactionId">
              <option value="">不关联已有流水（按上方扣款账户新建）</option>
              <option v-for="tx in linkableExpenseTxs" :key="tx.id" :value="tx.id">
                {{ tx.date }} · {{ tx.accountName }} · {{ formatAssetMoney(tx.amountMinor, tx.currency, hidden) }} {{ tx.note ? `(${tx.note})` : '' }}
              </option>
            </select>
          </label>
          <div v-if="repayPreview" class="ledger-span debt-preview">
            月供合计 <strong>{{ formatAssetMoney(repayPreview.total, activeLoan.loan.currency, hidden) }}</strong>
            （占用预算 {{ formatAssetMoney(repayPreview.total, activeLoan.loan.currency, hidden) }}，净资产减少利息 {{ formatAssetMoney(repayPreview.interest, activeLoan.loan.currency, hidden) }}，还后剩余本金 {{ formatAssetMoney(repayPreview.afterDebt, activeLoan.loan.currency, hidden) }}）
          </div>
          <div class="ledger-actions ledger-span">
            <button class="ledger-button ledger-button-primary" type="submit" :disabled="detailBusy">确认还款</button>
          </div>
        </form>

        <!-- Prepayment / Rate Adjustment -->
        <form v-if="activeLoan.loan.mode === 'auto'" class="ledger-form-grid debt-subbox" @submit.prevent="submitAdjustment">
          <strong class="ledger-span">调整计划（提前还款 / 利率调整）</strong>
          <label class="ledger-field">
            调整类型
            <select v-model="adjustForm.kind">
              <option value="prepayment">提前还款</option>
              <option value="rate_change">利率调整</option>
            </select>
          </label>
          <label class="ledger-field">
            生效日期
            <input v-model="adjustForm.effectiveDate" type="date" required>
          </label>
          <template v-if="adjustForm.kind === 'prepayment'">
            <label class="ledger-field">
              提前归还本金
              <input v-model="adjustForm.prepayment" type="text" inputmode="decimal" required>
            </label>
            <label class="ledger-field">
              调整方式
              <select v-model="adjustForm.strategy">
                <option value="reduce_payment">保持期限，降低月供</option>
                <option value="shorten_term">保持月供，缩短期限</option>
              </select>
            </label>
            <label class="ledger-field ledger-span">
              扣款账户
              <select v-model="adjustForm.accountId">
                <option value="">仅冲减本金（不扣银行卡）</option>
                <option v-for="a in normalAccounts" :key="a.id" :value="a.id">{{ a.name }}</option>
              </select>
            </label>
          </template>
          <label v-else class="ledger-field ledger-span">
            新执行年利率 (%)
            <input v-model="adjustForm.newAnnualRate" type="text" inputmode="decimal" required>
          </label>
          <div class="ledger-actions ledger-span">
            <button class="ledger-button" type="submit" :disabled="detailBusy">应用调整并重算后续计划</button>
          </div>
        </form>

        <!-- Repayment History -->
        <div v-if="activeLoan.repayments.length">
          <h3>已记录还款（{{ activeLoan.repayments.length }}）</h3>
          <ul class="ledger-list">
            <li v-for="r in activeLoan.repayments" :key="r.id" class="ledger-row">
              <div>
                <strong>{{ r.date }} · {{ r.isPrepayment ? '提前还款' : `第 ${r.periodNo} 期` }}</strong>
                <small class="ledger-muted" style="display: block;">
                  本金 {{ formatAssetMoney(r.principalMinor, activeLoan.loan.currency, hidden) }}
                  ＋ 利息 {{ formatAssetMoney(r.interestMinor, activeLoan.loan.currency, hidden) }}
                </small>
              </div>
              <button class="ledger-button ledger-button-danger" type="button" :disabled="detailBusy" @click="removeRepayment(r.id)">撤销</button>
            </li>
          </ul>
        </div>

        <!-- Upcoming Schedule Preview (first 12 periods) -->
        <div v-if="activeLoan.schedule.length">
          <h3>还款计划预览（共 {{ activeLoan.schedule.length }} 期，显示前 12 期）</h3>
          <ul class="ledger-list">
            <li v-for="s in activeLoan.schedule.slice(0, 12)" :key="s.periodNo" class="ledger-row">
              <span>第 {{ s.periodNo }} 期 · {{ s.dueDate }} <small v-if="s.paid" class="ledger-income">已还</small></span>
              <span class="ledger-amount">
                {{ formatAssetMoney(s.totalMinor, activeLoan.loan.currency, hidden) }}
                <small class="ledger-muted">（本 {{ formatAssetMoney(s.principalMinor, activeLoan.loan.currency, hidden) }} / 息 {{ formatAssetMoney(s.interestMinor, activeLoan.loan.currency, hidden) }}）</small>
              </span>
            </li>
          </ul>
        </div>
      </div>
    </LedgerDialog>

    <!-- Create Receivable Dialog -->
    <LedgerDialog v-if="showRecDialog" title="登记应收款" :busy="recBusy" @close="showRecDialog = false">
      <form class="ledger-form-grid" @submit.prevent="submitReceivable">
        <label class="ledger-field">
          应收对象
          <input v-model="recForm.counterparty" type="text" required placeholder="例如：租房押金、朋友借款">
        </label>
        <label class="ledger-field">
          类型
          <select v-model="recForm.kind">
            <option v-for="(label, k) in receivableKinds" :key="k" :value="k">{{ label }}</option>
          </select>
        </label>
        <label class="ledger-field">
          金额
          <input v-model="recForm.principal" type="text" inputmode="decimal" required>
        </label>
        <label class="ledger-field">
          币种
          <select v-model="recForm.currency">
            <option v-for="(label, code) in assetCurrencies" :key="code" :value="code">{{ label }}</option>
          </select>
        </label>
        <label class="ledger-field">
          发生日期
          <input v-model="recForm.startDate" type="date" required>
        </label>
        <label class="ledger-field">
          预计到期日（可选）
          <input v-model="recForm.dueDate" type="date">
        </label>
        <label class="ledger-span" style="display: flex; align-items: center; gap: 0.5rem;">
          <input v-model="recForm.isOpening" type="checkbox">
          补录期初应收（不扣减当前银行卡余额）
        </label>
        <template v-if="!recForm.isOpening">
          <label class="ledger-field">
            付款账户
            <select v-model="recForm.accountId">
              <option value="">不关联账户</option>
              <option v-for="a in normalAccounts" :key="a.id" :value="a.id">{{ a.name }}</option>
            </select>
          </label>
          <label class="ledger-field">
            预算来源（留空使用待分配资金）
            <select v-model="recForm.budgetCategoryId">
              <option value="">待分配资金</option>
              <option v-for="c in expenseCategories" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select>
          </label>
          <label class="ledger-field ledger-span">
            关联已有银行扣款流水（可选，避免重复扣款）
            <select v-model="recForm.transactionId">
              <option value="">不关联已有流水（按上方付款账户新建）</option>
              <option v-for="tx in linkableExpenseTxs" :key="tx.id" :value="tx.id">
                {{ tx.date }} · {{ tx.accountName }} · {{ formatAssetMoney(tx.amountMinor, tx.currency, hidden) }} {{ tx.note ? `(${tx.note})` : '' }}
              </option>
            </select>
          </label>
        </template>
        <p v-if="recErr" class="ledger-error ledger-span" role="alert">{{ recErr }}</p>
        <div class="ledger-actions ledger-span">
          <button class="ledger-button" type="button" @click="showRecDialog = false">取消</button>
          <button class="ledger-button ledger-button-primary" type="submit" :disabled="recBusy">保存应收款</button>
        </div>
      </form>
    </LedgerDialog>

    <!-- Receivable Detail Dialog -->
    <LedgerDialog v-if="activeRec" :title="activeRec.receivable.counterparty" :busy="detailBusy" @close="activeRec = null">
      <div class="ledger-stack">
        <p class="ledger-muted">
          原额 {{ formatAssetMoney(activeRec.receivable.principalMinor, activeRec.receivable.currency, hidden) }}
          · 已收回 {{ formatAssetMoney(activeRec.receivable.collectedMinor, activeRec.receivable.currency, hidden) }}
          · 剩余 <strong>{{ formatAssetMoney(activeRec.receivable.remainingMinor, activeRec.receivable.currency, hidden) }}</strong>
        </p>
        <p v-if="detailErr" class="ledger-error" role="alert">{{ detailErr }}</p>

        <form class="ledger-form-grid debt-subbox" @submit.prevent="submitRecEvent">
          <label class="ledger-field">
            操作类型
            <select v-model="recEvForm.kind">
              <option value="collect">收回本金</option>
              <option value="writeoff">确认扣款 / 坏账核销</option>
              <option value="recover">核销后追回</option>
            </select>
          </label>
          <label class="ledger-field">
            日期
            <input v-model="recEvForm.date" type="date" required>
          </label>
          <label class="ledger-field">
            金额
            <input v-model="recEvForm.amount" type="text" inputmode="decimal" required>
          </label>
          <label v-if="recEvForm.kind !== 'writeoff'" class="ledger-field">
            收款账户
            <select v-model="recEvForm.accountId">
              <option value="">仅登记收回</option>
              <option v-for="a in normalAccounts" :key="a.id" :value="a.id">{{ a.name }}</option>
            </select>
          </label>
          <label v-else class="ledger-field">
            损失分类
            <select v-model="recEvForm.lossCategoryId">
              <option v-for="c in expenseCategories" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select>
          </label>
          <label v-if="recEvForm.kind !== 'writeoff'" class="ledger-field ledger-span">
            关联已有银行入账流水（可选，避免重复入账）
            <select v-model="recEvForm.transactionId">
              <option value="">不关联已有流水（按上方收款账户新建）</option>
              <option v-for="tx in linkableIncomeTxs" :key="tx.id" :value="tx.id">
                {{ tx.date }} · {{ tx.accountName }} · {{ formatAssetMoney(tx.amountMinor, tx.currency, hidden) }} {{ tx.note ? `(${tx.note})` : '' }}
              </option>
            </select>
          </label>
          <label class="ledger-field ledger-span">
            备注
            <input v-model="recEvForm.note" type="text" placeholder="可选说明">
          </label>
          <div class="ledger-actions ledger-span">
            <button class="ledger-button ledger-button-primary" type="submit" :disabled="detailBusy">确认提交</button>
          </div>
        </form>

        <div v-if="activeRec.events.length">
          <h3>变动记录</h3>
          <ul class="ledger-list">
            <li v-for="ev in activeRec.events" :key="ev.id" class="ledger-row">
              <span>{{ ev.date }} · {{ ev.kind === 'collect' ? '收回' : ev.kind === 'writeoff' ? '核销/扣款' : '追回' }}</span>
              <strong class="ledger-amount">{{ formatAssetMoney(ev.amountMinor, activeRec.receivable.currency, hidden) }}</strong>
            </li>
          </ul>
        </div>
      </div>
    </LedgerDialog>
  </AssetsShell>
</template>

<style scoped>
.debt-card {
  display: grid;
  gap: 0.75rem;
  padding: 1rem 1.15rem;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.debt-row-end {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 0.6rem;
}

.debt-filter {
  min-height: 36px;
  padding: 0.25rem 0.55rem;
  border: 1px solid var(--line-strong);
  border-radius: 8px;
  background: var(--paper);
}

.debt-subbox {
  padding: 0.85rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
}

.debt-preview {
  padding: 0.5rem 0.75rem;
  border-radius: 6px;
  background: var(--accent-soft);
  color: var(--accent-deep);
  font-size: 0.88rem;
}
</style>
