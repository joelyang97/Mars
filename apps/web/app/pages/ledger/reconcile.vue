<script setup lang="ts">
import type { LedgerAccount, LedgerAccountKind, LedgerCurrency, LedgerKind } from '~/utils/ledger'
import {
  ledgerAccountLabel,
  ledgerError,
  ledgerKindLabels,
  ledgerMinorInput,
  ledgerMoney,
  ledgerTransactionAccounts,
  ledgerTransactionLabel,
  ledgerTransactionMoney,
  parseLedgerMinor,
} from '~/utils/ledger'
import type { ImportInput, LedgerImportRow } from '~/utils/ledger-import'
import type {
  AccountSourceStream,
  ImportSource,
  ParsedStatementFile,
  Statement,
  StatementEntry,
} from '~/utils/ledger-statement'
import {
  autoAssignAccountSources,
  importChunks,
  importSources,
  mergeAccountStatements,
  readLedgerStatement,
  readLedgerStatementAuto,
  statementCoverage,
} from '~/utils/ledger-statement'
import type {
  AccountReconcileDiff,
  CrossAccountTransferPair,
  LedgerReconcileBatch,
  LedgerReconcileDelete,
  LedgerReconcilePreview,
  LedgerReconcileResult,
  LedgerReconciliationSnapshot,
} from '~/utils/ledger-reconcile'
import {
  detectCrossAccountTransferPairs,
  reconcileAccountStatement,
  reconciliationFitsRequest,
  statementSignedDelta,
} from '~/utils/ledger-reconcile'

definePageMeta({ middleware: 'auth' })
useHead({ title: '账户对账 · Mars' })

const route = useRoute()
const api = useLedger()

const { data: options, error: optionsError, refresh: refreshOptions } = await useAsyncData('ledger:reconcile-options', async (_app, { signal }) => {
  const [accounts, categories] = await Promise.all([api.accounts(signal), api.categories(signal)])
  return { accounts: accounts.accounts, categories: categories.categories, today: accounts.book.today }
})

type Step = 'setup' | 'scope' | 'review' | 'done'
type DiffTab = 'issues' | 'matched' | 'blocked' | 'all'
type DiscrepancyAction = 'update' | 'replace' | 'split' | 'keep'
type ExtraAction = 'delete' | 'keep'

interface FileQueueItem {
  id: string
  file: File
  fileName: string
  source: ImportSource | 'auto'
  resolvedSource?: ImportSource
  password: string
  status: 'parsing' | 'ready' | 'needs_input' | 'error'
  error?: string
  statement?: Statement
}

interface AccountScopeConfig {
  accountId: string
  streams: AccountSourceStream[]
  startDate: string
  endDate: string
  closingInput: string
  duplicateRemovedCount: number
  rows: StatementEntry[]
  sources: ImportSource[]
}

interface MissingEdit {
  selected: boolean
  kind?: LedgerKind
  categoryId?: string
  counterAccountId?: string
  exchangeRate?: string
  originalExpenseId?: string
  accepted?: boolean
}

interface AccountReviewState {
  accountId: string
  config: AccountScopeConfig
  scope: 'full' | 'partial'
  snapshot: LedgerReconciliationSnapshot
  diff: AccountReconcileDiff
  missingEdits: Record<string, MissingEdit>
  discrepancyActions: Record<string, DiscrepancyAction>
  extraActions: Record<string, ExtraAction>
  unlinkKeys: Record<string, boolean>
  preview?: LedgerReconcilePreview
  previewing: boolean
  previewError: string
  snapshotStale?: boolean
  settled?: LedgerReconcileResult
  retryCommit?: { batch: LedgerReconcileBatch; token: string; operationId: string }
}

const groupLabels: Record<LedgerAccountKind, string> = {
  bank: '银行卡',
  wallet: '支付余额',
  credit: '信用欠款',
  cash: '现金',
}

const steps: { id: Step; label: string }[] = [
  { id: 'setup', label: '1. 多选账户与账单' },
  { id: 'scope', label: '2. 映射与范围' },
  { id: 'review', label: '3. 核对差异并确认' },
]

const step = ref<Step>('setup')
const preferredSource = ref<ImportSource | 'auto'>('auto')
const selectedAccountIds = reactive(new Set<string>())
const fileQueue = ref<FileQueueItem[]>([])
const scopeConfigs = ref<AccountScopeConfig[]>([])
const spendCategory = ref('')
const incomeCategory = ref('')
const checkedOpening = reactive(new Set<string>())
const loadingSnapshots = ref(false)
const pageError = ref('')

const reviewStates = ref<AccountReviewState[]>([])
const activeAccountId = ref('')
const diffTab = ref<DiffTab>('issues')
const expandedKey = ref('')
const submitting = ref(false)
const submittingProgress = ref('')
const sessionBatchId = ref('')

let previewGeneration = 0

const accounts = computed(() => options.value?.accounts || [])
const activeAccounts = computed(() => accounts.value.filter(a => !a.archived))
const accountById = computed(() => new Map(accounts.value.map(a => [a.id, a])))
const categories = computed(() => options.value?.categories || [])
const categoriesOf = (kind: string) => categories.value.filter(c => c.kind === kind && !c.archived)

const accountGroups = computed(() => (Object.entries(groupLabels) as [LedgerAccountKind, string][])
  .map(([kind, label]) => ({ kind, label, accounts: activeAccounts.value.filter(a => a.kind === kind) }))
  .filter(g => g.accounts.length > 0))

const parsedFiles = computed<ParsedStatementFile[]>(() => fileQueue.value.flatMap(item =>
  item.status === 'ready' && item.statement && item.resolvedSource
    ? [{ id: item.id, fileName: item.fileName, source: item.resolvedSource, statement: item.statement }]
    : [],
))

const allAvailableStreams = computed(() => {
  const streams: AccountSourceStream[] = []
  for (const file of parsedFiles.value) {
    for (const item of file.statement.fundingSummary) {
      streams.push({
        id: `${file.id}::${item.currency}:${item.funding}`,
        fileId: file.id,
        fileName: file.fileName,
        source: file.source,
        funding: item.funding,
        currency: item.currency,
        count: item.count,
        minDate: item.minDate,
        maxDate: item.maxDate,
        selected: true,
      })
    }
  }
  return streams
})

const selectedAccounts = computed(() => activeAccounts.value.filter(a => selectedAccountIds.has(a.id)))

function defaultCategory(kind: 'expense' | 'income', name: string): string {
  const list = categoriesOf(kind)
  return list.find(c => c.name === name)?.id || list[0]?.id || ''
}

// 初始化预选账户（支持从账户页 ?accountId=... 跳转）和默认分类
watch(options, (value) => {
  if (!value) return
  if (!spendCategory.value) spendCategory.value = defaultCategory('expense', '其他支出')
  if (!incomeCategory.value) incomeCategory.value = defaultCategory('income', '其他收入')
  if (selectedAccountIds.size === 0) {
    const queryAccount = typeof route.query.accountId === 'string' ? route.query.accountId : ''
    if (queryAccount && value.accounts.some(a => a.id === queryAccount && !a.archived)) {
      selectedAccountIds.add(queryAccount)
    } else if (activeAccounts.value[0]) {
      selectedAccountIds.add(activeAccounts.value[0].id)
    }
  }
}, { immediate: true })

function accountName(id: string | undefined): string {
  return (id && accountById.value.get(id)?.name) || '账户'
}

function formatAccountBalance(amount: number, account: LedgerAccount | undefined): string {
  if (account?.kind === 'credit') {
    return (amount < 0 ? '待还 ' : '可抵扣 ') + ledgerMoney(Math.abs(amount), account.currency)
  }
  return ledgerMoney(amount, account?.currency)
}

function formatSigned(amount: number, currency: LedgerCurrency = 'CNY'): string {
  if (amount === 0) return '余额不变'
  return (amount > 0 ? '+' : '') + ledgerMoney(amount, currency)
}

function toggleAccount(id: string): void {
  if (selectedAccountIds.has(id)) selectedAccountIds.delete(id)
  else selectedAccountIds.add(id)
}

function toggleAllAccounts(): void {
  if (selectedAccountIds.size === activeAccounts.value.length) {
    selectedAccountIds.clear()
    if (activeAccounts.value[0]) selectedAccountIds.add(activeAccounts.value[0].id)
  } else {
    for (const account of activeAccounts.value) selectedAccountIds.add(account.id)
  }
}

async function parseQueueItem(item: FileQueueItem): Promise<void> {
  item.status = 'parsing'
  item.error = undefined
  try {
    if (item.source === 'auto') {
      const result = await readLedgerStatementAuto(item.file, undefined, item.password)
      item.resolvedSource = result.source
      item.statement = result.statement
    } else {
      const statement = await readLedgerStatement(item.file, item.source, item.password)
      item.resolvedSource = item.source
      item.statement = statement
    }
    item.password = ''
    item.status = 'ready'
  } catch (cause) {
    const message = cause instanceof Error ? cause.message : '无法读取该账单文件。'
    item.error = message
    item.status = /密码|渠道/.test(message) ? 'needs_input' : 'error'
  }
}

async function handleSelectFiles(files: File[]): Promise<void> {
  pageError.value = ''
  for (const file of files) {
    const item: FileQueueItem = reactive({
      id: crypto.randomUUID(),
      file,
      fileName: file.name,
      source: preferredSource.value,
      password: '',
      status: 'parsing',
    })
    fileQueue.value.push(item)
    await parseQueueItem(item)
  }
}

function removeFile(id: string): void {
  fileQueue.value = fileQueue.value.filter(item => item.id !== id)
}

async function changeFileSource(item: FileQueueItem, event: Event): Promise<void> {
  if (!(event.target instanceof HTMLSelectElement)) return
  item.source = event.target.value as ImportSource | 'auto'
  await parseQueueItem(item)
}

