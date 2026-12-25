import type { LedgerAccount, LedgerBook, LedgerCurrency, LedgerTransaction } from './ledger'
import type { LedgerImportRow, LedgerImportRowPreview } from './ledger-import'
import type { StatementEntry } from './ledger-statement'

export interface LedgerReconciliation {
  id: string
  batchId?: string
  accountId: string
  source: string
  scope: 'full' | 'partial'
  startDate: string
  endDate: string
  bookBalanceMinor: number
  statementBalanceMinor?: number
  differenceMinor: number
  matchedCount: number
  createdCount: number
  updatedCount: number
  deletedCount: number
  linkedCount: number
  keptExtraCount: number
  note: string
  createdAt: string
}

export interface LedgerReconciliationList {
  book: LedgerBook
  reconciliations: LedgerReconciliation[]
}

export type LedgerSnapshotTransaction = LedgerTransaction & {
  importReferences?: Record<string, string>
  reconciled: boolean
  hasRefunds: boolean
  inRange: boolean
}

export interface LedgerReconciliationSnapshot {
  book: LedgerBook
  account: LedgerAccount
  startDate: string
  endDate: string
  openingBalanceMinor: number
  closingBalanceMinor: number
  transactions: LedgerSnapshotTransaction[]
  lastReconciliation?: LedgerReconciliation
}

export interface LedgerReconcileDelete {
  transactionId: string
  expectedVersion: number
}

export interface LedgerReconcileBatch {
  batchId?: string
  accountId: string
  source: string
  scope: 'full' | 'partial'
  startDate: string
  endDate: string
  statementBalanceMinor?: number
  rows: LedgerImportRow[]
  deletes: LedgerReconcileDelete[]
  reconcileIds?: string[]
  markAllInRange?: boolean
  excludeReconcileIds?: string[]
  matchedCount: number
  keptExtraCount: number
  note?: string
}

export interface LedgerReconcileDeletePreview {
  transactionId: string
  ready: boolean
  issue?: string
}

export interface LedgerReconcilePreview {
  accountId: string
  rows: LedgerImportRowPreview[]
  deletes: LedgerReconcileDeletePreview[]
  balances: { accountId: string; currency: LedgerCurrency; beforeMinor: number; afterMinor: number }[]
  beforeBalanceMinor: number
  afterBalanceMinor: number
  projectedClosingMinor: number
  statementBalanceMinor?: number
  differenceMinor: number
  ready: boolean
  token: string
}

export interface LedgerReconcileResult {
  reconciliation: LedgerReconciliation
  account: LedgerAccount
}

export interface ReconcileMatchedPair {
  bill: StatementEntry
  system: LedgerSnapshotTransaction
  boundary: boolean
}

export interface ReconcileDiscrepancy {
  id: string
  reason: 'reference_changed' | 'amount_or_date_diff'
  bill: StatementEntry
  system: LedgerSnapshotTransaction
  diffDays: number
  diffMinor: number
  boundary: boolean
}

export interface AccountReconcileDiff {
  accountId: string
  scope: 'full' | 'partial'
  matched: ReconcileMatchedPair[]
  matchedUnlinked: ReconcileMatchedPair[]
  discrepancies: ReconcileDiscrepancy[]
  missingInSystem: StatementEntry[]
  extraInSystem: LedgerSnapshotTransaction[]
  otherChannel: LedgerSnapshotTransaction[]
  skippedBill: StatementEntry[]
}

export interface CrossAccountTransferPair {
  id: string
  fromAccountId: string
  toAccountId: string
  outBillKey: string
  inBillKey: string
  amountMinor: number
  currency: LedgerCurrency
  date: string
}

export function accountSignedDelta(tx: LedgerTransaction, accountId: string): number {
  if (tx.kind === 'transfer') {
    if (tx.fromAccountId === accountId) {
      return -(tx.debitAmountMinor && tx.debitAmountMinor > 0 ? tx.debitAmountMinor : tx.amountMinor)
    }
    if (tx.toAccountId === accountId) {
      return tx.amountMinor
    }
    return 0
  }
  if (tx.accountId !== accountId) return 0
  return tx.kind === 'expense' ? -tx.amountMinor : tx.amountMinor
}

