import { parseMinorAmount, type LedgerBook } from './ledger.ts'

export type AssetCurrency = 'CNY' | 'USD' | 'EUR' | 'JPY' | 'HKD'

export const assetCurrencies: Record<AssetCurrency, string> = {
  CNY: '人民币',
  USD: '美元',
  EUR: '欧元',
  JPY: '日元',
  HKD: '港币',
}

export const investmentAssetClasses = {
  cn_stock: 'A 股',
  hk_stock: '港股',
  us_stock: '美股',
  etf: '场内 ETF',
  mutual_fund: '场外基金',
  bond: '债券',
  bank_wealth: '银行理财',
  time_deposit: '定期存款',
  gold: '黄金',
  crypto: '数字资产',
} as const
export type InvestmentAssetClass = keyof typeof investmentAssetClasses

export const physicalAssetCategories = {
  property: '房产',
  vehicle: '车辆',
  electronics: '电子设备',
  valuables: '贵重物品',
  other: '其他实物',
} as const
export type PhysicalAssetCategory = keyof typeof physicalAssetCategories

export const receivableKinds = {
  loan_out: '借出款',
  deposit: '押金',
  advance: '垫付款',
} as const
export type ReceivableKind = keyof typeof receivableKinds

export interface FXRate {
  id: string
  currency: AssetCurrency
  rateDate: string
  autoRate: string
  autoSource: string
  manualRate: string
  effectiveRate: string
  source: string
  updatedAt: string
}

export interface FXRateSummary {
  currency: AssetCurrency
  effectiveRate: string
  rateDate: string
  source: string
  autoRate: string
  manualRate: string
  staleDays: number
  expired: boolean
  missing: boolean
}

export interface FXRateList {
  book: LedgerBook
  asOfDate: string
  summaries: FXRateSummary[]
  history: FXRate[]
}

export interface FXRejectedRate {
  currency: AssetCurrency
  rateDate: string
  primaryRate: string
  backupRate: string
  deviationPct: string
  reason: string
}

export interface FXRefreshResult {
  updatedCount: number
  rateDate: string
  source: string
  summaries: FXRateSummary[]
  rejected?: FXRejectedRate[]
  warnings?: string[]
}

export function formatFXSourceLabel(source: string, short = false): string {
  switch (source) {
    case 'manual':
      return short ? '手动' : '手动修正'
    case 'cfets':
      return short ? '外汇交易中心' : '中国外汇交易中心中间价'
    case 'ecb':
      return short ? '欧洲央行' : '欧洲央行参考汇率推算'
    default:
      return short ? '暂无' : '暂无来源'
  }
}

export interface AssetItem {
  id: string
  sourceType: 'account' | 'investment' | 'receivable' | 'physical' | 'loan'
  name: string
  category: string
  subLabel: string
  institution: string
  side: 'asset' | 'liability'
  currency: AssetCurrency
  originalMinor: number
  cnyMinor: number | null
  valuationDate: string
  fxRate?: string
  fxRateDate?: string
  fxSource?: string
  stale: boolean
  missingValue: boolean
  unconverted: boolean
  statusReason?: string
  accountId?: string
  archived?: boolean
}

export interface CurrencyConversionRow {
  currency: AssetCurrency
  assetOriginalMinor: number
  liabilityOriginalMinor: number
  netOriginalMinor: number
  netCnyMinor: number | null
  effectiveRate: string
  rateDate: string
  source: string
  staleDays: number
  expired: boolean
  missing: boolean
  statusReason?: string
}

export interface AssetTodo {
  id: string
  priority: 'overdue' | 'upcoming' | 'review'
  kind: string
  title: string
  detail: string
  date: string
  amountMinor?: number
  currency?: AssetCurrency
  targetPath: string
}

