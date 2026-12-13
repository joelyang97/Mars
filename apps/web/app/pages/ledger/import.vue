<script setup lang="ts">
import type { LedgerAccount, LedgerKind, LedgerTransaction } from '~/utils/ledger'
import { ledgerAccountLabel, ledgerError, ledgerKindLabels, ledgerMoney, ledgerTransactionAccounts, ledgerTransactionLabel, ledgerTransactionMoney } from '~/utils/ledger'
import type { ImportInput, ImportSource, LedgerImportBatch, LedgerImportClosing, LedgerImportPreview, LedgerImportResult, LedgerImportRow, Statement, StatementEntry } from '~/utils/ledger-import'
import { importChunks, importSources, readLedgerStatement } from '~/utils/ledger-import'

definePageMeta({ middleware: 'auth' })
useHead({ title: '导入账单 · Mars' })

const route = useRoute()
const api = useLedger()
const { data: options, error: optionsError, refresh: refreshOptions } = await useAsyncData('ledger:import-options', async (_app, { signal }) => {
  const [accounts, categories] = await Promise.all([api.accounts(signal), api.categories(signal)])
  return { accounts: accounts.accounts, categories: categories.categories, today: accounts.book.today }
})

type Step = 'file' | 'mapping' | 'review' | 'done'
type Filter = 'all' | 'review' | 'blocked'
interface Edit {
  kind?: LedgerKind
  accountId?: string
  counterId?: string
  categoryId?: string
  original?: string
  exchangeRate?: string
  accepted?: boolean
  action?: LedgerImportRow['action']
  targetId?: string
  expectedVersion?: number
}
interface CommitRequest { batch: LedgerImportBatch; token: string; operationId: string }

const steps: { id: Step; label: string }[] = [
  { id: 'file', label: '选择文件' }, { id: 'mapping', label: '映射账户' }, { id: 'review', label: '核对并导入' },
]
const step = ref<Step>('file')
const source = ref<ImportSource>('wechat')
const file = shallowRef<File>()
const password = ref('')
const reading = ref(false)
const statement = shallowRef<Statement>()
const mappings = reactive(new Map<string, string>())
const checkedOpening = reactive(new Set<string>())
const edits = reactive(new Map<string, Edit>())
const excluded = reactive(new Set<string>())
const accounts = computed(() => options.value?.accounts || [])
const activeAccounts = computed(() => accounts.value.filter(account => !account.archived))
const categories = computed(() => options.value?.categories || [])
const spendCategory = ref('')
const incomeCategory = ref('')
const chunks = shallowRef<string[][]>([])
const batchIndex = ref(0)
const filter = ref<Filter>('all')
const expanded = ref('')
const currentPreview = shallowRef<LedgerImportPreview>()
const previewedBatch = shallowRef<LedgerImportBatch>()
const previewing = ref(false)
const submitting = ref(false)
const retryCommit = shallowRef<CommitRequest>()
const error = ref('')
const importResult = ref<LedgerImportResult>({ created: 0, updated: 0, linked: 0 })
const skipped = ref(0)
const submittedKeys = reactive(new Set<string>())
const skippedKeys = reactive(new Set<string>())
const affectedAccountIds = reactive(new Set<string>())
const affectedAccounts = computed(() => accounts.value.filter(account => affectedAccountIds.has(account.id)))
const settledBatch = ref(false)
const originalSearchMonth = ref('')
const originalSearchTarget = ref('')
const originalSearchResults = shallowRef<LedgerTransaction[]>([])
const originalSearchCursor = ref<string | null>(null)
const searching = ref(false)
const originalSearchError = ref('')
let previewGeneration = 0

const sourceInfo = computed(() => importSources[source.value])
const allRows = computed(() => statement.value?.rows || [])
const allByKey = computed(() => new Map(allRows.value.map(row => [row.key, row])))
const displayedRows = computed(() => (chunks.value[batchIndex.value] || []).flatMap(key => {
  const row = allByKey.value.get(key)
  return row ? [row] : []
}))
const accountById = computed(() => new Map(accounts.value.map(account => [account.id, account])))
const categoriesOf = (kind: string) => categories.value.filter(category => category.kind === kind && !category.archived)
const accountName = (id: string | undefined) => (id && accountById.value.get(id)?.name) || '待映射账户'
const balance = (amount: number, account: LedgerAccount | undefined) => account?.kind === 'credit'
  ? (amount < 0 ? '待还 ' : '可抵扣 ') + ledgerMoney(Math.abs(amount), account.currency)
  : ledgerMoney(amount, account?.currency)
const signed = (amount: number, currency: StatementEntry['currency']) => (amount > 0 ? '+' : '') + ledgerMoney(amount, currency)

const funding = computed(() => {
  const labels = new Map<string, { currency: StatementEntry['currency']; oldest: string }>()
  for (const row of allRows.value) {
    if (row.skipped || !row.date || !row.amountMinor) continue
    for (const name of [row.funding, row.counterFunding]) {
      if (!name) continue
      const key = fundingKey(name, row.currency)
      const previous = labels.get(key)
      if (!previous || row.date < previous.oldest) labels.set(key, { currency: row.currency, oldest: row.date })
    }
  }
  return Array.from(labels, ([key, fields]) => ({ key, name: key.slice(4), ...fields }))
})

function fundingKey(name: string, currency: StatementEntry['currency']): string {
  return currency + ':' + name
}

