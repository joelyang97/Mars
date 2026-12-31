package ledger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestImportAndBudgetRoutes(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, userID+"@example.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC) }
	opening := int64(10000)
	account, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "现金", Preset: "cash", OpeningDate: "2026-12-01", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatal(err)
	}
	categories, err := svc.Categories(ctx, userID, "expense", false)
	if err != nil || len(categories.Categories) == 0 {
		t.Fatalf("读取默认分类: %v", err)
	}
	categoryID := categories.Categories[0].ID

	cfg := authn.CookieConfig{Name: "test_sid"}
	session := &authn.SessionMiddleware{Cfg: cfg, Auth: func(context.Context, []byte) (*authn.Principal, time.Time, error) {
		return &authn.Principal{UserID: userID, Role: "editor"}, time.Time{}, nil
	}}
	mux := http.NewServeMux()
	NewHandler(svc).Register(mux, session.RequireUser)
	call := func(method, path string, body any, authenticated bool, status int) []byte {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/ledger"+path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.AddCookie(&http.Cookie{Name: cfg.Name, Value: "test-session"})
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: status=%d, expected=%d, body=%s", method, path, rec.Code, status, rec.Body)
		}
		if status == 204 && (rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "") {
			t.Fatal("204 忽略内容和 Content-Type")
		}
		return rec.Body.Bytes()
	}

	call(http.MethodGet, "/budget", nil, false, 401)
	call(http.MethodGet, "/budget/plans", nil, false, 401)
	call(http.MethodGet, "/budget/plans/year", nil, false, 401)
	call(http.MethodPut, "/budget/plans", nil, false, 401)
	call(http.MethodPost, "/budget/plans/copy", nil, false, 401)
	call(http.MethodPost, "/budget/plans/apply", nil, false, 401)
	call(http.MethodGet, "/budget/review", nil, false, 401)
	call(http.MethodPost, "/imports/preview", nil, false, 401)
	call(http.MethodPost, "/imports/commit", nil, false, 401)
	if body := call(http.MethodPost, "/imports/preview", map[string]bool{"extra": true}, true, 400); !bytes.Contains(body, []byte("validation_failed")) {
		t.Fatal("导入预览须返回稳定错误码")
	}

	movement := map[string]any{"operationId": uuid.NewString(), "month": "2026-12", "kind": "allocate",
		"amountMinor": 3000, "toCategoryId": categoryID}
	call(http.MethodPost, "/budget/movements", movement, true, 201)
	hash := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	batch := ImportBatch{Rows: []ImportRow{{
		Key: hash("row"), Digest: hash("expense"), Currency: cny, Selected: true, Action: "create",
		Input: TransactionInput{Kind: "expense", Date: "2026-12-02", AmountMinor: 500, AccountID: account.ID, CategoryID: categoryID},
	}}}
	var preview ImportPreview
	if err := json.Unmarshal(call(http.MethodPost, "/imports/preview", batch, true, 200), &preview); err != nil ||
		len(preview.Rows) != 1 || !preview.Rows[0].Ready {
		t.Fatalf("导入预览: %v", err)
	}
	commit := map[string]any{"operationId": uuid.NewString(), "token": hash("stale"), "batch": batch}
	if body := call(http.MethodPost, "/imports/commit", commit, true, 409); !bytes.Contains(body, []byte("ledger_import_stale")) {
		t.Fatal("过期导入预览须返回稳定错误码")
	}
	commit["token"] = preview.Token
	var result ImportResult
	if err := json.Unmarshal(call(http.MethodPost, "/imports/commit", commit, true, 200), &result); err != nil || result.Created != 1 {
		t.Fatalf("导入提交: %+v, %v", result, err)
	}
	var budget Budget
	if err := json.Unmarshal(call(http.MethodGet, "/budget?month=2026-12", nil, true, 200), &budget); err != nil ||
		budget.Month != "2026-12" || budget.BudgetFundsMinor != 9500 || budget.UnassignedMinor != 7000 {
		t.Fatalf("预算须包含已导入的支出: %+v, %v", budget, err)
	}
	list, err := svc.Transactions(ctx, userID, TransactionFilter{Month: "2026-12"})
	if err != nil || len(list.Transactions) != 1 {
		t.Fatalf("读取已导入流水: %v", err)
	}
	entry := list.Transactions[0]
	call(http.MethodDelete, "/transactions/"+entry.ID, map[string]int64{"expectedVersion": entry.Version}, true, 204)
}

func TestLedgerTextLengthLimits(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check func(string) error
		limit int
	}{
		{"name", validateNameLength, 100},
		{"note", validateNoteLength, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.check(strings.Repeat("字", tc.limit)); err != nil {
				t.Fatalf("边界长度应有效: %v", err)
			}
			if err := tc.check(strings.Repeat("字", tc.limit+1)); err == nil {
				t.Fatal("应拒绝超长字段")
			}
		})
	}
}
