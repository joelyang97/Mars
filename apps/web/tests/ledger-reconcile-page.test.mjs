import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildBatchForState,
  commitSingleAccountAndRefresh,
  initAccountReviewState,
} from '../app/utils/ledger-reconcile-workflow.ts'

function makeBill(overrides = {}) {
  return {
    key: 'bill-1',
    digest: 'v1',
    date: '2026-12-02',
    row: 1,
    amountMinor: 1000,
    kind: 'expense',
    direction: 'out',
    currency: 'CNY',
    note: '消费',
    reference: 'ref-1',
    time: '12:00:00',
    funding: 'bank',
    ...overrides,
  }
}

function makeTx(overrides = {}) {
  return {
    id: 'tx-1',
    accountId: 'A',
    categoryId: 'cat-exp',
    date: '2026-12-02',
    kind: 'expense',
    amountMinor: 1000,
    currency: 'CNY',
    note: '系统流水',
    version: 1,
    reconciled: false,
    hasRefunds: false,
    inRange: true,
    ...overrides,
  }
}

function makeConfig(accountId, rows, overrides = {}) {
  return {
    accountId,
    streams: [],
    startDate: '2026-12-01',
    endDate: '2026-12-03',
    closingInput: '',
    duplicateRemovedCount: 0,
    rows,
    sources: ['icbc'],
    ...overrides,
  }
}

function makeSnapshot(accountId, transactions) {
  return {
    book: { id: 'book-1', today: '2026-12-03' },
    account: { id: accountId, name: accountId, kind: 'bank', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false },
    startDate: '2026-12-01',
    endDate: '2026-12-03',
    openingBalanceMinor: 0,
    closingBalanceMinor: 0,
    transactions,
  }
}

test('buildBatchForState 处理差异动作 update/replace/split/keep、unlinkKeys 与额外流水 delete/keep', () => {
  const billUpdate = makeBill({ key: 'b-upd', amountMinor: 1200, note: '改金额' })
  const billReplace = makeBill({ key: 'b-rep', amountMinor: 2000, kind: 'income', direction: 'in', note: '删旧建新' })
  const billSplit = makeBill({ key: 'b-spl', amountMinor: 3000, kind: 'expense', direction: 'out', note: '拆开另记' })
  const billKeep = makeBill({ key: 'b-keep', amountMinor: 4000, note: '保留系统' })
  const billLinked = makeBill({ key: 'b-link', amountMinor: 500, note: '一致待关联' })
  const billUnlinked = makeBill({ key: 'b-unlink', amountMinor: 600, note: '取消关联' })

  const txUpdate = makeTx({ id: 'tx-upd', amountMinor: 1100, importReferences: { 'b-upd': 'old' } })
  const txReplace = makeTx({ id: 'tx-rep', amountMinor: 2000, kind: 'expense', importReferences: { 'b-rep': 'old' } })
  const txSplit = makeTx({ id: 'tx-spl', amountMinor: 3100, importReferences: { 'b-spl': 'old' } })
  const txKeep = makeTx({ id: 'tx-keep', amountMinor: 4100, importReferences: { 'b-keep': 'old' } })
  const txLinked = makeTx({ id: 'tx-link', amountMinor: 500 })
  const txUnlinked = makeTx({ id: 'tx-unlink', amountMinor: 600 })
  const txExtraDel = makeTx({ id: 'tx-extra-del', amountMinor: 700, version: 2 })
  const txExtraKeep = makeTx({ id: 'tx-extra-keep', amountMinor: 800, version: 3 })

  const state = initAccountReviewState(
    makeConfig('A', [billUpdate, billReplace, billSplit, billKeep, billLinked, billUnlinked]),
    makeSnapshot('A', [txUpdate, txReplace, txSplit, txKeep, txLinked, txUnlinked, txExtraDel, txExtraKeep]),
    'full',
  )

  const discId = key => state.diff.discrepancies.find(d => d.bill.key === key).id
  state.discrepancyActions[discId('b-upd')] = 'update'
  state.discrepancyActions[discId('b-rep')] = 'replace'
  state.discrepancyActions[discId('b-spl')] = 'split'
  state.discrepancyActions[discId('b-keep')] = 'keep'
  state.unlinkKeys['b-unlink'] = true
  state.extraActions['tx-extra-del'] = 'delete'
  state.extraActions['tx-extra-keep'] = 'keep'

  const { batch, excessCreates, localBlockedCount } = buildBatchForState(state, {
    reviewStates: [state],
    crossTransferPairs: [],
    spendCategoryId: 'spend',
    incomeCategoryId: 'income',
    sessionBatchId: 'session-1',
  })

  assert.equal(localBlockedCount, 0)
  assert.deepEqual(excessCreates, [])
  assert.equal(batch.batchId, 'session-1')
  assert.equal(batch.markAllInRange, true)

  // Rows: link(b-link), update(b-upd), create(b-rep), create(b-spl)
  const byKey = new Map(batch.rows.map(r => [r.key, r]))
  assert.equal(batch.rows.length, 4)
  assert.equal(byKey.get('b-link')?.action, 'link')
  assert.equal(byKey.get('b-link')?.targetId, 'tx-link')
  assert.equal(byKey.get('b-upd')?.action, 'update')
  assert.equal(byKey.get('b-upd')?.targetId, 'tx-upd')
  assert.equal(byKey.get('b-upd')?.input.amountMinor, 1200)
  assert.equal(byKey.get('b-rep')?.action, 'create')
  assert.equal(byKey.get('b-rep')?.input.kind, 'income')
  assert.equal(byKey.get('b-rep')?.input.categoryId, 'income')
  assert.equal(byKey.get('b-spl')?.action, 'create')
  assert.equal(byKey.get('b-spl')?.input.kind, 'expense')
  assert.equal(byKey.get('b-spl')?.input.categoryId, 'spend')

  // Deletes: tx-rep (from replace), tx-extra-del (from extra delete)
  assert.deepEqual(batch.deletes, [
    { transactionId: 'tx-rep', expectedVersion: 1 },
    { transactionId: 'tx-extra-del', expectedVersion: 2 },
  ])

  // Excludes: tx-unlink (unlinkKeys), tx-spl (disc split), tx-keep (disc keep), tx-extra-keep (extra keep)
  assert.deepEqual(batch.excludeReconcileIds, ['tx-unlink', 'tx-spl', 'tx-keep', 'tx-extra-keep'])
  assert.equal(batch.keptExtraCount, 3)
})

