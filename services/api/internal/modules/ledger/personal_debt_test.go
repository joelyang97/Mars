package ledger

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestPersonalDebtBorrowing(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	owner, other := uuid.NewString(), uuid.NewString()
	users := auth.NewRepo(pool)
	for _, user := range []string{owner, other} {
		if err := users.CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 12, 4, 0, 0, 0, time.UTC) }
	mux := http.NewServeMux()
	NewHandler(svc).Register(mux, func(h http.Handler) http.Handler { return h })
	request := func(t *testing.T, method, path string, body any, status int, out any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/ledger"+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req.WithContext(authn.WithPrincipal(ctx, &authn.Principal{UserID: owner})))
		if rec.Code != status {
			t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	const day = "2026-12-12"
	open := func(user, preset string, amount int64) Account {
		t.Helper()
		account, err := svc.CreateAccount(ctx, user, AccountInput{
			Name: preset, Preset: preset, OpeningDate: day, OpeningAmountMinor: &amount,
		})
		if err != nil {
			t.Fatal(err)
		}
		return account
	}
	bank := open(owner, "bank_card", 865200)
	alipay := open(owner, "alipay_balance", 0)
	wechat := open(owner, "wechat_balance", 0)
	if alipay.Kind != "wallet" || wechat.Kind != "wallet" {
		t.Fatalf("支付宝和微信应归入支付余额: %q / %q", alipay.Kind, wechat.Kind)
	}
	existing := open(owner, "personal_debt", 50000)
	inactive := open(owner, "cash", 0)
	request(t, "PATCH", "/accounts/"+inactive.ID, map[string]bool{"archived": true}, http.StatusOK, nil)
	foreign := open(other, "bank_card", 0)
	zero := int64(0)
	funding := AccountInput{
		Name: "陈明 · 借款", Preset: "personal_debt", OpeningDate: day, OpeningAmountMinor: &zero,
		Borrowing: &AccountBorrowingInput{bank.ID, 120000, uuid.NewString()},
	}
	for _, tc := range []struct {
		name, target, date string
		amount             int64
		status             int
	}{
		{"信用账户", existing.ID, day, 120000, http.StatusBadRequest},
		{"归档账户", inactive.ID, day, 120000, http.StatusBadRequest},
		{"其他账本", foreign.ID, day, 120000, http.StatusNotFound},
		{"早于收款账户期初", bank.ID, "2026-12-11", 120000, http.StatusBadRequest},
		{"零借款", bank.ID, day, 0, http.StatusBadRequest},
		{"到账后金额溢出", bank.ID, day, maxMinor, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := funding
			bad.OpeningDate = tc.date
			bad.Borrowing = &AccountBorrowingInput{tc.target, tc.amount, funding.Borrowing.OperationID}
			request(t, "POST", "/accounts", bad, tc.status, nil)
		})
	}
	var list AccountList
	request(t, "GET", "/accounts", nil, http.StatusOK, &list)
	if len(list.Accounts) != 4 || list.Totals != (AccountTotals{AssetTotalMinor: 865200, CreditDebtMinor: 50000}) {
		t.Fatalf("失败请求或补录改变了收款余额: %+v", list)
	}
	var entries TransactionList
	request(t, "GET", "/transactions", nil, http.StatusOK, &entries)
	if len(entries.Transactions) != 0 {
		t.Fatalf("补录或失败请求生成了流水: %+v", entries.Transactions)
	}

	var created, replay accountEnvelope
	request(t, "POST", "/accounts", funding, http.StatusCreated, &created)
	request(t, "POST", "/accounts", funding, http.StatusCreated, &replay)
	debt := created.Account
	if debt != replay.Account || debt.Kind != "credit" || debt.OpeningAmountMinor != 0 || debt.BalanceMinor != -120000 {
		t.Fatalf("账户或重试结果错误: %+v / %+v", debt, replay.Account)
	}
	walletFunding := funding
	walletFunding.Name = "支付宝到账"
	walletFunding.Borrowing = &AccountBorrowingInput{alipay.ID, 20000, funding.Borrowing.OperationID}
	request(t, "POST", "/accounts", walletFunding, http.StatusConflict, nil)
	walletFunding.Borrowing.OperationID = uuid.NewString()
	var alipayDebt accountEnvelope
	request(t, "POST", "/accounts", walletFunding, http.StatusCreated, &alipayDebt)
	walletFunding.Name = "微信到账"
	walletFunding.Borrowing = &AccountBorrowingInput{wechat.ID, 10000, uuid.NewString()}
	var wechatDebt accountEnvelope
	request(t, "POST", "/accounts", walletFunding, http.StatusCreated, &wechatDebt)

	request(t, "GET", "/accounts", nil, http.StatusOK, &list)
	if len(list.Accounts) != 7 || list.Totals != (AccountTotals{AssetTotalMinor: 1015200, CreditDebtMinor: 200000}) {
		t.Fatalf("借款后资产及欠款汇总错误: %+v", list)
	}
	for _, account := range list.Accounts {
		switch account.ID {
		case bank.ID:
			if account.BalanceMinor != 985200 {
				t.Fatalf("银行卡未收到借款: %+v", account)
			}
		case alipay.ID:
			if account.BalanceMinor != 20000 {
				t.Fatalf("支付宝未收到借款: %+v", account)
			}
		case wechat.ID:
			if account.BalanceMinor != 10000 {
				t.Fatalf("微信未收到借款: %+v", account)
			}
		}
	}
	request(t, "GET", "/transactions", nil, http.StatusOK, &entries)
	if len(entries.Transactions) != 3 || entries.Summary != (Summary{}) {
		t.Fatalf("借款生成了重复流水或计入收支: %+v", entries)
	}
	expectTransfers := map[string]string{debt.ID: bank.ID, alipayDebt.Account.ID: alipay.ID, wechatDebt.Account.ID: wechat.ID}
	for _, entry := range entries.Transactions {
		if entry.Kind != "transfer" || entry.Note != "借款到账" || expectTransfers[entry.FromAccountID] != entry.ToAccountID {
			t.Fatalf("借款到账流水错误: %+v", entry)
		}
	}
	var budget Budget
	request(t, "GET", "/budget", nil, http.StatusOK, &budget)
	if budget.BudgetFundsMinor != 815200 {
		t.Fatalf("借款到账增加了预算资金: %+v", budget)
	}

	repay := func(amount int64) {
		t.Helper()
		input := TransactionInput{
			Kind: "transfer", Date: day, AmountMinor: amount, FromAccountID: bank.ID, ToAccountID: debt.ID,
		}
		if _, err := svc.CreateTransaction(ctx, owner, uuid.NewString(), input); err != nil {
			t.Fatal(err)
		}
	}
	repay(40000)
	request(t, "GET", "/accounts", nil, http.StatusOK, &list)
	if list.Totals.CreditDebtMinor != 160000 {
		t.Fatalf("部分还款后的总欠款错误: %+v", list.Totals)
	}
	for _, account := range list.Accounts {
		if account.ID == debt.ID && account.BalanceMinor != -80000 {
			t.Fatalf("部分还款后的余额错误: %+v", account)
		}
	}
	request(t, "PATCH", "/accounts/"+debt.ID, map[string]bool{"archived": true}, http.StatusConflict, nil)
	repay(80000)
	var archived accountEnvelope
	request(t, "PATCH", "/accounts/"+debt.ID, map[string]bool{"archived": true}, http.StatusOK, &archived)
	if !archived.Account.Archived || archived.Account.BalanceMinor != 0 {
		t.Fatalf("个人欠账结清后未归档: %+v", archived.Account)
	}
	var report Report
	request(t, "GET", "/reports", nil, http.StatusOK, &report)
	if report.Summary != (Summary{}) {
		t.Fatalf("借款或还款计入收支统计: %+v", report.Summary)
	}
}
