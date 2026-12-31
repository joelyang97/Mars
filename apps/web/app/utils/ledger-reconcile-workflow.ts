import type { LedgerKind } from './ledger'
import { ledgerError } from './ledger.ts'
import type {
  ImportInput,
  LedgerImportBatch,
  LedgerImportPreview,
  LedgerImportResult,
  LedgerImportRow,
} from './ledger-import'
import type {
  AccountSourceStream,
  ImportSource,
  StatementEntry,
} from './ledger-statement'
import { importChunks } from './ledger-statement.ts'
import type {
  AccountReconcileDiff,
  CrossAccountTransferPair,
  LedgerReconcileBatch,
  LedgerReconcileDelete,
  LedgerReconcilePreview,
  LedgerReconcileResult,
  LedgerReconciliationSnapshot,
} from './ledger-reconcile'
import {
  detectCrossAccountTransferPairs,
  reconcileAccountStatement,
  reconciliationFitsRequest,
  statementSignedDelta,
} from './ledger-reconcile.ts'

export type DiscrepancyAction = 'update' | 'replace' | 'split' | 'keep'
export type ExtraAction = 'delete' | 'keep'

export interface AccountScopeConfig {
  accountId: string
  streams: AccountSourceStream[]
  startDate: string
  endDate: string
  closingInput: string
  duplicateRemovedCount: number
  rows: StatementEntry[]
  sources: ImportSource[]
}

export interface MissingEdit {
  selected: boolean
  kind?: LedgerKind
  categoryId?: string
  counterAccountId?: string
  exchangeRate?: string
  originalExpenseId?: string
  accepted?: boolean
}

