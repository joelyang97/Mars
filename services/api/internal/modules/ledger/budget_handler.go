package ledger

import (
	"net/http"
	"strconv"

	"github.com/joelabx/mars/services/api/internal/httpx"
)

func (h *Handler) budget(w http.ResponseWriter, r *http.Request, userID string) {
	result, err := h.service.Budget(r.Context(), userID, r.URL.Query().Get("month"))
	respond(w, r, http.StatusOK, result, err)
}

func (h *Handler) createBudgetMovement(w http.ResponseWriter, r *http.Request, userID string) {
	var body struct {
		OperationID string `json:"operationId"`
		BudgetMovementInput
	}
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	result, err := h.service.CreateBudgetMovement(r.Context(), userID, body.OperationID, body.BudgetMovementInput)
	respond(w, r, http.StatusCreated, struct {
		Movement BudgetMovement `json:"movement"`
	}{result}, err)
}

func (h *Handler) budgetActivity(w http.ResponseWriter, r *http.Request, userID string) {
	q := r.URL.Query()
	f := TransactionFilter{Month: q.Get("month"), Cursor: q.Get("cursor")}
	if raw := q.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			httpx.WriteError(w, r, validation("每页条数须介于 1 和 100"))
			return
		}
		f.Limit = limit
	}
	result, err := h.service.BudgetActivity(r.Context(), userID, r.PathValue("id"), f)
	respond(w, r, http.StatusOK, result, err)
}
