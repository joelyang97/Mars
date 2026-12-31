import assert from 'node:assert/strict'
import test from 'node:test'
import {
  autoAssignAccountSources,
  detectStatementSourceFromTable,
  formatClosingBalanceInput,
  guessAccountForFunding,
  identifyStatement,
  mergeAccountStatements,
  parseImportCSV,
  parseStatementTable,
  readLedgerStatementAuto,
  statementCoverage,
  summarizeStatement,
} from '../app/utils/ledger-statement.ts'
import {
  accountSignedDelta,
  detectCrossAccountTransferPairs,
  reconcileAccountStatement,
  reconciliationFitsRequest,
} from '../app/utils/ledger-reconcile.ts'

test('自动识别表头渠道并合并多月重叠银行账单去重', async () => {
  const novCsv = [
    '交易日期,摘要,交易币种,交易金额(支出),记账金额(收入),记账金额(支出),记账币种,余额',
    '2026-11-30,消费,CNY,20.00,0.00,20.00,人民币,1000.00',
    '2026-11-15,工资,CNY,,5000.00,0.00,人民币,1020.00',
  ].join('\n')
  const decCsv = [
    '交易日期,摘要,交易币种,交易金额(支出),记账金额(收入),记账金额(支出),记账币种,余额',
    '2026-12-10,餐饮,CNY,35.50,0.00,35.50,人民币,964.50',
    '2026-11-30,消费,CNY,20.00,0.00,20.00,人民币,1000.00',
  ].join('\n')

  const novTable = parseImportCSV(novCsv)
  assert.equal(detectStatementSourceFromTable(novTable), 'icbc')

  const novRows = await identifyStatement(parseStatementTable(novTable, 'icbc', '银行卡尾号 6218'), 'icbc', 'hash-nov')
  const decRows = await identifyStatement(parseStatementTable(parseImportCSV(decCsv), 'icbc', '银行卡尾号 6218'), 'icbc', 'hash-dec')

  const files = [
    {
      id: 'f1', fileName: 'icbc-11.csv', source: 'icbc',
      statement: { rows: novRows, closing: { date: '2026-11-30', amountMinor: 100000, funding: '银行卡尾号 6218' }, ...summarizeStatement(novRows) },
    },
    {
      id: 'f2', fileName: 'icbc-12.csv', source: 'icbc',
      statement: { rows: decRows, closing: { date: '2026-12-10', amountMinor: 96450, funding: '银行卡尾号 6218' }, ...summarizeStatement(decRows) },
    },
  ]

  const streams = [
    { id: 's1', fileId: 'f1', fileName: 'icbc-11.csv', source: 'icbc', funding: '银行卡尾号 6218', currency: 'CNY', count: 2, minDate: '2026-11-15', maxDate: '2026-11-30', selected: true },
    { id: 's2', fileId: 'f2', fileName: 'icbc-12.csv', source: 'icbc', funding: '银行卡尾号 6218', currency: 'CNY', count: 2, minDate: '2026-11-30', maxDate: '2026-12-10', selected: true },
  ]
  const merged = mergeAccountStatements(files, streams)
  assert.equal(merged.rows.length, 3)
  assert.equal(merged.duplicateRemovedCount, 1)
  assert.deepEqual(merged.dateRange, { start: '2026-11-15', end: '2026-12-10' })
  assert.equal(merged.closing?.amountMinor, 96450)
  assert.equal(merged.closing?.date, '2026-12-10')
})

