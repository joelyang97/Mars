package ledger

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func ledgerUser(handle func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := authn.PrincipalFrom(r.Context())
		if !ok {
			httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
			return
		}
		handle(w, r, user.UserID)
	})
}

func respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, body)
}

type accountEnvelope struct {
	Account Account `json:"account"`
}

type categoryEnvelope struct {
	Category Category `json:"category"`
}

type transactionEnvelope struct {
	Transaction Transaction `json:"transaction"`
}

type transactionBody struct {
	Kind              string          `json:"kind"`
	Date              string          `json:"date"`
	AmountMinor       int64           `json:"amountMinor"`
	Note              string          `json:"note"`
	AccountID         json.RawMessage `json:"accountId"`
	CategoryID        json.RawMessage `json:"categoryId"`
	FromAccountID     json.RawMessage `json:"fromAccountId"`
	ToAccountID       json.RawMessage `json:"toAccountId"`
	OriginalExpenseID json.RawMessage `json:"originalExpenseId"`
	ExchangeRate      json.RawMessage `json:"exchangeRate"`
}

func (b transactionBody) input() (TransactionInput, error) {
	in := TransactionInput{Kind: b.Kind, Date: b.Date, AmountMinor: b.AmountMinor, Note: b.Note}
	if b.ExchangeRate != nil && (json.Unmarshal(b.ExchangeRate, &in.ExchangeRate) != nil || in.ExchangeRate == "") {
		return in, validation("汇率须为非空的十进制字符串")
	}
	for _, field := range []struct {
		raw   json.RawMessage
		value *string
	}{
		{b.AccountID, &in.AccountID},
		{b.CategoryID, &in.CategoryID},
		{b.FromAccountID, &in.FromAccountID},
		{b.ToAccountID, &in.ToAccountID},
		{b.OriginalExpenseID, &in.OriginalExpenseID},
	} {
		if field.raw != nil && (json.Unmarshal(field.raw, field.value) != nil || *field.value == "") {
			return in, validation("记录标识须为非空字符串")
		}
	}
	return in, nil
}

func includeArchived(query url.Values) (bool, error) {
	switch query.Get("includeArchived") {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	default:
		return false, validation("includeArchived 须为 true 或 false")
	}
}

func (h *Handler) accounts(w http.ResponseWriter, r *http.Request, userID string) {
	archived, err := includeArchived(r.URL.Query())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := h.service.Accounts(r.Context(), userID, archived)
	respond(w, r, http.StatusOK, list, err)
}

func (h *Handler) createAccount(w http.ResponseWriter, r *http.Request, userID string) {
	var in AccountInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, err := h.service.CreateAccount(r.Context(), userID, in)
	respond(w, r, http.StatusCreated, accountEnvelope{a}, err)
}

func (h *Handler) updateAccount(w http.ResponseWriter, r *http.Request, userID string) {
	var in AccountPatch
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, err := h.service.UpdateAccount(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusOK, accountEnvelope{a}, err)
}

func (h *Handler) categories(w http.ResponseWriter, r *http.Request, userID string) {
	query := r.URL.Query()
	archived, err := includeArchived(query)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := h.service.Categories(r.Context(), userID, query.Get("kind"), archived)
	respond(w, r, http.StatusOK, list, err)
}

func (h *Handler) createCategory(w http.ResponseWriter, r *http.Request, userID string) {
	var in struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.service.CreateCategory(r.Context(), userID, in.Name, in.Kind)
	respond(w, r, http.StatusCreated, categoryEnvelope{c}, err)
}

func (h *Handler) updateCategory(w http.ResponseWriter, r *http.Request, userID string) {
	var in CategoryPatch
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.service.UpdateCategory(r.Context(), userID, r.PathValue("id"), in)
	respond(w, r, http.StatusOK, categoryEnvelope{c}, err)
}

func (h *Handler) transactions(w http.ResponseWriter, r *http.Request, userID string) {
	q := r.URL.Query()
	f := TransactionFilter{Month: q.Get("month"), AccountID: q.Get("accountId"), CategoryID: q.Get("categoryId"),
		Kind: q.Get("kind"), Currency: q.Get("currency"), Cursor: q.Get("cursor")}
	if q.Has("limit") {
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			httpx.WriteError(w, r, validation("每页条数须介于 1 和 100"))
			return
		}
		f.Limit = limit
	}
	list, err := h.service.Transactions(r.Context(), userID, f)
	respond(w, r, http.StatusOK, list, err)
}

