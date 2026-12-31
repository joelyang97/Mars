import assert from 'node:assert/strict'
import test from 'node:test'
import {
  computeApplyPlanPreview,
  formatBpsPercent,
  parseOptionalPlanMinor,
  splitAnnualBudgetMinor,
} from '../app/utils/ledger-budget.ts'

test('splitAnnualBudgetMinor splits cents evenly with remainder in last month', () => {
  assert.deepEqual(splitAnnualBudgetMinor(10000, 12), [833, 833, 833, 833, 833, 833, 833, 833, 833, 833, 833, 837])
  assert.deepEqual(splitAnnualBudgetMinor(0, 3), [0, 0, 0])
})

test('parseOptionalPlanMinor distinguishes empty (null) from explicit zero and rejects negatives', () => {
  assert.deepEqual(parseOptionalPlanMinor(''), { ok: true, value: null })
  assert.deepEqual(parseOptionalPlanMinor('   '), { ok: true, value: null })
  assert.deepEqual(parseOptionalPlanMinor('0'), { ok: true, value: 0 })
  assert.deepEqual(parseOptionalPlanMinor('1500.5'), { ok: true, value: 150050 })
  assert.deepEqual(parseOptionalPlanMinor('-10'), { ok: false })
  assert.deepEqual(parseOptionalPlanMinor('abc'), { ok: false })
})

test('formatBpsPercent formats basis points cleanly', () => {
  assert.equal(formatBpsPercent(9222), '92.2%')
  assert.equal(formatBpsPercent(10000), '100.0%')
  assert.equal(formatBpsPercent(0), '0.0%')
  assert.equal(formatBpsPercent(null), '—')
})

test('computeApplyPlanPreview computes top_up and full_plan gaps and shortfall', () => {
  const budget = {
    unassignedMinor: 150000,
    categories: [
      { categoryId: 'food', name: '餐饮', archived: false, carryoverMinor: 15000, netAssignedMinor: 165000, netUsedMinor: 192000, availableMinor: -12000, plannedMinor: 180000 },
      { categoryId: 'transport', name: '交通', archived: false, carryoverMinor: 10000, netAssignedMinor: 20000, netUsedMinor: 21000, availableMinor: 9000, plannedMinor: 60000 },
      { categoryId: 'travel', name: '旅行', archived: false, carryoverMinor: 60000, netAssignedMinor: 0, netUsedMinor: 0, availableMinor: 60000, plannedMinor: 140000 },
      { categoryId: 'other', name: '其他', archived: false, carryoverMinor: 0, netAssignedMinor: 20000, netUsedMinor: 14000, availableMinor: 6000, plannedMinor: null },
    ],
  }
  const topUp = computeApplyPlanPreview(budget, 'top_up')
  assert.equal(topUp.items.length, 2)
  assert.equal(topUp.totalNeedMinor, 110000)
  assert.equal(topUp.totalIncreaseMinor, 110000)
  assert.equal(topUp.shortfallMinor, 0)

  const fullPlan = computeApplyPlanPreview(budget, 'full_plan')
  assert.equal(fullPlan.items.length, 3)
  assert.equal(fullPlan.totalIncreaseMinor, 183000)
  assert.equal(fullPlan.shortfallMinor, 33000)
})