export interface AssetOverview {
  book: LedgerBook
  asOfDate: string
  hasAnyAccounts: boolean
  beforeEarliestOpening: boolean
  earliestOpeningDate?: string
  cnyAssetsMinor: number
  cnyLiabilitiesMinor: number
  cnyNetWorthMinor: number
  totalAssetsMinor: number
  totalLiabilitiesMinor: number
  totalNetWorthMinor: number
  partialTotal: boolean
  staleCount: number
  unconvertedCount: number
  missingValuationCount: number
  cashAssetsMinor: number
  investmentAssetsMinor: number
  receivableAssetsMinor: number
  physicalAssetsMinor: number
  shortTermDebtMinor: number
  loanDebtMinor: number
  monthStartDate: string
  monthDeltaMinor: number | null
  items: AssetItem[]
  conversions: CurrencyConversionRow[]
  todos: AssetTodo[]
}

export interface AssetTrendPoint {
  date: string
  label: string
  cnyNetWorthMinor: number
  totalAssetsMinor: number
  totalLiabilitiesMinor: number
  totalNetWorthMinor: number | null
  hasStaleQuote: boolean
  hasStaleFx: boolean
  hasExpiredFx: boolean
}

export interface AssetTrend {
  book: LedgerBook
  granularity: 'day' | 'month' | 'year'
  asOfDate: string
  points: AssetTrendPoint[]
}

export interface NetWorthChangeItem {
  key: string
  label: string
  amountMinor: number
  detail: string
}

export interface NetWorthChange {
  book: LedgerBook
  startDate: string
  endDate: string
  startNetWorthMinor: number
  endNetWorthMinor: number
  netChangeMinor: number | null
  growthRatePct: number | null
  complete: boolean
  missingReasons: string[]
  items: NetWorthChangeItem[]
}

export interface LinkableTransaction {
  id: string
  kind: 'expense' | 'income'
  date: string
  accountId: string
  accountName: string
  categoryId: string
  categoryName: string
  currency: AssetCurrency
  amountMinor: number
  note: string
  version: number
}

export interface LinkableTransactionQuery {
  kind?: 'expense' | 'income'
  accountId?: string
  currency?: AssetCurrency
  date?: string
}

export interface Loan {
  id: string
  name: string
  institution: string
  currency: AssetCurrency
  mode: 'auto' | 'manual'
  repaymentMethod: 'equal_installment' | 'equal_principal'
  startDate: string
  initialPrincipalMinor: number
  remainingPrincipalMinor: number
  annualRate: string
  totalPeriods: number
  paidPeriods: number
  nextDueDate?: string
  categoryId?: string
  archived: boolean
  needsReviewCount: number
}

export interface LoanScheduleItem {
  periodNo: number
  dueDate: string
  principalMinor: number
  interestMinor: number
  totalMinor: number
  remainingMinor: number
  paid: boolean
  repaymentId?: string
}

export interface LoanRepayment {
  id: string
  loanId: string
  date: string
  periodNo: number
  isPrepayment: boolean
  principalMinor: number
  interestMinor: number
  totalMinor: number
  accountId?: string
  categoryId?: string
  transactionId?: string
  note: string
  needsReview: boolean
}

export interface LoanAdjustment {
  id: string
  loanId: string
  effectiveDate: string
  kind: 'prepayment' | 'rate_change'
  strategy: string
  newAnnualRate: string
  newRemainingPeriods: number
  prepaymentMinor: number
  note: string
}

export interface LoanDetail {
  book: LedgerBook
  loan: Loan
  schedule: LoanScheduleItem[]
  repayments: LoanRepayment[]
  adjustments: LoanAdjustment[]
}

export interface Receivable {
  id: string
  counterparty: string
  kind: ReceivableKind
  currency: AssetCurrency
  principalMinor: number
  collectedMinor: number
  writtenOffMinor: number
  remainingMinor: number
  startDate: string
  dueDate?: string
  isOpening: boolean
  accountId?: string
  budgetCategoryId?: string
  transactionId?: string
  status: 'open' | 'partial' | 'settled' | 'overdue'
  overdueDays: number
  note: string
}