test('多账户多文件自动归集与跨渠道重复项排除', async () => {
  const icbcRows = await identifyStatement(parseStatementTable(parseImportCSV([
    '交易日期,摘要,交易币种,交易金额(支出),记账金额(收入),记账金额(支出),记账币种,余额',
    '2026-12-09,盒马,CNY,35.50,0.00,35.50,人民币,964.50',
  ].join('\n')), 'icbc', '银行卡尾号 6218'), 'icbc', 'h-icbc')

  const alipayRows = await identifyStatement(parseStatementTable(parseImportCSV([
    '交易时间,交易分类,交易对方,商品说明,收/支,金额,收/付款方式,交易状态,交易订单号',
    '2026-12-09 12:00:00,餐饮,盒马,水果,支出,35.50,工商银行储蓄卡(6218),交易成功,ali10000001',
    '2026-12-10 08:30:00,餐饮,早点,豆浆,支出,8.00,余额,交易成功,ali10000002',
    '2026-12-11 20:00:00,购物,淘宝,手套,支出,88.00,花呗,交易成功,ali10000003',
    '2026-12-12 09:00:00,餐饮,咖啡,拿铁,支出,18.00,招商银行储蓄卡(1234),交易成功,ali10000004',
  ].join('\n')), 'alipay'), 'alipay', 'h-ali')

  const accounts = [
    { id: 'icbc', name: '工商银行(6218)', kind: 'bank', preset: 'bank_card', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false },
    { id: 'cmb', name: '招商银行(1234)', kind: 'bank', preset: 'bank_card', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false },
    { id: 'ali', name: '支付宝余额', kind: 'wallet', preset: 'alipay_balance', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false },
    { id: 'hb', name: '花呗', kind: 'credit', preset: 'huabei', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false },
  ]
  const files = [
    { id: 'f-icbc', fileName: 'icbc.csv', source: 'icbc', statement: { rows: icbcRows, ...summarizeStatement(icbcRows) } },
    { id: 'f-ali', fileName: 'alipay.csv', source: 'alipay', statement: { rows: alipayRows, ...summarizeStatement(alipayRows) } },
  ]

  const assigned = autoAssignAccountSources(accounts, files)
  const icbcStreams = assigned.get('icbc') || []
  assert.equal(icbcStreams.length, 2)
  assert.equal(icbcStreams.find(s => s.source === 'icbc')?.selected, true)
  const aliForIcbc = icbcStreams.find(s => s.source === 'alipay')
  assert.equal(aliForIcbc?.selected, false)
  assert.ok(aliForIcbc?.autoExcludedReason)

  assert.equal(statementCoverage(['icbc'], 'bank_card'), 'full')
  assert.equal(statementCoverage(['alipay'], 'bank_card'), 'partial')
  assert.equal(statementCoverage(['alipay'], 'huabei'), 'full')
  assert.equal((assigned.get('cmb') || []).filter(s => s.selected).length, 1)
  assert.equal((assigned.get('ali') || []).filter(s => s.selected).length, 1)
  assert.equal((assigned.get('hb') || []).filter(s => s.selected).length, 1)
})

test('四阶段双向比对识别已核平、一致待关联、手工错记、漏记与系统多记', () => {
  const billMatched = {
    row: 1, reference: 'r1', date: '2026-12-01', time: '10:00:00', kind: 'expense', currency: 'CNY',
    amountMinor: 2000, note: '已核平', funding: '卡', direction: 'out', key: 'k-matched', digest: 'd-matched',
  }
  const billUnlinked = {
    row: 2, reference: 'r2', date: '2026-12-03', time: '12:00:00', kind: 'expense', currency: 'CNY',
    amountMinor: 1500, note: '午餐', funding: '卡', direction: 'out', key: 'k-unlinked', digest: 'd-unlinked',
  }
  const billWrongAmt = {
    row: 3, reference: 'r3', date: '2026-12-09', time: '18:00:00', kind: 'expense', currency: 'CNY',
    amountMinor: 3550, note: '盒马', funding: '卡', direction: 'out', key: 'k-wrong', digest: 'd-wrong',
  }
  const billMissing = {
    row: 4, reference: 'r4', date: '2026-12-11', time: '09:00:00', kind: 'expense', currency: 'CNY',
    amountMinor: 1890, note: '咖啡', funding: '卡', direction: 'out', key: 'k-missing', digest: 'd-missing',
  }

  const snapshot = {
    book: { initialized: true, currency: 'CNY', timeZone: 'Asia/Shanghai', today: '2026-12-13', currentMonth: '2026-12' },
    account: { id: 'acc-1', name: '工行卡', kind: 'bank', preset: 'bank_card', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 100000, archived: false },
    startDate: '2026-12-01',
    endDate: '2026-12-13',
    openingBalanceMinor: 100000,
    closingBalanceMinor: 92400,
    transactions: [
      { id: 'tx-1', kind: 'expense', date: '2026-12-01', amountMinor: 2000, accountId: 'acc-1', categoryId: 'c1', note: '', version: 1, createdAt: '', importReferences: { 'k-matched': 'd-matched' }, reconciled: true, hasRefunds: false, inRange: true },
      { id: 'tx-2', kind: 'expense', date: '2026-12-04', amountMinor: 1500, accountId: 'acc-1', categoryId: 'c1', note: '手工午餐', version: 1, createdAt: '', reconciled: false, hasRefunds: false, inRange: true },
      { id: 'tx-3', kind: 'expense', date: '2026-12-09', amountMinor: 3500, accountId: 'acc-1', categoryId: 'c1', note: '手工盒马', version: 1, createdAt: '', reconciled: false, hasRefunds: false, inRange: true },
      { id: 'tx-4', kind: 'expense', date: '2026-12-06', amountMinor: 600, accountId: 'acc-1', categoryId: 'c1', note: '多记地铁', version: 1, createdAt: '', reconciled: false, hasRefunds: false, inRange: true },
    ],
  }

  const fullDiff = reconcileAccountStatement([billMatched, billUnlinked, billWrongAmt, billMissing], snapshot, 'full')
  assert.equal(fullDiff.matched.length, 1)
  assert.equal(fullDiff.matchedUnlinked.length, 1)
  assert.equal(fullDiff.matchedUnlinked[0].system.id, 'tx-2')
  assert.equal(fullDiff.discrepancies.length, 1)
  assert.equal(fullDiff.discrepancies[0].system.id, 'tx-3')
  assert.equal(fullDiff.discrepancies[0].diffMinor, -50)
  assert.equal(fullDiff.missingInSystem.length, 1)
  assert.equal(fullDiff.missingInSystem[0].key, 'k-missing')
  assert.equal(fullDiff.extraInSystem.length, 1)
  assert.equal(fullDiff.extraInSystem[0].id, 'tx-4')

  // 部分渠道核对模式不应把 tx-4 判为系统多记，而归入 otherChannel
  const partialDiff = reconcileAccountStatement([billMatched, billUnlinked, billWrongAmt, billMissing], snapshot, 'partial')
  assert.equal(partialDiff.extraInSystem.length, 0)
  assert.equal(partialDiff.otherChannel.length, 1)
  assert.equal(partialDiff.otherChannel[0].id, 'tx-4')
})

