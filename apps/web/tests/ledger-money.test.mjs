import assert from 'node:assert/strict'
import test from 'node:test'
import {
  formatLedgerAccountBalance,
  formatSignedLedgerMoney,
  ledgerMinorInput,
  ledgerMoney,
  parseLedgerMinor,
  parseMinorAmount,
} from '../app/utils/ledger.ts'
import { sharedAssetOnlyMoneyParseCases, sharedLedgerMoneyParseCases } from './ledger-money-cases.mjs'

test('parseLedgerMinor and parseMinorAmount share core boundary cases', () => {
  for (const tc of sharedLedgerMoneyParseCases) {
    assert.equal(parseLedgerMinor(tc.input, tc.currency), tc.want, tc.name)
    assert.equal(parseMinorAmount(tc.input, tc.currency), tc.want, `parseMinorAmount: ${tc.name}`)
  }
  for (const tc of sharedAssetOnlyMoneyParseCases) {
    assert.equal(parseMinorAmount(tc.input, tc.currency), tc.want, `parseMinorAmount: ${tc.name}`)
  }
})

test('ledger money round-trips exact cents up to the API limit', () => {
  for (const [text, minor] of [['0.01', 1], ['28.5', 2850], ['-0.02', -2], ['90071992547409.91', Number.MAX_SAFE_INTEGER]]) {
    assert.equal(parseLedgerMinor(text), minor)
    assert.equal(parseLedgerMinor(ledgerMinorInput(minor)), minor)
  }
  assert.equal(ledgerMoney(Number.MAX_SAFE_INTEGER), '¥90,071,992,547,409.91')
  assert.equal(ledgerMoney(-200), '−¥2.00')
  for (const text of ['90071992547409.92', '1.003', '1e2', '']) assert.equal(parseLedgerMinor(text), null)
})

test('ledger money respects the selected currency precision', () => {
  assert.equal(parseLedgerMinor('40.50', 'USD'), 4050)
  assert.equal(ledgerMoney(8000, 'EUR'), 'EUR 80.00')
  assert.equal(parseLedgerMinor('12000', 'JPY'), 12000)
  assert.equal(parseLedgerMinor('12000.01', 'JPY'), null)
  assert.equal(ledgerMinorInput(12000, 'JPY'), '12000')
  assert.equal(ledgerMoney(12000, 'JPY'), 'JPY 12,000')
})

test('formatLedgerAccountBalance formats credit and non-credit accounts', () => {
  assert.equal(formatLedgerAccountBalance(12500, { kind: 'bank', currency: 'CNY' }), '¥125.00')
  assert.equal(formatLedgerAccountBalance(-5000, { kind: 'credit', currency: 'CNY' }), '待还 ¥50.00')
  assert.equal(formatLedgerAccountBalance(300, { kind: 'credit', currency: 'USD' }), '可抵扣 USD 3.00')
  assert.equal(formatLedgerAccountBalance(0, { kind: 'credit', currency: 'CNY' }), '可抵扣 ¥0.00')
  assert.equal(formatLedgerAccountBalance(-200, undefined), '−¥2.00')
})

test('formatSignedLedgerMoney formats positive, negative, and zero amounts', () => {
  assert.equal(formatSignedLedgerMoney(2500, 'CNY'), '+¥25.00')
  assert.equal(formatSignedLedgerMoney(-2500, 'CNY'), '−¥25.00')
  assert.equal(formatSignedLedgerMoney(0, 'CNY'), '¥0.00')
  assert.equal(formatSignedLedgerMoney(0, 'CNY', '余额不变'), '余额不变')
  assert.equal(formatSignedLedgerMoney(500, 'JPY'), '+JPY 500')
})