test('buildBatchForState 对退款/转账差异选择 replace/split 计入 localBlockedCount，并在 partial 范围输出 reconcileIds', () => {
  const billMatched = makeBill({ key: 'b-ok', amountMinor: 500 })
  const billRefund = makeBill({ key: 'b-ref', kind: 'refund', direction: 'in', amountMinor: 900 })
  const billTransfer = makeBill({ key: 'b-tr', kind: 'transfer', direction: 'out', amountMinor: 800 })

  const txMatched = makeTx({ id: 'tx-ok', amountMinor: 500, importReferences: { 'b-ok': 'v1' } })
  const txRefund = makeTx({ id: 'tx-ref', kind: 'income', amountMinor: 900, importReferences: { 'b-ref': 'old' } })
  const txTransfer = makeTx({ id: 'tx-tr', kind: 'expense', amountMinor: 800, importReferences: { 'b-tr': 'old' } })

  const state = initAccountReviewState(
    makeConfig('A', [billMatched, billRefund, billTransfer]),
    makeSnapshot('A', [txMatched, txRefund, txTransfer]),
    'partial',
  )
  const refDisc = state.diff.discrepancies.find(d => d.bill.key === 'b-ref')
  const trDisc = state.diff.discrepancies.find(d => d.bill.key === 'b-tr')
  assert.equal(state.discrepancyActions[refDisc.id], 'keep')
  assert.equal(state.discrepancyActions[trDisc.id], 'keep')

  state.discrepancyActions[refDisc.id] = 'replace'
  state.discrepancyActions[trDisc.id] = 'split'

  const { batch, localBlockedCount } = buildBatchForState(state, {
    reviewStates: [state],
    crossTransferPairs: [],
    spendCategoryId: 'spend',
    incomeCategoryId: 'income',
  })

  assert.equal(localBlockedCount, 2)
  assert.equal(batch.rows.length, 0)
  assert.equal(batch.deletes.length, 0)
  assert.equal(batch.markAllInRange, false)
  assert.deepEqual(batch.reconcileIds, ['tx-ok'])
})