test('外币信用卡还款双侧动账口径与跨账户联动转账检测', () => {
  const foreignRepay = {
    id: 'tx-fx', kind: 'transfer', date: '2026-12-10', amountMinor: 6000, debitAmountMinor: 43200,
    fromAccountId: 'cny-bank', toAccountId: 'usd-card', currency: 'USD', exchangeRate: '7.2', note: '', version: 1, createdAt: '',
  }
  assert.equal(accountSignedDelta(foreignRepay, 'cny-bank'), -43200)
  assert.equal(accountSignedDelta(foreignRepay, 'usd-card'), 6000)

  const diffs = new Map([
    ['bank', {
      accountId: 'bank', scope: 'full', matched: [], matchedUnlinked: [], discrepancies: [], extraInSystem: [], otherChannel: [], skippedBill: [],
      missingInSystem: [{
        row: 1, reference: 'r-out', date: '2026-12-10', time: '09:00:00', kind: 'transfer', currency: 'CNY',
        amountMinor: 120000, note: '花呗还款', funding: '工行', direction: 'out', key: 'k-out', digest: 'd-out',
      }],
    }],
    ['huabei', {
      accountId: 'huabei', scope: 'full', matched: [], matchedUnlinked: [], discrepancies: [], extraInSystem: [], otherChannel: [], skippedBill: [],
      missingInSystem: [{
        row: 2, reference: 'r-in', date: '2026-12-10', time: '09:00:05', kind: 'transfer', currency: 'CNY',
        amountMinor: 120000, note: '自动还款到账', funding: '花呗', direction: 'in', key: 'k-in', digest: 'd-in',
      }],
    }],
  ])
  const pairs = detectCrossAccountTransferPairs(diffs)
  assert.equal(pairs.length, 1)
  assert.equal(pairs[0].fromAccountId, 'bank')
  assert.equal(pairs[0].toAccountId, 'huabei')
  assert.equal(pairs[0].amountMinor, 120000)
})

test('账单来源相同时仍核对流水的当前金额', () => {
  const bill = { key: 'ref', digest: 'same', date: '2026-12-01', amountMinor: 10000, kind: 'expense', direction: 'out', currency: 'CNY' }
  const tx = {
    id: 'tx', date: bill.date, amountMinor: 20000, kind: 'expense', accountId: 'bank',
    currency: 'CNY', importReferences: { ref: 'same' }, inRange: true,
  }
  const diff = reconcileAccountStatement([bill], { account: { id: 'bank' }, transactions: [tx] }, 'full')
  assert.equal(diff.matched.length, 0)
  assert.equal(diff.discrepancies[0]?.reason, 'reference_changed')
})