function guessedAccount(name: string, currency: StatementEntry['currency']): string {
  const preset = /花呗/.test(name) ? 'huabei' : /白条/.test(name) ? 'jd_baitiao' :
    /零钱$/.test(name) ? 'wechat_balance' : name === '余额' && source.value === 'alipay' ? 'alipay_balance' : ''
  const tail = /(?:\((\d{4})\)|尾号\s*(\d{4}))/.exec(name)
  const digits = tail?.[1] || tail?.[2]
  const matches = activeAccounts.value.filter(account => account.currency === currency && (
    preset && account.preset === preset || digits && account.name.includes(digits)
  ))
  return matches.length === 1 ? matches[0]?.id || '' : ''
}

function defaultCategory(kind: 'expense' | 'income', name: string): string {
  const list = categoriesOf(kind)
  return list.find(category => category.name === name)?.id || list[0]?.id || ''
}

function clearFile() {
  file.value = undefined
  statement.value = undefined
  password.value = ''
  error.value = ''
}

function setFile(event: Event) {
  if (!(event.target instanceof HTMLInputElement)) return
  file.value = event.target.files?.[0]
  error.value = ''
}

async function openFile() {
  if (!file.value || reading.value) return
  if (!options.value || activeAccounts.value.length === 0) {
    error.value = '导入前请先建立至少一个未归档账户。'
    return
  }
  reading.value = true
  error.value = ''
  try {
    statement.value = await readLedgerStatement(file.value, source.value, password.value)
    password.value = ''
    mappings.clear()
    checkedOpening.clear()
    edits.clear()
    excluded.clear()
    submittedKeys.clear()
    skippedKeys.clear()
    affectedAccountIds.clear()
    currentPreview.value = undefined
    previewedBatch.value = undefined
    chunks.value = []
    batchIndex.value = 0
    settledBatch.value = false
    importResult.value = { created: 0, updated: 0, linked: 0 }
    skipped.value = 0
    for (const item of funding.value) mappings.set(item.key, guessedAccount(item.name, item.currency))
    spendCategory.value = defaultCategory('expense', '其他支出')
    incomeCategory.value = defaultCategory('income', '其他收入')
    step.value = 'mapping'
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取该账单。'
  } finally {
    reading.value = false
  }
}

function jump(to: Step) {
  if (reading.value || submitting.value || retryCommit.value || step.value === 'done' || to === step.value) return
  if ((to !== 'file' && !statement.value) || (to === 'review' && chunks.value.length === 0)) return
  error.value = ''
  step.value = to
}

function patchEdit(key: string, partial: Edit) {
  edits.set(key, { ...edits.get(key), ...partial })
}

function changeRow(key: string, partial: Edit) {
  patchEdit(key, { action: undefined, targetId: undefined, expectedVersion: undefined, ...partial })
}

function changeValue(event: Event): string {
  return event.target instanceof HTMLSelectElement || event.target instanceof HTMLInputElement ? event.target.value : ''
}

function primaryAccount(row: StatementEntry): string {
  return edits.get(row.key)?.accountId ?? mappings.get(fundingKey(row.funding, row.currency)) ?? ''
}

function counterAccount(row: StatementEntry): string {
  return edits.get(row.key)?.counterId ?? mappings.get(fundingKey(row.counterFunding || '', row.currency)) ?? ''
}

function requiresExchangeRate(row: StatementEntry): boolean {
  const account = accountById.value.get(primaryAccount(row))
  const counter = accountById.value.get(counterAccount(row))
  return !!account && !!counter && account.currency !== counter.currency
}

function changeRowAccount(row: StatementEntry, partial: Pick<Edit, 'accountId' | 'counterId'>) {
  changeRow(row.key, partial)
  if (!requiresExchangeRate(row)) patchEdit(row.key, { exchangeRate: undefined })
}

function chosenKind(row: StatementEntry): LedgerKind | undefined {
  return edits.get(row.key)?.kind ?? row.kind
}

const openingRisks = computed(() => {
  const risks = new Set<string>()
  for (const row of allRows.value) {
    if (row.skipped || !row.date || !row.amountMinor) continue
    for (const id of [primaryAccount(row), counterAccount(row)]) {
      const account = accountById.value.get(id)
      if (account && account.openingAmountMinor !== 0 && row.date === account.openingDate) risks.add(id)
    }
  }
  return risks
})

const openingRisk = (id: string) => openingRisks.value.has(id) && !checkedOpening.has(id)

const openingWarnings = computed(() => activeAccounts.value.filter(account => openingRisk(account.id)))

function toWire(row: StatementEntry, bypassLocalReview = false): LedgerImportRow | undefined {
  const kind = chosenKind(row)
  const edit = edits.get(row.key)
  if (row.skipped || !kind || !row.date || !row.amountMinor || row.issue && !edit?.accepted && !bypassLocalReview) return
  const account = primaryAccount(row)
  const counter = counterAccount(row)
  const input: ImportInput = { date: row.date, amountMinor: row.amountMinor, kind, note: row.note }
  let originalKey: string | undefined
  if (kind === 'transfer') {
    input.fromAccountId = row.direction === 'in' ? counter : account
    input.toAccountId = row.direction === 'in' ? account : counter
    if (requiresExchangeRate(row) && edit?.exchangeRate) input.exchangeRate = edit.exchangeRate
  } else {
    input.accountId = account
    if (kind === 'refund') {
      const original = edit?.original
      if (original?.startsWith('saved:')) input.originalExpenseId = original.slice(6)
      else originalKey = original?.startsWith('import:') ? original.slice(7) : row.originalKey
    } else {
      input.categoryId = edit?.categoryId ?? (kind === 'expense' ? spendCategory.value : incomeCategory.value)
    }
  }
  if (!account || kind === 'transfer' && !counter) return
  const selected = !excluded.has(row.key) && !openingRisk(account) && !openingRisk(counter)
  return { key: row.key, digest: row.digest, currency: row.currency, input, originalKey, action: edit?.action,
    targetId: edit?.targetId, expectedVersion: edit?.expectedVersion, selected }
}

