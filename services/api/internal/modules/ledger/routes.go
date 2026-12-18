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
	mux.Handle("GET /api/ledger/reports", requireUser(ledgerUser(h.reports)))
}