test('渠道对账的完整提交包含已匹配编号和确认字段', () => {
  const reconcileIds = Array.from({ length: 1700 }, (_, i) =>
    '00000000-0000-4000-a000-' + i.toString(16).padStart(12, '0'))
  assert.equal(reconciliationFitsRequest({ rows: [], deletes: [], reconcileIds }), false)
  assert.equal(reconciliationFitsRequest({ rows: [], deletes: [], reconcileIds: reconcileIds.slice(0, 500) }), true)
})

test('同分候选保留快照中的先后顺序', () => {
  const bill = { key: 'bill', row: 1, date: '2026-12-02', amountMinor: 1000, kind: 'expense', direction: 'out' }
  const transaction = { accountId: 'a', inRange: true, kind: 'expense', amountMinor: 1000 }
  const snapshot = {
    account: { id: 'a' },
    transactions: [
      { ...transaction, id: 'later', date: '2026-12-03' },
      { ...transaction, id: 'earlier', date: '2026-12-01' },
    ],
  }
  assert.equal(reconcileAccountStatement([bill], snapshot, 'partial').matchedUnlinked[0]?.system.id, 'later')
})

test('多币种转账与收支样本的浏览器端动账事实与后端口径完全对齐', () => {
  // 与后端 TestPostingsAndCashflowAttributionContract 采用同一组 2026-12 动账样本：
  // 工资 +1,200,000、聚餐 -30,000、退款 +5,000、同币种转账 50,000、外币信用卡还款 10,000 USD（人民币实扣 72,000）。
  const sampleTxs = [
    { id: 'tx-salary', kind: 'income', date: '2026-12-02', amountMinor: 1200000, accountId: 'cny-bank', categoryId: 'salary', currency: 'CNY', note: '十二月工资', version: 1, createdAt: '', reconciled: false, hasRefunds: false, inRange: true },
    { id: 'tx-food', kind: 'expense', date: '2026-12-05', amountMinor: 30000, accountId: 'cny-bank', categoryId: 'food', currency: 'CNY', note: '聚餐', version: 1, createdAt: '', reconciled: false, hasRefunds: true, inRange: true },
    { id: 'tx-refund', kind: 'refund', date: '2026-12-06', amountMinor: 5000, accountId: 'cny-bank', originalExpenseId: 'tx-food', currency: 'CNY', note: '聚餐部分退款', version: 1, createdAt: '', reconciled: false, hasRefunds: false, inRange: true },
    { id: 'tx-same-fx', kind: 'transfer', date: '2026-12-08', amountMinor: 50000, fromAccountId: 'cny-bank', toAccountId: 'cny-wallet', currency: 'CNY', note: '充值钱包', version: 1, createdAt: '', reconciled: false, hasRefunds: false, inRange: true },
    { id: 'tx-fx-repay', kind: 'transfer', date: '2026-12-10', amountMinor: 10000, debitAmountMinor: 72000, fromAccountId: 'cny-bank', toAccountId: 'usd-card', currency: 'USD', exchangeRate: '7.20', note: '外币信用卡还款', version: 1, createdAt: '', reconciled: false, hasRefunds: false, inRange: true },
  ]

  const sumFor = (accountId) => sampleTxs.reduce((sum, tx) => sum + accountSignedDelta(tx, accountId), 0)
  // 2026-12-10 当日累计动账：cny-bank +1,053,000（2,000,000 -> 3,053,000），cny-wallet +50,000，usd-card +10,000
  assert.equal(sumFor('cny-bank'), 1053000)
  assert.equal(sumFor('cny-wallet'), 50000)
  assert.equal(sumFor('usd-card'), 10000)
  assert.equal(sumFor('unrelated-account'), 0)

  // 外币信用卡还款在人民币银行侧按实扣 72,000 核平，在美元信用卡侧按入账 10,000 核平
  const cnyBankDiff = reconcileAccountStatement(
    [{
      row: 1, reference: 'bank-fx', date: '2026-12-10', time: '10:00:00', kind: 'expense', currency: 'CNY',
      amountMinor: 72000, note: '外币信用卡还款扣款', funding: '招行储蓄卡', direction: 'out', key: 'k-bank-fx', digest: 'd-bank-fx',
    }],
    {
      book: { initialized: true, currency: 'CNY', timeZone: 'Asia/Shanghai', today: '2026-12-31', currentMonth: '2026-12' },
      account: { id: 'cny-bank', name: '招行储蓄卡', kind: 'bank', preset: 'bank_card', currency: 'CNY', openingDate: '2026-11-01', openingAmountMinor: 2000000, balanceMinor: 3053000, archived: false },
      startDate: '2026-12-01', endDate: '2026-12-10', openingBalanceMinor: 2000000, closingBalanceMinor: 3053000,
      transactions: [sampleTxs[4]],
    },
    'full',
  )
  assert.equal(cnyBankDiff.matchedUnlinked.length, 1)
  assert.equal(cnyBankDiff.matchedUnlinked[0].system.id, 'tx-fx-repay')

  const usdCardDiff = reconcileAccountStatement(
    [{
      row: 1, reference: 'usd-fx', date: '2026-12-10', time: '10:00:00', kind: 'income', currency: 'USD',
      amountMinor: 10000, note: '还款入账', funding: '美元信用卡', direction: 'in', key: 'k-usd-fx', digest: 'd-usd-fx',
    }],
    {
      book: { initialized: true, currency: 'CNY', timeZone: 'Asia/Shanghai', today: '2026-12-31', currentMonth: '2026-12' },
      account: { id: 'usd-card', name: '美元信用卡', kind: 'credit', preset: 'credit_card', currency: 'USD', openingDate: '2026-11-01', openingAmountMinor: 20000, balanceMinor: -10000, archived: false },
      startDate: '2026-12-01', endDate: '2026-12-10', openingBalanceMinor: -20000, closingBalanceMinor: -10000,
      transactions: [sampleTxs[4]],
    },
    'full',
  )
  assert.equal(usdCardDiff.matchedUnlinked.length, 1)
  assert.equal(usdCardDiff.matchedUnlinked[0].system.id, 'tx-fx-repay')
})