const closing = computed<LedgerImportClosing | undefined>(() => {
  const value = statement.value?.closing
  if (!value || !options.value || value.date > options.value.today) return
  const row = allRows.value.find(item => item.date === value.date && item.balanceMinor === value.amountMinor)
  const accountId = row ? primaryAccount(row) : ''
  if (accountId) return { accountId, date: value.date, amountMinor: value.amountMinor }
})

const batch = computed<LedgerImportBatch>(() => ({
  rows: displayedRows.value.flatMap(row => {
    const wire = toWire(row)
    return wire ? [wire] : []
  }),
  closing: closing.value,
}))

function beginReview() {
  if (!chunks.value.length) {
    const order = [...allRows.value].sort((a, b) => Number(a.kind === 'refund') - Number(b.kind === 'refund'))
    const placeholder = 'x'.repeat(36)
    const sizes = order.map(row => toWire(row, true) || {
      key: row.key, digest: row.digest, currency: row.currency,
      input: { kind: row.kind || 'expense', date: row.date, amountMinor: row.amountMinor, note: row.note, accountId: placeholder },
      selected: false,
    })
    chunks.value = importChunks(sizes, closing.value)
  }
  error.value = ''
  step.value = 'review'
}

async function updatePreview(signal?: AbortSignal) {
  const generation = ++previewGeneration
  previewedBatch.value = undefined
  if (step.value !== 'review' || settledBatch.value || batch.value.rows.length === 0) {
    currentPreview.value = undefined
    previewing.value = false
    return
  }
  const requestedBatch = batch.value
  previewing.value = true
  try {
    const result = await api.previewImport(requestedBatch, signal)
    if (generation === previewGeneration) {
      currentPreview.value = result
      previewedBatch.value = requestedBatch
    }
  } catch (cause) {
    if (!signal?.aborted && generation === previewGeneration) {
      currentPreview.value = undefined
      error.value = ledgerError(cause, '无法预览账单，请重试。')
    }
  } finally {
    if (generation === previewGeneration) previewing.value = false
  }
}

watch([batch, step, settledBatch], (_value, _old, cleanup) => {
  const controller = new AbortController()
  cleanup(() => controller.abort())
  if (retryCommit.value || submitting.value) return
  void updatePreview(controller.signal)
})

const statuses = computed(() => new Map(currentPreview.value?.rows.map(row => [row.key, row]) || []))
const wireRows = computed(() => new Map(batch.value.rows.map(row => [row.key, row])))
const readyCount = computed(() => currentPreview.value?.rows.filter(row => row.ready && wireRows.value.get(row.key)?.selected).length || 0)

function rowState(row: StatementEntry): string {
  if (submittedKeys.has(row.key)) return '已提交'
  if (row.skipped || statuses.value.get(row.key)?.status === 'duplicate') return '跳过'
  if (row.issue && !edits.get(row.key)?.accepted) return row.reviewable ? '待确认' : '暂不可导入'
  if (!primaryAccount(row) || chosenKind(row) === 'transfer' && !counterAccount(row)) return '待确认'
  if (openingRisk(primaryAccount(row)) || openingRisk(counterAccount(row))) return '待确认'
  const result = statuses.value.get(row.key)
  if (!result) return previewing.value ? '核对中' : '待确认'
  if (result.status === 'blocked') return result.issue === 'refund_original' ? '待确认' : '暂不可导入'
  if (result.status === 'link') return '关联'
  if (result.status === 'match' || result.status === 'update' && !result.ready) return '待确认'
  return result.status === 'update' ? '更新' : '新增'
}

const awaitingCount = computed(() => displayedRows.value.filter(row => rowState(row) === '待确认').length)
const blockedCount = computed(() => displayedRows.value.filter(row => rowState(row) === '暂不可导入').length)
const visibleRows = computed(() => displayedRows.value.filter(row => filter.value === 'all' ||
  rowState(row) === (filter.value === 'review' ? '待确认' : '暂不可导入')))

function rowIssue(row: StatementEntry): string {
  if (row.issue && (!edits.get(row.key)?.accepted || row.skipped)) return row.issue
  if (statuses.value.get(row.key)?.status === 'duplicate') return '这笔账单流水已处理'
  if (!primaryAccount(row)) return '请选择实际扣款或到账账户'
  if (chosenKind(row) === 'transfer' && !counterAccount(row)) return '请选择转账的另一方账户'
  if (openingRisk(primaryAccount(row)) || openingRisk(counterAccount(row))) return '请先核对这段流水是否已包含在期初余额中'
  switch (statuses.value.get(row.key)?.issue) {
    case 'before_opening': return '早于账户期初日，请先在账户页校准，再刷新账户。'
    case 'refund_original': return '请选择对应的原支出'
    case 'refund_limit': return '所选退款合计超过原支出金额，请调整本批选择'
    case 'currency': return '账单与账户的记账币种不匹配'
    case 'same_target': return '同批已有一行选中这笔账本流水'
    case 'missing_target': return '匹配项已变化，请重新选择'
    case 'kind_changed': return '同号流水的交易类型发生变化，请先核对账本'
    case 'invalid_fields': return '请核对日期、账户、分类及汇率'
    case 'ledger_rules': return '账户、分类或退款不符合现有记账规则'
    default: return ''
  }
}

