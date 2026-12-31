package ledger

import "net/http"

func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("POST /api/ledger/imports/preview", requireUser(ledgerUser(h.previewImport)))
	mux.Handle("POST /api/ledger/imports/commit", requireUser(ledgerUser(h.commitImport)))
	mux.Handle("GET /api/ledger/reconciliations", requireUser(ledgerUser(h.reconciliations)))
	mux.Handle("GET /api/ledger/reconciliations/snapshot", requireUser(ledgerUser(h.reconciliationSnapshot)))
	mux.Handle("POST /api/ledger/reconciliations/preview", requireUser(ledgerUser(h.previewReconciliation)))
	mux.Handle("POST /api/ledger/reconciliations/commit", requireUser(ledgerUser(h.commitReconciliation)))
	mux.Handle("GET /api/ledger/accounts", requireUser(ledgerUser(h.accounts)))
	mux.Handle("POST /api/ledger/accounts", requireUser(ledgerUser(h.createAccount)))
	mux.Handle("PATCH /api/ledger/accounts/{id}", requireUser(ledgerUser(h.updateAccount)))
	mux.Handle("GET /api/ledger/categories", requireUser(ledgerUser(h.categories)))
	mux.Handle("POST /api/ledger/categories", requireUser(ledgerUser(h.createCategory)))
	mux.Handle("PATCH /api/ledger/categories/{id}", requireUser(ledgerUser(h.updateCategory)))
	mux.Handle("GET /api/ledger/transactions", requireUser(ledgerUser(h.transactions)))
	mux.Handle("GET /api/ledger/transactions/{id}", requireUser(ledgerUser(h.transaction)))
	mux.Handle("POST /api/ledger/transactions", requireUser(ledgerUser(h.createTransaction)))
	mux.Handle("POST /api/ledger/transactions/preview", requireUser(ledgerUser(h.previewTransaction)))
	mux.Handle("PATCH /api/ledger/transactions/{id}", requireUser(ledgerUser(h.updateTransaction)))
	mux.Handle("DELETE /api/ledger/transactions/{id}", requireUser(ledgerUser(h.deleteTransaction)))
	mux.Handle("GET /api/ledger/budget", requireUser(ledgerUser(h.budget)))
	mux.Handle("POST /api/ledger/budget/movements", requireUser(ledgerUser(h.createBudgetMovement)))
	mux.Handle("GET /api/ledger/budget/categories/{id}/activity", requireUser(ledgerUser(h.budgetActivity)))
	mux.Handle("GET /api/ledger/budget/plans", requireUser(ledgerUser(h.budgetPlan)))
	mux.Handle("GET /api/ledger/budget/plans/year", requireUser(ledgerUser(h.budgetYearPlan)))
	mux.Handle("PUT /api/ledger/budget/plans", requireUser(ledgerUser(h.upsertBudgetPlans)))
	mux.Handle("POST /api/ledger/budget/plans/copy", requireUser(ledgerUser(h.copyBudgetPlans)))
	mux.Handle("POST /api/ledger/budget/plans/apply", requireUser(ledgerUser(h.applyBudgetPlan)))
	mux.Handle("GET /api/ledger/budget/review", requireUser(ledgerUser(h.budgetReview)))
	mux.Handle("GET /api/ledger/reports", requireUser(ledgerUser(h.reports)))

	// Personal Assets Management (P0 - P2)
	mux.Handle("GET /api/ledger/assets/overview", requireUser(ledgerUser(h.assetOverview)))
	mux.Handle("GET /api/ledger/assets/trend", requireUser(ledgerUser(h.assetTrend)))
	mux.Handle("GET /api/ledger/assets/net-worth-change", requireUser(ledgerUser(h.netWorthChange)))
	mux.Handle("GET /api/ledger/assets/health", requireUser(ledgerUser(h.financialHealth)))
	mux.Handle("GET /api/ledger/assets/linkable-transactions", requireUser(ledgerUser(h.linkableTransactions)))

	// P1 FX Rates
	mux.Handle("GET /api/ledger/assets/fx", requireUser(ledgerUser(h.fxRates)))
	mux.Handle("POST /api/ledger/assets/fx/refresh", requireUser(ledgerUser(h.refreshFXRates)))
	mux.Handle("PUT /api/ledger/assets/fx/override", requireUser(ledgerUser(h.setFXRateOverride)))

	// P1 Loans & Receivables
	mux.Handle("GET /api/ledger/assets/debts", requireUser(ledgerUser(h.debtsAndReceivables)))
	mux.Handle("POST /api/ledger/assets/loans", requireUser(ledgerUser(h.createLoan)))
	mux.Handle("GET /api/ledger/assets/loans/{id}", requireUser(ledgerUser(h.loanDetail)))
	mux.Handle("POST /api/ledger/assets/loans/{id}/repayments", requireUser(ledgerUser(h.recordLoanRepayment)))
	mux.Handle("DELETE /api/ledger/assets/loans/{id}/repayments/{repaymentId}", requireUser(ledgerUser(h.deleteLoanRepayment)))
	mux.Handle("POST /api/ledger/assets/loans/{id}/adjustments", requireUser(ledgerUser(h.adjustLoan)))
	mux.Handle("POST /api/ledger/assets/receivables", requireUser(ledgerUser(h.createReceivable)))
	mux.Handle("GET /api/ledger/assets/receivables/{id}", requireUser(ledgerUser(h.receivableDetail)))
	mux.Handle("POST /api/ledger/assets/receivables/{id}/events", requireUser(ledgerUser(h.recordReceivableEvent)))

	// P2 Investments
	mux.Handle("GET /api/ledger/assets/investments", requireUser(ledgerUser(h.investments)))
	mux.Handle("POST /api/ledger/assets/investments", requireUser(ledgerUser(h.createInvestmentAccount)))
	mux.Handle("GET /api/ledger/assets/investments/{id}", requireUser(ledgerUser(h.investmentAccountDetail)))
	mux.Handle("POST /api/ledger/assets/investments/{id}/valuations", requireUser(ledgerUser(h.addInvestmentValuation)))
	mux.Handle("POST /api/ledger/assets/investments/{id}/transfers", requireUser(ledgerUser(h.addInvestmentTransfer)))
	mux.Handle("POST /api/ledger/assets/investments/{id}/holdings", requireUser(ledgerUser(h.addInvestmentHolding)))
	mux.Handle("POST /api/ledger/assets/holdings/{holdingId}/trades", requireUser(ledgerUser(h.addInvestmentTrade)))
	mux.Handle("PUT /api/ledger/assets/holdings/{holdingId}/quote", requireUser(ledgerUser(h.setInvestmentQuote)))
	mux.Handle("POST /api/ledger/assets/investments/refresh-quotes", requireUser(ledgerUser(h.refreshInvestmentQuotes)))

	// P2 Physical Assets
	mux.Handle("GET /api/ledger/assets/physical", requireUser(ledgerUser(h.physicalAssets)))
	mux.Handle("POST /api/ledger/assets/physical", requireUser(ledgerUser(h.createPhysicalAsset)))
	mux.Handle("GET /api/ledger/assets/physical/{id}", requireUser(ledgerUser(h.physicalAssetDetail)))
	mux.Handle("POST /api/ledger/assets/physical/{id}/valuations", requireUser(ledgerUser(h.addPhysicalValuation)))
	mux.Handle("POST /api/ledger/assets/physical/{id}/dispose", requireUser(ledgerUser(h.disposePhysicalAsset)))
	mux.Handle("POST /api/ledger/assets/physical/{id}/undo-dispose", requireUser(ledgerUser(h.undoPhysicalDisposal)))
}
