package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestNormalizeCurrency(t *testing.T) {
	t.Run("ledger currency", func(t *testing.T) {
		for _, tc := range []struct {
			input   string
			want    string
			wantErr bool
		}{
			{"", "CNY", false},
			{"  ", "CNY", false},
			{"CNY", "CNY", false},
			{" cny ", "CNY", false},
			{"USD", "USD", false},
			{" usd ", "USD", false},
			{"eur", "EUR", false},
			{"JPY", "JPY", false},
			{"HKD", "", true},
			{"GBP", "", true},
		} {
			got, err := normalizeCurrency(tc.input)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Errorf("normalizeCurrency(%q) = (%q, %v), want (%q, err=%v)", tc.input, got, err, tc.want, tc.wantErr)
			}
			if tc.wantErr && err != nil {
				var appErr *errs.Error
				if !errors.As(err, &appErr) || appErr.Code != "validation_failed" {
					t.Errorf("normalizeCurrency(%q) err = %v, want validation_failed", tc.input, err)
				}
			}
		}
	})

	t.Run("asset currency", func(t *testing.T) {
		for _, tc := range []struct {
			input   string
			want    string
			wantErr bool
		}{
			{"", "CNY", false},
			{"  ", "CNY", false},
			{"cny", "CNY", false},
			{" usd ", "USD", false},
			{"EUR", "EUR", false},
			{"jpy", "JPY", false},
			{" hkd ", "HKD", false},
			{"GBP", "", true},
		} {
			got, err := normalizeAssetCurrency(tc.input)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Errorf("normalizeAssetCurrency(%q) = (%q, %v), want (%q, err=%v)", tc.input, got, err, tc.want, tc.wantErr)
			}
		}
	})

	t.Run("fx currency", func(t *testing.T) {
		for _, tc := range []struct {
			input   string
			want    string
			wantErr bool
		}{
			{"", "", true},
			{"CNY", "", true},
			{" usd ", "USD", false},
			{"eur", "EUR", false},
			{"JPY", "JPY", false},
			{" hkd ", "HKD", false},
			{"GBP", "", true},
		} {
			got, err := normalizeFXCurrency(tc.input)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Errorf("normalizeFXCurrency(%q) = (%q, %v), want (%q, err=%v)", tc.input, got, err, tc.want, tc.wantErr)
			}
		}
	})
}

func TestConvertToCNYMinor(t *testing.T) {
	for _, tc := range []struct {
		name     string
		currency string
		amount   int64
		rate     string
		want     int64
		wantCode errs.Code
	}{
		{"CNY直通", cny, 12345, "", 12345, ""},
		{"CNY负数直通", cny, -12345, "", -12345, ""},
		{"零金额", "USD", 0, "7.2", 0, ""},
		{"美元正向", "USD", 6000, "7.2", 43200, ""},
		{"美元带空格汇率", "USD", 6000, " 7.2 ", 43200, ""},
		{"欧元半分远离零正数", "EUR", 100, "7.125", 713, ""},
		{"欧元半分远离零负数", "EUR", -100, "7.125", -713, ""},
		{"港币精确折算", "HKD", 10000, "0.9234", 9234, ""},
		{"日元整数单位", "JPY", 12000, "0.048", 57600, ""},
		{"日元小于半分舍入为零", "JPY", 1, "0.004", 0, ""},
		{"上限刚好不溢出", "USD", maxMinor, "1", maxMinor, ""},
		{"正数超上限", "USD", maxMinor, "2", 0, "ledger_amount_out_of_range"},
		{"负数超上限", "USD", -maxMinor, "2", 0, "ledger_amount_out_of_range"},
		{"最小int64超上限", "USD", math.MinInt64, "1", 0, "ledger_amount_out_of_range"},
		{"无效汇率", "USD", 100, "abc", 0, "validation_failed"},
		{"零汇率", "USD", 100, "0", 0, "validation_failed"},
		{"负汇率", "USD", 100, "-7.2", 0, "validation_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := convertToCNYMinor(tc.currency, tc.amount, tc.rate)
			if tc.wantCode == "" {
				if err != nil || got != tc.want {
					t.Fatalf("convertToCNYMinor(%s, %d, %q) = (%d, %v), want (%d, nil)", tc.currency, tc.amount, tc.rate, got, err, tc.want)
				}
				return
			}
			var appErr *errs.Error
			if !errors.As(err, &appErr) || appErr.Code != tc.wantCode || got != 0 {
				t.Fatalf("convertToCNYMinor(%s, %d, %q) = (%d, %v), want code %q", tc.currency, tc.amount, tc.rate, got, err, tc.wantCode)
			}
		})
	}
}

