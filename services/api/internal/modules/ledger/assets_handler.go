package ledger

import (
	"net/http"

	"github.com/joelabx/mars/services/api/internal/httpx"
)

// --- Overview, Trend, Net Worth Change, Financial Health ---

func (h *Handler) assetOverview(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.AssetOverview(r.Context(), userID, r.URL.Query().Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) assetTrend(w http.ResponseWriter, r *http.Request, userID string) {
	q := r.URL.Query()
	res, err := h.service.AssetTrend(r.Context(), userID, q.Get("granularity"), q.Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) netWorthChange(w http.ResponseWriter, r *http.Request, userID string) {
	q := r.URL.Query()
	res, err := h.service.NetWorthChange(r.Context(), userID, q.Get("startDate"), q.Get("endDate"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) financialHealth(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.FinancialHealth(r.Context(), userID, r.URL.Query().Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) linkableTransactions(w http.ResponseWriter, r *http.Request, userID string) {
	q := r.URL.Query()
	list, err := h.service.ListLinkableTransactions(r.Context(), userID, LinkableTransactionFilter{
		Kind:      q.Get("kind"),
		AccountID: q.Get("accountId"),
		Currency:  q.Get("currency"),
		Date:      q.Get("date"),
	})
	respond(w, r, http.StatusOK, map[string]any{"transactions": list}, err)
}

// --- FX Rates ---

func (h *Handler) fxRates(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.FXRates(r.Context(), userID, r.URL.Query().Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) refreshFXRates(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.RefreshFXRates(r.Context(), userID)
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) setFXRateOverride(w http.ResponseWriter, r *http.Request, userID string) {
	var in FXRateOverrideInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.SetFXRateOverride(r.Context(), userID, in)
	respond(w, r, http.StatusOK, res, err)
}

// --- Loans & Receivables ---

func (h *Handler) debtsAndReceivables(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.DebtsAndReceivables(r.Context(), userID, r.URL.Query().Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) createLoan(w http.ResponseWriter, r *http.Request, userID string) {
	var in LoanInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	loan, err := h.service.CreateLoan(r.Context(), userID, in)
	respond(w, r, http.StatusCreated, map[string]any{"loan": loan}, err)
}

func (h *Handler) loanDetail(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.LoanDetail(r.Context(), userID, r.PathValue("id"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) recordLoanRepayment(w http.ResponseWriter, r *http.Request, userID string) {
	var in LoanRepaymentInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.RecordLoanRepayment(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusCreated, res, err)
}

func (h *Handler) deleteLoanRepayment(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.DeleteLoanRepayment(r.Context(), userID, r.PathValue("id"), r.PathValue("repaymentId"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) adjustLoan(w http.ResponseWriter, r *http.Request, userID string) {
	var in LoanAdjustmentInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.AdjustLoan(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusCreated, res, err)
}

func (h *Handler) createReceivable(w http.ResponseWriter, r *http.Request, userID string) {
	var in ReceivableInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rec, err := h.service.CreateReceivable(r.Context(), userID, in)
	respond(w, r, http.StatusCreated, map[string]any{"receivable": rec}, err)
}

func (h *Handler) receivableDetail(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.ReceivableDetail(r.Context(), userID, r.PathValue("id"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) recordReceivableEvent(w http.ResponseWriter, r *http.Request, userID string) {
	var in ReceivableEventInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.RecordReceivableEvent(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusCreated, res, err)
}

// --- Investments ---

func (h *Handler) investments(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.Investments(r.Context(), userID, r.URL.Query().Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) createInvestmentAccount(w http.ResponseWriter, r *http.Request, userID string) {
	var in InvestmentAccountInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	acc, err := h.service.CreateInvestmentAccount(r.Context(), userID, in)
	respond(w, r, http.StatusCreated, map[string]any{"account": acc}, err)
}

func (h *Handler) investmentAccountDetail(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.InvestmentAccountDetail(r.Context(), userID, r.PathValue("id"), r.URL.Query().Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) addInvestmentValuation(w http.ResponseWriter, r *http.Request, userID string) {
	var in InvestmentValuationInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.AddInvestmentValuation(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusCreated, res, err)
}

func (h *Handler) addInvestmentTransfer(w http.ResponseWriter, r *http.Request, userID string) {
	var in InvestmentTransferInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.AddInvestmentTransfer(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusCreated, res, err)
}

func (h *Handler) addInvestmentHolding(w http.ResponseWriter, r *http.Request, userID string) {
	var in InvestmentHoldingInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.AddInvestmentHolding(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusCreated, res, err)
}

func (h *Handler) addInvestmentTrade(w http.ResponseWriter, r *http.Request, userID string) {
	var in InvestmentTradeInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.AddInvestmentTrade(r.Context(), userID, r.PathValue("holdingId"), in)
	respond(w, r, http.StatusCreated, res, err)
}

func (h *Handler) setInvestmentQuote(w http.ResponseWriter, r *http.Request, userID string) {
	var in InvestmentQuoteInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.SetInvestmentQuote(r.Context(), userID, r.PathValue("holdingId"), in)
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) refreshInvestmentQuotes(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.RefreshInvestmentQuotes(r.Context(), userID)
	respond(w, r, http.StatusOK, res, err)
}

// --- Physical Assets ---

func (h *Handler) physicalAssets(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.PhysicalAssets(r.Context(), userID, r.URL.Query().Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) createPhysicalAsset(w http.ResponseWriter, r *http.Request, userID string) {
	var in PhysicalAssetInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pa, err := h.service.CreatePhysicalAsset(r.Context(), userID, in)
	respond(w, r, http.StatusCreated, map[string]any{"asset": pa}, err)
}

func (h *Handler) physicalAssetDetail(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.PhysicalAssetDetail(r.Context(), userID, r.PathValue("id"), r.URL.Query().Get("date"))
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) addPhysicalValuation(w http.ResponseWriter, r *http.Request, userID string) {
	var in PhysicalValuationInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.AddPhysicalValuation(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusCreated, res, err)
}

func (h *Handler) disposePhysicalAsset(w http.ResponseWriter, r *http.Request, userID string) {
	var in PhysicalDisposalInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.service.DisposePhysicalAsset(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusOK, res, err)
}

func (h *Handler) undoPhysicalDisposal(w http.ResponseWriter, r *http.Request, userID string) {
	res, err := h.service.UndoPhysicalDisposal(r.Context(), userID, r.PathValue("id"))
	respond(w, r, http.StatusOK, res, err)
}
