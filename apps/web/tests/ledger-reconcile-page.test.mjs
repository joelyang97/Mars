import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { stripTypeScriptTypes } from 'node:module'
import test from 'node:test'
import ts from 'typescript'
import { computed, ref } from 'vue'
import {
  detectCrossAccountTransferPairs,
  reconcileAccountStatement,
  reconciliationFitsRequest,
  statementSignedDelta,
} from '../app/utils/ledger-reconcile.ts'
import { importChunks } from '../app/utils/ledger-statement.ts'

// Use the page's actual submit handlers and Vue state with an in-memory API.
const vue = readFileSync(new URL('../app/pages/ledger/reconcile.vue', import.meta.url), 'utf8')
const script = vue.slice(vue.indexOf('>') + 1, vue.indexOf('</script>'))
const source = ts.createSourceFile('reconcile.ts', script, ts.ScriptTarget.Latest, true)
const handlers = new Set([
  'initAccountReviewState', 'crossTransferPairs', 'transferPairForOut', 'transferPairForIn',
  'buildImportRowForMissing', 'buildBatchForState', 'reloadAccountSnapshot',
  'commitSingleAccount', 'commitSingleAccountAndRefresh', 'pendingTransferSources',
])
const code = stripTypeScriptTypes(source.statements
  .filter(statement => ts.isFunctionDeclaration(statement) && handlers.has(statement.name?.text) ||
    ts.isVariableStatement(statement) && statement.declarationList.declarations.some(d => handlers.has(d.name.getText(source))))
  .map(statement => statement.getText(source)).join('\n'))

function fixture(initial = {}) {
  const reviewStates = ref([])
  const spendCategory = ref('spend')
  const incomeCategory = ref('income')
  const sessionBatchId = ref('batch')
  const submittingProgress = ref('')
  const pageError = ref('')
  const configScope = () => 'full'
  const parseClosingMinor = () => undefined
  const accountName = id => id
  const ledgerError = (_cause, fallback) => fallback
  const saved = []
  const imports = []
  const stateByAccount = new Map(Object.entries(initial))
  const posting = row => ({
    ...row.input, id: row.key, version: 1, inRange: true, currency: row.currency,
    importReferences: { [row.key]: row.digest },
  })
  const create = row => {
    const tx = posting(row)
    const accounts = tx.kind === 'transfer' ? [tx.fromAccountId, tx.toAccountId] : [tx.accountId]
    for (const id of accounts) stateByAccount.set(id, [...stateByAccount.get(id) ?? [], tx])
  }
  const snapshot = accountId => ({ account: { id: accountId }, transactions: stateByAccount.get(accountId) ?? [] })
  const api = {
    previewImport: async ({ rows }) => ({ token: 'test', rows: rows.map(() => ({ ready: true })) }),
    commitImport: async ({ batch }) => { imports.push(...batch.rows); batch.rows.forEach(create) },
    reconciliationSnapshot: async ({ accountId }) => snapshot(accountId),
    previewReconciliation: async () => ({ ready: true }),
    commitReconciliation: async ({ batch }) => {
      saved.push(batch)
      batch.rows.filter(row => row.action === 'create').forEach(create)
      return { reconciliation: {} }
    },
  }
  const { init, commit } = eval(code + ';({ init: initAccountReviewState, commit: commitSingleAccountAndRefresh })')
  const account = (id, rows) => init({
    accountId: id, startDate: '2026-12-01', endDate: '2026-12-03', rows, sources: ['icbc'],
  }, snapshot(id))
  return { account, reviewStates, commit, saved, imports }
}

const bill = {
  key: 'out', digest: 'v', date: '2026-12-02', row: 1,
  amountMinor: 1000, kind: 'expense', direction: 'out', currency: 'CNY', note: '转账',
}
const extra = {
  id: 'manual', accountId: 'A', date: bill.date, kind: 'income', amountMinor: 1500, version: 1, inRange: true,
}

test('76 笔新增分批入账后保留手动选择，账单全量入账', async () => {
  const f = fixture({ A: [extra] })
  f.reviewStates.value = [f.account('A', Array.from({ length: 76 }, (_, i) => ({ ...bill, key: String(i), row: i })))]
  const state = f.reviewStates.value[0]
  state.extraActions.manual = 'keep'
  assert.equal(await f.commit(state), true)
  assert.equal(f.imports.length + f.saved[0].rows.length, 76)
  assert.deepEqual(f.saved[0].deletes, [])
  assert.deepEqual(f.saved[0].excludeReconcileIds, ['manual'])
})

test('跨账户同笔转账到账侧关联转账，避免再创建收入', async () => {
  const f = fixture()
  f.reviewStates.value = [
    f.account('A', [{ ...bill, kind: 'transfer' }]),
    f.account('B', [{ ...bill, key: 'in', kind: 'income', direction: 'in' }]),
  ]
  assert.equal(await f.commit(f.reviewStates.value[0]), true)
  assert.equal(await f.commit(f.reviewStates.value[1]), true)
  assert.deepEqual(f.saved.map(batch => batch.rows.map(row => [row.action, row.input.kind])),
    [[['create', 'transfer']], [['link', 'transfer']]])
})

test('类型不同的退款差异保留系统流水和正确动账方向', async () => {
  const f = fixture({ A: [extra] })
  f.reviewStates.value = [f.account('A', [{ ...bill, kind: 'refund', direction: 'in', amountMinor: extra.amountMinor }])]
  assert.equal(await f.commit(f.reviewStates.value[0]), true)
  assert.deepEqual(f.saved[0].deletes, [])
  assert.deepEqual(f.saved[0].rows, [])
})