func TestRepaymentDebit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		currency string
		rate     string
		amount   int64
		want     int64
		wantCode errs.Code
	}{
		{"美元", "USD", "007.2000", 6000, 43200, ""},
		{"欧元半分向上", "EUR", "7.125", 100, 713, ""},
		{"日元整数", "JPY", "0.048", 12000, 57600, ""},
		{"小于一分", "JPY", "0.004", 1, 0, "validation_failed"},
		{"超过金额范围", "USD", "2", maxMinor, 0, "ledger_amount_out_of_range"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rate, err := normalizeRate(tc.rate)
			if err != nil {
				t.Fatal(err)
			}
			got, err := repaymentDebit(tc.currency, tc.amount, rate)
			if tc.wantCode == "" {
				if err != nil || got != tc.want {
					t.Fatalf("实际扣款 %d，期望 %d，错误 %v", got, tc.want, err)
				}
				return
			}
			var appErr *errs.Error
			if !errors.As(err, &appErr) || appErr.Code != tc.wantCode || got != 0 {
				t.Fatalf("实际扣款 %d，错误 %v，期望错误码 %q", got, err, tc.wantCode)
			}
		})
	}
	for _, badRate := range []string{"", "0", "-7.2", "bad"} {
		got, err := repaymentDebit("USD", 100, badRate)
		var appErr *errs.Error
		if !errors.As(err, &appErr) || appErr.Code != "validation_failed" || got != 0 {
			t.Errorf("repaymentDebit with bad rate %q = (%d, %v), want validation_failed", badRate, got, err)
		}
	}
	for _, input := range []string{"", "0.0000", "-7", "1e-2", "7.123456789", "12,3"} {
		if _, err := normalizeRate(input); err == nil {
			t.Errorf("接受了无效汇率 %q", input)
		}
	}
}