function recomputeConfig(config: AccountScopeConfig): void {
  const account = accountById.value.get(config.accountId)
  const merged = mergeAccountStatements(parsedFiles.value, config.streams)
  config.rows = merged.rows
  config.duplicateRemovedCount = merged.duplicateRemovedCount
  config.sources = merged.sources
  const today = options.value?.today || ''
  if (merged.dateRange) {
    const opening = account?.openingDate || ''
    const start = opening && merged.dateRange.start < opening ? opening : merged.dateRange.start
    const end = today && merged.dateRange.end > today ? today : merged.dateRange.end
    config.startDate = start <= end ? start : end
    config.endDate = end
  }
  if (merged.closing && account) {
    config.closingInput = account.kind === 'credit'
      ? ledgerMinorInput(Math.max(0, -merged.closing.amountMinor), account.currency)
      : ledgerMinorInput(merged.closing.amountMinor, account.currency)
  }
}

function enterScopeStep(): void {
  pageError.value = ''
  if (selectedAccounts.value.length === 0 || parsedFiles.value.length === 0) {
    pageError.value = '请至少选择一个账户并导入至少一份已解析的账单文件。'
    return
  }
  const assigned = autoAssignAccountSources(selectedAccounts.value, parsedFiles.value)
  const configs: AccountScopeConfig[] = []
  for (const account of selectedAccounts.value) {
    const streams = (assigned.get(account.id) || []).map(s => ({ ...s }))
    const cfg: AccountScopeConfig = {
      accountId: account.id,
      streams,
      startDate: account.openingDate,
      endDate: options.value?.today || account.openingDate,
      closingInput: '',
      duplicateRemovedCount: 0,
      rows: [],
      sources: [],
    }
    recomputeConfig(cfg)
    configs.push(cfg)
  }
  scopeConfigs.value = configs
  checkedOpening.clear()
  step.value = 'scope'
}

function addManualStream(config: AccountScopeConfig, event: Event): void {
  if (!(event.target instanceof HTMLSelectElement) || !event.target.value) return
  const streamId = event.target.value
  event.target.value = ''
  if (config.streams.some(s => s.id === streamId)) return
  const found = allAvailableStreams.value.find(s => s.id === streamId)
  if (!found) return
  config.streams.push({ ...found, selected: true })
  recomputeConfig(config)
}

function toggleStream(config: AccountScopeConfig, stream: AccountSourceStream): void {
  stream.selected = !stream.selected
  recomputeConfig(config)
}

function configScope(config: AccountScopeConfig): 'full' | 'partial' {
  const account = accountById.value.get(config.accountId)
  if (!account) return 'partial'
  return statementCoverage(config.sources, account.preset)
}

const participatingConfigs = computed(() => scopeConfigs.value.filter(cfg => cfg.streams.some(s => s.selected)))

const scopeOpeningRisks = computed(() => participatingConfigs.value.filter(cfg => {
  const account = accountById.value.get(cfg.accountId)
  return Boolean(account && account.openingAmountMinor !== 0 && cfg.startDate === account.openingDate && !checkedOpening.has(cfg.accountId))
}))

function parseClosingMinor(config: AccountScopeConfig): number | undefined {
  const raw = config.closingInput.trim()
  if (!raw) return undefined
  const account = accountById.value.get(config.accountId)
  if (!account) return undefined
  const minor = parseLedgerMinor(raw, account.currency)
  if (minor === null) return undefined
  return account.kind === 'credit' ? -Math.abs(minor) : minor
}

function initAccountReviewState(config: AccountScopeConfig, snapshot: LedgerReconciliationSnapshot): AccountReviewState {
  const scope = configScope(config)
  const inRangeRows = config.rows.filter(r => !r.date || (r.date >= config.startDate && r.date <= config.endDate))
  const diff = reconcileAccountStatement(inRangeRows, snapshot, scope)
  const missingEdits: Record<string, MissingEdit> = {}
  for (const bill of diff.missingInSystem) {
    missingEdits[bill.key] = {
      selected: !bill.issue,
      kind: bill.kind,
      accepted: false,
    }
  }
  const discrepancyActions: Record<string, DiscrepancyAction> = {}
  for (const item of diff.discrepancies) {
    const billKind = item.bill.kind
    discrepancyActions[item.id] = (!billKind || billKind === item.system.kind)
      ? 'update'
      : billKind === 'refund' || billKind === 'transfer' ? 'keep' : 'replace'
  }
  const extraActions: Record<string, ExtraAction> = {}
  for (const sys of diff.extraInSystem) {
    extraActions[sys.id] = sys.hasRefunds ? 'keep' : 'delete'
  }
  return {
    accountId: config.accountId,
    config,
    scope,
    snapshot,
    diff,
    missingEdits,
    discrepancyActions,
    extraActions,
    unlinkKeys: {},
    previewing: false,
    previewError: '',
  }
}

async function startReconcile(): Promise<void> {
  if (loadingSnapshots.value) return
  pageError.value = ''
  const targets = participatingConfigs.value
  if (targets.length === 0) {
    pageError.value = '请至少为一个账户勾选对应的账单来源。'
    return
  }
  if (scopeOpeningRisks.value.length > 0) {
    pageError.value = '请先确认涉及账户期初日的核对勾选。'
    return
  }
  for (const cfg of targets) {
    const account = accountById.value.get(cfg.accountId)
    if (!cfg.startDate || !cfg.endDate || cfg.startDate > cfg.endDate) {
      pageError.value = `${account?.name || '账户'} 的对账日期区间无效。`
      return
    }
    if (account && cfg.startDate < account.openingDate) {
      pageError.value = `${account.name} 的对账起始日不能早于账户期初日（${account.openingDate}）。`
      return
    }
    if (cfg.closingInput.trim() && parseClosingMinor(cfg) === undefined) {
      pageError.value = `${account?.name || '账户'} 的期末余额格式无效。`
      return
    }
  }
  loadingSnapshots.value = true
  try {
    const snapshots = await Promise.all(targets.map(cfg =>
      api.reconciliationSnapshot({ accountId: cfg.accountId, startDate: cfg.startDate, endDate: cfg.endDate }),
    ))
    reviewStates.value = targets.map((cfg, idx) => initAccountReviewState(cfg, snapshots[idx]!))
    sessionBatchId.value = crypto.randomUUID()
    activeAccountId.value = reviewStates.value[0]?.accountId || ''
    const first = reviewStates.value[0]
    diffTab.value = first && hasAccountIssues(first) ? 'issues' : 'matched'
    step.value = 'review'
  } catch (cause) {
    pageError.value = ledgerError(cause, '无法拉取账户对账快照，请重试。')
  } finally {
    loadingSnapshots.value = false
  }
}

const crossTransferPairs = computed<CrossAccountTransferPair[]>(() => {
  const map = new Map<string, AccountReconcileDiff>()
  for (const state of reviewStates.value) {
    if (!state.settled) map.set(state.accountId, state.diff)
  }
  return detectCrossAccountTransferPairs(map)
})

function transferPairForOut(accountId: string, billKey: string): CrossAccountTransferPair | undefined {
  return crossTransferPairs.value.find(p => p.fromAccountId === accountId && p.outBillKey === billKey)
}

function transferPairForIn(accountId: string, billKey: string): CrossAccountTransferPair | undefined {
  return crossTransferPairs.value.find(p => p.toAccountId === accountId && p.inBillKey === billKey)
}

const activeReview = computed(() => reviewStates.value.find(r => r.accountId === activeAccountId.value))

function hasAccountIssues(state: AccountReviewState): boolean {
  return state.diff.discrepancies.length > 0 || state.diff.missingInSystem.length > 0 || state.diff.extraInSystem.length > 0
}

function accountIssueCount(state: AccountReviewState): number {
  return state.diff.discrepancies.length + state.diff.missingInSystem.length + state.diff.extraInSystem.length
}

function buildImportRowForMissing(state: AccountReviewState, bill: StatementEntry): LedgerImportRow | undefined {
  const edit = state.missingEdits[bill.key]
  if (!edit?.selected) return undefined
  if (bill.issue && !edit.accepted) return undefined

  // 如果是跨账户联动转账的转入侧，且转出侧已选中创建，本侧暂不重复创建
  const inPair = transferPairForIn(state.accountId, bill.key)
  if (inPair) {
    const outReview = reviewStates.value.find(r => r.accountId === inPair.fromAccountId)
    if (outReview && !outReview.settled && outReview.missingEdits[inPair.outBillKey]?.selected) {
      return undefined
    }
  }

  const outPair = transferPairForOut(state.accountId, bill.key)
  const kind: LedgerKind | undefined = outPair ? 'transfer' : (edit.kind ?? bill.kind)
  if (!kind) return undefined

  const delta = statementSignedDelta(bill)
  const input: ImportInput = { date: bill.date, amountMinor: bill.amountMinor, kind, note: bill.note }
  let originalKey: string | undefined

  if (kind === 'transfer') {
    const counterId = outPair ? outPair.toAccountId : (edit.counterAccountId || '')
    if (!counterId || counterId === state.accountId) return undefined
    input.fromAccountId = delta < 0 ? state.accountId : counterId
    input.toAccountId = delta < 0 ? counterId : state.accountId
    if (edit.exchangeRate?.trim()) input.exchangeRate = edit.exchangeRate.trim()
  } else if (kind === 'refund') {
    input.accountId = state.accountId
    if (edit.originalExpenseId) input.originalExpenseId = edit.originalExpenseId
    else originalKey = bill.originalKey
  } else {
    input.accountId = state.accountId
    input.categoryId = edit.categoryId || (kind === 'expense' ? spendCategory.value : incomeCategory.value)
    if (!input.categoryId) return undefined
  }

  return {
    key: bill.key,
    digest: bill.digest,
    currency: bill.currency,
    input,
    originalKey,
    action: 'create',
    selected: true,
  }
}

