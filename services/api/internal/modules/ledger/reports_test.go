package ledger

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestReportTrend(t *testing.T) {
	for _, tc := range []struct {
		month string
		want  []string
	}{
		{"2026-12", []string{"2026-07", "2026-08", "2026-09", "2026-10", "2026-11", "2026-12"}},
		{"2026-02", []string{"2025-09", "2025-10", "2025-11", "2025-12", "2026-01", "2026-02"}},
		{"0001-02", []string{"0001-01", "0001-02"}},
	} {
		t.Run(tc.month, func(t *testing.T) {
			month, err := time.Parse("2006-01", tc.month)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, point := range reportTrend(month) {
				got = append(got, point.Month)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("months = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLedgerReportsMatchTransactions(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	users := auth.NewRepo(pool)
	newUser := func() string {
		t.Helper()
		id := uuid.NewString()
		if err := users.CreateUser(ctx, id, id+"@mars.test", "test-hash", "", "editor"); err != nil {
			t.Fatal(err)
		}
		return id
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC) }
	user, other := newUser(), newUser()
	mux := http.NewServeMux()
	NewHandler(svc).Register(mux, func(h http.Handler) http.Handler { return h })
	request := func(user, query string, status int) Report {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/ledger/reports"+query, nil).WithContext(ctx)
		if user != "" {
			req = req.WithContext(authn.WithPrincipal(ctx, &authn.Principal{UserID: user}))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("GET reports%s: HTTP %d, want %d: %s", query, rec.Code, status, rec.Body)
		}
		var result Report
		if status == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	request("", "", http.StatusUnauthorized)
	request(user, "?month=2027-01", http.StatusBadRequest)
	request(user, "?month=2026-2", http.StatusBadRequest)
	empty := request(user, "", http.StatusOK)
	if empty.Book.Initialized || empty.Month != "2026-12" || len(empty.Trend) != 6 || empty.ExpenseCategories == nil ||
		len(empty.ExpenseCategories) != 0 || empty.Summary != (Summary{}) {
		t.Fatalf("incorrect uninitialized report: %+v", empty)
	}

	open := func(owner, preset string, balance int64) Account {
		t.Helper()
		a, err := svc.CreateAccount(ctx, owner, AccountInput{Name: preset, Preset: preset,
			OpeningDate: "2026-06-01", OpeningAmountMinor: &balance})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	cash := open(user, "bank_card", 100000)
	credit := open(user, "jd_baitiao", 30000)
	open(other, "cash", 999000)
	categories, err := svc.Categories(ctx, user, "", false)
	if err != nil {
		t.Fatal(err)
	}
	food, transport, rent, fees, salary := categories.Categories[0], categories.Categories[1],
		categories.Categories[2], categories.Categories[3], categories.Categories[5]
	create := func(in TransactionInput) Transaction {
		t.Helper()
		result, err := svc.CreateTransaction(ctx, user, uuid.NewString(), in)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	expense := func(a Account, c Category, day string, amount int64) Transaction {
		return create(TransactionInput{Kind: "expense", AccountID: a.ID, CategoryID: c.ID, Date: day, AmountMinor: amount})
	}
	income := func(day string, amount int64) {
		create(TransactionInput{Kind: "income", AccountID: cash.ID, CategoryID: salary.ID, Date: day, AmountMinor: amount})
	}
	expense(cash, rent, "2026-06-30", 30000)
	income("2026-07-01", 10000)
	original := expense(credit, food, "2026-11-30", 3000)
	archived := true
	if _, err := svc.UpdateCategory(ctx, user, food.ID, CategoryPatch{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	income("2026-12-01", 50000)
	expense(cash, transport, "2026-12-01", 1000)
	expense(cash, transport, "2026-12-02", 500)
	expense(cash, rent, "2026-12-01", 1500)
	fee := expense(cash, fees, "2026-12-01", 400)
	create(TransactionInput{Kind: "refund", AccountID: cash.ID, OriginalExpenseID: fee.ID, Date: "2026-12-02", AmountMinor: 400})
	create(TransactionInput{Kind: "transfer", FromAccountID: cash.ID, ToAccountID: credit.ID, Date: "2026-12-02", AmountMinor: 10000})
	create(TransactionInput{Kind: "refund", AccountID: credit.ID, OriginalExpenseID: original.ID, Date: "2026-12-03", AmountMinor: 2000})

	if isolated := request(other, "", http.StatusOK); !isolated.Book.Initialized || isolated.Summary != (Summary{}) || len(isolated.ExpenseCategories) != 0 {
		t.Fatalf("report included another user's transactions: %+v", isolated)
	}
	report := request(user, "", http.StatusOK)
	if !report.Book.Initialized || report.Summary != (Summary{IncomeMinor: 50000, NetExpenseMinor: 1000, NetIncomeMinor: 49000}) ||
		len(report.Trend) != 6 || report.Trend[0].Month != "2026-07" || report.Trend[0].IncomeMinor != 10000 ||
		report.Trend[1].Summary != (Summary{}) || report.Trend[4].NetExpenseMinor != 3000 || report.Trend[5].Summary != report.Summary {
		t.Fatalf("incorrect report summary or trend: %+v", report)
	}
	first, second := transport, rent
	if first.ID > second.ID {
		first, second = second, first
	}
	want := []ReportExpenseCategory{
		{CategoryID: first.ID, Name: first.Name, NetExpenseMinor: 1500},
		{CategoryID: second.ID, Name: second.Name, NetExpenseMinor: 1500},
		{CategoryID: fees.ID, Name: fees.Name, NetExpenseMinor: 0},
		{CategoryID: food.ID, Name: food.Name, NetExpenseMinor: -2000},
	}
	if !slices.Equal(report.ExpenseCategories, want) {
		t.Fatalf("categories = %+v, want %+v", report.ExpenseCategories, want)
	}
	for _, category := range append([]ReportExpenseCategory{{NetExpenseMinor: report.Summary.NetExpenseMinor}}, want...) {
		f := TransactionFilter{Month: report.Month, CategoryID: category.CategoryID, Limit: 1}
		pages := 0
		for {
			list, err := svc.Transactions(ctx, user, f)
			if err != nil || list.Summary.NetExpenseMinor != category.NetExpenseMinor ||
				(category.CategoryID == "" && list.Summary != report.Summary) {
				t.Fatalf("report and list differ for filter %+v: %+v, %v", f, list, err)
			}
			pages++
			if list.NextCursor == nil {
				break
			}
			f.Cursor = *list.NextCursor
		}
		if category.CategoryID == transport.ID && pages != 2 {
			t.Fatalf("expected two filtered pages, got %d", pages)
		}
	}
	in := original.TransactionInput
	in.CategoryID = transport.ID
	if _, err := svc.UpdateTransaction(ctx, user, original.ID, original.Version, in); err != nil {
		t.Fatal(err)
	}
	updated := request(user, "?month=2026-12", http.StatusOK)
	if updated.Summary != report.Summary || len(updated.ExpenseCategories) != 3 ||
		updated.ExpenseCategories[2].CategoryID != transport.ID || updated.ExpenseCategories[2].NetExpenseMinor != -500 {
		t.Fatalf("refund did not follow historical reclassification: %+v", updated)
	}
	history := request(user, "?month=2026-11", http.StatusOK)
	if history.Month != "2026-11" || history.Summary.NetExpenseMinor != 3000 || len(history.ExpenseCategories) != 1 ||
		history.ExpenseCategories[0].CategoryID != transport.ID {
		t.Fatalf("incorrect historical month after edit: %+v", history)
	}
}
