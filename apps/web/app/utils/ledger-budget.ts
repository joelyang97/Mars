import type { LedgerBook, LedgerBudget, LedgerBudgetCategory, LedgerMovementInput } from './ledger.ts'
import { ledgerMinorInput, parseLedgerMinor } from './ledger.ts'

export type LedgerBudgetApplyMode = 'top_up' | 'full_plan'
export type LedgerBudgetReviewScope = 'month' | 'year'
export type LedgerBudgetReviewBaseline = 'plan' | 'envelope'

export interface LedgerBudgetPlanReference {
  recentMonths: number
  avgIncomeMinor: number
  avgNetExpenseMinor: number
  sameMonthLastYear?: string
  lastYearIncomeMinor?: number | null
  lastYearNetExpenseMinor?: number | null
}

export interface LedgerBudgetPlanCategory {
  categoryId: string
  name: string
  archived: boolean
  plannedMinor: number | null
  lastMonthPlannedMinor: number | null
  lastMonthActualMinor: number | null
}

export interface LedgerBudgetPlan {
  book: LedgerBook
  month: string
  canEdit: boolean
  maxPlanMonth: string
  plannedTotalMinor: number
  reference: LedgerBudgetPlanReference
  categories: LedgerBudgetPlanCategory[]
}

export interface LedgerBudgetYearPlanMonth {
  month: string
  canEdit: boolean
  plannedTotalMinor: number
}

export interface LedgerBudgetYearPlanCategory {
  categoryId: string
  name: string
  archived: boolean
  annualPlannedMinor: number
  monthlyPlannedMinor: (number | null)[]
}

export interface LedgerBudgetYearPlan {
  book: LedgerBook
  year: number
  maxPlanMonth: string
  months: LedgerBudgetYearPlanMonth[]
  annualPlannedTotalMinor: number
  reference: LedgerBudgetPlanReference
  categories: LedgerBudgetYearPlanCategory[]
}

export interface LedgerBudgetPlanItemInput {
  month: string
  categoryId: string
  amountMinor: number | null
}

export interface LedgerBudgetPlanUpsertResult {
  updatedCount: number
  clearedCount: number
}

export interface LedgerBudgetPlanCopyFromMonthInput {
  mode: 'from_month'
  sourceMonth: string
  sourceType: 'plan' | 'actual_expense'
  targetMonth: string
}

export interface LedgerBudgetPlanApplyTemplateInput {
  mode: 'apply_template'
  targetYear: number
  onlyEmptyMonths: boolean
  entries: { categoryId: string; amountMinor: number | null }[]
}

export type LedgerBudgetPlanCopyInput = LedgerBudgetPlanCopyFromMonthInput | LedgerBudgetPlanApplyTemplateInput

export interface LedgerBudgetPlanCopyResult {
  affectedMonths: string[]
  updatedCount: number
  clearedCount: number
}

export interface LedgerBudgetPlanApplyInput {
  operationId: string
  month: string
  mode: LedgerBudgetApplyMode
  categoryIds?: string[]
}

export interface LedgerBudgetPlanApplyResult {
  month: string
  mode: LedgerBudgetApplyMode
  appliedCount: number
  totalAllocatedMinor: number
  movements: (LedgerMovementInput & { id: string; createdAt: string })[]
}

export interface LedgerBudgetReviewSummary {
  hasBaseline: boolean
  plannedTotalMinor: number
  ytdPlannedMinor: number
  remainingPlannedMinor: number
  envelopeTotalMinor: number
  actualTotalMinor: number
  baselineCoveredActualMinor: number
  unplannedActualMinor: number
  unplannedCategoryCount: number
  varianceMinor: number
  executionRateBps: number | null
  overspentCategoryCount: number
  overspentMonthCount: number
}

export interface LedgerBudgetReviewTrendPoint {
  month: string
  isFuture: boolean
  plannedMinor: number | null
  envelopeBudgetMinor: number | null
  actualMinor: number | null
  endingCarryoverMinor: number | null
  budgetFundsMinor: number | null
  unplannedAdjustmentCount: number
  isOverspent: boolean
}

export interface LedgerBudgetReviewCategory {
  categoryId: string
  name: string
  archived: boolean
  plannedMinor: number | null
  envelopeBudgetMinor: number
  actualMinor: number
  varianceMinor: number | null
  executionRateBps: number | null
  isOverspent: boolean
  plannedMonths: number
  overspentMonths: number
  onTrackMonths: number
}

export interface LedgerBudgetAdjustmentStat {
  count: number
  amountMinor: number
}

export interface LedgerBudgetAdjustmentCategory {
  categoryId: string
  name: string
  archived: boolean
  totalUnplannedCount: number
  moveInCount: number
  moveInAmountMinor: number
  moveOutCount: number
  moveOutAmountMinor: number
  coverOverspendingCount: number
  coverOverspendingAmountMinor: number
  returnCount: number
  returnAmountMinor: number
}