function buildBatchForState(state: AccountReviewState): {
  batch: LedgerReconcileBatch
  excessCreates: LedgerImportRow[]
  localBlockedCount: number
} {
  const rows: LedgerImportRow[] = []
  const deletes: LedgerReconcileDelete[] = []
  const excludeReconcileIds: string[] = []
  const explicitReconcileIds: string[] = []
  let keptExtraCount = 0
  let localBlockedCount = 0

  // 1. 一致待关联 -> link (不改余额)
  for (const pair of state.diff.matchedUnlinked) {
    if (state.unlinkKeys[pair.bill.key]) {
      excludeReconcileIds.push(pair.system.id)
      continue
    }
    const sys = pair.system
    const input: ImportInput = sys.kind === 'transfer'
      ? { kind: 'transfer', date: sys.date, amountMinor: sys.amountMinor, note: sys.note, fromAccountId: sys.fromAccountId, toAccountId: sys.toAccountId, ...(sys.exchangeRate ? { exchangeRate: sys.exchangeRate } : {}) }
      : sys.kind === 'refund'
        ? { kind: 'refund', date: sys.date, amountMinor: sys.amountMinor, note: sys.note, accountId: sys.accountId, originalExpenseId: sys.originalExpenseId }
        : { kind: sys.kind, date: sys.date, amountMinor: sys.amountMinor, note: sys.note, accountId: sys.accountId, categoryId: sys.categoryId }
    rows.push({
      key: pair.bill.key,
      digest: pair.bill.digest,
      currency: pair.bill.currency,
      input,
      action: 'link',
      targetId: sys.id,
      expectedVersion: sys.version,
      selected: true,
    })
  }

  // 2. 疑似错记 -> update / replace / split / keep
  for (const disc of state.diff.discrepancies) {
    const action = state.discrepancyActions[disc.id] || 'update'
    if (action === 'keep') {
      excludeReconcileIds.push(disc.system.id)
      keptExtraCount++
      continue
    }
    if (action === 'update') {
      const sys = disc.system
      const input: ImportInput = sys.kind === 'transfer'
        ? {
            kind: 'transfer', date: disc.bill.date, amountMinor: disc.bill.amountMinor, note: sys.note,
            fromAccountId: sys.fromAccountId, toAccountId: sys.toAccountId,
            ...(sys.exchangeRate ? { exchangeRate: sys.exchangeRate } : {}),
          }
        : sys.kind === 'refund'
          ? {
              kind: 'refund', date: disc.bill.date, amountMinor: disc.bill.amountMinor, note: sys.note,
              accountId: sys.accountId, originalExpenseId: sys.originalExpenseId,
            }
          : {
              kind: sys.kind, date: disc.bill.date, amountMinor: disc.bill.amountMinor, note: sys.note,
              accountId: sys.accountId, categoryId: sys.categoryId,
            }
      rows.push({
        key: disc.bill.key,
        digest: disc.bill.digest,
        currency: disc.bill.currency,
        input,
        action: 'update',
        targetId: sys.id,
        expectedVersion: sys.version,
        selected: true,
      })
      continue
    }
    if (disc.bill.kind === 'refund' || disc.bill.kind === 'transfer') {
      localBlockedCount++
      continue
    }
    if (action === 'replace') {
      deletes.push({ transactionId: disc.system.id, expectedVersion: disc.system.version })
      const delta = statementSignedDelta(disc.bill)
      const kind = disc.bill.kind ?? (delta < 0 ? 'expense' : 'income')
      const input: ImportInput = {
        kind, date: disc.bill.date, amountMinor: disc.bill.amountMinor, note: disc.bill.note,
        accountId: state.accountId, categoryId: kind === 'expense' ? spendCategory.value : incomeCategory.value,
      }
      rows.push({
        key: disc.bill.key,
        digest: disc.bill.digest,
        currency: disc.bill.currency,
        input,
        action: 'create',
        selected: true,
      })
      continue
    }
    if (action === 'split') {
      excludeReconcileIds.push(disc.system.id)
      keptExtraCount++
      const delta = statementSignedDelta(disc.bill)
      const kind: LedgerKind = disc.bill.kind === 'income' || disc.bill.kind === 'expense'
        ? disc.bill.kind
        : (delta < 0 ? 'expense' : 'income')
      rows.push({
        key: disc.bill.key,
        digest: disc.bill.digest,
        currency: disc.bill.currency,
        input: {
          kind, date: disc.bill.date, amountMinor: disc.bill.amountMinor, note: disc.bill.note,
          accountId: state.accountId, categoryId: kind === 'expense' ? spendCategory.value : incomeCategory.value,
        },
        action: 'create',
        selected: true,
      })
    }
  }

  // 3. 漏记 -> create
  const pureCreates: LedgerImportRow[] = []
  for (const bill of state.diff.missingInSystem) {
    const edit = state.missingEdits[bill.key]
    if (!edit?.selected) continue
    const inPair = transferPairForIn(state.accountId, bill.key)
    const outReview = inPair ? reviewStates.value.find(r => r.accountId === inPair.fromAccountId) : undefined
    if (inPair && outReview && !outReview.settled && outReview.missingEdits[inPair.outBillKey]?.selected) {
      continue
    }
    const wire = buildImportRowForMissing(state, bill)
    if (!wire) {
      localBlockedCount++
      continue
    }
    pureCreates.push(wire)
  }

  // 4. 系统多记 -> delete / keep
  for (const sys of state.diff.extraInSystem) {
    const act = state.extraActions[sys.id] || 'keep'
    if (act === 'delete') {
      deletes.push({ transactionId: sys.id, expectedVersion: sys.version })
    } else {
      excludeReconcileIds.push(sys.id)
      keptExtraCount++
    }
  }

  // 5. 已核平流水
  for (const pair of state.diff.matched) {
    if (state.scope === 'partial' || pair.boundary) {
      explicitReconcileIds.push(pair.system.id)
    }
  }

  // 若总数超过 75 笔，先分出超额纯新增行供预导入
  const nonCreateCount = rows.length + deletes.length
  const createRoom = Math.max(0, 75 - nonCreateCount)
  const includedCreates = pureCreates.slice(0, createRoom)
  const excessCreates = pureCreates.slice(createRoom)
  const allRows = [...rows, ...includedCreates]

  const batch: LedgerReconcileBatch = {
    batchId: sessionBatchId.value || undefined,
    accountId: state.accountId,
    source: state.config.sources.join(',') || 'manual',
    scope: state.scope,
    startDate: state.config.startDate,
    endDate: state.config.endDate,
    statementBalanceMinor: parseClosingMinor(state.config),
    rows: allRows,
    deletes,
    reconcileIds: explicitReconcileIds.length > 0 ? explicitReconcileIds : undefined,
    markAllInRange: state.scope === 'full',
    excludeReconcileIds: excludeReconcileIds.length > 0 ? excludeReconcileIds : undefined,
    matchedCount: state.diff.matched.length,
    keptExtraCount,
  }

  return { batch, excessCreates, localBlockedCount }
}

async function refreshPreviewForState(state: AccountReviewState, signal?: AbortSignal): Promise<void> {
  if (state.settled) return
  const { batch } = buildBatchForState(state)
  if (batch.rows.length + batch.deletes.length > 75) {
    state.preview = undefined
    state.previewError = '当前非新增变更超过 75 笔，请先减少部分操作分次处理。'
    return
  }
  if (!reconciliationFitsRequest(batch)) {
    state.previewing = false
    state.preview = undefined
    state.previewError = '对账范围超过单次请求上限，请缩短对账日期区间。'
    return
  }
  state.previewing = true
  state.previewError = ''
  try {
    const result = await api.previewReconciliation(batch, signal)
    if (!signal?.aborted) {
      state.preview = result
    }
  } catch (cause) {
    if (!signal?.aborted) {
      state.preview = undefined
      state.previewError = ledgerError(cause, '无法预览对账结果，请重试。')
    }
  } finally {
    if (!signal?.aborted) state.previewing = false
  }
}

watch(
  () => {
    const current = activeReview.value
    if (step.value !== 'review' || !current || current.settled) return ''
    return JSON.stringify(buildBatchForState(current).batch)
  },
  (serialized, _old, onCleanup) => {
    const current = activeReview.value
    if (!serialized || !current || current.settled || submitting.value) return
    const generation = ++previewGeneration
    const controller = new AbortController()
    onCleanup(() => controller.abort())
    void (async () => {
      if (generation !== previewGeneration) return
      await refreshPreviewForState(current, controller.signal)
    })()
  },
)

function accountBalanceImpacts(state: AccountReviewState) {
  if (state.preview?.balances?.length) return state.preview.balances
  const account = accountById.value.get(state.accountId)
  if (!account) return []
  return [{
    accountId: account.id,
    currency: account.currency,
    beforeMinor: state.preview?.beforeBalanceMinor ?? account.balanceMinor,
    afterMinor: state.preview?.afterBalanceMinor ?? account.balanceMinor,
  }]
}

function accountClosingInfo(state: AccountReviewState) {
  if (!state.preview || state.preview.statementBalanceMinor === undefined) return undefined
  return {
    accountId: state.accountId,
    date: state.config.endDate,
    amountMinor: state.preview.statementBalanceMinor,
    projectedMinor: state.preview.projectedClosingMinor,
  }
}

function previewRowByKey(state: AccountReviewState, key: string) {
  return state.preview?.rows.find(r => r.key === key)
}

function previewDeleteById(state: AccountReviewState, id: string) {
  return state.preview?.deletes.find(d => d.transactionId === id)
}

