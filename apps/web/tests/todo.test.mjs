import test from 'node:test'
import assert from 'node:assert/strict'

import {
  buildCreateTodoPayload,
  buildRecurrencePreviewPayload,
  formatRecurrenceSummary,
  groupEntriesByDate,
  TODO_TAG_COLORS,
  toIntOrZero,
} from '../app/utils/todo.ts'

test('formatRecurrenceSummary formats solar and lunar rules clearly', () => {
  assert.equal(formatRecurrenceSummary({ type: 'daily', interval: 1 }), '公历 · 每天')
  assert.equal(formatRecurrenceSummary({ type: 'daily', interval: 3 }), '公历 · 每 3 天')
  assert.equal(formatRecurrenceSummary({ type: 'weekly', weekdays: [1, 4] }), '公历 · 每周一、四')
  assert.equal(formatRecurrenceSummary({ type: 'monthly_last_day' }), '公历 · 每月最后一天')
  assert.equal(formatRecurrenceSummary({ type: 'monthly_day', dayOfMonth: 15 }), '公历 · 每月 15 日')
  assert.equal(formatRecurrenceSummary({ type: 'yearly', month: 1, dayOfMonth: 1 }), '公历 · 每年 1 月 1 日')
  assert.equal(formatRecurrenceSummary({ type: 'lunar_monthly_day', lunarDay: 1 }), '农历 · 每月初一（含闰月）')
  assert.equal(formatRecurrenceSummary({ type: 'lunar_monthly_last_day' }), '农历 · 每月最后一天（含闰月）')
  assert.equal(formatRecurrenceSummary({ type: 'lunar_yearly', lunarMonth: 8, lunarDay: 15 }), '农历 · 每年八月十五')
  assert.equal(formatRecurrenceSummary({ type: 'lunar_yearly_last_day' }), '农历 · 每年腊月最后一天（除夕）')
})

test('buildRecurrencePreviewPayload preserves activeFrom only when editing with unchanged startDate', () => {
  const created = buildRecurrencePreviewPayload({
    recurrence: { type: 'lunar_yearly_last_day' },
    startDate: '2026-01-01',
    endDate: '  ',
    count: 4,
  })
  assert.deepEqual(created, {
    recurrence: { type: 'lunar_yearly_last_day' },
    startDate: '2026-01-01',
    activeFrom: null,
    endDate: null,
    count: 4,
  })

  const resumedSameStart = buildRecurrencePreviewPayload({
    recurrence: { type: 'daily', interval: 3 },
    startDate: '2026-12-01',
    endDate: '2026-12-31',
    editingStartDate: '2026-12-01',
    editingActiveFrom: '2026-12-05',
  })
  assert.deepEqual(resumedSameStart, {
    recurrence: { type: 'daily', interval: 3 },
    startDate: '2026-12-01',
    activeFrom: '2026-12-05',
    endDate: '2026-12-31',
    count: 4,
  })

  const resumedChangedStart = buildRecurrencePreviewPayload({
    recurrence: { type: 'daily', interval: 3 },
    startDate: '2026-12-02',
    endDate: null,
    editingStartDate: '2026-12-01',
    editingActiveFrom: '2026-12-05',
  })
  assert.equal(resumedChangedStart.activeFrom, null)
})

test('buildCreateTodoPayload validates and normalizes once and recurring drafts', () => {
  const once = buildCreateTodoPayload({
    kind: 'once',
    title: '  元旦行李清单  ',
    note: '  护照  ',
    dueDate: '2026-12-31',
    tagIds: ['t1'],
  })
  assert.equal(once.kind, 'once')
  assert.equal(once.title, '元旦行李清单')
  assert.equal(once.note, '护照')
  assert.equal(once.dueDate, '2026-12-31')
  assert.equal(once.recurrence, undefined)

  const rec = buildCreateTodoPayload({
    kind: 'recurring',
    title: '月底对账',
    note: '',
    startDate: '2026-12-31',
    endDate: '',
    tagIds: ['t1', 't2'],
    recurrence: { type: 'monthly_last_day' },
  })
  assert.equal(rec.kind, 'recurring')
  assert.equal(rec.startDate, '2026-12-31')
  assert.equal(rec.endDate, null)
  assert.deepEqual(rec.recurrence, { type: 'monthly_last_day' })
})

test('groupEntriesByDate indexes entries by effectiveDate', () => {
  const map = groupEntriesByDate([
    { entryKey: 'a', effectiveDate: '2026-12-31' },
    { entryKey: 'b', effectiveDate: '2026-12-31' },
    { entryKey: 'c', effectiveDate: null },
  ])
  assert.equal(map['2026-12-31']?.length, 2)
  assert.equal(Object.keys(map).length, 1)
  assert.ok(TODO_TAG_COLORS.length >= 6)
})

test('toIntOrZero normalizes finite numbers and numeric strings and rejects invalid inputs', () => {
  assert.equal(toIntOrZero(15), 15)
  assert.equal(toIntOrZero(3.9), 3)
  assert.equal(toIntOrZero(-2.7), -2)
  assert.equal(toIntOrZero(' 42 '), 42)
  assert.equal(toIntOrZero('7.8'), 7)
  assert.equal(toIntOrZero(''), 0)
  assert.equal(toIntOrZero('   '), 0)
  assert.equal(toIntOrZero('abc'), 0)
  assert.equal(toIntOrZero(Number.NaN), 0)
  assert.equal(toIntOrZero(Number.POSITIVE_INFINITY), 0)
  assert.equal(toIntOrZero(null), 0)
  assert.equal(toIntOrZero(undefined), 0)
  assert.equal(toIntOrZero({}), 0)
})
