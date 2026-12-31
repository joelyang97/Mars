import type {
  AssetCurrency,
  AssetOverview,
  AssetTrend,
  DebtAndReceivableList,
  FinancialHealth,
  FXRateList,
  FXRefreshResult,
  InvestmentAccount,
  InvestmentAccountDetail,
  InvestmentAssetClass,
  InvestmentOverview,
  LinkableTransaction,
  LinkableTransactionQuery,
  Loan,
  LoanDetail,
  NetWorthChange,
  PhysicalAsset,
  PhysicalAssetCategory,
  PhysicalAssetDetail,
  PhysicalAssetList,
  Receivable,
  ReceivableDetail,
  ReceivableKind,
} from '~/utils/ledger-assets'
import { buildLinkableTransactionQuery } from '~/utils/ledger-assets'

export interface LinkableTransactionsLoaderOptions {
  kind?: 'expense' | 'income'
  getSelectedId: () => string
  clearSelection: () => void
}

export function useLinkableTransactionsLoader(options: LinkableTransactionsLoaderOptions) {
  const api = useLedgerAssets()
  const transactions = ref<LinkableTransaction[]>([])
  let seq = 0

  function clear(): void {
    seq++
    transactions.value = []
    options.clearSelection()
  }

  async function load(currency: AssetCurrency, date: string): Promise<void> {
    const currentSeq = ++seq
    const query = buildLinkableTransactionQuery({ kind: options.kind, currency, date })
    if (!query) {
      transactions.value = []
      options.clearSelection()
      return
    }
    try {
      const res = await api.linkableTransactions(query)
      if (currentSeq !== seq) return
      transactions.value = res.transactions
      const selectedId = options.getSelectedId()
      if (selectedId && !res.transactions.some(t => t.id === selectedId)) {
        options.clearSelection()
      }
    } catch {
      if (currentSeq !== seq) return
      transactions.value = []
      options.clearSelection()
    }
  }

  return { transactions, load, clear }
}

export function useAssetPrivacy() {
  const hidden = useState<boolean>('mars:assets:hideAmounts', () => false)
  const toggle = () => {
    hidden.value = !hidden.value
  }
  return { hidden, toggle }
}