function setSelected(key: string, event: Event) {
  if (event.target instanceof HTMLInputElement && event.target.checked) excluded.delete(key)
  else excluded.add(key)
}

function chooseAction(key: string, action: 'link' | 'update', target: LedgerTransaction) {
  excluded.delete(key)
  patchEdit(key, { action, targetId: target.id, expectedVersion: target.version })
}

function similarOriginals(row: StatementEntry) {
  return allRows.value.filter(other => other.key !== row.key && chosenKind(other) === 'expense' && !other.skipped &&
    other.date <= row.date && other.currency === row.currency && other.amountMinor >= row.amountMinor).slice(0, 30)
}

function openDetails(row: StatementEntry) {
  expanded.value = expanded.value === row.key ? '' : row.key
  originalSearchMonth.value = row.date.slice(0, 7)
  originalSearchTarget.value = ''
  originalSearchError.value = ''
  originalSearchCursor.value = null
  originalSearchResults.value = []
}

async function findOriginal(row: StatementEntry, more = false) {
  searching.value = true
  originalSearchError.value = ''
  try {
    const result = await api.transactions({ month: originalSearchMonth.value, kind: 'expense',
      currency: row.currency, cursor: more ? originalSearchCursor.value || undefined : undefined })
    if (expanded.value !== row.key) return
    originalSearchResults.value = [...(more ? originalSearchResults.value : []),
      ...result.transactions.filter(item => item.date <= row.date && item.amountMinor >= row.amountMinor)]
    originalSearchTarget.value = row.key
    originalSearchCursor.value = result.nextCursor
  } catch (cause) {
    if (expanded.value === row.key) originalSearchError.value = ledgerError(cause, '无法查找原支出。')
  } finally {
    searching.value = false
  }
}

function originalOptions(row: StatementEntry) {
  const options = [...(statuses.value.get(row.key)?.originals || []),
    ...(originalSearchTarget.value === row.key ? originalSearchResults.value : [])]
  return [...new Map(options.map(item => [item.id, item])).values()]
}

function existingAccountLabel(row: StatementEntry): string {
  const existing = statuses.value.get(row.key)?.existing
  return existing ? ledgerTransactionAccounts(existing, accounts.value) : ''
}

function rowAmount(row: StatementEntry): number {
  const kind = chosenKind(row)
  return kind === 'expense' || kind === 'transfer' && row.direction !== 'in' || !kind && row.direction === 'out'
    ? -row.amountMinor : row.amountMinor
}

function recordSkipped() {
  for (const row of displayedRows.value) {
    if (rowState(row) === '跳过' && !skippedKeys.has(row.key)) {
      skippedKeys.add(row.key)
      skipped.value++
    }
  }
}

function nextBatch() {
  recordSkipped()
  if (batchIndex.value + 1 >= chunks.value.length) {
    step.value = 'done'
    return
  }
  batchIndex.value++
  currentPreview.value = undefined
  settledBatch.value = false
  expanded.value = ''
  filter.value = 'all'
  error.value = ''
}

function statusCode(cause: unknown) {
  return typeof cause === 'object' && cause !== null && 'statusCode' in cause ? cause.statusCode : undefined
}

async function submit() {
  if (submitting.value || !retryCommit.value && (previewedBatch.value !== batch.value || !currentPreview.value || !readyCount.value)) return
  const preview = currentPreview.value
  const request = retryCommit.value || { batch: batch.value, token: preview?.token || '', operationId: crypto.randomUUID() }
  const submitted = request.batch.rows.filter(row => row.selected && preview?.rows.some(item => item.key === row.key && item.ready))
  submitting.value = true
  error.value = ''
  try {
    const result = await api.commitImport(request)
    retryCommit.value = undefined
    for (const row of submitted) submittedKeys.add(row.key)
    for (const impact of preview?.balances || []) affectedAccountIds.add(impact.accountId)
    importResult.value.created += result.created
    importResult.value.updated += result.updated
    importResult.value.linked += result.linked
    recordSkipped()
    settledBatch.value = true
    await refreshOptions()
    if (batchIndex.value + 1 >= chunks.value.length) step.value = 'done'
  } catch (cause) {
    const status = statusCode(cause)
    retryCommit.value = typeof status !== 'number' || status >= 500 ? request : undefined
    error.value = ledgerError(cause, retryCommit.value ? '未能确认提交结果，请使用同一次操作重试。' : '导入未成功，请核对账单后重试。')
    if (status === 409) await updatePreview()
  } finally {
    submitting.value = false
  }
}

const unsubmitted = computed(() => allRows.value.length - submittedKeys.size - skippedKeys.size)
</script>

