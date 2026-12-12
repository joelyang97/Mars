package ledger

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestOpeningBalance(t *testing.T) {
	for _, tc := range []struct {
		name, preset, day string
		amount, want      int64
		invalid           bool
	}{
		{"花呗期初欠款", "huabei", "2026-12-01", 30000, -30000, false},
		{"白条期初欠款", "jd_baitiao", "2026-12-01", 20000, -20000, false},
		{"个人期初欠款", "personal_debt", "2026-12-01", 120000, -120000, false},
		{"个人期初欠款方向错误", "personal_debt", "2026-12-01", -10, 0, true},
		{"现金负余额", "cash", "2026-12-01", -10, -10, false},
		{"欠款方向错误", "credit_card", "2026-12-01", -10, 0, true},
		{"非法日期", "cash", "2026-11-31", 0, 0, true},
		{"期初晚于今天", "cash", "2026-12-04", 0, 0, true},
		{"金额超界", "cash", "2026-12-01", maxMinor + 1, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := Account{Name: "账户", Preset: tc.preset, Kind: accountKind(tc.preset), OpeningDate: tc.day, OpeningAmountMinor: tc.amount}
			got, err := openingBalance(a, "2026-12-03")
			if got != tc.want || (err != nil) != tc.invalid {
				t.Fatalf("期初余额 %d，错误 %v", got, err)
			}
		})
	}
}

func TestAccountTotals(t *testing.T) {
	for _, tc := range []struct {
		name     string
		accounts []Account
		want     AccountTotals
		overflow bool
	}{
		{"资产与欠款", []Account{{Kind: "wallet", BalanceMinor: 1100}, {Kind: "credit", BalanceMinor: -500}, {Kind: "credit", BalanceMinor: 50}}, AccountTotals{1150, 500}, false},
		{"资产和溢出", []Account{{Kind: "bank", BalanceMinor: maxMinor}, {Kind: "cash", BalanceMinor: 1}}, AccountTotals{}, true},
		{"欠款和溢出", []Account{{Kind: "credit", BalanceMinor: -maxMinor}, {Kind: "credit", BalanceMinor: -1}}, AccountTotals{}, true},
		{"账户溢出", []Account{{Kind: "bank", BalanceMinor: -maxMinor - 1}}, AccountTotals{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i := range tc.accounts {
				tc.accounts[i].Currency = cny
			}
			got, err := accountTotals(tc.accounts)
			if got[cny] != tc.want || (err != nil) != tc.overflow {
				t.Fatalf("账户总计 %+v，错误 %v", got, err)
			}
			if tc.overflow && errs.From(err).Code != "ledger_amount_out_of_range" {
				t.Fatalf("金额超限返回了错误的代码: %v", err)
			}
		})
	}
}