function issueLabel(code: string | undefined): string {
  switch (code) {
    case 'before_opening': return '早于账户期初日，请先在账户页校准'
    case 'refund_original': return '请选择对应的原支出'
    case 'refund_limit': return '所选退款合计超过原支出金额'
    case 'currency': return '账单与账户币种不匹配'
    case 'same_target': return '同批已存在指向同一笔流水的操作'
    case 'missing_target': return '目标流水已变化，请刷新快照'
    case 'kind_changed': return '交易类型不一致，请选择「删旧建新」'
    case 'has_refunds': return '该支出已有关联退款，不能单独删除（请保留或同时删除退款）'
    case 'business_link': return '请先解除该流水的资产关联'
    case 'wrong_account': return '流水未涉及当前对账账户'
    case 'invalid_fields': return '请核对日期、账户、分类或汇率'
    case 'ledger_rules': return '不符合现有记账规则'
    default: return ''
  }
}

async function reloadAccountSnapshot(state: AccountReviewState): Promise<void> {
  const snapshot = await api.reconciliationSnapshot({
    accountId: state.accountId,
    startDate: state.config.startDate,
    endDate: state.config.endDate,
  })
  const refreshed = initAccountReviewState(state.config, snapshot)
  for (const key of Object.keys(refreshed.missingEdits)) {
    const edit = state.missingEdits[key]
    if (edit) refreshed.missingEdits[key] = edit
  }
  const previousVersions = new Map(state.snapshot.transactions.map(tx => [tx.id, tx.version]))
  for (const item of refreshed.diff.discrepancies) {
    const previous = state.discrepancyActions[item.id]
    const sameVersion = previous && previousVersions.get(item.system.id) === item.system.version
    refreshed.discrepancyActions[item.id] = sameVersion ? previous : 'keep'
  }
  for (const tx of refreshed.diff.extraInSystem) {
    const sameVersion = previousVersions.get(tx.id) === tx.version
    refreshed.extraActions[tx.id] = sameVersion ? state.extraActions[tx.id] ?? 'keep' : 'keep'
  }
  for (const { bill } of refreshed.diff.matchedUnlinked) {
    if (state.unlinkKeys[bill.key]) refreshed.unlinkKeys[bill.key] = true
  }
  state.snapshot = refreshed.snapshot
  state.diff = refreshed.diff
  state.missingEdits = refreshed.missingEdits
  state.discrepancyActions = refreshed.discrepancyActions
  state.extraActions = refreshed.extraActions
  state.unlinkKeys = refreshed.unlinkKeys
  state.preview = undefined
  state.retryCommit = undefined
  state.snapshotStale = false
}

async function commitSingleAccount(state: AccountReviewState): Promise<boolean> {
  pageError.value = ''
  const built = buildBatchForState(state)
  if (!reconciliationFitsRequest(state.retryCommit?.batch ?? built.batch)) {
    pageError.value = '对账范围超过单次请求上限，请缩短对账日期区间。'
    return false
  }
  if (built.localBlockedCount > 0 && !state.retryCommit) {
    pageError.value = `${accountName(state.accountId)} 存在 ${built.localBlockedCount} 笔信息不完整的待导入流水，请展开补齐或取消勾选。`
    return false
  }

  // 若存在超过 75 笔的超额新增流水，先分批通过共享 imports/commit 入账，再刷新快照完成最终对账提交
  if (!state.retryCommit && built.excessCreates.length > 0) {
    const chunks = importChunks(built.excessCreates)
    for (let i = 0; i < chunks.length; i++) {
      const keys = new Set(chunks[i] || [])
      const rows = built.excessCreates.filter(r => keys.has(r.key))
      submittingProgress.value = `${accountName(state.accountId)}：正在分批预导入漏记流水 (${i + 1}/${chunks.length})…`
      const importPreview = await api.previewImport({ rows })
      if (importPreview.rows.some(row => !row.ready && row.status !== 'duplicate')) {
        await reloadAccountSnapshot(state)
        pageError.value = '部分分批导入流水无法入账，请核对退款关联或缩短对账日期区间。'
        return false
      }
      await api.commitImport({
        batch: { rows },
        token: importPreview.token,
        operationId: crypto.randomUUID(),
      })
    }
    submittingProgress.value = `${accountName(state.accountId)}：正在刷新对账快照…`
    await reloadAccountSnapshot(state)
    const refreshedBatch = buildBatchForState(state).batch
    if (JSON.stringify([built.batch.rows, built.batch.deletes]) !== JSON.stringify([refreshedBatch.rows, refreshedBatch.deletes])) {
      pageError.value = '分批导入后，待确认操作发生变化，请核对并重新确认。'
      return false
    }
  }

  // 每次提交前确保拿到最新 preview token
  const latestBuilt = buildBatchForState(state)
  if (!state.retryCommit && (latestBuilt.localBlockedCount || latestBuilt.excessCreates.length ||
    !reconciliationFitsRequest(latestBuilt.batch))) {
    pageError.value = '刷新后仍有未处理的流水，请重新核对后确认。'
    return false
  }
  submittingProgress.value = `正在提交「${accountName(state.accountId)}」的对账确认…`
  const preview = state.retryCommit
    ? undefined
    : await api.previewReconciliation(latestBuilt.batch)
  if (preview) {
    state.preview = preview
    if (!preview.ready) {
      pageError.value = `${accountName(state.accountId)} 存在尚未解决的阻塞项，请检查后重试。`
      return false
    }
  }
  const request = state.retryCommit || {
    batch: latestBuilt.batch,
    token: preview?.token || '',
    operationId: crypto.randomUUID(),
  }

  try {
    const result = await api.commitReconciliation(request)
    state.retryCommit = undefined
    state.settled = result

    // 如果本账户创建了跨账户联动转账，刷新涉及的对端未确认账户快照以便自动转为 link
    return true
  } catch (cause) {
    const status = typeof cause === 'object' && cause !== null && 'statusCode' in cause ? cause.statusCode : undefined
    state.retryCommit = typeof status !== 'number' || Number(status) >= 500 ? request : undefined
    pageError.value = ledgerError(cause, state.retryCommit ? '未能确认提交结果，请使用同一次操作重试。' : '对账提交未成功，请核对后重试。')
    if (status === 409) {
      await reloadAccountSnapshot(state)
      await refreshPreviewForState(state)
    }
    return false
  }
}

function pendingTransferSources(accountId: string): string[] {
  return crossTransferPairs.value.filter(pair => pair.toAccountId === accountId && reviewStates.value.some(other =>
    other.accountId === pair.fromAccountId && other.missingEdits[pair.outBillKey]?.selected))
    .map(pair => pair.fromAccountId)
}

async function commitSingleAccountAndRefresh(state: AccountReviewState): Promise<boolean> {
  const pairs = crossTransferPairs.value
  if (!state.snapshotStale && pendingTransferSources(state.accountId).length > 0) {
    pageError.value = '请先确认关联转账的转出账户。'
    return false
  }
  const counterpartIds = new Set(pairs.filter(pair => pair.fromAccountId === state.accountId &&
    state.missingEdits[pair.outBillKey]?.selected).map(pair => pair.toAccountId))
  const counterparts = reviewStates.value.filter(other => !other.settled && counterpartIds.has(other.accountId))
  try {
    if (state.snapshotStale) {
      await reloadAccountSnapshot(state)
      pageError.value = '已刷新关联转账的账户流水，请重新核对后确认。'
      return false
    }
    for (const other of counterparts) other.snapshotStale = true
    const committed = await commitSingleAccount(state)
    for (const other of counterparts) await reloadAccountSnapshot(other)
    return committed
  } catch (cause) {
    pageError.value = state.settled
      ? '对账已保存。读取对端流水失败，请重新核对后继续。'
      : ledgerError(cause, '对账处理中断，请重新核对快照。')
    return false
  }
}

async function confirmActiveAccount(): Promise<void> {
  const current = activeReview.value
  if (!current || current.settled || submitting.value) return
  submitting.value = true
  try {
    const ok = await commitSingleAccountAndRefresh(current)
    if (ok) {
      await refreshOptions()
      const nextUnsettled = reviewStates.value.find(r => !r.settled)
      if (!nextUnsettled) {
        step.value = 'done'
      } else {
        activeAccountId.value = nextUnsettled.accountId
        diffTab.value = hasAccountIssues(nextUnsettled) ? 'issues' : 'matched'
      }
    }
  } finally {
    submitting.value = false
    submittingProgress.value = ''
  }
}

async function confirmAllAccounts(): Promise<void> {
  if (submitting.value) return
  submitting.value = true
  pageError.value = ''
  try {
    const pending = reviewStates.value.filter(state => !state.settled)
    while (pending.length) {
      const index = pending.findIndex(state => state.snapshotStale || !pendingTransferSources(state.accountId).length)
      if (index < 0) {
        pageError.value = '这些账户互有待确认转账。请按日期分段核对，先完成一侧的转出。'
        return
      }
      const [state] = pending.splice(index, 1)
      if (!state) break
      activeAccountId.value = state.accountId
      const ok = await commitSingleAccountAndRefresh(state)
      if (!ok) {
        await refreshOptions()
        return
      }
    }
    await refreshOptions()
    step.value = 'done'
  } finally {
    submitting.value = false
    submittingProgress.value = ''
  }
}

function resetAll(): void {
  fileQueue.value = []
  scopeConfigs.value = []
  reviewStates.value = []
  activeAccountId.value = ''
  pageError.value = ''
  step.value = 'setup'
}

const unsettledCount = computed(() => reviewStates.value.filter(r => !r.settled).length)

function setMissingSelected(key: string, event: Event): void {
  const current = activeReview.value
  const edit = current?.missingEdits[key]
  if (edit && event.target instanceof HTMLInputElement) edit.selected = event.target.checked
}

function setDiscrepancyAction(id: string, action: DiscrepancyAction): void {
  if (activeReview.value) activeReview.value.discrepancyActions[id] = action
}

function setExtraAction(id: string, action: ExtraAction): void {
  if (activeReview.value) activeReview.value.extraActions[id] = action
}