<template>
  <LedgerShell title="导入账单">
    <template #action>
      <NuxtLink class="ledger-button" :to="{ path: '/ledger', query: route.query }">返回流水</NuxtLink>
    </template>

    <nav class="import-steps" aria-label="导入步骤">
      <button v-for="item in steps" :key="item.id" class="ledger-button" type="button"
        :aria-current="step === item.id ? 'step' : undefined"
        :disabled="step === 'done' || submitting || !!retryCommit || item.id !== 'file' && !statement || item.id === 'review' && !chunks.length"
        @click="jump(item.id)">{{ item.label }}</button>
    </nav>
    <p v-if="error" class="ledger-error" role="alert">{{ error }}</p>
    <p v-if="optionsError" class="ledger-error" role="alert">{{ ledgerError(optionsError, '无法加载账户和分类。') }}
      <button class="ledger-button" type="button" @click="refreshOptions()">重试</button>
    </p>

    <section v-if="step === 'file'" class="ledger-stack">
      <div class="import-card ledger-stack">
        <h2>选择账单来源</h2>
        <label class="ledger-field import-field">渠道
          <select v-model="source" :disabled="reading" @change="clearFile">
            <option v-for="(item, key) in importSources" :key="key" :value="key">{{ item.label }}</option>
          </select>
        </label>
        <p class="ledger-muted">{{ sourceInfo.guide }}</p>
        <label class="ledger-field import-field">选择账单文件
          <input :key="source" type="file" :accept="sourceInfo.accept" :disabled="reading" @change="setFile">
        </label>
        <label v-if="source === 'bocom'" class="ledger-field import-field">PDF 打开密码（如有）
          <input v-model="password" type="password" autocomplete="off" :disabled="reading">
        </label>
      </div>
      <div class="import-footer">
        <p class="ledger-muted">文件在浏览器中读取。</p>
        <button class="ledger-button ledger-button-primary" type="button" :disabled="!file || reading || !!optionsError" @click="openFile">
          {{ reading ? '正在读取…' : '读取账单' }}
        </button>
      </div>
      <p v-if="!activeAccounts.length"><NuxtLink to="/ledger/accounts" target="_blank">去账户与分类建立账户</NuxtLink> ·
        <button class="ledger-button" type="button" @click="refreshOptions()">刷新账户</button>
      </p>
    </section>

    <section v-else-if="step === 'mapping'" class="ledger-stack">
      <div class="import-card ledger-stack">
        <div class="ledger-section-head"><h2>选择实际扣款或到账账户</h2><span class="ledger-muted">{{ file?.name }}</span></div>
        <label v-for="item in funding" :key="item.key" class="ledger-field import-mapping">
          <span>{{ item.name }} · {{ item.currency }}</span>
          <select :value="mappings.get(item.key) || ''" @change="mappings.set(item.key, changeValue($event))">
            <option value="">请选择账户</option>
            <option v-for="account in activeAccounts.filter(a => a.currency === item.currency)" :key="account.id" :value="account.id">
              {{ ledgerAccountLabel(account) }}
            </option>
          </select>
        </label>
        <div class="import-mapping">
          <label class="ledger-field">本批未分类支出
            <select v-model="spendCategory"><option value="">请选择</option>
              <option v-for="category in categoriesOf('expense')" :key="category.id" :value="category.id">{{ category.name }}</option>
            </select>
          </label>
          <label class="ledger-field">本批未分类收入
            <select v-model="incomeCategory"><option value="">请选择</option>
              <option v-for="category in categoriesOf('income')" :key="category.id" :value="category.id">{{ category.name }}</option>
            </select>
          </label>
        </div>
        <p class="ledger-muted">已匹配的流水保留账本分类和手写备注。</p>
        <div class="ledger-actions">
          <NuxtLink to="/ledger/accounts" target="_blank">管理账户与分类</NuxtLink>
          <button class="ledger-button" type="button" @click="refreshOptions()">刷新账户与分类</button>
        </div>
      </div>
      <div class="import-footer">
        <button class="ledger-button" type="button" @click="jump('file')">上一步</button>
        <button class="ledger-button ledger-button-primary" type="button" @click="beginReview">预览流水</button>
      </div>
    </section>

    <section v-else-if="step === 'review'" class="ledger-stack" :aria-busy="previewing || submitting">
      <div v-if="openingWarnings.length" class="import-card ledger-stack">
        <h2>核对期初余额</h2>
        <label v-for="account in openingWarnings" :key="account.id" class="import-check">
          <input type="checkbox" :disabled="!!retryCommit || submitting" @change="checkedOpening.add(account.id)">
          <span>已核对 {{ account.name }} 的期初余额未包含本次要导入的流水。期初日 {{ account.openingDate }} · {{ ledgerMoney(account.openingAmountMinor, account.currency) }}</span>
        </label>
        <div class="ledger-actions">
          <NuxtLink to="/ledger/accounts" target="_blank">校准期初日和金额</NuxtLink>
          <button class="ledger-button" type="button" @click="refreshOptions()">刷新账户</button>
        </div>
      </div>

      <div class="import-review">
        <div class="import-card">
          <div class="ledger-section-head">
            <h2>核对流水</h2>
            <span class="ledger-muted">{{ file?.name }}<template v-if="chunks.length > 1"> · 第 {{ batchIndex + 1 }} / {{ chunks.length }} 批</template></span>
          </div>
          <div class="import-tabs" role="group" aria-label="流水状态">
            <button class="ledger-button" type="button" :aria-pressed="filter === 'all'" @click="filter = 'all'">全部 {{ displayedRows.length }}</button>
            <button class="ledger-button" type="button" :aria-pressed="filter === 'review'" @click="filter = 'review'">待确认 {{ awaitingCount }}</button>
            <button class="ledger-button" type="button" :aria-pressed="filter === 'blocked'" @click="filter = 'blocked'">暂不可导入 {{ blockedCount }}</button>
          </div>
          <p v-if="!visibleRows.length" class="ledger-muted">没有此状态的流水。</p>
          <article v-for="row in visibleRows" :key="row.key" class="import-line">
            <div class="import-line-main">
              <label v-if="statuses.get(row.key)?.ready && !settledBatch" class="import-check">
                <input type="checkbox" :aria-label="'选择第 ' + row.row + ' 行'" :checked="wireRows.get(row.key)?.selected"
                  :disabled="openingRisk(primaryAccount(row)) || openingRisk(counterAccount(row)) || submitting || !!retryCommit"
                  @change="setSelected(row.key, $event)">
              </label>
              <span v-else aria-hidden="true"></span>
              <div>
                <strong>{{ row.note || '账单第 ' + row.row + ' 行' }}</strong>
                <p class="ledger-muted">{{ row.date || '日期未知' }} · {{ accountName(primaryAccount(row)) }}</p>
                <p v-if="rowIssue(row)" class="ledger-muted">{{ rowIssue(row) }}</p>
              </div>
              <div class="import-line-end">
                <strong class="ledger-amount">{{ signed(rowAmount(row), row.currency) }}</strong>
                <div class="import-line-actions">
                  <span class="import-tag" :data-status="rowState(row)">{{ rowState(row) }}</span>
                  <button v-if="!row.skipped && rowState(row) !== '跳过' && !settledBatch" class="import-details" type="button"
                    :aria-expanded="expanded === row.key" :aria-controls="'import-line-' + row.key" @click="openDetails(row)">
                    {{ expanded === row.key ? '收起' : '核对' }}
                  </button>
                </div>
              </div>
            </div>

            <fieldset v-if="expanded === row.key" :id="'import-line-' + row.key" class="import-detail ledger-stack"
              :disabled="submitting || !!retryCommit" :aria-label="'核对第 ' + row.row + ' 行'">
              <template v-if="statuses.get(row.key)?.status === 'update'">
                <h3>同号流水的资金信息有变化</h3>
                <dl class="import-dl">
                  <dt>账本流水</dt><dd>{{ statuses.get(row.key)?.existing?.date }} · {{ ledgerMoney(statuses.get(row.key)?.existing?.amountMinor || 0, row.currency) }} ·
                    {{ existingAccountLabel(row) }}</dd>
                  <dt>本次账单</dt><dd>{{ row.date }} · {{ ledgerMoney(row.amountMinor, row.currency) }} · {{ accountName(primaryAccount(row)) }}<template v-if="chosenKind(row) === 'transfer'"> · {{ accountName(counterAccount(row)) }}</template></dd>
                </dl>
                <p class="ledger-muted">保留已有分类和手写备注。</p>
                <div class="ledger-actions">
                  <button class="ledger-button" type="button" @click="changeRow(row.key, {}); excluded.add(row.key)">暂不处理</button>
                  <button v-if="statuses.get(row.key)?.existing" class="ledger-button ledger-button-primary" type="button"
                    @click="chooseAction(row.key, 'update', statuses.get(row.key)!.existing!)">接受流水更新</button>
                </div>
              </template>
              <template v-else-if="statuses.get(row.key)?.status === 'match' || statuses.get(row.key)?.status === 'link'">
                <h3>找到可能重复的流水</h3>
                <div v-for="candidate in statuses.get(row.key)?.candidates" :key="candidate.id" class="ledger-actions">
                  <div>{{ candidate.date }} · {{ ledgerTransactionLabel(candidate, categories, accounts) }} · {{ ledgerTransactionMoney(candidate) }}
                    <p v-if="candidate.note" class="ledger-muted">{{ candidate.note }}</p>
                  </div>
                  <button class="ledger-button" type="button" @click="chooseAction(row.key, 'link', candidate)">关联已有流水</button>
                </div>
                <div class="ledger-actions">
                  <button class="ledger-button" type="button" @click="changeRow(row.key, { action: 'create' }); excluded.delete(row.key)">另记一笔</button>
                  <button class="ledger-button" type="button" @click="changeRow(row.key, {}); excluded.add(row.key)">暂不处理</button>
                </div>
              </template>
              <template v-else>
                <button v-if="statuses.get(row.key)?.issue === 'missing_target'" class="ledger-button" type="button" @click="changeRow(row.key, {})">重新匹配流水</button>
                <p v-if="row.issue && !row.reviewable" class="ledger-muted">{{ row.issue }}</p>
                <template v-else>
                  <label v-if="row.reviewable" class="import-check">
                    <input type="checkbox" :checked="edits.get(row.key)?.accepted" @change="changeRow(row.key, { accepted: !edits.get(row.key)?.accepted })">
                    <span>已核对这笔账单的金额和资金方向</span>
                  </label>
                  <div class="import-mapping">
                    <label class="ledger-field">流水类型
                      <select :value="chosenKind(row) || ''" @change="changeRow(row.key, { kind: changeValue($event) as LedgerKind, categoryId: undefined, exchangeRate: undefined, original: undefined })">
                        <option disabled value="">请选择</option>
                        <option v-for="(label, kind) in ledgerKindLabels" :key="kind" :value="kind"
                          :disabled="row.direction === 'in' && kind === 'expense' || row.direction === 'out' && (kind === 'refund' || kind === 'income')">{{ label }}</option>
                      </select>
                    </label>
                    <label class="ledger-field">{{ chosenKind(row) === 'transfer' ? (row.direction === 'in' ? '转入账户' : '转出账户') : '记账账户' }}
                      <select :value="primaryAccount(row)" @change="changeRowAccount(row, { accountId: changeValue($event) })">
                        <option value="">请选择</option>
                        <option v-for="account in accounts.filter(a => a.currency === row.currency && (!a.archived || chosenKind(row) === 'refund'))" :key="account.id" :value="account.id">{{ ledgerAccountLabel(account) }}</option>
                      </select>
                    </label>
                    <label v-if="chosenKind(row) === 'transfer'" class="ledger-field">{{ row.direction === 'in' ? '转出账户' : '转入账户' }}
                      <select :value="counterAccount(row)" @change="changeRowAccount(row, { counterId: changeValue($event) })">
                        <option value="">请选择</option>
                        <option v-for="account in activeAccounts.filter(a => a.id !== primaryAccount(row))" :key="account.id" :value="account.id">{{ ledgerAccountLabel(account) }}</option>
                      </select>
                    </label>
                    <label v-if="chosenKind(row) === 'transfer' && requiresExchangeRate(row)" class="ledger-field">每单位外币的人民币汇率
                      <input type="text" inputmode="decimal" :value="edits.get(row.key)?.exchangeRate || ''"
                        @change="changeRow(row.key, { exchangeRate: changeValue($event).trim() })">
                    </label>
                    <label v-if="chosenKind(row) === 'expense' || chosenKind(row) === 'income'" class="ledger-field">分类
                      <select :value="edits.get(row.key)?.categoryId || (chosenKind(row) === 'expense' ? spendCategory : incomeCategory)"
                        @change="changeRow(row.key, { categoryId: changeValue($event) })">
                        <option v-for="category in categoriesOf(chosenKind(row) || '')" :key="category.id" :value="category.id">{{ category.name }}</option>
                      </select>
                    </label>
                  </div>
                  <template v-if="chosenKind(row) === 'refund'">
                    <label class="ledger-field">关联原支出
                      <select :value="edits.get(row.key)?.original || ''" @change="changeRow(row.key, { original: changeValue($event) })">
                        <option value="">{{ row.originalKey ? '按账单所附原单关联' : '请选择原支出' }}</option>
                        <option v-for="item in originalOptions(row)" :key="item.id" :value="'saved:' + item.id">
                          {{ item.date }} · {{ item.note || ledgerTransactionLabel(item, categories, accounts) }} · {{ ledgerMoney(item.amountMinor, row.currency) }}
                        </option>
                        <option v-for="item in similarOriginals(row)" :key="item.key" :value="'import:' + item.key">
                          本文件 · {{ item.date }} · {{ item.note }} · {{ ledgerMoney(item.amountMinor, row.currency) }}
                        </option>
                      </select>
                    </label>
                    <div class="import-mapping">
                      <label class="ledger-field">按月份查找原支出<input v-model="originalSearchMonth" type="month"></label>
                      <button class="ledger-button" type="button" :disabled="!originalSearchMonth || searching" @click="findOriginal(row)">查找原支出</button>
                    </div>
                    <p v-if="originalSearchError" class="ledger-error" role="alert">{{ originalSearchError }}</p>
                    <button v-if="originalSearchCursor && originalSearchTarget === row.key" class="ledger-button" type="button"
                      :disabled="searching" @click="findOriginal(row, true)">加载更多原支出</button>
                  </template>
                  <p v-if="statuses.get(row.key)?.issue === 'before_opening'" class="ledger-muted">
                    <NuxtLink to="/ledger/accounts" target="_blank">去账户页校准</NuxtLink>
                  </p>
                </template>
              </template>
            </fieldset>
          </article>
        </div>

        <aside class="import-card ledger-stack" aria-label="账户余额影响" aria-live="polite">
          <h2>账户余额影响</h2>
          <p v-if="previewing" class="ledger-muted">正在重新预览…</p>
          <p v-else-if="!currentPreview?.balances.length" class="ledger-muted">选择可导入的流水后查看余额变化。</p>
          <div v-for="impact in currentPreview?.balances" :key="impact.accountId" class="import-impact">
            <div class="ledger-section-head"><strong>{{ accountName(impact.accountId) }}</strong>
              <span class="ledger-amount">{{ signed(impact.afterMinor - impact.beforeMinor, impact.currency) }}</span>
            </div>
            <dl class="import-dl">
              <dt>当前余额</dt><dd>{{ balance(impact.beforeMinor, accountById.get(impact.accountId)) }}</dd>
              <dt>预计余额</dt><dd>{{ balance(impact.afterMinor, accountById.get(impact.accountId)) }}</dd>
            </dl>
          </div>
          <div v-if="currentPreview?.reconciliation" class="import-impact">
            <h3>{{ currentPreview.reconciliation.date }} 余额核对</h3>
            <dl class="import-dl">
              <dt>银行账单</dt><dd>{{ balance(currentPreview.reconciliation.amountMinor, accountById.get(currentPreview.reconciliation.accountId)) }}</dd>
              <dt>预计差额</dt><dd>{{ signed(currentPreview.reconciliation.projectedMinor - currentPreview.reconciliation.amountMinor, accountById.get(currentPreview.reconciliation.accountId)?.currency || 'CNY') }}</dd>
            </dl>
          </div>
          <p class="ledger-muted">关联已有流水时，账户余额不变。</p>
        </aside>
      </div>

      <div class="import-footer">
        <button class="ledger-button" type="button" :disabled="submitting || !!retryCommit" @click="jump('mapping')">上一步</button>
        <div class="ledger-actions">
          <span class="ledger-muted" aria-live="polite">{{ awaitingCount + blockedCount }} 笔暂不提交</span>
          <button v-if="!settledBatch && !retryCommit" class="ledger-button" type="button" :disabled="submitting || previewing" @click="nextBatch">
            {{ batchIndex + 1 < chunks.length ? '跳过本批' : '结束导入' }}
          </button>
          <button v-if="settledBatch" class="ledger-button ledger-button-primary" type="button" @click="nextBatch">处理下一批</button>
          <button v-else class="ledger-button ledger-button-primary" type="button" :disabled="submitting || !retryCommit && (previewing || !readyCount)" @click="submit">
            {{ submitting ? '正在提交…' : retryCommit ? '重试本次提交' : '确认导入 ' + readyCount + ' 笔' }}
          </button>
        </div>
      </div>
      <p v-if="error && !retryCommit && !currentPreview && !previewing"><button type="button" class="ledger-button" @click="updatePreview()">重新预览</button></p>
    </section>

    <section v-else class="import-card ledger-stack" aria-live="polite">
      <h2>导入结果</h2>
      <p>新增 {{ importResult.created }} 笔 · 更新 {{ importResult.updated }} 笔 · 关联 {{ importResult.linked }} 笔</p>
      <p class="ledger-muted">重复或无动账跳过 {{ skipped }} 笔 · 尚未提交 {{ unsubmitted }} 笔</p>
      <div v-if="affectedAccounts.length" class="import-impact ledger-stack">
        <h3>导入后账户余额</h3>
        <dl class="import-dl">
          <template v-for="account in affectedAccounts" :key="account.id">
            <dt>{{ account.name }}</dt><dd class="ledger-amount">{{ balance(account.balanceMinor, account) }}</dd>
          </template>
        </dl>
      </div>
      <div class="ledger-actions">
        <button class="ledger-button" type="button" @click="clearFile(); step = 'file'">继续导入</button>
        <NuxtLink class="ledger-button ledger-button-primary" :to="{ path: '/ledger', query: route.query }">返回流水</NuxtLink>
      </div>
    </section>
  </LedgerShell>
