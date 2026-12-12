import assert from 'node:assert/strict'
import test from 'node:test'
import { ledgerMinorInput, ledgerMoney, parseLedgerMinor } from '../app/utils/ledger.ts'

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