test('工行信用卡 CSV 识别完整卡号与卡种，并支持按尾号、所属机构及多币种自动匹配信用卡账户', async () => {
  const csv = [
    '中国工商银行贷记卡交易明细',
    '卡号: 6222021234565678',
    '交易日期,摘要,交易币种,交易金额(支出),记账金额(收入),记账金额(支出),记账币种,余额',
    '2026-12-09,消费,CNY,88.00,0.00,88.00,人民币,',
    '2026-12-10,境外消费,USD,12.50,0.00,12.50,美元,',
  ].join('\n')
  const parsed = await readLedgerStatementAuto(new File([csv], 'icbc-credit.csv'))
  assert.equal(parsed.source, 'icbc')
  assert.equal(parsed.statement.fundingSummary.length, 2)
  assert.equal(parsed.statement.fundingSummary[0].funding, '信用卡尾号 5678')

  const icbcDebit = { id: 'icbc-debit', name: '工行储蓄卡', institution: '中国工商银行', kind: 'bank', preset: 'bank_card', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false }
  const icbcCreditNoTail = { id: 'icbc-cc-cny', name: '日常主卡', institution: '中国工商银行', kind: 'credit', preset: 'credit_card', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false }
  const icbcCreditUsd = { id: 'icbc-cc-usd', name: '外币主卡', institution: '工行', kind: 'credit', preset: 'credit_card', currency: 'USD', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false }
  const cmbCredit = { id: 'cmb-cc', name: '招商银行信用卡', institution: '招商银行', kind: 'credit', preset: 'credit_card', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false }

  // 1. 账户名无尾号时，按银行名 + institution 匹配，且在同时有工行借记卡与信用卡时优先 credit_card
  assert.equal(
    guessAccountForFunding([icbcDebit, icbcCreditNoTail, icbcCreditUsd, cmbCredit], '信用卡尾号 5678', 'CNY', 'icbc'),
    'icbc-cc-cny',
  )
  // 2. 多币种流分别按币种匹配对应外币信用卡
  assert.equal(
    guessAccountForFunding([icbcDebit, icbcCreditNoTail, icbcCreditUsd, cmbCredit], '信用卡尾号 5678', 'USD', 'icbc'),
    'icbc-cc-usd',
  )
  // 3. 无尾号且无卡种特征时，若同银行同币种同时有借记卡与信用卡则不误绑
  assert.equal(
    guessAccountForFunding([icbcDebit, icbcCreditNoTail], '该银行卡', 'CNY', 'icbc'),
    '',
  )
  // 4. 无尾号且无卡种特征时，若同银行仅有一张信用卡则通过 institution 命中
  assert.equal(
    guessAccountForFunding([icbcCreditNoTail, cmbCredit], '该银行卡', 'CNY', 'icbc'),
    'icbc-cc-cny',
  )
  // 5. 不将工行账单误兜底到明确标注为其他银行的唯一信用卡，且不跨卡种误绑借记卡
  assert.equal(
    guessAccountForFunding([cmbCredit], '信用卡尾号 5678', 'CNY', 'icbc'),
    '',
  )
  assert.equal(
    guessAccountForFunding([icbcDebit], '信用卡尾号 5678', 'CNY', 'icbc'),
    '',
  )
  // 6. 借记卡前导特征应生成「借记卡」标签，避免 14 位时间戳误提取为尾号，并在同时存在工行借记/信用卡时命中借记卡
  const debitCsv = [
    '中国工商银行个人借记卡历史明细',
    '导出批次: 20261210153000',
    '交易日期,摘要,交易币种,交易金额(支出),记账金额(收入),记账金额(支出),记账币种,余额',
    '2026-12-09,消费,CNY,20.00,0.00,20.00,人民币,980.00',
  ].join('\n')
  const parsedDebit = await readLedgerStatementAuto(new File([debitCsv], 'icbc-debit.csv'))
  assert.equal(parsedDebit.statement.fundingSummary[0].funding, '该借记卡')
  assert.equal(
    guessAccountForFunding([icbcDebit, icbcCreditNoTail], '该借记卡', 'CNY', 'icbc'),
    'icbc-debit',
  )
  // 7. 同尾号多账户冲突时按卡种收敛，以及无机构名唯一同类型卡片兜底
  const debitSameTail = { ...icbcDebit, id: 'd-5678', name: '工资卡(5678)' }
  const creditSameTail = { ...icbcCreditNoTail, id: 'c-5678', name: '消费卡(5678)' }
  assert.equal(
    guessAccountForFunding([debitSameTail, creditSameTail], '信用卡尾号 5678', 'CNY', 'icbc'),
    'c-5678',
  )
  const genericCredit = { id: 'generic-cc', name: '主力信用卡', institution: '', kind: 'credit', preset: 'credit_card', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false }
  assert.equal(
    guessAccountForFunding([icbcDebit, genericCredit], '信用卡尾号 5678', 'CNY', 'icbc'),
    'generic-cc',
  )
  // 8. 真实工行网银导出格式（无「信用卡/借记卡」字样）：按「记账日期 / 钞/汇 / 子账户类别」区分卡种
  const realShapeCreditCsv = [
    '明细查询文件下载',
    '',
    '卡号: 4500****0001,卡别名:',
    '',
    '子账户类别: 0',
    '',
    '交易日期,记账日期,摘要,交易场所,交易国家或地区简称,交易金额(收入),交易金额(支出),交易币种,记账金额(收入),记账金额(支出),记账币种,余额,对方户名,对方账户',
    '2026-12-29,2026-12-29,境外消费,EXAMPLE MERCHANT,USA,,20.00,美元,,20.00,美元,-20.00,,',
    '2026-12-24,2026-12-24,转帐,手机银行,CHN,100.00,,美元,100.00,,美元,0.00,,',
  ].join('\n')
  const realShapeDebitCsv = [
    '明细查询文件下载',
    '',
    '卡号: 6212****0002,卡别名:',
    '',
    '子账户序号: 00000,子账户类别: 活期,子账户别名:',
    '',
    '交易日期,摘要,交易详情,交易场所,交易国家或地区简称,钞/汇,交易金额(收入),交易金额(支出),交易币种,记账金额(收入),记账金额(支出),记账币种,余额,对方户名,对方账户',
    '2026-12-26,消费,,示例商户,CHN,钞,-,-,-,,29.39,人民币,"8,644.59",示例支付机构,2155****0009',
  ].join('\n')
  const parsedRealCredit = await readLedgerStatementAuto(new File([realShapeCreditCsv], 'hisdetail-credit.csv'))
  const parsedRealDebit = await readLedgerStatementAuto(new File([realShapeDebitCsv], 'hisdetail-debit.csv'))
  assert.equal(parsedRealCredit.statement.fundingSummary[0].funding, '信用卡尾号 0001')
  assert.equal(parsedRealCredit.statement.rows[0].note, '境外消费 · EXAMPLE MERCHANT')
  assert.equal(parsedRealCredit.statement.rows[1].kind, 'transfer')
  assert.equal(parsedRealDebit.statement.fundingSummary[0].funding, '借记卡尾号 0002')
  assert.equal(
    guessAccountForFunding([icbcDebit, icbcCreditNoTail, icbcCreditUsd], '信用卡尾号 0001', 'USD', 'icbc'),
    'icbc-cc-usd',
  )
  assert.equal(
    guessAccountForFunding([icbcDebit, icbcCreditNoTail], '借记卡尾号 0002', 'CNY', 'icbc'),
    'icbc-debit',
  )
})

