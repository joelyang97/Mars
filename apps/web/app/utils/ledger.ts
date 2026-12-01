export type LedgerCategoryKind = 'expense' | 'income'
export type LedgerKind = LedgerCategoryKind | 'transfer' | 'refund'
export type LedgerAccountKind = 'cash' | 'bank' | 'wallet' | 'credit'

export const ledgerPresets = {
  cash: { label: '现金', kind: 'cash' },
  bank_card: { label: '银行卡', kind: 'bank' },
  alipay_balance: { label: '支付宝余额', kind: 'wallet' },
  payment_balance: { label: '其他支付余额', kind: 'wallet' },
  credit_card: { label: '信用卡', kind: 'credit' },
  huabei: { label: '支付宝花呗', kind: 'credit' },
  jd_baitiao: { label: '京东白条', kind: 'credit' },
} as const

export type LedgerPreset = keyof typeof ledgerPresets

export interface LedgerBook {
  initialized: boolean
  currency: 'CNY'
  timeZone: 'Asia/Shanghai'
  today: string
  currentMonth: string
}

export interface LedgerAccountInput {
  name: string
  preset: LedgerPreset
  openingDate: string
  openingAmountMinor: number
}

export interface LedgerAccount extends LedgerAccountInput {
  id: string
  kind: LedgerAccountKind
  balanceMinor: number
  archived: boolean
}

export interface LedgerAccountList {
  book: LedgerBook
  totals: { assetTotalMinor: number; creditDebtMinor: number }
  accounts: LedgerAccount[]
}

export interface LedgerCategory {
  id: string
  name: string
  kind: LedgerCategoryKind
  archived: boolean
}

interface LedgerTransactionFields {
  date: string
  amountMinor: number
  note: string
}

export type LedgerTransferInput = LedgerTransactionFields & { kind: 'transfer'; fromAccountId: string; toAccountId: string }
type LedgerRefundInput = LedgerTransactionFields & { kind: 'refund'; accountId: string; originalExpenseId: string }
type LedgerEntryInput = LedgerTransactionFields & { kind: LedgerCategoryKind; accountId: string; categoryId: string }
export type LedgerExpenseInput = LedgerEntryInput & { kind: 'expense' }

export type LedgerTransactionInput = LedgerEntryInput | LedgerTransferInput | LedgerRefundInput
export type LedgerTransaction = (LedgerEntryInput | LedgerTransferInput | (LedgerRefundInput & { categoryId: string })) & {
  id: string
  version: number
  createdAt: string
}

export interface LedgerTransferPreview {
  kind: 'transfer'
  debtBeforeMinor: number
  debtAfterMinor: number
  offsetBeforeMinor: number
  offsetAfterMinor: number
}

export interface LedgerExpensePreview {
  kind: 'expense'
  month: string
  availableBeforeMinor: number
  availableAfterMinor: number
  budgetUsedMinor: number
}

export interface LedgerBudgetCategory {
  categoryId: string
  name: string
  archived: boolean
  carryoverMinor: number
  netAssignedMinor: number
  netUsedMinor: number
  availableMinor: number
}

export interface LedgerBudget {
  book: LedgerBook
  month: string
  asOfDate: string
  canEdit: boolean
  budgetFundsMinor: number
  unassignedMinor: number
  categories: LedgerBudgetCategory[]
}

export type LedgerMovementKind = 'allocate' | 'move' | 'return' | 'cover_overspending'

export interface LedgerMovementInput {
  month: string
  kind: LedgerMovementKind
  amountMinor: number
  fromCategoryId: string | null
  toCategoryId: string | null
}

export interface LedgerBudgetActivity {
  book: LedgerBook
  month: string
  category: LedgerCategory
  netUsedMinor: number
  entries: { transactionId: string; date: string; kind: 'expense' | 'refund'; amountMinor: number; budgetUsedMinor: number }[]
  nextCursor: string | null
}

export interface LedgerFilters {
  month?: string
  accountId?: string
  categoryId?: string
  kind?: string
}

interface LedgerSummary {
  incomeMinor: number
  netExpenseMinor: number
  netIncomeMinor: number
}

export interface LedgerTransactionList {
  book: LedgerBook
  month: string
  summary: LedgerSummary
  transactions: LedgerTransaction[]
  nextCursor: string | null
}

export interface LedgerReport {
  book: LedgerBook
  month: string
  summary: LedgerSummary
  trend: (LedgerSummary & { month: string })[]
  expenseCategories: { categoryId: string; name: string; netExpenseMinor: number }[]
}

export const ledgerKindLabels: Record<LedgerKind, string> = { expense: '支出', income: '收入', transfer: '转账', refund: '退款' }

export function ledgerTransactionLabel(t: LedgerTransaction, categories: LedgerCategory[], accounts: LedgerAccount[]): string {
  if (t.kind === 'transfer') return accounts.some(a => a.id === t.toAccountId && a.kind === 'credit') ? '还款' : '转账'
  const category = categories.find(c => c.id === t.categoryId)?.name
  return t.kind === 'refund' && category ? `退款 · ${category}` : category ?? ledgerKindLabels[t.kind]
}

export function ledgerTransactionAccounts(t: LedgerTransaction, accounts: LedgerAccount[]): string {
  const name = (id: string) => accounts.find(a => a.id === id)?.name ?? '账户'
  return t.kind === 'transfer' ? `${name(t.fromAccountId)} → ${name(t.toAccountId)}` : name(t.accountId)
}

export function parseLedgerMinor(value: string): number | null {
  const match = /^(-?)([0-9]+)(?:\.([0-9]{1,2}))?$/.exec(value.trim())
  if (!match) return null
  const [, sign, whole, decimals = ''] = match
  const minor = Number(`${sign}${whole}${decimals.padEnd(2, '0')}`)
  return Number.isSafeInteger(minor) ? minor : null
}

export function ledgerMinorInput(minor: number): string {
  const absolute = String(Math.abs(minor)).padStart(3, '0')
  return `${minor < 0 ? '-' : ''}${absolute.slice(0, -2)}.${absolute.slice(-2)}`
}

export function ledgerMoney(minor: number): string {
  const [whole = '', cents] = ledgerMinorInput(Math.abs(minor)).split('.')
  return `${minor < 0 ? '−' : ''}¥${whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',')}.${cents}`
}

export function ledgerMonthLabel(month: string): string {
  const [year, index] = month.split('-')
  return `${year}年${Number(index)}月`
}

export function ledgerError(error: unknown, fallback: string): string {
  return formatApiErrorMessage(error, fallback, {
    passthroughCodes: ['validation_failed'],
    overrides: {
      not_found: '账本中找不到这条记录，请刷新后重试。',
      ledger_version_conflict: '这笔流水已有更新，请核对最新内容后再提交。',
      ledger_operation_conflict: '此提交标识已用于其他操作，请刷新后核对。',
      ledger_amount_out_of_range: '这次操作会使余额或汇总超出支持的金额范围。',
      ledger_refund_conflict: '请核对关联退款的日期和累计金额后再操作。',
      ledger_archive_conflict: '可用额或账户余额归零后可归档。',
      ledger_budget_conflict: '预算余额或月份已变化，请核对最新金额后重试。',
    },
  })
}