func (h *Handler) transaction(w http.ResponseWriter, r *http.Request, userID string) {
	detail, err := h.service.Transaction(r.Context(), userID, r.PathValue("id"))
	respond(w, r, http.StatusOK, detail, err)
}

func (h *Handler) reports(w http.ResponseWriter, r *http.Request, userID string) {
	q := r.URL.Query()
	result, err := h.service.Reports(r.Context(), userID, q.Get("month"), q.Get("currency"))
	respond(w, r, http.StatusOK, result, err)
}

func (h *Handler) createTransaction(w http.ResponseWriter, r *http.Request, userID string) {
	var in struct {
		OperationID string `json:"operationId"`
		transactionBody
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	input, err := in.input()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := h.service.CreateTransaction(r.Context(), userID, in.OperationID, input)
	respond(w, r, http.StatusCreated, transactionEnvelope{t}, err)
}

func (h *Handler) updateTransaction(w http.ResponseWriter, r *http.Request, userID string) {
	var in struct {
		ExpectedVersion int64 `json:"expectedVersion"`
		transactionBody
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	input, err := in.input()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := h.service.UpdateTransaction(r.Context(), userID, r.PathValue("id"), in.ExpectedVersion, input)
	respond(w, r, http.StatusOK, transactionEnvelope{t}, err)
}

func (h *Handler) previewTransaction(w http.ResponseWriter, r *http.Request, userID string) {
	var body struct {
		transactionBody
		ReplacingID string `json:"replacingId"`
	}
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	input, err := body.input()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if input.Kind == "expense" {
		if body.ReplacingID != "" {
			httpx.WriteError(w, r, validation("支出预览只适用于新流水"))
			return
		}
		preview, err := h.service.PreviewExpense(r.Context(), userID, input)
		respond(w, r, http.StatusOK, preview, err)
		return
	}
	preview, err := h.service.PreviewTransfer(r.Context(), userID, input, body.ReplacingID)
	respond(w, r, http.StatusOK, preview, err)
}

func (h *Handler) deleteTransaction(w http.ResponseWriter, r *http.Request, userID string) {
	var in struct {
		ExpectedVersion int64 `json:"expectedVersion"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := h.service.DeleteTransaction(r.Context(), userID, r.PathValue("id"), in.ExpectedVersion)
	respond(w, r, http.StatusNoContent, nil, err)
}

func (h *Handler) previewImport(w http.ResponseWriter, r *http.Request, userID string) {
	var batch ImportBatch
	if err := httpx.DecodeJSON(w, r, &batch); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.service.PreviewImport(r.Context(), userID, batch)
	respond(w, r, http.StatusOK, out, err)
}

func (h *Handler) commitImport(w http.ResponseWriter, r *http.Request, userID string) {
	var in struct {
		Batch       ImportBatch `json:"batch"`
		OperationID string      `json:"operationId"`
		Token       string      `json:"token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.service.CommitImport(r.Context(), userID, in.OperationID, in.Token, in.Batch)
	respond(w, r, http.StatusOK, out, err)
}

func (h *Handler) reconciliations(w http.ResponseWriter, r *http.Request, userID string) {
	q := r.URL.Query()
	limit := 0
	if q.Has("limit") {
		parsed, err := strconv.Atoi(q.Get("limit"))
		if err != nil || parsed < 1 || parsed > 50 {
			httpx.WriteError(w, r, validation("每页条数须介于 1 和 50"))
			return
		}
		limit = parsed
	}
	out, err := h.service.Reconciliations(r.Context(), userID, q.Get("accountId"), limit)
	respond(w, r, http.StatusOK, out, err)
}

func (h *Handler) reconciliationSnapshot(w http.ResponseWriter, r *http.Request, userID string) {
	q := r.URL.Query()
	out, err := h.service.ReconciliationSnapshot(r.Context(), userID, q.Get("accountId"), q.Get("startDate"), q.Get("endDate"))
	respond(w, r, http.StatusOK, out, err)
}

func (h *Handler) previewReconciliation(w http.ResponseWriter, r *http.Request, userID string) {
	var batch ReconcileBatch
	if err := httpx.DecodeJSON(w, r, &batch); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.service.PreviewReconciliation(r.Context(), userID, batch)
	respond(w, r, http.StatusOK, out, err)
}

func (h *Handler) commitReconciliation(w http.ResponseWriter, r *http.Request, userID string) {
	var in struct {
		Batch       ReconcileBatch `json:"batch"`
		OperationID string         `json:"operationId"`
		Token       string         `json:"token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.service.CommitReconciliation(r.Context(), userID, in.OperationID, in.Token, in.Batch)
	respond(w, r, http.StatusOK, out, err)
}