test('信用卡账户关联官方银行账单视为全量对账，并自动排除聚合渠道重复项', async () => {
  assert.equal(statementCoverage(['icbc'], 'credit_card'), 'full')
  assert.equal(statementCoverage(['bocom'], 'credit_card'), 'full')
  assert.equal(statementCoverage(['alipay'], 'credit_card'), 'partial')

  const icbcCreditRows = await identifyStatement(parseStatementTable(parseImportCSV([
    '交易日期,摘要,交易币种,交易金额(支出),记账金额(收入),记账金额(支出),记账币种,余额',
    '2026-12-09,盒马,CNY,52.00,0.00,52.00,人民币,',
  ].join('\n')), 'icbc', '信用卡尾号 5678'), 'icbc', 'h-icbc-cc')

  const alipayRows = await identifyStatement(parseStatementTable(parseImportCSV([
    '交易时间,交易分类,交易对方,商品说明,收/支,金额,收/付款方式,交易状态,交易订单号',
    '2026-12-09 12:00:00,餐饮,盒马,水果,支出,52.00,工商银行信用卡(5678),交易成功,ali20000001',
  ].join('\n')), 'alipay'), 'alipay', 'h-ali-cc')

  const accounts = [
    { id: 'icbc-cc', name: '工行信用卡(5678)', institution: '中国工商银行', kind: 'credit', preset: 'credit_card', currency: 'CNY', openingDate: '2026-01-01', openingAmountMinor: 0, balanceMinor: 0, archived: false },
  ]
  const files = [
    { id: 'f-icbc', fileName: 'icbc-cc.csv', source: 'icbc', statement: { rows: icbcCreditRows, ...summarizeStatement(icbcCreditRows) } },
    { id: 'f-ali', fileName: 'alipay.csv', source: 'alipay', statement: { rows: alipayRows, ...summarizeStatement(alipayRows) } },
  ]

  const assigned = autoAssignAccountSources(accounts, files)
  const streams = assigned.get('icbc-cc') || []
  assert.equal(streams.length, 2)
  assert.equal(streams.find(s => s.source === 'icbc')?.selected, true)
  const aliStream = streams.find(s => s.source === 'alipay')
  assert.equal(aliStream?.selected, false)
  assert.ok(aliStream?.autoExcludedReason)
})

test('信用卡期末待还仅在账单余额非正时自动回填，避免将正余额误填为待还', () => {
  const creditAcc = { kind: 'credit', currency: 'CNY' }
  const debitAcc = { kind: 'bank', currency: 'CNY' }
  assert.equal(formatClosingBalanceInput(undefined, creditAcc), '')
  assert.equal(formatClosingBalanceInput({ date: '2026-12-10', amountMinor: 0, funding: '信用卡尾号 5678' }, creditAcc), '0.00')
  assert.equal(formatClosingBalanceInput({ date: '2026-12-10', amountMinor: 50000, funding: '信用卡尾号 5678' }, creditAcc), '')
  assert.equal(formatClosingBalanceInput({ date: '2026-12-10', amountMinor: -12345, funding: '信用卡尾号 5678' }, creditAcc), '123.45')
  assert.equal(formatClosingBalanceInput({ date: '2026-12-10', amountMinor: 50000, funding: '银行卡尾号 6218' }, debitAcc), '500.00')
})