function workflowFixture(initial = {}) {
  const reviewStates = []
  const saved = []
  const imports = []
  const errors = []
  const stateByAccount = new Map(Object.entries(initial))
  const posting = row => ({
    ...row.input,
    id: row.key,
    version: 1,
    inRange: true,
    reconciled: false,
    hasRefunds: false,
    currency: row.currency,
    importReferences: { [row.key]: row.digest },
  })
  const create = row => {
    const tx = posting(row)
    const accounts = tx.kind === 'transfer' ? [tx.fromAccountId, tx.toAccountId] : [tx.accountId]
    for (const id of accounts) stateByAccount.set(id, [...(stateByAccount.get(id) ?? []), tx])
  }
  const snapshot = accountId => makeSnapshot(accountId, stateByAccount.get(accountId) ?? [])
  const api = {
    previewImport: async ({ rows }) => ({ token: 'test', rows: rows.map(() => ({ ready: true, status: 'new' })) }),
    commitImport: async ({ batch }) => {
      imports.push(...batch.rows)
      batch.rows.forEach(create)
      return { createdCount: batch.rows.length }
    },
    reconciliationSnapshot: async ({ accountId }) => snapshot(accountId),
    previewReconciliation: async () => ({ ready: true, token: 'recon-token', rows: [], deletes: [], balances: [] }),
    commitReconciliation: async ({ batch }) => {
      saved.push(batch)
      batch.rows.filter(row => row.action === 'create').forEach(create)
      return { reconciliation: {}, account: snapshot(batch.accountId).account }
    },
  }
  const ctx = {
    api,
    getReviewStates: () => reviewStates,
    spendCategoryId: () => 'spend',
    incomeCategoryId: () => 'income',
    sessionBatchId: () => 'batch',
    resolveScope: () => 'full',
    accountName: id => id || '账户',
    formatError: (_cause, fallback) => fallback,
    onError: message => { if (message) errors.push(message) },
  }
  const account = (id, rows) => initAccountReviewState(makeConfig(id, rows), snapshot(id), 'full')
  const commit = state => commitSingleAccountAndRefresh(state, ctx)
  return { account, reviewStates, commit, saved, imports, errors }
}

const bill = makeBill({ key: 'out', digest: 'v', note: '转账' })
const extra = makeTx({ id: 'manual', accountId: 'A', date: bill.date, kind: 'income', amountMinor: 1500 })

test('76 笔新增分批入账后保留手动选择，账单全量入账', async () => {
  const f = workflowFixture({ A: [extra] })
  f.reviewStates.push(f.account('A', Array.from({ length: 76 }, (_, i) => ({ ...bill, key: String(i), row: i }))))
  const state = f.reviewStates[0]
  state.extraActions.manual = 'keep'
  assert.equal(await f.commit(state), true)
  assert.equal(f.imports.length + f.saved[0].rows.length, 76)
  assert.deepEqual(f.saved[0].deletes, [])
  assert.deepEqual(f.saved[0].excludeReconcileIds, ['manual'])
})

test('跨账户同笔转账到账侧关联转账，避免再创建收入', async () => {
  const f = workflowFixture()
  f.reviewStates.push(
    f.account('A', [{ ...bill, kind: 'transfer' }]),
    f.account('B', [{ ...bill, key: 'in', kind: 'income', direction: 'in' }]),
  )
  assert.equal(await f.commit(f.reviewStates[0]), true)
  assert.equal(await f.commit(f.reviewStates[1]), true)
  assert.deepEqual(
    f.saved.map(batch => batch.rows.map(row => [row.action, row.input.kind])),
    [[['create', 'transfer']], [['link', 'transfer']]],
  )
})

test('类型不同的退款差异保留系统流水和正确动账方向', async () => {
  const f = workflowFixture({ A: [extra] })
  f.reviewStates.push(f.account('A', [{ ...bill, kind: 'refund', direction: 'in', amountMinor: extra.amountMinor }]))
  assert.equal(await f.commit(f.reviewStates[0]), true)
  assert.deepEqual(f.saved[0].deletes, [])
  assert.deepEqual(f.saved[0].rows, [])
})
