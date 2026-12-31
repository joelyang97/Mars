import assert from 'node:assert/strict'
import test from 'node:test'
import {
  defaultStatementCategory,
  identifyStatement,
  importChunks,
  importMoney,
  parseImportCSV,
  parseStatementTable,
  readLedgerStatementAuto,
} from '../app/utils/ledger-statement.ts'

const channels = [
  ['alipay', '交易时间,交易分类,交易对方,商品说明,收/支,金额,收/付款方式,交易状态,交易订单号\n2026-11-23 12:34:56,餐饮,小店,"午饭,两人",支出,20.00,余额,交易成功,ali0000001', 2000],
  ['wechat', '交易时间,交易类型,交易对方,商品,收/支,金额(元),支付方式,当前状态,交易单号\n2026-11-23 12:34:56,商户消费,小店,午饭,支出,¥18.80,"工商银行(1286)",支付成功,wx00000001 ', 1880],
  ['jd', '交易时间,商户名称,交易说明,金额,收/付款方式,交易状态,收/支,交易分类,交易订单号\n2026-11-23 12:34:56,网店,商品,131.77(已退款89.84),钱包余额,交易成功,支出,购物,jd00000001', 13177],
  ['icbc', '交易日期,摘要,交易币种,交易金额(支出),记账金额(收入),记账金额(支出),记账币种,余额\n2026-11-23,消费,USD,8.00,0.00,61.08,人民币,"3,438.92"\n人民币合计,,,,,61.08,人民币,', 6108],
  ['bocom', '交易日期,交易时间,收入金额,支出金额,余额,对方户名,摘要,币种\n2026-11-23,13:01:43,,42.00,3458.00,餐厅,消费,CNY', 4200],
]

test('账单归一化使用原始支出或实际银行记账金额，忽略汇总行', () => {
  for (const [source, input, amount] of channels) {
    const rows = parseStatementTable(parseImportCSV(input), source)
    assert.equal(rows.length, 1, source)
    assert.equal(rows[0].date, '2026-11-23', source)
    assert.equal(rows[0].amountMinor, amount, source)
    assert.equal(rows[0].kind, 'expense', source)
    assert.equal(rows[0].issue, undefined, source)
  }
})

test('京东退款保留实际入账额，未支付交易跳过', () => {
  const [, input] = channels[2]
  const rows = parseStatementTable(parseImportCSV(input.concat(
    '\n2026-12-03 10:01:05,网店,退款-商品,89.84,钱包余额,退款成功,不计收支,购物,jd00000001',
    '\n2026-12-04 14:01:05,网店,商品,21.00,钱包余额,交易关闭,不计收支,购物,jd00000002',
  )), 'jd')
  assert.equal(rows[1].amountMinor, 8984)
  assert.equal(rows[1].kind, 'refund')
  assert.equal(rows[1].date, '2026-12-03')
  assert.equal(rows[2].skipped, true)
})

test('稳定交易号可跨文件识别，退款原单使用同一来源范围', async () => {
  const [source, input] = channels[0]
  const lines = parseStatementTable(parseImportCSV(input.concat(
    '\n2026-12-01 13:01:05,退款,小店,退款-午饭,不计收支,10.00,余额,退款成功,ali0000001_12345678',
  )), source)
  const [purchase, refund] = await identifyStatement(lines, source, 'file1', 'account-A')
  const [again] = await identifyStatement(lines, source, 'file2', 'account-A')
  const [another] = await identifyStatement(lines, source, 'file1', 'account-B')
  assert.equal(refund.originalKey, purchase.key)
  assert.equal(again.key, purchase.key)
  assert.notEqual(another.key, purchase.key)
})

test('金额精确解析及分批请求空间', () => {
  assert.equal(importMoney('￥1,234.56', 'CNY'), 123456)
  assert.equal(importMoney('-1,234.56', 'CNY'), -123456)
  assert.equal(importMoney('1,234', 'JPY'), 1234)
  assert.equal(importMoney('12,34', 'CNY'), undefined)
  const rows = Array.from({ length: 120 }, (_, i) => ({ key: String(i), digest: 'a'.repeat(64), currency: 'CNY',
    selected: true, input: { kind: 'expense', date: '2026-11-23', amountMinor: 1234, note: '中'.repeat(220) } }))
  const chunks = importChunks(rows)
  assert.deepEqual(chunks.flat(), rows.map(row => row.key))
  for (const keys of chunks) {
    const size = new TextEncoder().encode(JSON.stringify(rows.filter(row => keys.includes(row.key)))).length
    assert.ok(size < 64 * 1024)
    assert.ok(keys.length <= 75)
  }
})

test('CSV 自动识别在读文件前校验大小，正常账单仅读取一次', async () => {
  let reads = 0
  const input = new File([channels[3][1]], 'unknown.csv')
  const file = { name: input.name, size: input.size, arrayBuffer: () => { reads++; return input.arrayBuffer() } }
  await assert.rejects(readLedgerStatementAuto({ ...file, size: 16 * 1024 * 1024 }), /15 MiB/)
  assert.equal(reads, 0)
  const result = await readLedgerStatementAuto(file)
  assert.equal(result.source, 'icbc')
  assert.equal(result.statement.rows.length, 1)
  assert.equal(reads, 1)
})

test('defaultStatementCategory 按类型和名称匹配未归档分类并回退首项', () => {
  const categories = [
    { id: 'c1', name: '其他支出', kind: 'expense', archived: true },
    { id: 'c2', name: '餐饮', kind: 'expense', archived: false },
    { id: 'c3', name: '其他支出', kind: 'expense', archived: false },
    { id: 'c4', name: '工资', kind: 'income', archived: false },
  ]
  assert.equal(defaultStatementCategory(categories, 'expense', '其他支出'), 'c3')
  assert.equal(defaultStatementCategory(categories, 'expense', '不存在'), 'c2')
  assert.equal(defaultStatementCategory(categories, 'income', '其他收入'), 'c4')
  assert.equal(defaultStatementCategory([], 'income', '其他收入'), '')
})

test('工行信用卡账单识别还款与转账存入为 transfer，保留退款与返现语义', () => {
  const csv = [
    '交易日期,摘要,交易币种,交易金额(支出),记账金额(收入),记账金额(支出),记账币种,余额',
    '2026-12-01,自动还款,CNY,,500.00,0.00,人民币,',
    '2026-12-02,购汇还款,USD,,100.00,0.00,美元,',
    '2026-12-03,转账存入,CNY,,200.00,0.00,人民币,',
    '2026-12-04,商户退货,CNY,,30.00,0.00,人民币,',
    '2026-12-05,活动返现,CNY,,10.00,0.00,人民币,',
  ].join('\n')
  const rows = parseStatementTable(parseImportCSV(csv), 'icbc', '信用卡尾号 5678')
  assert.deepEqual(rows.map(r => r.kind), ['transfer', 'transfer', 'transfer', 'refund', 'income'])
})