export interface ReceivableEvent {
  id: string
  receivableId: string
  kind: 'collect' | 'writeoff' | 'recover'
  date: string
  amountMinor: number
  accountId?: string
  lossCategoryId?: string
  transactionId?: string
  note: string
}

export interface ReceivableDetail {
  book: LedgerBook
  receivable: Receivable
  events: ReceivableEvent[]
}

export interface DebtAndReceivableList {
  book: LedgerBook
  asOfDate: string
  loans: Loan[]
  receivables: Receivable[]
  totalLoanRemainingMinor: number
  totalReceivableRemainingMinor: number
  openReceivableCount: number
  overdueReceivableCount: number
}

export interface InvestmentAccount {
  id: string
  name: string
  institution: string
  mode: 'simple' | 'detailed'
  currency: AssetCurrency
  openingDate: string
  openingCashMinor: number
  cashMinor: number
  holdingsValueMinor: number
  totalValueMinor: number | null
  realizedPnlMinor: number
  unrealizedPnlMinor: number
  valuationDate?: string
  liquidWithin30d: boolean
  archived: boolean
  missingQuoteCount: number
  staleQuoteCount: number
}

export interface InvestmentValuation {
  id: string
  accountId: string
  valuationDate: string
  valueMinor: number
  includedTransferIds: string[]
  note: string
}

export interface InvestmentTransfer {
  id: string
  investmentAccountId: string
  direction: 'in' | 'out'
  date: string
  amountMinor: number
  bankAccountId?: string
  transactionId?: string
  note: string
}

export interface InvestmentHolding {
  id: string
  accountId: string
  assetClass: InvestmentAssetClass
  symbol: string
  name: string
  market: string
  shareClass: string
  currency: AssetCurrency
  unit: string
  metadata?: Record<string, string>
  quantity: string
  avgCost: string
  costBasisMinor: number
  latestPrice: string
  quoteDate: string
  quoteSource: string
  quoteStaleDays: number
  quoteStatus: 'fresh' | 'pending' | 'stale' | 'missing'
  marketValueMinor: number | null
  realizedPnlMinor: number
  unrealizedPnlMinor: number | null
  dividendTotalMinor: number
}

export interface InvestmentTrade {
  id: string
  holdingId: string
  kind: 'buy' | 'sell' | 'dividend' | 'split'
  date: string
  quantity: string
  price: string
  amountMinor: number
  feeMinor: number
  note: string
}

export interface InvestmentOverview {
  book: LedgerBook
  asOfDate: string
  totalMarketCnyMinor: number
  detailedPnlCnyMinor: number
  detailedAccountCount: number
  simpleAccountCount: number
  accounts: InvestmentAccount[]
}

export interface InvestmentAccountDetail {
  book: LedgerBook
  asOfDate: string
  account: InvestmentAccount
  valuations: InvestmentValuation[]
  transfers: InvestmentTransfer[]
  holdings: InvestmentHolding[]
  trades: InvestmentTrade[]
}

export interface PhysicalAsset {
  id: string
  name: string
  category: PhysicalAssetCategory
  currency: AssetCurrency
  acquisitionMode: 'opening' | 'purchase'
  acquiredDate: string
  ownershipRatioBps: number
  valuationMode: 'manual' | 'depreciation'
  initialValueMinor: number
  residualValueMinor: number
  depreciationMonths: number
  currentValueMinor: number
  ownedValueMinor: number
  valuationDate: string
  valuationSource: string
  linkedLoanId?: string
  linkedLoanName?: string
  linkedLoanDebtMinor: number
  netEquityMinor: number
  disposalKind?: string
  disposalDate?: string
  disposalProceedsMinor?: number
  disposalFeeMinor?: number
  disposalGainLossMinor?: number
  note: string
}

export interface PhysicalValuation {
  id: string
  assetId: string
  valuationDate: string
  valueMinor: number
  residualValueMinor?: number
  remainingMonths?: number
  source: string
  note: string
}