export interface LedgerBudgetReviewAdjustments {
  allocate: LedgerBudgetAdjustmentStat
  move: LedgerBudgetAdjustmentStat
  coverOverspending: LedgerBudgetAdjustmentStat
  return: LedgerBudgetAdjustmentStat
  unplannedTotalCount: number
  unplannedTotalAmountMinor: number
  topCategories: LedgerBudgetAdjustmentCategory[]
}

export interface LedgerBudgetCarryoverCategory {
  categoryId: string
  name: string
  archived: boolean
  endingCarryoverMinor: number
  netUsedMinor: number
}

export interface LedgerBudgetStagnantCategory {
  categoryId: string
  name: string
  archived: boolean
  stagnantStreakMonths: number
  endingCarryoverMinor: number
  avgUsageRateBps: number
}

export interface LedgerBudgetReviewCarryover {
  asOfMonth: string
  totalEndingCarryoverMinor: number
  budgetFundsMinor: number
  carryoverShareBps: number | null
  topCategories: LedgerBudgetCarryoverCategory[]
  stagnantCategories: LedgerBudgetStagnantCategory[]
}

export interface LedgerBudgetReview {
  book: LedgerBook
  scope: LedgerBudgetReviewScope
  baseline: LedgerBudgetReviewBaseline
  month: string | null
  year: number | null
  cutoffMonth: string
  summary: LedgerBudgetReviewSummary
  monthlyTrend: LedgerBudgetReviewTrendPoint[]
  categories: LedgerBudgetReviewCategory[]
  adjustments: LedgerBudgetReviewAdjustments
  carryover: LedgerBudgetReviewCarryover
}

export function splitAnnualBudgetMinor(annualMinor: number, count: number): number[] {
  if (count <= 0) return []
  const safe = Math.max(0, Math.trunc(annualMinor))
  const base = Math.floor(safe / count)
  const rem = safe % count
  const parts = Array.from({ length: count }, () => base)
  parts[count - 1] = base + rem
  return parts
}

export function parseOptionalPlanMinor(raw: string): { ok: true; value: number | null } | { ok: false } {
  const trimmed = raw.trim()
  if (trimmed === '') return { ok: true, value: null }
  const minor = parseLedgerMinor(trimmed, 'CNY')
  if (minor === null || minor < 0) return { ok: false }
  return { ok: true, value: minor }
}

export function formatBpsPercent(bps: number | null | undefined): string {
  if (bps === null || bps === undefined) return '—'
  return `${(bps / 100).toFixed(1)}%`
}

export function formatPlanMinorInput(minor: number | null): string {
  if (minor === null) return ''
  return minor % 100 === 0 ? String(minor / 100) : ledgerMinorInput(minor)
}

export function addBudgetMonths(month: string, delta: number): string {
  const [y = 2026, m = 1] = month.split('-').map(Number)
  const d = new Date(Date.UTC(y, m - 1 + delta, 1))
  return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`
}

export function buildYearOptions(currentMonth: string | undefined, pastYears: number, futureYears: number): number[] {
  const baseYear = Number((currentMonth ?? '2026-01').slice(0, 4))
  const list: number[] = []
  for (let y = baseYear - pastYears; y <= baseYear + futureYears; y++) {
    if (y >= 1970) list.push(y)
  }
  return list
}

export function rowTopUpGap(row: Pick<LedgerBudgetCategory, 'archived' | 'plannedMinor' | 'carryoverMinor' | 'netAssignedMinor'>): number {
  if (row.archived || row.plannedMinor === null || row.plannedMinor === undefined) return 0
  return Math.max(0, row.plannedMinor - (row.carryoverMinor + row.netAssignedMinor))
}

export interface ApplyPlanPreviewItem {
  category: LedgerBudgetCategory
  needMinor: number
  increaseMinor: number
}

export function computeApplyPlanPreview(
  budget: Pick<LedgerBudget, 'unassignedMinor' | 'categories'>,
  mode: LedgerBudgetApplyMode,
  filterIds?: string[],
): {
  items: ApplyPlanPreviewItem[]
  totalNeedMinor: number
  totalIncreaseMinor: number
  shortfallMinor: number
} {
  const filter = filterIds && filterIds.length > 0 ? new Set(filterIds) : null
  const items: ApplyPlanPreviewItem[] = []
  let totalNeedMinor = 0
  let totalIncreaseMinor = 0
  for (const category of budget.categories) {
    if (category.archived || category.plannedMinor === null || category.plannedMinor === undefined) continue
    if (filter && !filter.has(category.categoryId)) continue
    const needMinor = mode === 'full_plan'
      ? category.plannedMinor - category.netAssignedMinor
      : category.plannedMinor - (category.carryoverMinor + category.netAssignedMinor)
    if (needMinor <= 0) continue
    const increaseMinor = Math.max(0, category.availableMinor + needMinor) - Math.max(0, category.availableMinor)
    totalNeedMinor += needMinor
    totalIncreaseMinor += increaseMinor
    items.push({ category, needMinor, increaseMinor })
  }
  const shortfallMinor = items.length > 0 && budget.unassignedMinor < totalIncreaseMinor
    ? totalIncreaseMinor - budget.unassignedMinor
    : 0
  return { items, totalNeedMinor, totalIncreaseMinor, shortfallMinor }
}
