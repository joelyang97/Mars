<script setup lang="ts">
import type { LedgerAccount, LedgerBook, LedgerCategory, LedgerCurrency, LedgerExpenseInput, LedgerExpensePreview, LedgerKind, LedgerTransaction, LedgerTransactionInput, LedgerTransferInput, LedgerTransferPreview } from '~/utils/ledger'
import { ledgerAccountLabel, ledgerCurrency, ledgerError, ledgerKindLabels, ledgerMinorInput, ledgerMoney, ledgerTransactionAccounts, ledgerTransactionLabel, ledgerTransactionMoney, parseLedgerMinor } from '~/utils/ledger'

const props = defineProps<{
  book: LedgerBook
  accounts: LedgerAccount[]
  categories: LedgerCategory[]
  day: string
  transactionId?: string
  repaymentAccountId?: string
  recentAccountId: string
  recentCurrency?: LedgerCurrency
  refreshOptions: () => Promise<void>
}>()
const emit = defineEmits<{ close: []; saved: [accountId?: string, expense?: { month: string; categoryId: string }]; openTransaction: [id: string] }>()
const api = useLedger()
const detail = shallowRef<LedgerTransaction>()
const refundOrigin = shallowRef<LedgerTransaction>()
const refunds = shallowRef<LedgerTransaction[]>([])
const mode = ref<'create' | 'detail' | 'edit' | 'refund'>(props.transactionId ? 'detail' : 'create')
const deleting = ref(false)
const reconcileConfirmed = ref(false)
const loading = ref(Boolean(props.transactionId))
const saving = ref(false)
const accountBusy = ref(false)
const buildingAccount = ref(false)
const addedAccount = shallowRef<LedgerAccount>()
const errorMessage = ref('')
const changed = ref(false)
const kind = ref<LedgerKind>(props.repaymentAccountId ? 'transfer' : 'expense')
const date = ref(props.day)
const amount = ref('')
const accountId = ref('')
const categoryId = ref('')
const fromAccountId = ref('')
const toAccountId = ref(props.repaymentAccountId ?? '')
const exchangeRate = ref('')
const note = ref('')
const preview = shallowRef<LedgerTransferPreview | LedgerExpensePreview>()
const previewError = ref('')
let lastAttempt: { payload: string; id: string } | undefined

const accounts = computed(() => addedAccount.value && !props.accounts.some(a => a.id === addedAccount.value?.id)
  ? [...props.accounts, addedAccount.value]
  : props.accounts)
const previous = computed(() => mode.value === 'edit' ? detail.value : undefined)
const original = computed(() => mode.value === 'refund' ? detail.value : refundOrigin.value)
const transferTarget = computed(() => accounts.value.find(a => a.id === toAccountId.value))
const amountCurrency = computed(() => ledgerCurrency(kind.value === 'transfer'
  ? transferTarget.value?.currency
  : accounts.value.find(a => a.id === accountId.value)?.currency))
const isForeignRepayment = computed(() => kind.value === 'transfer' && amountCurrency.value !== 'CNY')
const amountUnit = computed(() => amountCurrency.value === 'CNY' ? '元' : amountCurrency.value)
const minorAmount = computed(() => parseLedgerMinor(amount.value, amountCurrency.value))
const usableAccounts = computed(() => accounts.value.filter(a =>
  (!a.archived || (previous.value?.kind !== 'transfer' && previous.value?.accountId === a.id)
    || (kind.value === 'refund' && original.value?.kind !== 'transfer' && original.value?.accountId === a.id))
  && (kind.value !== 'income' || a.kind !== 'credit')
  && (kind.value !== 'refund' || ledgerCurrency(a.currency) === ledgerCurrency(original.value?.currency))))
const fromAccounts = computed(() => accounts.value.filter(a =>
  a.id !== toAccountId.value && ledgerCurrency(a.currency) === 'CNY' && (!isForeignRepayment.value || a.kind !== 'credit')
  && (!a.archived || (previous.value?.kind === 'transfer' && previous.value.fromAccountId === a.id))))
