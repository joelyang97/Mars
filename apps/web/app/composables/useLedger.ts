import type {
  LedgerAccount,
  LedgerAccountCreateInput,
  LedgerAccountInput,
  LedgerAccountList,
  LedgerBook,
  LedgerBudget,
  LedgerBudgetActivity,
  LedgerCategory,
  LedgerCategoryKind,
  LedgerCurrency,
  LedgerExpenseInput,
  LedgerExpensePreview,
  LedgerFilters,
  LedgerMovementInput,
  LedgerReport,
  LedgerTransaction,
  LedgerTransactionInput,
  LedgerTransactionList,
  LedgerTransferInput,
  LedgerTransferPreview,
} from '~/utils/ledger'
import type {
  LedgerBudgetPlan,
  LedgerBudgetPlanApplyInput,
  LedgerBudgetPlanApplyResult,
  LedgerBudgetPlanCopyInput,
  LedgerBudgetPlanCopyResult,
  LedgerBudgetPlanItemInput,
  LedgerBudgetPlanUpsertResult,
  LedgerBudgetReview,
  LedgerBudgetReviewBaseline,
  LedgerBudgetReviewScope,
  LedgerBudgetYearPlan,
} from '~/utils/ledger-budget'
import type { LedgerImportBatch, LedgerImportPreview, LedgerImportResult } from '~/utils/ledger-import'
import type {
  LedgerReconcileBatch,
  LedgerReconcilePreview,
  LedgerReconcileResult,
  LedgerReconciliationList,
  LedgerReconciliationSnapshot,
} from '~/utils/ledger-reconcile'