function setUnlinkChecked(key: string, event: Event): void {
  if (activeReview.value && event.target instanceof HTMLInputElement) {
    activeReview.value.unlinkKeys[key] = !event.target.checked
  }
}
const settledResults = computed(() => reviewStates.value.flatMap(r => (r.settled ? [{ state: r, result: r.settled }] : [])))
const changedAccountCount = computed(() => settledResults.value.filter(({ result }) =>
  result.reconciliation.createdCount + result.reconciliation.updatedCount + result.reconciliation.deletedCount > 0,
).length)
const unchangedAccountCount = computed(() => settledResults.value.length - changedAccountCount.value)
</script>

<template>
  <LedgerShell title="账户对账">
    <template #action>
      <div class="ledger-actions">
        <NuxtLink class="ledger-button" to="/ledger/accounts">账户与分类</NuxtLink>
        <NuxtLink class="ledger-button" :to="{ path: '/ledger', query: route.query }">返回流水</NuxtLink>
      </div>
    </template>

    <nav class="reconcile-steps" aria-label="对账步骤">
      <button
        v-for="item in steps"
        :key="item.id"
        class="ledger-button"
        type="button"
        :aria-current="step === item.id ? 'step' : undefined"
        :disabled="step === 'done' || submitting || loadingSnapshots || (item.id === 'scope' && !scopeConfigs.length) || (item.id === 'review' && !reviewStates.length)"
        @click="step = item.id"
      >{{ item.label }}</button>
    </nav>

    <p v-if="pageError" class="ledger-error" role="alert">{{ pageError }}</p>
    <p v-if="optionsError" class="ledger-error" role="alert">
      {{ ledgerError(optionsError, '无法加载账户和分类。') }}
      <button class="ledger-button" type="button" @click="refreshOptions()">重试</button>
    </p>

    <!-- STEP 1: 多选账户 + 多份账单文件 -->
    <section v-if="step === 'setup'" class="ledger-stack">
      <div class="reconcile-card ledger-stack">
        <div class="ledger-section-head">
          <div>
            <h2>选择要对账的账户（可多选）</h2>
            <p class="ledger-muted">支持同时勾选多个账户联合对账，各账户独立追踪对账截止日与余额。</p>
          </div>
          <div class="ledger-actions">
            <span class="reconcile-tag" data-tone="accent">已选 {{ selectedAccountIds.size }} 个账户</span>
            <button v-if="activeAccounts.length > 1" class="ledger-button" type="button" @click="toggleAllAccounts">
              {{ selectedAccountIds.size === activeAccounts.length ? '仅留 1 个' : '全选' }}
            </button>
          </div>
        </div>

        <p v-if="!activeAccounts.length" class="ledger-empty">
          还没有未归档账户。<NuxtLink to="/ledger/accounts">去账户与分类新建账户</NuxtLink>
        </p>

        <div v-for="group in accountGroups" :key="group.kind" class="ledger-stack">
          <h3 class="group-heading">{{ group.label }}</h3>
          <div class="account-check-grid">
            <label
              v-for="account in group.accounts"
              :key="account.id"
              class="account-check-card"
              :data-checked="selectedAccountIds.has(account.id)"
            >
              <input
                type="checkbox"
                :checked="selectedAccountIds.has(account.id)"
                @change="toggleAccount(account.id)"
              >
              <div class="account-check-body">
                <div class="ledger-section-head">
                  <strong>{{ ledgerAccountLabel(account) }}</strong>
                  <span class="ledger-amount">{{ formatAccountBalance(account.balanceMinor, account) }}</span>
                </div>
                <small class="ledger-muted">
                  {{ account.lastReconciledDate ? `上次全量对账至 ${account.lastReconciledDate}` : '尚未完成全量对账' }}
                </small>
              </div>
            </label>
          </div>
        </div>
      </div>

      <LedgerStatementPicker
        v-model:source="preferredSource"
        heading="导入外部账单文件（支持多文件）"
        multiple
        :disabled="submitting"
        @select-files="handleSelectFiles"
      />

      <div v-if="fileQueue.length" class="reconcile-card ledger-stack">
        <div class="ledger-section-head">
          <h2>已添加账单文件（{{ fileQueue.length }}）</h2>
          <span class="ledger-muted">已成功解析 {{ parsedFiles.length }} 份 · 同渠道多月重叠流水将自动去重</span>
        </div>
        <article v-for="item in fileQueue" :key="item.id" class="file-row">
          <div class="file-row-head">
            <div>
              <strong>{{ item.fileName }}</strong>
              <p v-if="item.status === 'ready' && item.statement" class="ledger-muted">
                共 {{ item.statement.rows.length }} 行
                <template v-if="item.statement.dateRange"> · {{ item.statement.dateRange.start }} ~ {{ item.statement.dateRange.end }}</template>
                <template v-if="item.statement.fundingSummary.length"> · {{ item.statement.fundingSummary.map(f => `${f.funding}(${f.count}笔)`).join('、') }}</template>
              </p>
              <p v-else-if="item.status === 'parsing'" class="ledger-muted">正在浏览器本地解析…</p>
              <p v-else class="ledger-error">{{ item.error }}</p>
            </div>
            <div class="ledger-actions">
              <span
                class="reconcile-tag"
                :data-tone="item.status === 'ready' ? 'success' : item.status === 'parsing' ? 'neutral' : 'warn'"
              >{{ item.status === 'ready' ? '已解析' : item.status === 'parsing' ? '解析中' : '待处理' }}</span>
              <select
                class="compact-select"
                aria-label="选择渠道"
                :value="item.resolvedSource || item.source"
                @change="changeFileSource(item, $event)"
              >
                <option value="auto">自动识别</option>
                <option v-for="(info, key) in importSources" :key="key" :value="key">{{ info.label }}</option>
              </select>
              <button class="ledger-button ledger-button-danger" type="button" @click="removeFile(item.id)">移除</button>
            </div>
          </div>
          <div v-if="item.status === 'needs_input' && (item.source === 'bocom' || item.fileName.toLowerCase().endsWith('.pdf'))" class="ledger-actions">
            <input v-model="item.password" class="compact-input" type="password" placeholder="输入交行 PDF 打开密码" autocomplete="off">
            <button class="ledger-button" type="button" @click="parseQueueItem(item)">解锁解析</button>
          </div>
        </article>
      </div>

      <div class="reconcile-footer">
        <p class="ledger-muted">文件仅在浏览器本地读取解析。</p>
        <button
          class="ledger-button ledger-button-primary"
          type="button"
          :disabled="!selectedAccountIds.size || !parsedFiles.length || !!optionsError"
          @click="enterScopeStep"
        >下一步：映射来源与范围</button>
      </div>
    </section>

    <!-- STEP 2: 按账户映射来源、区间与期末余额 -->
    <section v-else-if="step === 'scope'" class="ledger-stack">
      <div v-if="scopeOpeningRisks.length" class="reconcile-card ledger-stack">
        <h2>核对期初余额</h2>
        <label v-for="cfg in scopeOpeningRisks" :key="cfg.accountId" class="reconcile-check">
          <input type="checkbox" @change="checkedOpening.add(cfg.accountId)">
          <span>
            已核对 {{ accountName(cfg.accountId) }} 的期初余额（期初日 {{ accountById.get(cfg.accountId)?.openingDate }}）未重复包含本次对账起始日流水。
          </span>
        </label>
      </div>

      <div v-for="cfg in scopeConfigs" :key="cfg.accountId" class="reconcile-card ledger-stack">
        <div class="ledger-section-head">
          <div class="ledger-actions">
            <h2>{{ accountName(cfg.accountId) }}</h2>
            <span class="reconcile-tag" :data-tone="configScope(cfg) === 'full' ? 'accent' : 'warn'">
              {{ configScope(cfg) === 'full' ? '全量对账' : '渠道核对（部分）' }}
            </span>
            <span v-if="cfg.duplicateRemovedCount > 0" class="reconcile-tag" data-tone="success">
              多文件已合并去重 {{ cfg.duplicateRemovedCount }} 笔
            </span>
          </div>
          <span class="ledger-amount">
            当前 {{ formatAccountBalance(accountById.get(cfg.accountId)?.balanceMinor || 0, accountById.get(cfg.accountId)) }}
          </span>
        </div>

        <p v-if="configScope(cfg) === 'partial' && cfg.streams.some(s => s.selected)" class="reconcile-banner" data-tone="warn">
          未导入该账户的官方全量明细，本次采用「渠道核对（部分）」模式：仅核对账单内流水，不会将其他渠道的系统流水误判为系统多记，也不会更新账户的全量对账截止日。
        </p>

        <div class="ledger-stack">
          <div v-if="cfg.streams.length" class="stream-chips">
            <label v-for="stream in cfg.streams" :key="stream.id" class="stream-chip" :data-selected="stream.selected">
              <input type="checkbox" :checked="stream.selected" @change="toggleStream(cfg, stream)">
              <span>
                {{ stream.fileName }} · {{ stream.funding }}（{{ stream.count }} 笔）
                <small v-if="stream.autoExcludedReason && !stream.selected" class="ledger-muted"> · {{ stream.autoExcludedReason }}</small>
              </span>
            </label>
          </div>
          <p v-else class="ledger-muted">未自动匹配到该账户的账单来源，可在下方手动关联或暂不参与本次对账。</p>

          <label class="ledger-field compact-field">
            手动添加账单来源到此账户
            <select @change="addManualStream(cfg, $event)">
              <option value="">选择文件与资金来源…</option>
              <option
                v-for="s in allAvailableStreams.filter(item => item.currency === accountById.get(cfg.accountId)?.currency && !cfg.streams.some(x => x.id === item.id))"
                :key="s.id"
                :value="s.id"
              >{{ s.fileName }} · {{ s.funding }}（{{ s.count }} 笔 · {{ s.minDate }}~{{ s.maxDate }}）</option>
            </select>
          </label>
        </div>

        <div v-if="cfg.streams.some(s => s.selected)" class="scope-grid">
          <label class="ledger-field">
            对账起始日
            <input v-model="cfg.startDate" type="date" :min="accountById.get(cfg.accountId)?.openingDate" :max="cfg.endDate">
          </label>
          <label class="ledger-field">
            对账截止日
            <input v-model="cfg.endDate" type="date" :min="cfg.startDate" :max="options?.today">
          </label>
          <label class="ledger-field">
            {{ accountById.get(cfg.accountId)?.kind === 'credit' ? '截止日账单待还（可选）' : '截止日账单期末余额（可选）' }}
            <input v-model="cfg.closingInput" type="text" inputmode="decimal" placeholder="留空仅核对明细">
          </label>
        </div>
      </div>

      <div class="reconcile-card ledger-stack">
        <h3>漏记流水默认分类（应用于全部账户）</h3>
        <div class="ledger-controls">
          <label class="ledger-field">
            默认支出分类
            <select v-model="spendCategory">
              <option v-for="c in categoriesOf('expense')" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select>
          </label>
          <label class="ledger-field">
            默认收入分类
            <select v-model="incomeCategory">
              <option v-for="c in categoriesOf('income')" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select>
          </label>
        </div>
      </div>

      <div class="reconcile-footer">
        <button class="ledger-button" type="button" :disabled="loadingSnapshots" @click="step = 'setup'">上一步</button>
        <button
          class="ledger-button ledger-button-primary"
          type="button"
          :disabled="loadingSnapshots || !participatingConfigs.length"
          @click="startReconcile"
        >{{ loadingSnapshots ? '正在拉取快照并比对…' : `开始双向比对（${participatingConfigs.length} 个账户）` }}</button>
      </div>
    </section>

    <!-- STEP 3: 多账户双向核对工作台 -->
    <section v-else-if="step === 'review' && activeReview" class="ledger-stack" :aria-busy="submitting">
      <!-- 顶部多账户切换条 -->
      <div class="acct-switcher" role="tablist" aria-label="对账账户切换">
        <button
          v-for="item in reviewStates"
          :key="item.accountId"
          type="button"
          role="tab"
          class="acct-pill"
          :aria-selected="item.accountId === activeAccountId"
          @click="activeAccountId = item.accountId; diffTab = hasAccountIssues(item) ? 'issues' : 'matched'"
        >
          <div class="ledger-section-head">
            <strong>{{ accountName(item.accountId) }}</strong>
            <span
              class="reconcile-tag"
              :data-tone="item.settled ? 'success' : hasAccountIssues(item) ? 'warn' : 'success'"
            >
              {{ item.settled ? '已确认 ✓' : hasAccountIssues(item) ? `有出入 ${accountIssueCount(item)}` : '无出入 ✓' }}
            </span>
          </div>
          <div class="ledger-section-head">
            <small class="ledger-muted">{{ item.scope === 'full' ? '全量' : '部分' }} · {{ item.config.startDate }} ~ {{ item.config.endDate }}</small>
            <small v-if="item.preview" class="ledger-amount">
              {{ formatSigned(item.preview.afterBalanceMinor - item.preview.beforeBalanceMinor, accountById.get(item.accountId)?.currency) }}
            </small>
          </div>
        </button>
      </div>

      <!-- 当前账户状态横幅 -->
      <div v-if="activeReview.settled" class="reconcile-banner" data-tone="success">
        「{{ accountName(activeReview.accountId) }}」已完成对账确认。
      </div>
      <div v-else-if="!hasAccountIssues(activeReview)" class="reconcile-banner" data-tone="success">
        <strong>账单与系统流水完全一致，无出入。</strong>
        经你确认后将完成本次对账并标记已对账，<strong>账户余额保持不变</strong>。
      </div>
      <div v-else class="reconcile-banner" data-tone="warn">
        <strong>发现 {{ accountIssueCount(activeReview) }} 笔有出入的账单</strong>
        （漏记 {{ activeReview.diff.missingInSystem.length }} · 疑似错记 {{ activeReview.diff.discrepancies.length }} · 系统多记 {{ activeReview.diff.extraInSystem.length }}）。
        请核对处理方式，确认后将同步入账并更新余额。
      </div>

      <p v-if="activeReview.previewError" class="ledger-error" role="alert">{{ activeReview.previewError }}</p>
      <p v-if="submittingProgress" class="ledger-muted" role="status">{{ submittingProgress }}</p>

      <div class="reconcile-review">
        <!-- 左侧差异核对明细 -->
        <div class="reconcile-card">
          <div class="ledger-section-head">
            <h2>{{ accountName(activeReview.accountId) }} · 核对明细</h2>
            <span class="ledger-muted">{{ activeReview.config.startDate }} ~ {{ activeReview.config.endDate }}</span>
          </div>

          <div class="reconcile-tabs" role="group" aria-label="明细筛选">
            <button class="ledger-button" type="button" :aria-pressed="diffTab === 'issues'" @click="diffTab = 'issues'">
              有出入 {{ accountIssueCount(activeReview) }}
            </button>
            <button class="ledger-button" type="button" :aria-pressed="diffTab === 'matched'" @click="diffTab = 'matched'">
              已一致 {{ activeReview.diff.matched.length + activeReview.diff.matchedUnlinked.length }}
            </button>
            <button class="ledger-button" type="button" :aria-pressed="diffTab === 'all'" @click="diffTab = 'all'">
              全部
            </button>
          </div>

          <!-- 有出入：漏记 / 错记 / 多记 -->
          <template v-if="diffTab === 'issues' || diffTab === 'all'">
            <!-- 漏记 -->
            <article v-for="bill in activeReview.diff.missingInSystem" :key="'miss-' + bill.key" class="diff-row">
              <div class="diff-row-main">
                <input
                  type="checkbox"
                  :checked="Boolean(activeReview.missingEdits[bill.key]?.selected)"
                  :disabled="Boolean(activeReview.settled) || submitting || Boolean(transferPairForIn(activeReview.accountId, bill.key))"
                  @change="setMissingSelected(bill.key, $event)"
                >
                <div>
                  <strong>{{ bill.note || '账单流水' }}</strong>
                  <p class="ledger-muted">
                    {{ bill.date }} · {{ bill.sourceFileName || '导出账单' }} · 漏记（账单有、系统无）
                  </p>
                  <p v-if="transferPairForOut(activeReview.accountId, bill.key)" class="reconcile-hint">
                    跨账户联动转账：将向「{{ accountName(transferPairForOut(activeReview.accountId, bill.key)?.toAccountId) }}」创建 1 笔转账，对端自动关联防重。
                  </p>
                  <p v-else-if="transferPairForIn(activeReview.accountId, bill.key)" class="reconcile-hint">
                    跨账户联动转账：将由「{{ accountName(transferPairForIn(activeReview.accountId, bill.key)?.fromAccountId) }}」侧创建，本侧随后自动关联。
                  </p>
                  <p v-if="bill.issue && !activeReview.missingEdits[bill.key]?.accepted" class="ledger-error">{{ bill.issue }}</p>
                  <p v-if="previewRowByKey(activeReview, bill.key)?.issue" class="ledger-error">
                    {{ issueLabel(previewRowByKey(activeReview, bill.key)?.issue) }}
                  </p>
                </div>
                <div class="diff-row-end">
                  <strong class="ledger-amount" :class="statementSignedDelta(bill) < 0 ? 'ledger-expense' : 'ledger-income'">
                    {{ formatSigned(statementSignedDelta(bill), bill.currency) }}
                  </strong>
                  <div class="ledger-actions">
                    <span
                      class="reconcile-tag"
                      :data-tone="transferPairForIn(activeReview.accountId, bill.key) ? 'accent' : activeReview.missingEdits[bill.key]?.selected ? 'success' : 'neutral'"
                    >
                      {{ transferPairForIn(activeReview.accountId, bill.key) ? '对端联动' : activeReview.missingEdits[bill.key]?.selected ? '将导入' : '跳过' }}
                    </span>
                    <button
                      v-if="!activeReview.settled && !transferPairForIn(activeReview.accountId, bill.key)"
                      class="text-link-button"
                      type="button"
                      @click="expandedKey = expandedKey === bill.key ? '' : bill.key"
                    >{{ expandedKey === bill.key ? '收起' : '调整' }}</button>
                  </div>
                </div>
              </div>

              <div v-if="expandedKey === bill.key && activeReview.missingEdits[bill.key]" class="diff-detail ledger-stack">
                <label v-if="bill.reviewable" class="reconcile-check">
                  <input v-model="activeReview.missingEdits[bill.key]!.accepted" type="checkbox">
                  <span>已核对这笔流水的金额与方向</span>
                </label>
                <div class="ledger-controls">
                  <label class="ledger-field">
                    类型
                    <select v-model="activeReview.missingEdits[bill.key]!.kind">
                      <option v-for="(label, k) in ledgerKindLabels" :key="k" :value="k">{{ label }}</option>
                    </select>
                  </label>
                  <label v-if="(activeReview.missingEdits[bill.key]!.kind || bill.kind) === 'expense' || (activeReview.missingEdits[bill.key]!.kind || bill.kind) === 'income'" class="ledger-field">
                    分类
                    <select v-model="activeReview.missingEdits[bill.key]!.categoryId">
                      <option value="">使用默认分类</option>
                      <option
                        v-for="cat in categoriesOf((activeReview.missingEdits[bill.key]!.kind || bill.kind) === 'income' ? 'income' : 'expense')"
                        :key="cat.id"
                        :value="cat.id"
                      >{{ cat.name }}</option>
                    </select>
                  </label>
                  <label v-if="(activeReview.missingEdits[bill.key]!.kind || bill.kind) === 'transfer'" class="ledger-field">
                    对方账户
                    <select v-model="activeReview.missingEdits[bill.key]!.counterAccountId">
                      <option value="">请选择对方账户</option>
                      <option v-for="acc in activeAccounts.filter(a => a.id !== activeAccountId)" :key="acc.id" :value="acc.id">
                        {{ ledgerAccountLabel(acc) }}
                      </option>
                    </select>
                  </label>
                  <label v-if="(activeReview.missingEdits[bill.key]!.kind || bill.kind) === 'refund'" class="ledger-field">
                    原支出 ID（可选）
                    <input v-model="activeReview.missingEdits[bill.key]!.originalExpenseId" type="text" placeholder="留空按原单号自动关联">
                  </label>
                </div>
              </div>
            </article>

            <!-- 疑似错记 -->
            <article v-for="disc in activeReview.diff.discrepancies" :key="disc.id" class="diff-row">
              <div class="diff-row-main">
                <span class="diff-icon" data-tone="warn">!</span>
                <div class="ledger-stack">
                  <div>
                    <strong>{{ disc.bill.note || ledgerTransactionLabel(disc.system, categories, accounts) }}</strong>
                    <p class="ledger-muted">
                      {{ disc.reason === 'reference_changed' ? '同单号资金信息有变化' : '疑似手工错记（金额或日期有出入）' }}
                    </p>
                  </div>
                  <div class="compare-grid">
                    <div class="compare-box">
                      <small class="ledger-muted">系统已有流水</small>
                      <div>{{ disc.system.date }} · {{ ledgerTransactionLabel(disc.system, categories, accounts) }}</div>
                      <strong class="ledger-amount">{{ ledgerTransactionMoney(disc.system) }}</strong>
                      <small v-if="disc.system.note" class="ledger-muted">备注：{{ disc.system.note }}</small>
                    </div>
                    <div class="compare-box" data-highlight="true">
                      <small class="ledger-muted">导出账单记录</small>
                      <div>{{ disc.bill.date }} · {{ disc.bill.sourceFileName || '账单' }}</div>
                      <strong class="ledger-amount">{{ formatSigned(statementSignedDelta(disc.bill), disc.bill.currency) }}</strong>
                      <small v-if="disc.bill.note" class="ledger-muted">{{ disc.bill.note }}</small>
                    </div>
                  </div>
                  <p v-if="previewRowByKey(activeReview, disc.bill.key)?.issue" class="ledger-error">
                    {{ issueLabel(previewRowByKey(activeReview, disc.bill.key)?.issue) }}
                  </p>
                  <p v-if="(disc.bill.kind === 'refund' || disc.bill.kind === 'transfer') && disc.bill.kind !== disc.system.kind" class="ledger-muted">
                    请保留现有流水，并在流水页核实退款原单或转账对端后处理。
                  </p>
                  <div v-if="!activeReview.settled" class="ledger-actions">
                    <button
                      v-if="!disc.bill.kind || disc.bill.kind === disc.system.kind"
                      class="ledger-button"
                      type="button"
                      :aria-pressed="activeReview.discrepancyActions[disc.id] === 'update'"
                      @click="setDiscrepancyAction(disc.id, 'update')"
                    >以账单修正系统</button>
                    <button
                      v-if="disc.bill.kind !== 'refund' && disc.bill.kind !== 'transfer'"
                      class="ledger-button"
                      type="button"
                      :aria-pressed="activeReview.discrepancyActions[disc.id] === 'replace'"
                      @click="setDiscrepancyAction(disc.id, 'replace')"
                    >删旧建新</button>
                    <button
                      v-if="disc.bill.kind !== 'refund' && disc.bill.kind !== 'transfer'"
                      class="ledger-button"
                      type="button"
                      :aria-pressed="activeReview.discrepancyActions[disc.id] === 'split'"
                      @click="setDiscrepancyAction(disc.id, 'split')"
                    >拆开另记</button>
                    <button
                      class="ledger-button"
                      type="button"
                      :aria-pressed="activeReview.discrepancyActions[disc.id] === 'keep'"
                      @click="setDiscrepancyAction(disc.id, 'keep')"
                    >保留系统</button>
                  </div>
                </div>
                <div class="diff-row-end">
                  <span class="reconcile-tag" data-tone="warn">
                    {{ activeReview.discrepancyActions[disc.id] === 'update' ? '将修正' : activeReview.discrepancyActions[disc.id] === 'replace' ? '删旧建新' : activeReview.discrepancyActions[disc.id] === 'split' ? '拆开另记' : '保留系统' }}
                  </span>
                </div>
              </div>
            </article>

            <!-- 系统多记 -->
            <article v-for="sys in activeReview.diff.extraInSystem" :key="'extra-' + sys.id" class="diff-row">
              <div class="diff-row-main">
                <span class="diff-icon" data-tone="danger">−</span>
                <div>
                  <strong>{{ ledgerTransactionLabel(sys, categories, accounts) }}<template v-if="sys.note"> · {{ sys.note }}</template></strong>
                  <p class="ledger-muted">
                    {{ sys.date }} · {{ ledgerTransactionAccounts(sys, accounts) }} · 系统多记（导出账单中无对应记录）
                  </p>
                  <p v-if="sys.hasRefunds" class="ledger-error">该支出有关联退款，不能单独删除。</p>
                  <p v-if="previewDeleteById(activeReview, sys.id)?.issue" class="ledger-error">
                    {{ issueLabel(previewDeleteById(activeReview, sys.id)?.issue) }}
                  </p>
                  <div v-if="!activeReview.settled" class="ledger-actions">
                    <button
                      class="ledger-button ledger-button-danger"
                      type="button"
                      :disabled="sys.hasRefunds"
                      :aria-pressed="activeReview.extraActions[sys.id] === 'delete'"
                      @click="setExtraAction(sys.id, 'delete')"
                    >删除该多记流水</button>
                    <button
                      class="ledger-button"
                      type="button"
                      :aria-pressed="activeReview.extraActions[sys.id] === 'keep'"
                      @click="setExtraAction(sys.id, 'keep')"
                    >保留（暂不对账）</button>
                  </div>
                </div>
                <div class="diff-row-end">
                  <strong class="ledger-amount">{{ ledgerTransactionMoney(sys) }}</strong>
                  <span class="reconcile-tag" :data-tone="activeReview.extraActions[sys.id] === 'delete' ? 'danger' : 'neutral'">
                    {{ activeReview.extraActions[sys.id] === 'delete' ? '将删除' : '保留' }}
                  </span>
                </div>
              </div>
            </article>

            <p v-if="diffTab === 'issues' && !hasAccountIssues(activeReview)" class="ledger-muted">
              当前账户没有出入项。
            </p>
          </template>

          <!-- 已一致：待关联手工流水 + 已核平流水 -->
          <template v-if="diffTab === 'matched' || diffTab === 'all'">
            <article v-for="pair in activeReview.diff.matchedUnlinked" :key="'link-' + pair.bill.key" class="diff-row">
              <div class="diff-row-main">
                <input
                  type="checkbox"
                  :checked="!activeReview.unlinkKeys[pair.bill.key]"
                  :disabled="Boolean(activeReview.settled) || submitting"
                  @change="setUnlinkChecked(pair.bill.key, $event)"
                >
                <div>
                  <strong>{{ pair.system.note || ledgerTransactionLabel(pair.system, categories, accounts) }}</strong>
                  <p class="ledger-muted">
                    {{ pair.system.date }} · 一致待关联（确认后仅补充账单来源并标记已对账，不改余额）
                    <template v-if="pair.boundary"> · 跨边界匹配</template>
                  </p>
                </div>
                <div class="diff-row-end">
                  <strong class="ledger-amount">{{ ledgerTransactionMoney(pair.system) }}</strong>
                  <span class="reconcile-tag" data-tone="success">一致关联</span>
                </div>
              </div>
            </article>

            <article v-for="pair in activeReview.diff.matched" :key="'match-' + pair.bill.key" class="diff-row">
              <div class="diff-row-main">
                <span class="diff-icon" data-tone="success">✓</span>
                <div>
                  <strong>{{ pair.system.note || ledgerTransactionLabel(pair.system, categories, accounts) }}</strong>
                  <p class="ledger-muted">
                    {{ pair.system.date }} · 已核平
                    <template v-if="pair.boundary"> · 跨边界匹配</template>
                  </p>
                </div>
                <div class="diff-row-end">
                  <strong class="ledger-amount">{{ ledgerTransactionMoney(pair.system) }}</strong>
                  <span class="reconcile-tag" data-tone="neutral">已核平</span>
                </div>
              </div>
            </article>

            <p v-if="activeReview.diff.otherChannel.length" class="ledger-muted other-channel-note">
              另有 {{ activeReview.diff.otherChannel.length }} 笔其他渠道系统流水已自动保留（渠道核对模式不计为多记）。
            </p>
          </template>
        </div>

        <!-- 右侧共享余额影响面板 -->
        <LedgerBalanceImpactPanel
          :accounts="accounts"
          :impacts="accountBalanceImpacts(activeReview)"
          :reconciliation="accountClosingInfo(activeReview)"
          :previewing="activeReview.previewing"
          footer-note="无出入或仅关联流水时，账户余额保持不变。"
        >
          <template v-if="reviewStates.length > 1" #extra>
            <div class="all-accounts-summary">
              <h3>全部已选账户变动总览</h3>
              <dl class="impact-dl">
                <template v-for="item in reviewStates" :key="item.accountId">
                  <dt>{{ accountName(item.accountId) }}</dt>
                  <dd>
                    <template v-if="item.settled">已确认 ✓</template>
                    <template v-else-if="item.preview">
                      {{ formatSigned(item.preview.afterBalanceMinor - item.preview.beforeBalanceMinor, accountById.get(item.accountId)?.currency) }}
                    </template>
                    <template v-else>{{ hasAccountIssues(item) ? '待核对' : '余额不变' }}</template>
                  </dd>
                </template>
              </dl>
            </div>
          </template>
        </LedgerBalanceImpactPanel>
      </div>

      <!-- 底部确认操作栏 -->
      <div class="reconcile-footer">
        <button class="ledger-button" type="button" :disabled="submitting" @click="step = 'scope'">上一步</button>
        <div class="ledger-actions">
          <button
            v-if="!activeReview.settled"
            class="ledger-button"
            type="button"
            :disabled="submitting || activeReview.previewing || Boolean(activeReview.preview && !activeReview.preview.ready)"
            @click="confirmActiveAccount"
          >
            {{
              activeReview.retryCommit
                ? '重试当前账户提交'
                : activeReview.preview && activeReview.preview.afterBalanceMinor !== activeReview.preview.beforeBalanceMinor
                  ? `确认「${accountName(activeReview.accountId)}」（更新余额）`
                  : `确认「${accountName(activeReview.accountId)}」（不更新余额）`
            }}
          </button>
          <button
            v-if="unsettledCount > 0"
            class="ledger-button ledger-button-primary"
            type="button"
            :disabled="submitting"
            @click="confirmAllAccounts"
          >
            {{ submitting ? '正在提交…' : unsettledCount === 1 ? '确认完成对账' : `一键确认全部账户（${unsettledCount}）` }}
          </button>
          <button v-else class="ledger-button ledger-button-primary" type="button" @click="step = 'done'">查看对账汇总</button>
        </div>
      </div>
    </section>

    <!-- STEP 4: 多账户对账完成汇总 -->
    <section v-else-if="step === 'done'" class="reconcile-card ledger-stack" aria-live="polite">
      <div class="ledger-section-head">
        <h2>已完成 {{ settledResults.length }} 个账户的对账</h2>
        <span class="reconcile-tag" data-tone="success">
          {{ changedAccountCount }} 个有出入已更新余额 · {{ unchangedAccountCount }} 个无出入余额不变
        </span>
      </div>

      <article v-for="{ state: item, result } in settledResults" :key="item.accountId" class="done-row">
        <div>
          <div class="ledger-actions">
            <strong>{{ result.account.name }}</strong>
            <span class="reconcile-tag" :data-tone="result.reconciliation.scope === 'full' ? 'accent' : 'warn'">
              {{ result.reconciliation.scope === 'full' ? '全量对账' : '渠道核对' }}
            </span>
          </div>
          <p class="ledger-muted">
            区间 {{ result.reconciliation.startDate }} ~ {{ result.reconciliation.endDate }} ·
            新增 {{ result.reconciliation.createdCount }} ·
            修正 {{ result.reconciliation.updatedCount }} ·
            删除 {{ result.reconciliation.deletedCount }} ·
            关联 {{ result.reconciliation.linkedCount }} ·
            已核平 {{ result.reconciliation.matchedCount }}
            <template v-if="result.reconciliation.keptExtraCount"> · 保留 {{ result.reconciliation.keptExtraCount }}</template>
          </p>
        </div>
        <div class="diff-row-end">
          <strong class="ledger-amount">{{ formatAccountBalance(result.account.balanceMinor, result.account) }}</strong>
          <small class="ledger-muted">
            {{
              result.reconciliation.statementBalanceMinor !== undefined
                ? (result.reconciliation.differenceMinor === 0 ? '期末余额已平账' : `期末差额 ${formatSigned(result.reconciliation.differenceMinor, result.account.currency)}`)
                : '仅明细核对'
            }}
          </small>
        </div>
      </article>

      <div class="ledger-actions">
        <button class="ledger-button" type="button" @click="resetAll">继续对账</button>
        <NuxtLink class="ledger-button" to="/ledger">查看流水</NuxtLink>
        <NuxtLink class="ledger-button ledger-button-primary" to="/ledger/accounts">返回账户与分类</NuxtLink>
      </div>
    </section>
  </LedgerShell>