const toAccounts = computed(() => accounts.value.filter(a =>
  a.id !== fromAccountId.value && (!a.archived || (previous.value?.kind === 'transfer' && previous.value.toAccountId === a.id))))
const usableCategories = computed(() => props.categories.filter(c => c.kind === kind.value &&
  (!c.archived || (previous.value?.kind !== 'transfer' && previous.value?.categoryId === c.id))))
const earliestDate = computed(() => {
  const ids = kind.value === 'transfer' ? [fromAccountId.value, toAccountId.value] : [accountId.value]
  const dates = accounts.value.filter(a => ids.includes(a.id)).map(a => a.openingDate)
  if (kind.value === 'refund' && original.value) dates.push(original.value.date)
  return dates.sort().at(-1)
})
const title = computed(() => {
  if (mode.value === 'refund') return '记录退款'
  if (mode.value === 'edit') return '编辑流水'
  if (mode.value === 'detail') return '流水详情'
  return props.repaymentAccountId ? (isForeignRepayment.value ? '记录外币还款' : '记录还款') : '记一笔'
})
const busy = computed(() => saving.value || accountBusy.value)
const refundedMinor = computed(() => refunds.value.reduce((total, entry) => total + entry.amountMinor, 0))
const reconciledAccountNames = computed(() => (detail.value?.reconciledAccountIds ?? []).map(id => accounts.value.find(a => a.id === id)?.name ?? '账户'))
const financialFieldsChanged = computed(() => {
  const prev = previous.value
  if (!prev) return false
  if (date.value !== prev.date) return true
  if (minorAmount.value !== prev.amountMinor) return true
  if (prev.kind === 'transfer') {
    return fromAccountId.value !== prev.fromAccountId || toAccountId.value !== prev.toAccountId || (exchangeRate.value.trim() || '') !== (prev.exchangeRate || '')
  }
  return accountId.value !== prev.accountId
})
const needsReconcileEditWarning = computed(() => mode.value === 'edit' && reconciledAccountNames.value.length > 0 && financialFieldsChanged.value)

watch([usableAccounts, kind], ([choices, selectedKind]) => {
  if (selectedKind !== 'transfer' && !choices.some(a => a.id === accountId.value)) {
    const preferred = choices.filter(a => !props.recentCurrency || ledgerCurrency(a.currency) === props.recentCurrency)
    accountId.value = preferred.find(a => a.id === props.recentAccountId)?.id ?? preferred[0]?.id ?? choices[0]?.id ?? ''
  }
}, { immediate: true })

watch([fromAccounts, kind], ([choices, selectedKind]) => {
  if (selectedKind === 'transfer' && !choices.some(a => a.id === fromAccountId.value)) {
    fromAccountId.value = choices.find(a => a.id === props.recentAccountId)?.id ?? choices[0]?.id ?? ''
  }
}, { immediate: true })

watch(usableCategories, (categories) => {
  if (kind.value !== 'refund' && !categories.some(c => c.id === categoryId.value)) categoryId.value = ''
})

const transferInput = computed<LedgerTransferInput | undefined>(() => {
  const minor = minorAmount.value
  const rate = isForeignRepayment.value ? exchangeRate.value.trim() : undefined
  if (kind.value !== 'transfer' || !minor || minor < 0 || !fromAccountId.value || !toAccountId.value
    || fromAccountId.value === toAccountId.value || rate === '') return
  return {
    kind: 'transfer', date: date.value, amountMinor: minor, fromAccountId: fromAccountId.value, toAccountId: toAccountId.value,
    note: '', ...(rate ? { exchangeRate: rate } : {}),
  }
})
const previewInput = computed<LedgerExpenseInput | (LedgerTransferInput & { replacingId?: string }) | undefined>(() => {
  const replacingId = isForeignRepayment.value && mode.value === 'edit' ? previous.value?.id : undefined
  if ((mode.value !== 'create' && !replacingId) || buildingAccount.value || !date.value || date.value > props.book.today
    || (earliestDate.value && date.value < earliestDate.value)) return
  if (transferInput.value && transferTarget.value?.kind === 'credit') {
    return { ...transferInput.value, replacingId }
  }
  const minor = minorAmount.value
  if (kind.value === 'expense' && amountCurrency.value === 'CNY' && accountId.value && categoryId.value && minor !== null && minor > 0) {
    return { kind: 'expense', date: date.value, amountMinor: minor, accountId: accountId.value, categoryId: categoryId.value, note: '' }
  }
})