export function useLedgerAssets() {
  const fetch = useAuthorizedFetch()
  const base = '/api/ledger/assets'

  return {
    overview: (date?: string, signal?: AbortSignal) =>
      fetch<AssetOverview>(`${base}/overview`, { query: date ? { date } : undefined, signal }),
    trend: (granularity: 'day' | 'month' | 'year', date?: string, signal?: AbortSignal) =>
      fetch<AssetTrend>(`${base}/trend`, { query: { granularity, ...(date ? { date } : {}) }, signal }),
    netWorthChange: (startDate?: string, endDate?: string, signal?: AbortSignal) =>
      fetch<NetWorthChange>(`${base}/net-worth-change`, { query: { startDate, endDate }, signal }),
    health: (date?: string, signal?: AbortSignal) =>
      fetch<FinancialHealth>(`${base}/health`, { query: date ? { date } : undefined, signal }),
    linkableTransactions: (query?: LinkableTransactionQuery, signal?: AbortSignal) =>
      fetch<{ transactions: LinkableTransaction[] }>(`${base}/linkable-transactions`, { query, signal }),

    // FX
    fxRates: (date?: string, signal?: AbortSignal) =>
      fetch<FXRateList>(`${base}/fx`, { query: date ? { date } : undefined, signal }),
    refreshFX: () =>
      fetch<FXRefreshResult>(`${base}/fx/refresh`, { method: 'POST' }),
    setFXOverride: (body: { currency: AssetCurrency; rateDate: string; rate: string }) =>
      fetch<FXRateList>(`${base}/fx/override`, { method: 'PUT', body }),

    // Loans & Receivables
    debts: (date?: string, signal?: AbortSignal) =>
      fetch<DebtAndReceivableList>(`${base}/debts`, { query: date ? { date } : undefined, signal }),
    createLoan: (body: {
      name: string
      institution: string
      currency: AssetCurrency
      mode: 'auto' | 'manual'
      repaymentMethod: 'equal_installment' | 'equal_principal'
      startDate: string
      initialPrincipalMinor: number
      annualRate: string
      totalPeriods: number
      nextDueDate?: string | null
      categoryId?: string | null
    }) => fetch<{ loan: Loan }>(`${base}/loans`, { method: 'POST', body }),
    loanDetail: (id: string, signal?: AbortSignal) =>
      fetch<LoanDetail>(`${base}/loans/${encodeURIComponent(id)}`, { signal }),
    recordLoanRepayment: (id: string, body: {
      date: string
      periodNo: number
      isPrepayment: boolean
      principalMinor: number
      interestMinor: number
      accountId: string
      categoryId: string
      transactionId?: string
      transactionVersion?: number
      note: string
    }) => fetch<LoanDetail>(`${base}/loans/${encodeURIComponent(id)}/repayments`, { method: 'POST', body }),
    deleteLoanRepayment: (id: string, repaymentId: string) =>
      fetch<LoanDetail>(`${base}/loans/${encodeURIComponent(id)}/repayments/${encodeURIComponent(repaymentId)}`, { method: 'DELETE' }),
    adjustLoan: (id: string, body: {
      effectiveDate: string
      kind: 'prepayment' | 'rate_change'
      strategy: '' | 'reduce_payment' | 'shorten_term'
      newAnnualRate: string
      newRemainingPeriods: number
      prepaymentMinor: number
      accountId?: string
      categoryId?: string
      note: string
    }) => fetch<LoanDetail>(`${base}/loans/${encodeURIComponent(id)}/adjustments`, { method: 'POST', body }),

    createReceivable: (body: {
      counterparty: string
      kind: ReceivableKind
      currency: AssetCurrency
      principalMinor: number
      startDate: string
      dueDate?: string | null
      isOpening: boolean
      accountId?: string
      budgetCategoryId?: string
      transactionId?: string
      transactionVersion?: number
      note: string
    }) => fetch<{ receivable: Receivable }>(`${base}/receivables`, { method: 'POST', body }),
    receivableDetail: (id: string, signal?: AbortSignal) =>
      fetch<ReceivableDetail>(`${base}/receivables/${encodeURIComponent(id)}`, { signal }),
    recordReceivableEvent: (id: string, body: {
      kind: 'collect' | 'writeoff' | 'recover'
      date: string
      amountMinor: number
      accountId?: string
      lossCategoryId?: string
      transactionId?: string
      transactionVersion?: number
      note: string
    }) => fetch<ReceivableDetail>(`${base}/receivables/${encodeURIComponent(id)}/events`, { method: 'POST', body }),

    // Investments
    investments: (date?: string, signal?: AbortSignal) =>
      fetch<InvestmentOverview>(`${base}/investments`, { query: date ? { date } : undefined, signal }),
    createInvestmentAccount: (body: {
      name: string
      institution: string
      mode: 'simple' | 'detailed'
      currency: AssetCurrency
      openingDate: string
      openingCashMinor: number
      liquidWithin30d: boolean
    }) => fetch<{ account: InvestmentAccount }>(`${base}/investments`, { method: 'POST', body }),
    investmentDetail: (id: string, date?: string, signal?: AbortSignal) =>
      fetch<InvestmentAccountDetail>(`${base}/investments/${encodeURIComponent(id)}`, { query: date ? { date } : undefined, signal }),
    addInvestmentValuation: (id: string, body: {
      valuationDate: string
      valueMinor: number
      includedTransferIds: string[]
      note: string
    }) => fetch<InvestmentAccountDetail>(`${base}/investments/${encodeURIComponent(id)}/valuations`, { method: 'POST', body }),
    addInvestmentTransfer: (id: string, body: {
      direction: 'in' | 'out'
      date: string
      amountMinor: number
      bankAccountId: string
      transactionId?: string
      transactionVersion?: number
      note: string
    }) => fetch<InvestmentAccountDetail>(`${base}/investments/${encodeURIComponent(id)}/transfers`, { method: 'POST', body }),
    addInvestmentHolding: (id: string, body: {
      assetClass: InvestmentAssetClass
      symbol: string
      name: string
      market: string
      shareClass: string
      currency: AssetCurrency
      unit: string
      metadata?: Record<string, string>
    }) => fetch<InvestmentAccountDetail>(`${base}/investments/${encodeURIComponent(id)}/holdings`, { method: 'POST', body }),
    addInvestmentTrade: (holdingId: string, body: {
      kind: 'buy' | 'sell' | 'dividend' | 'split'
      date: string
      quantity: string
      price: string
      amountMinor: number
      feeMinor: number
      note: string
    }) => fetch<InvestmentAccountDetail>(`${base}/holdings/${encodeURIComponent(holdingId)}/trades`, { method: 'POST', body }),
    setInvestmentQuote: (holdingId: string, body: { quoteDate: string; price: string }) =>
      fetch<InvestmentAccountDetail>(`${base}/holdings/${encodeURIComponent(holdingId)}/quote`, { method: 'PUT', body }),
    refreshInvestmentQuotes: () =>
      fetch<{ refreshedCount: number; pendingManual: number; message: string }>(`${base}/investments/refresh-quotes`, { method: 'POST' }),

    // Physical Assets
    physicalAssets: (date?: string, signal?: AbortSignal) =>
      fetch<PhysicalAssetList>(`${base}/physical`, { query: date ? { date } : undefined, signal }),
    createPhysicalAsset: (body: {
      name: string
      category: PhysicalAssetCategory
      currency: AssetCurrency
      acquisitionMode: 'opening' | 'purchase'
      acquiredDate: string
      ownershipRatioBps: number
      valuationMode: 'manual' | 'depreciation'
      initialValueMinor: number
      downPaymentMinor?: number
      residualValueMinor: number
      depreciationMonths: number
      linkedLoanId?: string | null
      purchaseAccountId?: string
      purchaseTxId?: string
      purchaseTxVersion?: number
      note: string
    }) => fetch<{ asset: PhysicalAsset }>(`${base}/physical`, { method: 'POST', body }),
    physicalDetail: (id: string, date?: string, signal?: AbortSignal) =>
      fetch<PhysicalAssetDetail>(`${base}/physical/${encodeURIComponent(id)}`, { query: date ? { date } : undefined, signal }),
    addPhysicalValuation: (id: string, body: {
      valuationDate: string
      valueMinor: number
      residualValueMinor?: number | null
      remainingMonths?: number | null
      note: string
    }) => fetch<PhysicalAssetDetail>(`${base}/physical/${encodeURIComponent(id)}/valuations`, { method: 'POST', body }),
    disposePhysicalAsset: (id: string, body: {
      kind: 'sold' | 'scrapped' | 'gifted' | 'lost'
      date: string
      proceedsMinor: number
      feeMinor: number
      accountId?: string
      transactionId?: string
      transactionVersion?: number
      note: string
    }) => fetch<PhysicalAssetDetail>(`${base}/physical/${encodeURIComponent(id)}/dispose`, { method: 'POST', body }),
    undoPhysicalDisposal: (id: string) =>
      fetch<PhysicalAssetDetail>(`${base}/physical/${encodeURIComponent(id)}/undo-dispose`, { method: 'POST' }),
  }
}