</template>

<style scoped>
.reconcile-steps,
.reconcile-footer,
.reconcile-tabs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 0.5rem;
}
.reconcile-steps { margin-bottom: 1.2rem; }
.reconcile-footer { justify-content: space-between; }
.reconcile-steps [aria-current],
.reconcile-tabs [aria-pressed="true"],
.diff-row [aria-pressed="true"] {
  background: var(--accent-soft);
  border-color: var(--accent);
  color: var(--accent-deep);
}
.reconcile-card {
  min-width: 0;
  padding: clamp(0.8rem, 2.6vw, 1.15rem);
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}
.reconcile-card :is(h2, h3, p, dl) {
  margin: 0;
  overflow-wrap: anywhere;
}
.reconcile-card h2 {
  font-family: var(--font-display);
  font-size: 1.16rem;
}
.group-heading {
  font-size: 0.9rem;
  color: var(--ink-soft);
}
.account-check-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.65rem;
}
.account-check-card {
  display: flex;
  align-items: flex-start;
  gap: 0.55rem;
  padding: 0.7rem 0.8rem;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--paper);
  cursor: pointer;
}
.account-check-card[data-checked="true"] {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.account-check-card input {
  margin-top: 0.25rem;
  accent-color: var(--accent-deep);
}
.account-check-body {
  min-width: 0;
  flex: 1;
}
.file-row {
  padding-top: 0.7rem;
  border-top: 1px solid var(--line);
  display: grid;
  gap: 0.5rem;
}
.file-row-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 0.6rem;
}
.compact-select,
.compact-input {
  min-height: 36px;
  padding: 0.3rem 0.55rem;
  border: 1px solid var(--line-strong);
  border-radius: 8px;
  background: var(--paper-raised);
  color: var(--ink);
  font-size: 0.88rem;
}
.compact-field {
  max-width: 28rem;
}
.stream-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
}
.stream-chip {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.45rem 0.7rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
  font-size: 0.88rem;
  cursor: pointer;
}
.stream-chip[data-selected="true"] {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.stream-chip input {
  accent-color: var(--accent-deep);
}
.scope-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0.75rem;
}
.acct-switcher {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr));
  gap: 0.65rem;
}
.acct-pill {
  display: grid;
  gap: 0.35rem;
  padding: 0.7rem 0.85rem;
  border: 1px solid var(--line-strong);
  border-radius: 10px;
  background: var(--paper-raised);
  text-align: left;
  cursor: pointer;
}
.acct-pill[aria-selected="true"] {
  border-color: var(--accent-deep);
  background: var(--accent-soft);
}
.reconcile-banner {
  margin: 0;
  padding: 0.75rem 1rem;
  border-radius: var(--ledger-radius);
  font-size: 0.92rem;
}
.reconcile-banner[data-tone="success"] {
  background: #e7f3ed;
  border: 1px solid #b9dec9;
  color: var(--success);
}
.reconcile-banner[data-tone="warn"] {
  background: #faf1e1;
  border: 1px solid #e6d1a8;
  color: var(--warning);
}
.reconcile-review {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: 0.9rem;
  align-items: start;
}
.reconcile-tabs {
  margin: 0.75rem 0;
}
.diff-row {
  padding: 0.75rem 0;
  border-top: 1px solid var(--line);
}
.diff-row-main {
  display: grid;
  grid-template-columns: 1.3rem minmax(0, 1fr) auto;
  gap: 0.55rem;
  align-items: start;
}
.diff-row-main input[type="checkbox"] {
  margin-top: 0.25rem;
  accent-color: var(--accent-deep);
}
.diff-icon {
  font-weight: 700;
  text-align: center;
}
.diff-icon[data-tone="warn"] { color: var(--warning); }
.diff-icon[data-tone="danger"] { color: var(--danger); }
.diff-icon[data-tone="success"] { color: var(--success); }
.diff-row-end {
  text-align: end;
  display: grid;
  justify-items: end;
  gap: 0.25rem;
}
.diff-detail {
  margin: 0.6rem 0 0 1.85rem;
  padding: 0.7rem 0.85rem;
  border-radius: 8px;
  background: var(--paper);
}
.compare-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.6rem;
}
.compare-box {
  display: grid;
  gap: 0.15rem;
  padding: 0.6rem 0.7rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
  font-size: 0.88rem;
}
.compare-box[data-highlight="true"] {
  border-color: var(--accent);
  background: var(--paper-raised);
}
.reconcile-tag {
  display: inline-flex;
  align-items: center;
  padding: 0.13rem 0.42rem;
  border-radius: 5px;
  font-size: 0.78rem;
  font-weight: 600;
  background: var(--paper-deep);
  color: var(--ink-soft);
  white-space: nowrap;
}
.reconcile-tag[data-tone="accent"] { background: var(--accent-soft); color: var(--accent-deep); }
.reconcile-tag[data-tone="success"] { background: #e7f3ed; color: var(--success); }
.reconcile-tag[data-tone="warn"] { background: #faf1e1; color: var(--warning); }
.reconcile-tag[data-tone="danger"] { background: #faeeec; color: var(--danger); }
.reconcile-hint {
  color: var(--accent-deep);
  font-size: 0.84rem;
}
.text-link-button {
  padding: 0.2rem 0.15rem;
  border: 0;
  background: transparent;
  color: var(--accent-deep);
  text-decoration: underline;
  cursor: pointer;
}
.reconcile-check {
  display: flex;
  align-items: flex-start;
  gap: 0.45rem;
}
.reconcile-check input {
  margin-top: 0.25rem;
  accent-color: var(--accent-deep);
}
.other-channel-note {
  padding-top: 0.7rem;
  border-top: 1px solid var(--line);
}
.all-accounts-summary {
  padding-top: 0.65rem;
  border-top: 1px solid var(--line);
}
.all-accounts-summary h3 {
  font-size: 0.92rem;
  margin-bottom: 0.35rem;
}
.impact-dl {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 0.2rem 0.5rem;
  font-size: 0.86rem;
}
.impact-dl dd {
  margin: 0;
  text-align: end;
  font-variant-numeric: tabular-nums;
}
.done-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 0.75rem;
  padding: 0.75rem 0.85rem;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--paper);
}

@media (max-width: 760px) {
  .reconcile-review,
  .scope-grid,
  .account-check-grid,
  .compare-grid {
    grid-template-columns: 1fr;
  }
  .diff-detail {
    margin-left: 0;
  }
}
</style>