export function useLedger() {
  const fetch = useAuthorizedFetch()
  const base = '/api/ledger'

  return {
    accounts: (signal?: AbortSignal) => fetch<LedgerAccountList>(`${base}/accounts`, { query: { includeArchived: true }, signal }),
    categories: (signal?: AbortSignal) =>
      fetch<{ book: LedgerBook; categories: LedgerCategory[] }>(`${base}/categories`, { query: { includeArchived: true }, signal }),
    transactions: (query: LedgerFilters & { cursor?: string }, signal?: AbortSignal) =>
      fetch<LedgerTransactionList>(`${base}/transactions`, { query, signal }),
    transaction: (id: string) =>
      fetch<{ transaction: LedgerTransaction; refunds: LedgerTransaction[] }>(`${base}/transactions/${encodeURIComponent(id)}`),
    createAccount: (body: LedgerAccountCreateInput) =>
      fetch<{ account: LedgerAccount }>(`${base}/accounts`, { method: 'POST', body }),
    updateAccount: (id: string, body: Omit<LedgerAccountInput, 'preset'>) =>
      fetch<{ account: LedgerAccount }>(`${base}/accounts/${encodeURIComponent(id)}`, { method: 'PATCH', body }),
    setAccountArchived: (id: string, archived: boolean) =>
      fetch<{ account: LedgerAccount }>(`${base}/accounts/${encodeURIComponent(id)}`, { method: 'PATCH', body: { archived } }),
    createCategory: (name: string, kind: LedgerCategoryKind) =>
      fetch<{ category: LedgerCategory }>(`${base}/categories`, { method: 'POST', body: { name, kind } }),
    renameCategory: (id: string, name: string) =>
      fetch<{ category: LedgerCategory }>(`${base}/categories/${encodeURIComponent(id)}`, { method: 'PATCH', body: { name } }),
    setCategoryArchived: (id: string, archived: boolean) =>
      fetch<{ category: LedgerCategory }>(`${base}/categories/${encodeURIComponent(id)}`, { method: 'PATCH', body: { archived } }),
    createTransaction: (input: LedgerTransactionInput, operationId: string) =>
      fetch<{ transaction: LedgerTransaction }>(`${base}/transactions`, { method: 'POST', body: { ...input, operationId } }),
    previewTransaction: (body: LedgerExpenseInput | (LedgerTransferInput & { replacingId?: string }), signal: AbortSignal) =>
      fetch<LedgerTransferPreview | LedgerExpensePreview>(`${base}/transactions/preview`, { method: 'POST', body, signal }),
    budget: (month?: string, signal?: AbortSignal) =>
      fetch<LedgerBudget>(`${base}/budget`, { query: { month }, signal }),
    budgetPlan: (month?: string, signal?: AbortSignal) =>
      fetch<LedgerBudgetPlan>(`${base}/budget/plans`, { query: { month }, signal }),
    budgetYearPlan: (year?: number, signal?: AbortSignal) =>
      fetch<LedgerBudgetYearPlan>(`${base}/budget/plans/year`, { query: { year }, signal }),
    upsertBudgetPlans: (items: LedgerBudgetPlanItemInput[]) =>
      fetch<LedgerBudgetPlanUpsertResult>(`${base}/budget/plans`, { method: 'PUT', body: { items } }),
    copyBudgetPlans: (body: LedgerBudgetPlanCopyInput) =>
      fetch<LedgerBudgetPlanCopyResult>(`${base}/budget/plans/copy`, { method: 'POST', body }),
    applyBudgetPlan: (body: LedgerBudgetPlanApplyInput) =>
      fetch<LedgerBudgetPlanApplyResult>(`${base}/budget/plans/apply`, { method: 'POST', body }),
    budgetReview: (
      query: { scope?: LedgerBudgetReviewScope; month?: string; year?: number; baseline?: LedgerBudgetReviewBaseline },
      signal?: AbortSignal,
    ) => fetch<LedgerBudgetReview>(`${base}/budget/review`, { query, signal }),
    reports: (month: string | undefined, currency: LedgerCurrency, signal?: AbortSignal) =>
      fetch<LedgerReport>(`${base}/reports`, { query: { month, currency }, signal }),
    previewImport: (batch: LedgerImportBatch, signal?: AbortSignal) =>
      fetch<LedgerImportPreview>(`${base}/imports/preview`, { method: 'POST', body: batch, signal }),
    commitImport: (body: { batch: LedgerImportBatch; token: string; operationId: string }) =>
      fetch<LedgerImportResult>(`${base}/imports/commit`, { method: 'POST', body }),
    reconciliations: (query?: { accountId?: string; limit?: number }, signal?: AbortSignal) =>
      fetch<LedgerReconciliationList>(`${base}/reconciliations`, { query, signal }),
    reconciliationSnapshot: (query: { accountId: string; startDate: string; endDate: string }, signal?: AbortSignal) =>
      fetch<LedgerReconciliationSnapshot>(`${base}/reconciliations/snapshot`, { query, signal }),
    previewReconciliation: (batch: LedgerReconcileBatch, signal?: AbortSignal) =>
      fetch<LedgerReconcilePreview>(`${base}/reconciliations/preview`, { method: 'POST', body: batch, signal }),
    commitReconciliation: (body: { batch: LedgerReconcileBatch; token: string; operationId: string }) =>
      fetch<LedgerReconcileResult>(`${base}/reconciliations/commit`, { method: 'POST', body }),
    budgetActivity: (categoryId: string, month: string, cursor?: string, signal?: AbortSignal) =>
      fetch<LedgerBudgetActivity>(`${base}/budget/categories/${encodeURIComponent(categoryId)}/activity`, { query: { month, cursor }, signal }),
    createBudgetMovement: (body: LedgerMovementInput, operationId: string) =>
      fetch<{ movement: LedgerMovementInput & { id: string; createdAt: string } }>(`${base}/budget/movements`, {
        method: 'POST', body: { ...body, operationId },
      }),
    updateTransaction: (id: string, input: LedgerTransactionInput, expectedVersion: number) =>
      fetch<{ transaction: LedgerTransaction }>(`${base}/transactions/${encodeURIComponent(id)}`, {
        method: 'PATCH',
        body: { ...input, expectedVersion },
      }),
    deleteTransaction: (id: string, expectedVersion: number) =>
      fetch<void>(`${base}/transactions/${encodeURIComponent(id)}`, { method: 'DELETE', body: { expectedVersion } }),
  }
}