func TestLedgerHTTPPhaseOne(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	users := auth.NewRepo(pool)
	owner, other := uuid.NewString(), uuid.NewString()
	for _, user := range []string{owner, other} {
		if err := users.CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"); err != nil {
			t.Fatal(err)
		}
	}
	service := NewService(NewRepo(pool))
	service.now = func() time.Time { return time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC) }
	mux := http.NewServeMux()
	NewHandler(service).Register(mux, func(h http.Handler) http.Handler { return h })
	request := func(user, method, path, body string, want int, out any) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/ledger"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req = req.WithContext(authn.WithPrincipal(ctx, &authn.Principal{UserID: user}))
		}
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
		return rec
	}
	request("", http.MethodGet, "/transactions", "", http.StatusUnauthorized, nil)
	var empty TransactionList
	request(owner, http.MethodGet, "/transactions", "", http.StatusOK, &empty)
	if empty.Book.Initialized || empty.Book.Today != "2026-12-03" || empty.Transactions == nil {
		t.Fatalf("账本日历或空账本错误: %+v", empty)
	}
	request(owner, http.MethodPost, "/accounts",
		`{"name":"测试","preset":"bank_card","openingDate":"2026-12-01","openingAmountMinor":0,"userId":"bad"}`,
		http.StatusBadRequest, nil)
	var huabei, bank, baitiao accountEnvelope
	request(owner, http.MethodPost, "/accounts",
		`{"name":"支付宝花呗","preset":"huabei","openingDate":"2026-12-01","openingAmountMinor":30000}`, http.StatusCreated, &huabei)
	request(owner, http.MethodPost, "/accounts",
		`{"name":"银行卡","preset":"bank_card","openingDate":"2026-12-01","openingAmountMinor":100000}`, http.StatusCreated, &bank)
	request(owner, http.MethodPost, "/accounts",
		`{"name":"京东白条","preset":"jd_baitiao","openingDate":"2026-12-01","openingAmountMinor":20000}`, http.StatusCreated, &baitiao)
	if huabei.Account.BalanceMinor != -30000 || baitiao.Account.BalanceMinor != -20000 {
		t.Fatalf("信用期初欠款方向错误: %+v %+v", huabei, baitiao)
	}
	var categories CategoryList
	request(owner, http.MethodGet, "/categories?kind=expense", "", http.StatusOK, &categories)
	if len(categories.Categories) != 5 || categories.Categories[0].Name != "餐饮" {
		t.Fatalf("默认分类错误: %+v", categories)
	}
	food, transport := categories.Categories[0].ID, categories.Categories[1].ID
	var lunch, transportResult transactionEnvelope
	post := func(id, account, category, date string, amount int64) string {
		value, err := json.Marshal(map[string]any{
			"operationId": id, "kind": "expense", "accountId": account, "categoryId": category, "date": date, "amountMinor": amount,
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(value)
	}
	firstOperation := uuid.NewString()
	lunchBody := post(firstOperation, huabei.Account.ID, food, "2026-12-03", 12000)
	created := request(owner, http.MethodPost, "/transactions", lunchBody, http.StatusCreated, &lunch)
	replayed := request(owner, http.MethodPost, "/transactions", lunchBody, http.StatusCreated, nil)
	if !bytes.Equal(created.Body.Bytes(), replayed.Body.Bytes()) {
		t.Fatal("重试必须返回首次成功响应")
	}
	conflict := request(owner, http.MethodPost, "/transactions", post(firstOperation, huabei.Account.ID, food, "2026-12-03", 12001), http.StatusConflict, nil)
	if !strings.Contains(conflict.Body.String(), `"ledger_operation_conflict"`) {
		t.Fatal(conflict.Body.String())
	}
	request(owner, http.MethodPost, "/transactions", post(uuid.NewString(), bank.Account.ID, transport, "2026-12-01", 2200), http.StatusCreated, &transportResult)
	var page, next TransactionList
	request(owner, http.MethodGet, "/transactions?limit=1", "", http.StatusOK, &page)
	if page.NextCursor == nil || len(page.Transactions) != 1 || page.Transactions[0].ID != lunch.Transaction.ID || page.Summary.NetExpenseMinor != 14200 {
		t.Fatalf("第一页或汇总错误: %+v", page)
	}
	cursor := url.QueryEscape(*page.NextCursor)
	request(owner, http.MethodGet, "/transactions?limit=1&cursor="+cursor, "", http.StatusOK, &next)
	if next.NextCursor != nil || len(next.Transactions) != 1 || next.Transactions[0].ID != transportResult.Transaction.ID || next.Summary != page.Summary {
		t.Fatalf("第二页或汇总错误: %+v", next)
	}
	request(owner, http.MethodGet, "/transactions?cursor="+cursor+"&kind=income", "", http.StatusBadRequest, nil)
	var balances AccountList
	request(owner, http.MethodGet, "/accounts", "", http.StatusOK, &balances)
	if balances.Accounts[0].BalanceMinor != -42000 || balances.Totals.CreditDebtMinor != 62000 || balances.Totals.AssetTotalMinor != 97800 {
		t.Fatalf("资产与欠款合计错误: %+v", balances)
	}
	request(other, http.MethodGet, "/transactions/"+lunch.Transaction.ID, "", http.StatusNotFound, nil)
	request(other, http.MethodDelete, "/transactions/"+lunch.Transaction.ID, `{"expectedVersion":1}`, http.StatusNotFound, nil)
	request(other, http.MethodPost, "/transactions", post(uuid.NewString(), bank.Account.ID, transport, "2026-12-01", 1), http.StatusNotFound, nil)
	request(owner, http.MethodPatch, "/accounts/"+bank.Account.ID, `{"openingDate":"2026-12-02"}`, http.StatusBadRequest, nil)
	encoded, err := json.Marshal(struct {
		ExpectedVersion int64 `json:"expectedVersion"`
		TransactionInput
	}{1, TransactionInput{Kind: "expense", Date: "2026-12-01", AmountMinor: 2500, AccountID: bank.Account.ID, CategoryID: transport}})
	if err != nil {
		t.Fatal(err)
	}
	var edited transactionEnvelope
	path := "/transactions/" + transportResult.Transaction.ID
	request(owner, http.MethodPatch, path, string(encoded), http.StatusOK, &edited)
	if edited.Transaction.AmountMinor != 2500 || edited.Transaction.Version != 2 {
		t.Fatalf("修改版本错误: %+v", edited)
	}
	request(owner, http.MethodDelete, path, `{"expectedVersion":1}`, http.StatusConflict, nil)
	request(owner, http.MethodDelete, path, `{"expectedVersion":2}`, http.StatusNoContent, nil)
	request(owner, http.MethodGet, path, "", http.StatusNotFound, nil)
}

func TestConcurrentLedgerWritesDoNotDuplicateBookOrTransaction(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, user, "ledger-concurrent@mars.test", "test-hash", "", "owner"); err != nil {
		t.Fatal(err)
	}
	service := NewService(NewRepo(pool))
	parallel := func(action func() error) {
		var jobs sync.WaitGroup
		for range 6 {
			jobs.Go(func() {
				if err := action(); err != nil {
					t.Error(err)
				}
			})
		}
		jobs.Wait()
	}
	amount := int64(1000)
	parallel(func() error {
		_, err := service.CreateAccount(ctx, user, AccountInput{Name: "现金", Preset: "cash", OpeningDate: service.book().Today, OpeningAmountMinor: &amount})
		return err
	})
	list, err := service.Accounts(ctx, user, false)
	if err != nil || len(list.Accounts) != 6 {
		t.Fatalf("并发创建账户错误: %+v %v", list, err)
	}
	cats, err := service.Categories(ctx, user, "expense", false)
	if err != nil || len(cats.Categories) != 5 {
		t.Fatalf("并发初始化重复了默认分类: %+v %v", cats, err)
	}
	id := uuid.NewString()
	input := TransactionInput{Kind: "expense", Date: service.book().Today, AmountMinor: 300, AccountID: list.Accounts[0].ID, CategoryID: cats.Categories[0].ID}
	parallel(func() error {
		_, err := service.CreateTransaction(ctx, user, id, input)
		return err
	})
	page, err := service.Transactions(ctx, user, TransactionFilter{})
	if err != nil || len(page.Transactions) != 1 || page.Summary.NetExpenseMinor != input.AmountMinor {
		t.Fatalf("相同请求被重复入账: %+v %v", page, err)
	}
}
