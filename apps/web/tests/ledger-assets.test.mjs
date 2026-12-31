import assert from 'node:assert/strict'
import test from 'node:test'
import { buildAssetCsv, buildLinkableTransactionQuery, formatAssetMoney, formatSignedAssetMoney, parseAssetMinor } from '../app/utils/ledger-assets.ts'
import { sharedAssetOnlyMoneyParseCases, sharedLedgerMoneyParseCases } from './ledger-money-cases.mjs'

test('parseAssetMinor shares core boundary cases including HKD', () => {
  for (const tc of [...sharedLedgerMoneyParseCases, ...sharedAssetOnlyMoneyParseCases]) {
    assert.equal(parseAssetMinor(tc.input, tc.currency), tc.want, tc.name)
  }
})

test('asset money formatting, HKD/JPY precision, and privacy mask', () => {
  assert.equal(formatAssetMoney(1030000, 'CNY', false), '¥10,300.00')
  assert.equal(formatAssetMoney(-20000, 'CNY', false), '−¥200.00')
  assert.equal(formatAssetMoney(50000, 'HKD', false), 'HKD 500.00')
  assert.equal(formatAssetMoney(12000, 'JPY', false), 'JPY 12,000')
  assert.equal(formatAssetMoney(1030000, 'CNY', true), '••••')
  assert.equal(formatSignedAssetMoney(1570000, 'CNY', false), '＋¥15,700.00')
  assert.equal(formatSignedAssetMoney(1570000, 'CNY', true), '••••')
  assert.equal(parseAssetMinor('123.45', 'HKD'), 12345)
  assert.equal(parseAssetMinor('123.45', 'JPY'), null)
})

test('asset CSV export leaves missing or unconverted cells blank with reason', () => {
  const csv = buildAssetCsv([
    {
      id: '1',
      sourceType: 'account',
      name: '美元卡',
      category: 'credit',
      subLabel: '信用账户',
      institution: '',
      side: 'liability',
      currency: 'USD',
      originalMinor: 20000,
      cnyMinor: null,
      valuationDate: '2026-12-05',
      stale: false,
      missingValue: false,
      unconverted: true,
      statusReason: '汇率已过期（2026-11-27）',
    },
  ])
  assert.ok(csv.startsWith('\uFEFF名称,类别,方向,机构,币种,原币余额,估值日,汇率,报价日期,折合人民币,状态与说明'))
  assert.ok(csv.includes('美元卡,信用账户,负债,未指定,USD,USD 200.00,2026-12-05,,, ,汇率已过期（2026-11-27）') || csv.includes('美元卡,信用账户,负债,未指定,USD,USD 200.00,2026-12-05,,,,汇率已过期（2026-11-27）'))
})

test('buildLinkableTransactionQuery requires valid YYYY-MM-DD business date and preserves optional filters', () => {
  assert.deepEqual(
    buildLinkableTransactionQuery({ kind: 'expense', currency: 'CNY', date: '2026-12-10' }),
    { kind: 'expense', currency: 'CNY', date: '2026-12-10' },
  )
  assert.deepEqual(
    buildLinkableTransactionQuery({ currency: 'USD', date: ' 2026-12-10 ' }),
    { currency: 'USD', date: '2026-12-10' },
  )
  assert.equal(buildLinkableTransactionQuery({ kind: 'expense', date: '' }), null)
  assert.equal(buildLinkableTransactionQuery({ kind: 'expense', date: '2026-12' }), null)
  assert.equal(buildLinkableTransactionQuery({ kind: 'expense', date: 'not-a-date' }), null)
})