watch(previewInput, (input, _old, onCleanup) => {
  preview.value = undefined
  previewError.value = ''
  if (!input) return
  const controller = new AbortController()
  const timer = setTimeout(async () => {
    try {
      const result = await api.previewTransaction(input, controller.signal)
      if (!controller.signal.aborted) preview.value = result
    } catch (error: unknown) {
      if (!controller.signal.aborted) previewError.value = ledgerError(error, input.kind === 'expense' ? '暂时无法预览预算。' : '暂时无法预览还款。')
    }
  }, 180)
  onCleanup(() => {
    clearTimeout(timer)
    controller.abort()
  })
})

function describe(t: LedgerTransaction): string {
  const label = ledgerTransactionLabel(t, props.categories, accounts.value)
  if ((t.kind === 'income' || t.kind === 'expense') && label !== ledgerKindLabels[t.kind]) {
    return `${ledgerKindLabels[t.kind]} · ${label}`
  }
  return label
}

function describeAccounts(t: LedgerTransaction): string {
  return ledgerTransactionAccounts(t, accounts.value)
}

function categoryName(id: string): string {
  return props.categories.find(c => c.id === id)?.name ?? '分类'
}

async function loadDetail(): Promise<void> {
  if (!props.transactionId) return
  loading.value = true
  errorMessage.value = ''
  try {
    const result = await api.transaction(props.transactionId)
    detail.value = result.transaction
    refunds.value = result.refunds
    if (result.transaction.kind === 'refund') {
      refundOrigin.value = (await api.transaction(result.transaction.originalExpenseId)).transaction
    }
  } catch (error: unknown) {
    detail.value = undefined
    errorMessage.value = ledgerError(error, '无法读取这笔流水，请稍后重试。')
  } finally {
    loading.value = false
  }
}

onMounted(loadDetail)

function startEditing(t: LedgerTransaction): void {
  mode.value = 'edit'
  kind.value = t.kind
  date.value = t.date
  amount.value = ledgerMinorInput(t.amountMinor, t.currency)
  if (t.kind === 'transfer') {
    fromAccountId.value = t.fromAccountId
    toAccountId.value = t.toAccountId
    exchangeRate.value = t.exchangeRate ?? ''
  } else {
    accountId.value = t.accountId
    categoryId.value = t.categoryId
  }
  note.value = t.note
  deleting.value = false
  reconcileConfirmed.value = false
  errorMessage.value = ''
  changed.value = false
}

function startRefund(t: LedgerTransaction): void {
  if (t.kind !== 'expense') return
  mode.value = 'refund'
  kind.value = 'refund'
  date.value = props.book.today
  amount.value = ''
  accountId.value = t.accountId
  note.value = ''
  errorMessage.value = ''
  changed.value = false
}

async function added(account: LedgerAccount): Promise<void> {
  addedAccount.value = account
  if (kind.value !== 'transfer') accountId.value = account.id
  else if (fromAccountId.value && !toAccountId.value) toAccountId.value = account.id
  else fromAccountId.value = account.id
  buildingAccount.value = false
  await props.refreshOptions()
}