</template>

<style scoped>
.import-steps, .import-footer, .import-tabs, .import-line-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: .5rem;
}
.import-steps { margin-bottom: 1.2rem; }
.import-steps [aria-current], .import-tabs [aria-pressed="true"] {
  background: var(--accent-soft);
  border-color: var(--accent);
  color: var(--accent-deep);
}
.import-card {
  min-width: 0;
  padding: clamp(.8rem, 2.6vw, 1.1rem);
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}
.import-card :is(h2, h3, p, dl) { margin: 0; overflow-wrap: anywhere; }
.import-card h2 { font-family: var(--font-display); font-size: 1.18rem; }
.import-card h3 { font-size: 1rem; }
.import-field { max-width: 30rem; }
.import-footer { justify-content: space-between; }
.import-footer > p { margin: 0; }
.import-review, .import-mapping { display: grid; gap: .8rem; align-items: start; }
.import-review { grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); }
.import-mapping { grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: end; }
.import-tabs { margin: .8rem 0; }
.import-line { padding: .65rem 0; border-top: 1px solid var(--line); }
.import-line-main { display: grid; grid-template-columns: 1.25rem minmax(0, 1fr) auto; align-items: start; gap: .5rem; }
.import-line-end { text-align: end; }
.import-line-end > strong { display: block; }
.import-line-actions { justify-content: flex-end; }
.import-line-main strong, .import-line-main p { overflow-wrap: anywhere; }
.import-tag { padding: .13rem .35rem; border-radius: 5px; background: var(--paper-deep); color: var(--ink-soft); font-size: .8rem; }
.import-tag[data-status="待确认"] { background: #faf1e1; color: var(--warning); }
.import-tag[data-status="暂不可导入"] { background: #faeeec; color: var(--danger); }
.import-tag:is([data-status="关联"], [data-status="更新"], [data-status="新增"]) { background: #e7f3ed; color: var(--success); }
.import-details { padding: .3rem .15rem; color: var(--accent-deep); background: transparent; border: 0; text-decoration: underline; cursor: pointer; }
.import-detail { margin: .55rem 0 0 1.75rem; min-width: 0; padding: .65rem .8rem; background: var(--paper); border: 0; border-radius: 8px; }
.import-impact { padding: .65rem 0 0; border-top: 1px solid var(--line); }
.import-dl { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: .15rem .5rem; }
.import-dl dd { margin: 0; text-align: end; }
.import-check { display: flex; gap: .4rem; align-items: flex-start; }
.import-check input { margin: .24rem 0 0; accent-color: var(--accent-deep); }
@media (max-width: 720px) { .import-review { grid-template-columns: 1fr; } }
@media (max-width: 460px) {
  .import-mapping { grid-template-columns: 1fr; }
  .import-detail { margin-left: 0; }
}
</style>