export function statementSignedDelta(entry: StatementEntry): number {
  if (entry.direction === 'out') return -entry.amountMinor
  if (entry.direction === 'in') return entry.amountMinor
  if (entry.kind === 'expense') return -entry.amountMinor
  return entry.amountMinor
}

export function reconciliationFitsRequest(batch: LedgerReconcileBatch): boolean {
  // Commit wraps the same batch with a 64-character preview token and a UUID.
  const body = { batch, token: '0'.repeat(64), operationId: '0'.repeat(36) }
  return new TextEncoder().encode(JSON.stringify(body)).length <= 64 * 1024
}

export function dayDistance(a: string, b: string): number {
  if (!a || !b) return 999
  const ta = Date.parse(a + 'T00:00:00Z')
  const tb = Date.parse(b + 'T00:00:00Z')
  if (Number.isNaN(ta) || Number.isNaN(tb)) return 999
  return Math.round(Math.abs(ta - tb) / 86_400_000)
}

function isBankSideOfTransfer(bill: StatementEntry, system: LedgerSnapshotTransaction): boolean {
  return system.kind === 'transfer' && (bill.kind === 'income' || bill.kind === 'expense')
}

export function reconcileAccountStatement(
  billRows: StatementEntry[],
  snapshot: LedgerReconciliationSnapshot,
  scope: 'full' | 'partial',
): AccountReconcileDiff {
  const accountId = snapshot.account.id
  const matched: ReconcileMatchedPair[] = []
  const matchedUnlinked: ReconcileMatchedPair[] = []
  const discrepancies: ReconcileDiscrepancy[] = []
  const skippedBill: StatementEntry[] = []

  const activeBills: StatementEntry[] = []
  for (const row of billRows) {
    if (row.skipped || !row.date || !row.amountMinor) {
      skippedBill.push(row)
    } else {
      activeBills.push(row)
    }
  }

  const usedBillKeys = new Set<string>()
  const usedSystemIds = new Set<string>()

  // Index snapshot transactions by import_references key for O(1) Stage 1 lookup.
  const systemByRef = new Map<string, LedgerSnapshotTransaction>()
  for (const tx of snapshot.transactions) {
    if (!tx.importReferences) continue
    for (const key of Object.keys(tx.importReferences)) {
      systemByRef.set(key, tx)
    }
  }

  // Stage 1: Exact reference key match.
  for (const bill of activeBills) {
    const sys = systemByRef.get(bill.key)
    if (!sys || usedSystemIds.has(sys.id)) continue
    usedBillKeys.add(bill.key)
    usedSystemIds.add(sys.id)
    const billDelta = statementSignedDelta(bill)
    const sysDelta = accountSignedDelta(sys, accountId)
    const matchingType = !bill.kind || sys.kind === bill.kind
    const bankSideOfTransfer = isBankSideOfTransfer(bill, sys)
    const matchingDate = sys.date === bill.date || (bankSideOfTransfer && dayDistance(sys.date, bill.date) <= 1)
    if (matchingDate && sysDelta === billDelta && (matchingType || bankSideOfTransfer) &&
        (!bill.currency || (sys.currency ?? snapshot.account.currency) === bill.currency || (sys.kind === 'transfer' && sys.fromAccountId === accountId && bill.currency === 'CNY' && Boolean(sys.debitAmountMinor)))) {
      matched.push({ bill, system: sys, boundary: !sys.inRange })
    } else {
      discrepancies.push({
        id: `ref:${bill.key}:${sys.id}`,
        reason: 'reference_changed',
        bill,
        system: sys,
        diffDays: dayDistance(bill.date, sys.date),
        diffMinor: billDelta - sysDelta,
        boundary: !sys.inRange,
      })
    }
  }

  // Index by day and signed amount once. Keep the original snapshot order as
  // the final tie breaker when a bill has candidates in several date buckets.
  type IndexedPosting = { system: LedgerSnapshotTransaction; delta: number; order: number }
  const exactByDay = new Map<string, IndexedPosting[]>()
  const directionByDay = new Map<string, IndexedPosting[]>()
  const dayNumber = (date: string) => Date.parse(date + 'T00:00:00Z') / 86_400_000
  const addPosting = (index: Map<string, IndexedPosting[]>, key: string, posting: IndexedPosting) => {
    const bucket = index.get(key)
    if (bucket) bucket.push(posting)
    else index.set(key, [posting])
  }
  for (const [order, system] of snapshot.transactions.entries()) {
    if (usedSystemIds.has(system.id)) continue
    const day = dayNumber(system.date)
    if (!Number.isFinite(day)) continue
    const delta = accountSignedDelta(system, accountId)
    const posting = { system, delta, order }
    addPosting(exactByDay, `${day}:${delta}`, posting)
    if (system.inRange) addPosting(directionByDay, `${day}:${Math.sign(delta)}`, posting)
  }

  // Stage 2: Exact posting match on unmatched manual transactions (same signed delta, <= 3 days).
  const remainingBillsAfterStage1 = activeBills.filter(b => !usedBillKeys.has(b.key))
  type PairCandidate = { bill: StatementEntry; system: LedgerSnapshotTransaction; score: number; billOrder: number; systemOrder: number }
  const compareCandidates = (a: PairCandidate, b: PairCandidate) =>
    a.score - b.score || a.bill.row - b.bill.row || a.billOrder - b.billOrder || a.systemOrder - b.systemOrder
  const exactCandidates: PairCandidate[] = []
  for (const [billOrder, bill] of remainingBillsAfterStage1.entries()) {
    const billDelta = statementSignedDelta(bill)
    const day = dayNumber(bill.date)
    for (let offset = -3; offset <= 3; offset++) {
      for (const { system, order } of exactByDay.get(`${day + offset}:${billDelta}`) ?? []) {
        const kindMismatch = bill.kind && system.kind !== bill.kind
        if (kindMismatch && !isBankSideOfTransfer(bill, system)) continue
        const boundaryPenalty = system.inRange ? 0 : 10
        const score = boundaryPenalty * 100 + Math.abs(offset) * 10 + Number(Boolean(kindMismatch))
        exactCandidates.push({ bill, system, score, billOrder, systemOrder: order })
      }
    }
  }
  exactCandidates.sort(compareCandidates)
  for (const cand of exactCandidates) {
    if (usedBillKeys.has(cand.bill.key) || usedSystemIds.has(cand.system.id)) continue
    usedBillKeys.add(cand.bill.key)
    usedSystemIds.add(cand.system.id)
    matchedUnlinked.push({ bill: cand.bill, system: cand.system, boundary: !cand.system.inRange })
  }

  // Stage 3: Fuzzy discrepancy match (same direction, same day OR <= 3 days with small amount delta).
  const remainingBillsAfterStage2 = activeBills.filter(b => !usedBillKeys.has(b.key))
  const fuzzyCandidates: (PairCandidate & { diffDays: number; diffMinor: number })[] = []
  for (const [billOrder, bill] of remainingBillsAfterStage2.entries()) {
    const billDelta = statementSignedDelta(bill)
    const billSign = Math.sign(billDelta)
    if (billSign === 0) continue
    const absBill = Math.abs(billDelta)
    const tolerance = Math.max(500, Math.round(absBill * 0.1))
    const day = dayNumber(bill.date)
    for (let offset = -3; offset <= 3; offset++) {
      for (const { system, delta, order } of directionByDay.get(`${day + offset}:${billSign}`) ?? []) {
        if (usedSystemIds.has(system.id)) continue
        const diffMinor = billDelta - delta
        const absDiff = Math.abs(diffMinor)
        if (offset !== 0 && absDiff > tolerance) continue
        const diffDays = Math.abs(offset)
        const score = diffDays * 2000 + Math.min(1000, Math.round((absDiff / absBill) * 1000))
        fuzzyCandidates.push({ bill, system, score, diffDays, diffMinor, billOrder, systemOrder: order })
      }
    }
  }
  fuzzyCandidates.sort(compareCandidates)
  for (const cand of fuzzyCandidates) {
    if (usedBillKeys.has(cand.bill.key) || usedSystemIds.has(cand.system.id)) continue
    usedBillKeys.add(cand.bill.key)
    usedSystemIds.add(cand.system.id)
    discrepancies.push({
      id: `fuzzy:${cand.bill.key}:${cand.system.id}`,
      reason: 'amount_or_date_diff',
      bill: cand.bill,
      system: cand.system,
      diffDays: cand.diffDays,
      diffMinor: cand.diffMinor,
      boundary: false,
    })
  }

  // Stage 4: Classify remaining unmatched entries.
  const missingInSystem = activeBills.filter(b => !usedBillKeys.has(b.key))
  const extraInSystem: LedgerSnapshotTransaction[] = []
  const otherChannel: LedgerSnapshotTransaction[] = []
  for (const sys of snapshot.transactions) {
    if (!sys.inRange || usedSystemIds.has(sys.id)) continue
    if (scope === 'full') extraInSystem.push(sys)
    else otherChannel.push(sys)
  }

  return {
    accountId,
    scope,
    matched,
    matchedUnlinked,
    discrepancies,
    missingInSystem,
    extraInSystem,
    otherChannel,
    skippedBill,
  }
}