export interface PhysicalAssetList {
  book: LedgerBook
  asOfDate: string
  activeAssets: PhysicalAsset[]
  disposedAssets: PhysicalAsset[]
  totalOwnedCnyMinor: number
}

export interface PhysicalAssetDetail {
  book: LedgerBook
  asOfDate: string
  asset: PhysicalAsset
  valuations: PhysicalValuation[]
}

export interface HealthMetric {
  key: string
  title: string
  core: boolean
  displayValue: string
  numericValue?: number
  unit: string
  status: 'healthy' | 'watch' | 'warning' | 'unavailable'
  formula: string
  dateRange: string
  explanation: string
  unavailableReason?: string
}

export interface AssetClassShare {
  key: string
  label: string
  amountMinor: number
  sharePct: number
}

export interface FinancialHealth {
  book: LedgerBook
  asOfDate: string
  windowStart: string
  windowEnd: string
  prepaymentMinor: number
  shortTermDueMinor: number
  metrics: HealthMetric[]
  assetBreakdown: AssetClassShare[]
  warnings: string[]
}

export function formatAssetMoney(minor: number, currency: AssetCurrency = 'CNY', hidden = false): string {
  if (hidden) return '••••'
  const abs = Math.abs(minor)
  const prefix = minor < 0 ? '−' : ''
  const symbol = currency === 'CNY' ? '¥' : `${currency} `
  if (currency === 'JPY') {
    return `${prefix}${symbol}${String(abs).replace(/\B(?=(\d{3})+(?!\d))/g, ',')}`
  }
  const padded = String(abs).padStart(3, '0')
  const whole = padded.slice(0, -2).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  const cents = padded.slice(-2)
  return `${prefix}${symbol}${whole}.${cents}`
}

export function formatSignedAssetMoney(minor: number, currency: AssetCurrency = 'CNY', hidden = false): string {
  if (hidden) return '••••'
  const sign = minor > 0 ? '＋' : ''
  return `${sign}${formatAssetMoney(minor, currency, false)}`
}

export function parseAssetMinor(value: string, currency: AssetCurrency = 'CNY'): number | null {
  return parseMinorAmount(value, currency)
}

export function buildLinkableTransactionQuery(input: {
  kind?: 'expense' | 'income'
  accountId?: string
  currency?: AssetCurrency
  date: string
}): LinkableTransactionQuery | null {
  const date = input.date.trim()
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) {
    return null
  }
  const query: LinkableTransactionQuery = { date }
  if (input.kind) query.kind = input.kind
  if (input.accountId) query.accountId = input.accountId
  if (input.currency) query.currency = input.currency
  return query
}

function csvEscape(v: string): string {
  if (/[",\r\n]/.test(v)) return `"${v.replace(/"/g, '""')}"`
  return v
}

export function buildAssetCsv(items: AssetItem[]): string {
  const header = ['名称', '类别', '方向', '机构', '币种', '原币余额', '估值日', '汇率', '报价日期', '折合人民币', '状态与说明']
  const rows = items.map(item => {
    const orig = item.missingValue ? '' : formatAssetMoney(item.originalMinor, item.currency, false)
    const cny = item.cnyMinor === null ? '' : formatAssetMoney(item.cnyMinor, 'CNY', false)
    const status = item.statusReason || (item.missingValue ? '待补价' : item.unconverted ? '未折算' : '正常')
    return [
      item.name,
      item.subLabel || item.category,
      item.side === 'asset' ? '资产' : '负债',
      item.institution || '未指定',
      item.currency,
      orig,
      item.valuationDate,
      item.fxRate || (item.currency === 'CNY' ? '1' : ''),
      item.fxRateDate || '',
      cny,
      status,
    ].map(csvEscape).join(',')
  })
  return `\uFEFF${header.map(csvEscape).join(',')}\r\n${rows.join('\r\n')}`
}