async function handleWriteError(error: unknown, fallback: string): Promise<void> {
  const { code } = parseApiError(error)
  const message = ledgerError(error, fallback)
  if (code !== 'ledger_version_conflict' && code !== 'ledger_refund_conflict') {
    errorMessage.value = message
    return
  }
  deleting.value = false
  await loadDetail()
  changed.value = code === 'ledger_version_conflict' && Boolean(detail.value)
  if (detail.value && code === 'ledger_refund_conflict') errorMessage.value = message
}

async function save(): Promise<void> {
  if (busy.value) return
  const minor = minorAmount.value
  if (minor === null || minor <= 0) {
    errorMessage.value = amountCurrency.value === 'JPY' ? '请输入大于零的日元整数金额。' : '请输入大于零的金额，最多两位小数。'
    return
  }
  const fields = { date: date.value, amountMinor: minor, note: note.value.trim() }
  let input: LedgerTransactionInput
  if (kind.value === 'transfer' && transferInput.value) {
    input = { ...transferInput.value, ...fields }
  } else if (kind.value === 'refund' && accountId.value && original.value) {
    input = { ...fields, kind: 'refund', accountId: accountId.value, originalExpenseId: original.value.id }
  } else if ((kind.value === 'expense' || kind.value === 'income') && accountId.value && categoryId.value) {
    input = { ...fields, kind: kind.value, accountId: accountId.value, categoryId: categoryId.value }
  } else {
    errorMessage.value = '请填齐这笔流水所需的账户和分类。'
    return
  }
  saving.value = true
  errorMessage.value = ''
  try {
    if (mode.value === 'edit') {
      if (!detail.value) return
      await api.updateTransaction(detail.value.id, input, detail.value.version)
    } else {
      const payload = JSON.stringify(input)
      if (lastAttempt?.payload !== payload) lastAttempt = { payload, id: crypto.randomUUID() }
      await api.createTransaction(input, lastAttempt.id)
    }
    emit('saved', input.kind === 'transfer' ? input.fromAccountId : input.accountId,
      input.kind === 'expense' && amountCurrency.value === 'CNY' ? { month: input.date.slice(0, 7), categoryId: input.categoryId } : undefined)
  } catch (error: unknown) {
    await handleWriteError(error, '保存失败，请稍后用相同内容重试。')
  } finally {
    saving.value = false
  }
}