export function detectCrossAccountTransferPairs(
  diffs: Map<string, AccountReconcileDiff>,
): CrossAccountTransferPair[] {
  const outflows: { accountId: string; bill: StatementEntry }[] = []
  const inflows: { accountId: string; bill: StatementEntry }[] = []
  for (const [accountId, diff] of diffs.entries()) {
    for (const bill of diff.missingInSystem) {
      if (bill.issue && !bill.reviewable) continue
      const delta = statementSignedDelta(bill)
      if (delta < 0) outflows.push({ accountId, bill })
      else if (delta > 0) inflows.push({ accountId, bill })
    }
  }
  const incomingByAmount = new Map<string, typeof inflows>()
  const transferKey = (bill: StatementEntry) => `${bill.currency}:${bill.amountMinor}`
  for (const incoming of inflows) {
    const key = transferKey(incoming.bill)
    const group = incomingByAmount.get(key)
    if (group) group.push(incoming)
    else incomingByAmount.set(key, [incoming])
  }
  const usedOut = new Set<string>()
  const usedIn = new Set<string>()
  const pairs: CrossAccountTransferPair[] = []
  for (const out of outflows) {
    for (const incoming of incomingByAmount.get(transferKey(out.bill)) ?? []) {
      if (out.accountId === incoming.accountId) continue
      if (usedOut.has(out.bill.key) || usedIn.has(incoming.bill.key)) continue
      if (dayDistance(out.bill.date, incoming.bill.date) > 1) continue
      const hasTransferHint = out.bill.kind === 'transfer' || incoming.bill.kind === 'transfer' ||
        /还款|提现|充值|互转|转账/.test(out.bill.note + ' ' + incoming.bill.note)
      if (!hasTransferHint) continue
      usedOut.add(out.bill.key)
      usedIn.add(incoming.bill.key)
      pairs.push({
        id: `${out.accountId}:${out.bill.key}->${incoming.accountId}:${incoming.bill.key}`,
        fromAccountId: out.accountId,
        toAccountId: incoming.accountId,
        outBillKey: out.bill.key,
        inBillKey: incoming.bill.key,
        amountMinor: out.bill.amountMinor,
        currency: out.bill.currency,
        date: out.bill.date,
      })
    }
  }
  return pairs
}