func TestLedgerForeignCreditCard(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC) }
	mux := http.NewServeMux()
	NewHandler(svc).Register(mux, func(h http.Handler) http.Handler { return h })

	request := func(method, path string, body any, want int, out any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/ledger"+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(authn.WithPrincipal(ctx, &authn.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: HTTP %d, 期望 %d: %s", method, path, rec.Code, want, rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}

	const opening, chargeDate, paymentDate = "2026-11-01", "2026-11-30", "2026-12-10"
	account := func(name, preset, currency string, amount int64) Account {
		t.Helper()
		var out accountEnvelope
		request("POST", "/accounts", AccountInput{
			Name: name, Preset: preset, Currency: currency, OpeningDate: opening, OpeningAmountMinor: &amount,
		}, http.StatusCreated, &out)
		return out.Account
	}
	bank := account("银行卡", "bank_card", "", 865200)
	rmbCard := account("旅行卡人民币", "credit_card", cny, 0)
	usd := account("旅行卡美元", "credit_card", "USD", 8000)
	eur := account("旅行卡欧元", "credit_card", "EUR", 8000)
	jpy := account("旅行卡日元", "credit_card", "JPY", 12000)
	zero := int64(0)
	request("POST", "/accounts", AccountInput{
		Name: "外币钱包", Preset: "alipay_balance", Currency: "USD", OpeningDate: opening, OpeningAmountMinor: &zero,
	}, http.StatusBadRequest, nil)
	request("PATCH", "/accounts/"+usd.ID, map[string]string{"currency": "EUR"}, http.StatusBadRequest, nil)
	var categories CategoryList
	request("GET", "/categories?kind=expense", nil, http.StatusOK, &categories)
	categoryID := categories.Categories[0].ID
	create := func(in TransactionInput) Transaction {
		t.Helper()
		var out transactionEnvelope
		request("POST", "/transactions", struct {
			TransactionInput
			OperationID string `json:"operationId"`
		}{in, uuid.NewString()}, http.StatusCreated, &out)
		return out.Transaction
	}
	budgetFunds := func(month string, amount, debtUSD int64) {
		t.Helper()
		var budget Budget
		request("GET", "/budget?month="+month, nil, http.StatusOK, &budget)
		row, _ := budget.category(categoryID)
		if budget.BudgetFundsMinor != amount || budget.ForeignDebtMinor["USD"] != debtUSD || row.NetUsedMinor != 0 {
			t.Fatalf("%s 预算或外币欠款错误: %+v", month, budget)
		}
	}
	expense := create(TransactionInput{
		Kind: "expense", Date: chargeDate, AccountID: usd.ID, CategoryID: categoryID, AmountMinor: 4000,
	})
	if expense.Currency != "USD" || usd.Currency != "USD" || bank.Currency != cny {
		t.Fatalf("创建账户或支出的币种错误: %+v / %+v / %+v", expense, usd, bank)
	}
	budgetFunds("2026-11", 865200, 12000)
	budgetFunds("2026-12", 865200, 12000)
	var report Report
	request("GET", "/reports?month=2026-11&currency=USD", nil, http.StatusOK, &report)
	if report.Currency != "USD" || report.Summary.NetExpenseMinor != 4000 || len(report.ExpenseCategories) != 1 {
		t.Fatalf("美元月度统计错误: %+v", report)
	}
	request("GET", "/reports?month=2026-11", nil, http.StatusOK, &report)
	if report.Currency != cny || report.Summary != (Summary{}) || len(report.ExpenseCategories) != 0 {
		t.Fatalf("外币支出混入人民币统计: %+v", report)
	}

	payment := TransactionInput{
		Kind: "transfer", Date: paymentDate, AmountMinor: 6000, FromAccountID: bank.ID, ToAccountID: usd.ID, ExchangeRate: "7.20",
	}
	for _, bad := range []TransactionInput{
		{Kind: "transfer", Date: paymentDate, AmountMinor: 6000, FromAccountID: bank.ID, ToAccountID: usd.ID},
		{Kind: "transfer", Date: paymentDate, AmountMinor: 6000, FromAccountID: rmbCard.ID, ToAccountID: usd.ID, ExchangeRate: "7.2"},
		{Kind: "transfer", Date: paymentDate, AmountMinor: 6000, FromAccountID: eur.ID, ToAccountID: usd.ID, ExchangeRate: "7.2"},
		{Kind: "transfer", Date: paymentDate, AmountMinor: 6000, FromAccountID: bank.ID, ToAccountID: rmbCard.ID, ExchangeRate: "7.2"},
	} {
		request("POST", "/transactions/preview", bad, http.StatusBadRequest, nil)
	}
	var preview TransferPreview
	request("POST", "/transactions/preview", payment, http.StatusOK, &preview)
	if preview.Currency != "USD" || preview.DebitAmountMinor != 43200 || preview.DebtBeforeMinor != 12000 || preview.DebtAfterMinor != 6000 {
		t.Fatalf("美元还款预览错误: %+v", preview)
	}
	post := struct {
		TransactionInput
		OperationID string `json:"operationId"`
	}{payment, uuid.NewString()}
	var saved, retried transactionEnvelope
	request("POST", "/transactions", post, http.StatusCreated, &saved)
	post.ExchangeRate = "07.2000"
	request("POST", "/transactions", post, http.StatusCreated, &retried)
	if !reflect.DeepEqual(saved.Transaction, retried.Transaction) || saved.Transaction.ExchangeRate != "7.2" || saved.Transaction.DebitAmountMinor != 43200 {
		t.Fatalf("还款汇率、金额或重试错误: %+v / %+v", saved, retried)
	}
	path := "/transactions/" + saved.Transaction.ID
	budgetFunds("2026-12", 822000, 6000)
	for _, currency := range []string{cny, "USD", "EUR"} {
		var list TransactionList
		request("GET", "/transactions?month=2026-12&currency="+currency, nil, http.StatusOK, &list)
		count := 1
		if currency == "EUR" {
			count = 0
		}
		if list.Currency != currency || len(list.Transactions) != count || list.Summary != (Summary{}) {
			t.Fatalf("%s 还款流水或汇总错误: %+v", currency, list)
		}
	}

	payment.AmountMinor, payment.ExchangeRate = 5000, "7.125"
	request("POST", "/transactions/preview", struct {
		TransactionInput
		ReplacingID string `json:"replacingId"`
	}{payment, saved.Transaction.ID}, http.StatusOK, &preview)
	if preview.DebitAmountMinor != 35625 || preview.DebtBeforeMinor != 12000 || preview.DebtAfterMinor != 7000 {
		t.Fatalf("编辑还款的预览重复计入旧流水: %+v", preview)
	}
	var updated transactionEnvelope
	request("PATCH", path, struct {
		TransactionInput
		ExpectedVersion int64 `json:"expectedVersion"`
	}{payment, saved.Transaction.Version}, http.StatusOK, &updated)
	budgetFunds("2026-12", 829575, 7000)
	request("DELETE", path, map[string]int64{"expectedVersion": updated.Transaction.Version}, http.StatusNoContent, nil)
	budgetFunds("2026-12", 865200, 12000)

	refund := TransactionInput{Kind: "refund", Date: paymentDate, AmountMinor: 1000, AccountID: usd.ID, OriginalExpenseID: expense.ID}
	create(refund)
	wrongRefund := refund
	wrongRefund.AccountID = eur.ID
	request("POST", "/transactions", struct {
		TransactionInput
		OperationID string `json:"operationId"`
	}{wrongRefund, uuid.NewString()}, http.StatusBadRequest, nil)
	budgetFunds("2026-12", 865200, 11000)
	payment.AmountMinor, payment.ExchangeRate = 11000, "7.20"
	create(payment)
	var archived accountEnvelope
	request("PATCH", "/accounts/"+usd.ID, map[string]bool{"archived": true}, http.StatusOK, &archived)
	if archived.Account.BalanceMinor != 0 || !archived.Account.Archived {
		t.Fatalf("美元账户结清后未归档: %+v", archived)
	}
	payment.ToAccountID, payment.AmountMinor, payment.ExchangeRate = jpy.ID, 12000, "0.048"
	create(payment)
	budgetFunds("2026-12", 728400, 0)
	budgetFunds("2026-11", 865200, 12000)
	var final AccountList
	request("GET", "/accounts", nil, http.StatusOK, &final)
	if final.ForeignDebtMinor["EUR"] != 8000 || len(final.ForeignDebtMinor) != 1 || final.Totals.AssetTotalMinor != 728400 {
		t.Fatalf("结清后各币种资产与欠款汇总错误: %+v", final)
	}
}