async function remove(): Promise<void> {
  if (busy.value || !detail.value) return
  saving.value = true
  errorMessage.value = ''
  try {
    await api.deleteTransaction(detail.value.id, detail.value.version)
    emit('saved')
  } catch (error: unknown) {
    await handleWriteError(error, '删除失败，请稍后重试。')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <LedgerDialog :title="title" :busy="busy" @close="emit('close')">
    <p v-if="errorMessage" class="ledger-error" role="alert">{{ errorMessage }}</p>
    <p v-if="loading" class="ledger-muted" role="status">正在读取流水…</p>

    <div v-else-if="transactionId && !detail">
      <button class="ledger-button" type="button" @click="loadDetail">重新读取</button>
    </div>

    <template v-else>
      <p v-if="changed && detail" class="ledger-empty" role="alert">
        这笔流水已更新为 {{ detail.date }}、{{ describe(detail) }}、{{ describeAccounts(detail) }}、
        {{ ledgerTransactionMoney(detail) }}<template v-if="detail.note">（{{ detail.note }}）</template>。请核对后再操作。
      </p>

      <div v-if="detail && mode === 'detail'" class="ledger-stack">
        <dl class="transaction-detail">
          <dt>{{ detail.debitAmountMinor ? '原币还款' : '金额' }}</dt>
          <dd class="ledger-amount">{{ ledgerMoney(detail.amountMinor, detail.currency) }}</dd>
          <template v-if="detail.kind === 'transfer' && detail.debitAmountMinor">
            <dt>人民币扣款</dt><dd>{{ ledgerMoney(detail.debitAmountMinor) }}</dd>
            <dt>汇率</dt><dd>1 {{ detail.currency }} = {{ detail.exchangeRate }} CNY</dd>
          </template>
          <dt>类型与分类</dt><dd>{{ describe(detail) }}</dd>
          <dt>账户</dt><dd>{{ describeAccounts(detail) }}</dd>
          <dt>日期</dt><dd>{{ detail.date }}</dd>
          <template v-if="detail.kind === 'refund'">
            <dt>原支出</dt>
            <dd>
              <button class="ledger-button" type="button" :disabled="busy" @click="emit('openTransaction', detail.originalExpenseId)">
                查看原支出<template v-if="refundOrigin"> · {{ refundOrigin.date }}</template>
              </button>
            </dd>
          </template>
          <template v-if="detail.note"><dt>备注</dt><dd>{{ detail.note }}</dd></template>
          <template v-if="reconciledAccountNames.length"><dt>对账状态</dt><dd>已在 {{ reconciledAccountNames.join('、') }} 完成对账</dd></template>
        </dl>
        <div v-if="deleting && reconciledAccountNames.length" class="reconcile-warn" role="alert">
          <strong>此流水已在「{{ reconciledAccountNames.join('、') }}」完成对账</strong>
          <p>删除后会影响已核平余额，确认继续删除吗？</p>
        </div>
        <div class="ledger-actions">
          <template v-if="deleting">
            <button class="ledger-button" type="button" :disabled="busy" @click="deleting = false">取消删除</button>
            <button class="ledger-button ledger-button-danger" type="button" :disabled="busy" @click="remove">确认删除</button>
          </template>
          <template v-else>
            <button class="ledger-button ledger-button-danger" type="button" :disabled="busy" @click="deleting = true">删除</button>
            <button v-if="detail.kind === 'expense' && refundedMinor < detail.amountMinor" class="ledger-button" type="button" :disabled="busy" @click="startRefund(detail)">记录退款</button>
            <button class="ledger-button ledger-button-primary" type="button" :disabled="busy" @click="startEditing(detail)">编辑</button>
          </template>
        </div>
      </div>

      <template v-else-if="buildingAccount">
        <p class="ledger-muted">创建一个账户后继续记账。</p>
        <LedgerAccountForm
          :today="book.today"
          :default-date="date"
          :accounts="accounts"
          :income-only="kind === 'income' || isForeignRepayment"
          @busy="accountBusy = $event"
          @saved="added"
          @cancel="buildingAccount = false"
        />
      </template>

      <form v-else class="ledger-form-grid" @submit.prevent="save">
        <label v-if="!isForeignRepayment || (!repaymentAccountId && mode === 'create')" class="ledger-field" :class="{ 'ledger-span': isForeignRepayment }">
          类型
          <select v-model="kind" :disabled="busy || mode !== 'create' || Boolean(repaymentAccountId)">
            <option value="expense">支出</option>
            <option value="income">收入</option>
            <option value="transfer">{{ repaymentAccountId ? '还款' : '转账' }}</option>
            <option v-if="kind === 'refund'" value="refund">退款</option>
          </select>
        </label>
        <label v-if="!isForeignRepayment" class="ledger-field">
          金额（{{ amountUnit }}）
          <input v-model="amount" type="text" :inputmode="amountCurrency === 'JPY' ? 'numeric' : 'decimal'"
            :placeholder="amountCurrency === 'JPY' ? '0' : '0.00'" required :disabled="busy">
        </label>
        <template v-if="kind === 'transfer'">
          <label class="ledger-field">
            {{ isForeignRepayment ? '还款账户（人民币）' : '转出账户' }}
            <select v-model="fromAccountId" required :disabled="busy">
              <option value="" disabled>选择转出账户</option>
              <option v-for="item in fromAccounts" :key="item.id" :value="item.id">{{ ledgerAccountLabel(item) }}</option>
            </select>
          </label>
          <label class="ledger-field">
            {{ isForeignRepayment ? '信用卡账户' : '转入账户' }}
            <select v-model="toAccountId" required :disabled="busy || Boolean(repaymentAccountId)">
              <option value="" disabled>选择转入账户</option>
              <option v-for="item in toAccounts" :key="item.id" :value="item.id">{{ ledgerAccountLabel(item) }}</option>
            </select>
          </label>
          <button v-if="!fromAccounts.length || !toAccounts.length" class="ledger-button ledger-span" type="button" :disabled="busy" @click="buildingAccount = true">创建另一个账户</button>
          <template v-if="isForeignRepayment">
            <label class="ledger-field">
              还款金额（{{ amountUnit }}）
              <input v-model="amount" type="text" :inputmode="amountCurrency === 'JPY' ? 'numeric' : 'decimal'" required :disabled="busy">
            </label>
            <label class="ledger-field">
              汇率（1 {{ amountCurrency }} 折合多少 CNY）
              <input v-model="exchangeRate" type="text" inputmode="decimal" required :disabled="busy">
            </label>
          </template>
        </template>
        <template v-else>
          <p v-if="kind === 'refund' && original && original.kind !== 'transfer'" class="ledger-empty ledger-span repayment-preview">
            原支出分类 · {{ categoryName(original.categoryId) }}
            <template v-if="mode === 'refund'"> · 最多可退 {{ ledgerMoney(original.amountMinor - refundedMinor, original.currency) }}</template>
          </p>
          <label v-else class="ledger-field">
            分类
            <select v-model="categoryId" required :disabled="busy">
              <option value="" disabled>选择分类</option>
              <option v-for="item in usableCategories" :key="item.id" :value="item.id">{{ item.name }}</option>
            </select>
          </label>
          <label v-if="usableAccounts.length" class="ledger-field" :class="{ 'ledger-span': kind === 'refund' }">
            {{ kind === 'refund' ? '退款到账账户' : '账户' }}
            <select v-model="accountId" required :disabled="busy">
              <option v-for="item in usableAccounts" :key="item.id" :value="item.id">{{ ledgerAccountLabel(item) }}</option>
            </select>
          </label>
          <div v-else class="ledger-field">
            账户
            <button class="ledger-button" type="button" :disabled="busy" @click="buildingAccount = true">先创建账户</button>
          </div>
        </template>
        <label class="ledger-field ledger-span">
          {{ isForeignRepayment ? '还款日期' : '日期' }}
          <input v-model="date" type="date" :min="earliestDate" :max="book.today" required :disabled="busy">
        </label>
        <dl v-if="preview?.kind === 'transfer' && preview.debitAmountMinor" class="ledger-summary ledger-summary-two ledger-span" role="status">
          <div><dt>人民币扣款</dt><dd>{{ ledgerMoney(preview.debitAmountMinor) }}</dd></div>
          <div>
            <dt>还款后待还</dt><dd>{{ ledgerMoney(preview.debtAfterMinor, preview.currency) }}</dd>
            <small class="ledger-muted">原待还 {{ ledgerMoney(preview.debtBeforeMinor, preview.currency) }}</small>
            <small v-if="preview.offsetAfterMinor > 0" class="ledger-muted"> · 可抵扣 {{ ledgerMoney(preview.offsetAfterMinor, preview.currency) }}</small>
          </div>
        </dl>
        <p v-else-if="preview?.kind === 'transfer'" class="ledger-empty ledger-span repayment-preview" role="status">
          待还 {{ ledgerMoney(preview.debtBeforeMinor) }} → {{ ledgerMoney(preview.debtAfterMinor) }}
          <template v-if="preview.offsetAfterMinor > 0"> · 还款后可抵扣 {{ ledgerMoney(preview.offsetAfterMinor) }}</template>
        </p>
        <p v-if="repaymentAccountId && !isForeignRepayment && transferTarget?.preset !== 'personal_debt'" class="ledger-muted ledger-span repayment-preview">分期手续费可另记为「手续费与利息」支出。</p>
        <div v-if="preview?.kind === 'expense'" class="ledger-empty ledger-span repayment-preview" role="status">
          <div>分类可用 {{ ledgerMoney(preview.availableBeforeMinor) }} → {{ ledgerMoney(preview.availableAfterMinor) }}</div>
          <div v-if="preview.availableAfterMinor < 0" class="ledger-expense">超支 {{ ledgerMoney(-preview.availableAfterMinor) }}，仍可保存流水。</div>
          <div v-if="preview.budgetUsedMinor !== minorAmount">本笔占用预算 {{ ledgerMoney(preview.budgetUsedMinor) }}</div>
        </div>
        <p v-if="kind === 'expense' && amountCurrency !== 'CNY'" class="ledger-muted ledger-span repayment-preview">本笔支出按原币统计。</p>
        <p v-if="previewError" class="ledger-muted ledger-span repayment-preview" role="status">{{ previewError }}</p>
        <label class="ledger-field ledger-span">
          备注（可选）
          <textarea v-model="note" rows="2" :disabled="busy"></textarea>
        </label>
        <div v-if="needsReconcileEditWarning" class="reconcile-warn ledger-span" role="alert">
          <strong>此流水已在「{{ reconciledAccountNames.join('、') }}」完成对账</strong>
          <p>修改金额、日期、账户或汇率后，系统会清除受影响账户的「已对账」标记以便下次复核（仅修改备注或分类不受影响）。</p>
          <label class="reconcile-warn-check">
            <input v-model="reconcileConfirmed" type="checkbox" :disabled="busy">
            <span>我已了解，确认保存修改</span>
          </label>
        </div>
        <div class="ledger-actions ledger-span">
          <button v-if="mode === 'edit' || mode === 'refund'" class="ledger-button" type="button" :disabled="busy" @click="mode = 'detail'; errorMessage = ''">返回详情</button>
          <button class="ledger-button ledger-button-primary" type="submit" :disabled="busy || (needsReconcileEditWarning && !reconcileConfirmed) || (kind === 'transfer' ? !fromAccountId || !toAccountId : !usableAccounts.length)">
            {{ saving ? '保存中…' : kind === 'refund' ? '保存退款' : repaymentAccountId || isForeignRepayment ? '保存还款' : '保存流水' }}
          </button>
        </div>
      </form>

      <section v-if="refunds.length" class="refund-history" aria-label="关联退款">
        <h3>关联退款 · {{ ledgerMoney(refundedMinor, original?.currency ?? detail?.currency) }}</h3>
        <ul class="ledger-list">
          <li v-for="entry in refunds" :key="entry.id">
            <button class="ledger-row" type="button" :disabled="busy" @click="emit('openTransaction', entry.id)">
              <span><strong>{{ entry.date }}</strong><small>{{ describeAccounts(entry) }}</small></span>
              <strong class="ledger-amount">{{ ledgerMoney(entry.amountMinor, entry.currency) }}</strong>
            </button>
          </li>
        </ul>
      </section>
    </template>
  </LedgerDialog>
</template>

<style scoped>
.transaction-detail {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 0.5rem 1rem;
  margin: 0;
}

.transaction-detail dt {
  color: var(--ink-soft);
}

.transaction-detail dd {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.repayment-preview {
  margin: 0;
}

.refund-history {
  margin-top: 1rem;
  border-top: 1px solid var(--line);
}

.refund-history h3 {
  margin: 0.75rem 0 0.25rem;
  font-size: 0.95rem;
}

.reconcile-warn {
  padding: 0.65rem 0.8rem;
  border: 1px solid #e6d1a8;
  border-radius: 8px;
  background: #faf1e1;
  color: var(--warning);
  font-size: 0.88rem;
}

.reconcile-warn p {
  margin: 0.25rem 0 0;
}

.reconcile-warn-check {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  margin-top: 0.45rem;
  color: var(--ink);
  font-weight: 600;
}

.reconcile-warn-check input {
  accent-color: var(--warning);
}
</style>