export interface AccountReviewState {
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

export interface ReconcileWorkflowApi {
  previewImport: (batch: LedgerImportBatch, signal?: AbortSignal) => Promise<LedgerImportPreview>
  commitImport: (body: { batch: LedgerImportBatch; token: string; operationId: string }) => Promise<LedgerImportResult>
  reconciliationSnapshot: (query: { accountId: string; startDate: string; endDate: string }, signal?: AbortSignal) => Promise<LedgerReconciliationSnapshot>
  previewReconciliation: (batch: LedgerReconcileBatch, signal?: AbortSignal) => Promise<LedgerReconcilePreview>
  commitReconciliation: (body: { batch: LedgerReconcileBatch; token: string; operationId: string }) => Promise<LedgerReconcileResult>
}

export interface BuildBatchContext {
  reviewStates: readonly AccountReviewState[]
  crossTransferPairs: readonly CrossAccountTransferPair[]
  spendCategoryId: string
  incomeCategoryId: string
  sessionBatchId?: string
  parseClosingMinor?: (config: AccountScopeConfig) => number | undefined
}

export interface BuiltReconcileBatch {
  batch: LedgerReconcileBatch
  excessCreates: LedgerImportRow[]
  localBlockedCount: number
}

export function initAccountReviewState(
  config: AccountScopeConfig,
  snapshot: LedgerReconciliationSnapshot,
  scope: 'full' | 'partial',
): AccountReviewState {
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

export function detectActiveCrossTransferPairs(reviewStates: readonly AccountReviewState[]): CrossAccountTransferPair[] {
  const map = new Map<string, AccountReconcileDiff>()
  for (const state of reviewStates) {
    if (!state.settled) map.set(state.accountId, state.diff)
  }
  return detectCrossAccountTransferPairs(map)
}

export function transferPairForOut(
  pairs: readonly CrossAccountTransferPair[],
  accountId: string,
  billKey: string,
): CrossAccountTransferPair | undefined {
  return pairs.find(p => p.fromAccountId === accountId && p.outBillKey === billKey)
}

export function transferPairForIn(
  pairs: readonly CrossAccountTransferPair[],
  accountId: string,
  billKey: string,
): CrossAccountTransferPair | undefined {
  return pairs.find(p => p.toAccountId === accountId && p.inBillKey === billKey)
}

export function pendingTransferSources(
  pairs: readonly CrossAccountTransferPair[],
  reviewStates: readonly AccountReviewState[],
  accountId: string,
): string[] {
  return pairs
    .filter(pair => pair.toAccountId === accountId && reviewStates.some(other =>
      other.accountId === pair.fromAccountId && other.missingEdits[pair.outBillKey]?.selected))
    .map(pair => pair.fromAccountId)
}

export function buildImportRowForMissing(
  state: AccountReviewState,
  bill: StatementEntry,
  ctx: Pick<BuildBatchContext, 'reviewStates' | 'crossTransferPairs' | 'spendCategoryId' | 'incomeCategoryId'>,
): LedgerImportRow | undefined {
  const edit = state.missingEdits[bill.key]
  if (!edit?.selected) return undefined
  if (bill.issue && !edit.accepted) return undefined

  // 如果是跨账户联动转账的转入侧，且转出侧已选中创建，本侧暂不重复创建
  const inPair = transferPairForIn(ctx.crossTransferPairs, state.accountId, bill.key)
  if (inPair) {
    const outReview = ctx.reviewStates.find(r => r.accountId === inPair.fromAccountId)
    if (outReview && !outReview.settled && outReview.missingEdits[inPair.outBillKey]?.selected) {
      return undefined
    }
  }

  const outPair = transferPairForOut(ctx.crossTransferPairs, state.accountId, bill.key)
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
    input.categoryId = edit.categoryId || (kind === 'expense' ? ctx.spendCategoryId : ctx.incomeCategoryId)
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

export function buildBatchForState(state: AccountReviewState, ctx: BuildBatchContext): BuiltReconcileBatch {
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
        accountId: state.accountId, categoryId: kind === 'expense' ? ctx.spendCategoryId : ctx.incomeCategoryId,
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
          accountId: state.accountId, categoryId: kind === 'expense' ? ctx.spendCategoryId : ctx.incomeCategoryId,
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
    const inPair = transferPairForIn(ctx.crossTransferPairs, state.accountId, bill.key)
    const outReview = inPair ? ctx.reviewStates.find(r => r.accountId === inPair.fromAccountId) : undefined
    if (inPair && outReview && !outReview.settled && outReview.missingEdits[inPair.outBillKey]?.selected) {
      continue
    }
    const wire = buildImportRowForMissing(state, bill, ctx)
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
    batchId: ctx.sessionBatchId || undefined,
    accountId: state.accountId,
    source: state.config.sources.join(',') || 'manual',
    scope: state.scope,
    startDate: state.config.startDate,
    endDate: state.config.endDate,
    statementBalanceMinor: ctx.parseClosingMinor?.(state.config),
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

export interface ReconcileCommitContext {
  api: ReconcileWorkflowApi
  getReviewStates: () => readonly AccountReviewState[]
  getCrossTransferPairs?: () => readonly CrossAccountTransferPair[]
  spendCategoryId: () => string
  incomeCategoryId: () => string
  sessionBatchId: () => string
  resolveScope?: (config: AccountScopeConfig) => 'full' | 'partial'
  parseClosingMinor?: (config: AccountScopeConfig) => number | undefined
  accountName: (id: string | undefined) => string
  formatError?: (cause: unknown, fallback: string) => string
  onProgress?: (message: string) => void
  onError?: (message: string) => void
  onAfterConflictReload?: (state: AccountReviewState) => Promise<void>
  createOperationId?: () => string
}

function buildBatchContextFromCommit(ctx: ReconcileCommitContext): BuildBatchContext {
  const reviewStates = ctx.getReviewStates()
  return {
    reviewStates,
    crossTransferPairs: ctx.getCrossTransferPairs
      ? ctx.getCrossTransferPairs()
      : detectActiveCrossTransferPairs(reviewStates),
    spendCategoryId: ctx.spendCategoryId(),
    incomeCategoryId: ctx.incomeCategoryId(),
    sessionBatchId: ctx.sessionBatchId(),
    parseClosingMinor: ctx.parseClosingMinor,
  }
}

export async function reloadAccountSnapshot(
  state: AccountReviewState,
  api: Pick<ReconcileWorkflowApi, 'reconciliationSnapshot'>,
  resolveScope?: (config: AccountScopeConfig) => 'full' | 'partial',
): Promise<void> {
  const snapshot = await api.reconciliationSnapshot({
    accountId: state.accountId,
    startDate: state.config.startDate,
    endDate: state.config.endDate,
  })
  const scope = resolveScope ? resolveScope(state.config) : state.scope
  const refreshed = initAccountReviewState(state.config, snapshot, scope)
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
  state.scope = refreshed.scope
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

export async function commitSingleAccount(
  state: AccountReviewState,
  ctx: ReconcileCommitContext,
): Promise<boolean> {
  const formatError = ctx.formatError ?? ledgerError
  const nextOperationId = ctx.createOperationId ?? (() => crypto.randomUUID())

  ctx.onError?.('')
  const built = buildBatchForState(state, buildBatchContextFromCommit(ctx))
  if (!reconciliationFitsRequest(state.retryCommit?.batch ?? built.batch)) {
    ctx.onError?.('对账范围超过单次请求上限，请缩短对账日期区间。')
    return false
  }
  if (built.localBlockedCount > 0 && !state.retryCommit) {
    ctx.onError?.(`${ctx.accountName(state.accountId)} 存在 ${built.localBlockedCount} 笔信息不完整的待导入流水，请展开补齐或取消勾选。`)
    return false
  }

  // 若存在超过 75 笔的超额新增流水，先分批通过共享 imports/commit 入账，再刷新快照完成最终对账提交
  if (!state.retryCommit && built.excessCreates.length > 0) {
    const chunks = importChunks(built.excessCreates)
    for (let i = 0; i < chunks.length; i++) {
      const keys = new Set(chunks[i] || [])
      const rows = built.excessCreates.filter(r => keys.has(r.key))
      ctx.onProgress?.(`${ctx.accountName(state.accountId)}：正在分批预导入漏记流水 (${i + 1}/${chunks.length})…`)
      const importPreview = await ctx.api.previewImport({ rows })
      if (importPreview.rows.some(row => !row.ready && row.status !== 'duplicate')) {
        await reloadAccountSnapshot(state, ctx.api, ctx.resolveScope)
        ctx.onError?.('部分分批导入流水无法入账，请核对退款关联或缩短对账日期区间。')
        return false
      }
      await ctx.api.commitImport({
        batch: { rows },
        token: importPreview.token,
        operationId: nextOperationId(),
      })
    }
    ctx.onProgress?.(`${ctx.accountName(state.accountId)}：正在刷新对账快照…`)
    await reloadAccountSnapshot(state, ctx.api, ctx.resolveScope)
    const refreshedBatch = buildBatchForState(state, buildBatchContextFromCommit(ctx)).batch
    if (JSON.stringify([built.batch.rows, built.batch.deletes]) !== JSON.stringify([refreshedBatch.rows, refreshedBatch.deletes])) {
      ctx.onError?.('分批导入后，待确认操作发生变化，请核对并重新确认。')
      return false
    }
  }

  // 每次提交前确保拿到最新 preview token
  const latestBuilt = buildBatchForState(state, buildBatchContextFromCommit(ctx))
  if (!state.retryCommit && (latestBuilt.localBlockedCount || latestBuilt.excessCreates.length ||
    !reconciliationFitsRequest(latestBuilt.batch))) {
    ctx.onError?.('刷新后仍有未处理的流水，请重新核对后确认。')
    return false
  }
  ctx.onProgress?.(`正在提交「${ctx.accountName(state.accountId)}」的对账确认…`)
  const preview = state.retryCommit
    ? undefined
    : await ctx.api.previewReconciliation(latestBuilt.batch)
  if (preview) {
    state.preview = preview
    if (!preview.ready) {
      ctx.onError?.(`${ctx.accountName(state.accountId)} 存在尚未解决的阻塞项，请检查后重试。`)
      return false
    }
  }
  const request = state.retryCommit || {
    batch: latestBuilt.batch,
    token: preview?.token || '',
    operationId: nextOperationId(),
  }

  try {
    const result = await ctx.api.commitReconciliation(request)
    state.retryCommit = undefined
    state.settled = result
    return true
  } catch (cause) {
    const status = typeof cause === 'object' && cause !== null && 'statusCode' in cause ? cause.statusCode : undefined
    state.retryCommit = typeof status !== 'number' || Number(status) >= 500 ? request : undefined
    ctx.onError?.(formatError(cause, state.retryCommit ? '未能确认提交结果，请使用同一次操作重试。' : '对账提交未成功，请核对后重试。'))
    if (status === 409) {
      await reloadAccountSnapshot(state, ctx.api, ctx.resolveScope)
      await ctx.onAfterConflictReload?.(state)
    }
    return false
  }
}

export async function commitSingleAccountAndRefresh(
  state: AccountReviewState,
  ctx: ReconcileCommitContext,
): Promise<boolean> {
  const formatError = ctx.formatError ?? ledgerError
  const reviewStates = ctx.getReviewStates()
  const pairs = ctx.getCrossTransferPairs
    ? ctx.getCrossTransferPairs()
    : detectActiveCrossTransferPairs(reviewStates)

  if (!state.snapshotStale && pendingTransferSources(pairs, reviewStates, state.accountId).length > 0) {
    ctx.onError?.('请先确认关联转账的转出账户。')
    return false
  }
  const counterpartIds = new Set(pairs.filter(pair => pair.fromAccountId === state.accountId &&
    state.missingEdits[pair.outBillKey]?.selected).map(pair => pair.toAccountId))
  const counterparts = reviewStates.filter(other => !other.settled && counterpartIds.has(other.accountId))
  try {
    if (state.snapshotStale) {
      await reloadAccountSnapshot(state, ctx.api, ctx.resolveScope)
      ctx.onError?.('已刷新关联转账的账户流水，请重新核对后确认。')
      return false
    }
    for (const other of counterparts) other.snapshotStale = true
    const committed = await commitSingleAccount(state, ctx)
    for (const other of counterparts) await reloadAccountSnapshot(other, ctx.api, ctx.resolveScope)
    return committed
  } catch (cause) {
    ctx.onError?.(state.settled
      ? '对账已保存。读取对端流水失败，请重新核对后继续。'
      : formatError(cause, '对账处理中断，请重新核对快照。'))
    return false
  }
}
