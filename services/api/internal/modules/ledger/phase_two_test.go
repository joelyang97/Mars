package ledger

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
	"github.com/joelabx/mars/services/api/migrations"
)

func TestTransferPreview(t *testing.T) {
	for _, tc := range []struct {
		name           string
		before, amount int64
		want           TransferPreview
		code           string
	}{
		{"部分还款", -20000, 10000, TransferPreview{Kind: "transfer", DebtBeforeMinor: 20000, DebtAfterMinor: 10000}, ""},
		{"超额还款", -20000, 25000, TransferPreview{Kind: "transfer", DebtBeforeMinor: 20000, OffsetAfterMinor: 5000}, ""},
		{"增加已有可抵扣余额", 100, 500, TransferPreview{Kind: "transfer", OffsetBeforeMinor: 100, OffsetAfterMinor: 600}, ""},
		{"金额超界", maxMinor, 1, TransferPreview{}, "ledger_amount_out_of_range"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := makeTransferPreview(tc.before, tc.amount)
			var code string
			if err != nil {
				code = string(errs.From(err).Code)
			}
			if got != tc.want || code != tc.code {
				t.Fatalf("预览结果 %+v，错误码 %q", got, code)
			}
		})
	}
}

func TestRefundLimits(t *testing.T) {
	refunds := []Transaction{
		{ID: "first", TransactionInput: TransactionInput{AmountMinor: 3000, Date: "2026-12-01"}},
		{ID: "second", TransactionInput: TransactionInput{AmountMinor: 2000, Date: "2026-12-02"}},
	}
	for _, tc := range []struct {
		name, date, exclude string
		maximum, amount     int64
		conflict            bool
	}{
		{"可一次退完", "2026-11-30", "", 6000, 1000, false},
		{"多退一分", "2026-11-30", "", 6000, 1001, true},
		{"编辑被替换的金额", "2026-11-30", "second", 6000, 3000, false},
		{"原支出后移到退款之后", "2026-12-02", "", 6000, 0, true},
		{"原支出与首笔退款同日", "2026-12-01", "", 5000, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkRefundLimits(TransactionInput{AmountMinor: tc.maximum, Date: tc.date}, refunds, tc.exclude, tc.amount)
			if (err != nil) != tc.conflict {
				t.Fatalf("退款上限校验结果: %v", err)
			}
		})
	}
}

func TestPhaseTwoMigrationPreservesPhaseOneLedger(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	sqlDB := stdlib.OpenDB(*pool.Config().ConnConfig)
	t.Cleanup(func() { sqlDB.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	user, book, account, category, transaction, operation := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, user, "ledger-upgrade@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO ledger_books (id, user_id) VALUES ($1::uuid, $2::uuid)`, book, user)
	mustExec(`INSERT INTO ledger_accounts (id, book_id, name, preset, opening_date, opening_balance_minor)
		VALUES ($1::uuid, $2::uuid, '现金', 'cash', '2026-11-01', 10000)`, account, book)
	mustExec(`INSERT INTO ledger_categories (id, book_id, name, kind) VALUES ($1::uuid, $2::uuid, '餐饮', 'expense')`, category, book)
	mustExec(`INSERT INTO ledger_transactions (id, book_id, account_id, category_id, kind, day, amount_minor, created_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, 'expense', '2026-11-29', 2800, '2026-11-29T06:30:00Z')`,
		transaction, book, account, category)

	// 固定第一阶段写入的字段顺序与响应，避免升级后将旧重试当成新请求。
	legacyInput := fmt.Sprintf(`{"kind":"expense","date":"2026-11-29","amountMinor":2800,"accountId":%q,"categoryId":%q,"note":""}`, account, category)
	hash := sha256.Sum256([]byte(legacyInput))
	legacyResponse := fmt.Sprintf(`{"id":%q,"version":1,"createdAt":"2026-11-29T06:30:00Z",%s`, transaction, legacyInput[1:])
	mustExec(`INSERT INTO ledger_transaction_operations (book_id, operation_id, request_hash, response)
		VALUES ($1::uuid, $2::uuid, $3, $4::jsonb)`, book, operation, hash[:], legacyResponse)
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }
	var input TransactionInput
	if err := json.Unmarshal([]byte(legacyInput), &input); err != nil {
		t.Fatal(err)
	}
	replay, err := svc.CreateTransaction(ctx, user, operation, input)
	if err != nil || replay.ID != transaction || replay.Version != 1 {
		t.Fatalf("升级后重试旧交易: %+v, %v", replay, err)
	}
	list, err := svc.Transactions(ctx, user, TransactionFilter{Month: "2026-11"})
	if err != nil || len(list.Transactions) != 1 || !reflect.DeepEqual(list.Transactions[0], replay) || list.Summary.NetExpenseMinor != 2800 {
		t.Fatalf("升级后历史流水错误: %+v, %v", list, err)
	}
	budget, err := svc.Budget(ctx, user, "2026-11")
	if err != nil || budget.BudgetFundsMinor != 7200 || len(budget.Categories) != 1 || budget.Categories[0].AvailableMinor != -2800 {
		t.Fatalf("升级后历史预算错误: %+v, %v", budget, err)
	}
}

func TestLedgerTransferRefundAndArchive(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, userID+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }
	makeAccount := func(name, preset string, amount int64) Account {
		t.Helper()
		a, err := svc.CreateAccount(ctx, userID, AccountInput{Name: name, Preset: preset, OpeningDate: "2026-11-01", OpeningAmountMinor: &amount})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	bank := makeAccount("银行卡", "bank_card", 60000)
	credit := makeAccount("京东白条", "jd_baitiao", 0)
	categories, err := svc.Categories(ctx, userID, "expense", false)
	if err != nil {
		t.Fatal(err)
	}
	food := categories.Categories[0].ID
	transport := categories.Categories[1].ID
	fee := categories.Categories[3].ID
	mux := http.NewServeMux()
	NewHandler(svc).Register(mux, func(h http.Handler) http.Handler { return h })
	request := func(method, path string, body any, status int, out any) []byte {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/ledger"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(authn.WithPrincipal(ctx, &authn.Principal{UserID: userID}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: HTTP %d，期望 %d: %s", method, path, rec.Code, status, rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Body.Bytes()
	}
	create := func(in TransactionInput, operationID string) Transaction {
		t.Helper()
		var out transactionEnvelope
		request(http.MethodPost, "/transactions", struct {
			OperationID string `json:"operationId"`
			TransactionInput
		}{operationID, in}, http.StatusCreated, &out)
		return out.Transaction
	}
	update := func(tx Transaction, in TransactionInput, status int) {
		t.Helper()
		request(http.MethodPatch, "/transactions/"+tx.ID, struct {
			Version int64 `json:"expectedVersion"`
			TransactionInput
		}{tx.Version, in}, status, nil)
	}
	order := create(TransactionInput{Kind: "expense", Date: "2026-11-29", AccountID: credit.ID, CategoryID: food, AmountMinor: 35000}, uuid.NewString())
	transfer := TransactionInput{Kind: "transfer", Date: "2026-12-01", FromAccountID: bank.ID, ToAccountID: credit.ID, AmountMinor: 40000}
	var preview TransferPreview
	request(http.MethodPost, "/transactions/preview", transfer, http.StatusOK, &preview)
	if preview.DebtBeforeMinor != 35000 || preview.OffsetAfterMinor != 5000 {
		t.Fatalf("预览错误: %+v", preview)
	}
	request(http.MethodPost, "/transactions/preview", map[string]any{
		"kind": "transfer", "date": "2026-12-01", "fromAccountId": bank.ID, "toAccountId": credit.ID, "amountMinor": 10000, "categoryId": nil,
	}, http.StatusBadRequest, nil)
	transfer.AmountMinor = 10000
	repayment := create(transfer, uuid.NewString())
	if repayment.AccountID != "" || repayment.CategoryID != "" || repayment.ToAccountID != credit.ID {
		t.Fatalf("转账记录错误: %+v", repayment)
	}
	create(TransactionInput{Kind: "expense", Date: "2026-12-01", AccountID: bank.ID, CategoryID: fee, AmountMinor: 500}, uuid.NewString())
	var monthly TransactionList
	request(http.MethodGet, "/transactions?accountId="+bank.ID, nil, http.StatusOK, &monthly)
	if len(monthly.Transactions) != 2 || monthly.Summary.NetExpenseMinor != 500 {
		t.Fatalf("本金或手续费统计错误: %+v", monthly)
	}
	request(http.MethodGet, "/transactions?accountId="+credit.ID+"&kind=transfer", nil, http.StatusOK, &monthly)
	if len(monthly.Transactions) != 1 || monthly.Transactions[0].ID != repayment.ID || monthly.Summary != (Summary{}) {
		t.Fatalf("转入账户筛选错误: %+v", monthly)
	}
	var accounts AccountList
	request(http.MethodGet, "/accounts", nil, http.StatusOK, &accounts)
	if accounts.Totals != (AccountTotals{AssetTotalMinor: 49500, CreditDebtMinor: 25000}) {
		t.Fatalf("白条本金及手续费余额错误: %+v", accounts.Totals)
	}
	request(http.MethodPatch, "/accounts/"+credit.ID, map[string]bool{"archived": true}, http.StatusConflict, nil)
	refundInput := TransactionInput{Kind: "refund", Date: "2026-12-02", AccountID: bank.ID, OriginalExpenseID: order.ID, AmountMinor: 3000}
	operation := uuid.NewString()
	refund := create(refundInput, operation)
	if repeat := create(refundInput, operation); !reflect.DeepEqual(repeat, refund) || refund.CategoryID != food {
		t.Fatalf("退款重试或分类错误: %+v %+v", repeat, refund)
	}
	updateInput := order.TransactionInput
	updateInput.AmountMinor = 2999
	update(order, updateInput, http.StatusConflict)
	updateInput.AmountMinor = order.AmountMinor
	updateInput.Date = "2026-12-03"
	update(order, updateInput, http.StatusConflict)
	request(http.MethodDelete, "/transactions/"+order.ID, map[string]int64{"expectedVersion": 1}, http.StatusConflict, nil)
	updateInput.Date = order.Date
	updateInput.CategoryID = transport
	update(order, updateInput, http.StatusOK)
	var detail TransactionDetail
	request(http.MethodGet, "/transactions/"+order.ID, nil, http.StatusOK, &detail)
	if len(detail.Refunds) != 1 || detail.Refunds[0].ID != refund.ID || detail.Refunds[0].CategoryID != transport {
		t.Fatalf("关联退款未随原支出分类更新: %+v", detail)
	}
	request(http.MethodGet, "/transactions?month=2026-11&categoryId="+transport, nil, http.StatusOK, &monthly)
	if monthly.Summary.NetExpenseMinor != 35000 {
		t.Fatalf("原支出月错误: %+v", monthly)
	}
	request(http.MethodGet, "/transactions?categoryId="+transport, nil, http.StatusOK, &monthly)
	if monthly.Summary != (Summary{NetExpenseMinor: -3000, NetIncomeMinor: 3000}) {
		t.Fatalf("退款到账月错误: %+v", monthly)
	}
	transfer.AmountMinor = 25000
	transfer.Date = "2026-12-03"
	create(transfer, uuid.NewString())
	request(http.MethodPatch, "/accounts/"+credit.ID, map[string]bool{"archived": true}, http.StatusOK, nil)
	request(http.MethodGet, "/accounts", nil, http.StatusOK, &accounts)
	if len(accounts.Accounts) != 1 {
		t.Fatalf("已结清归档账户仍在默认列表: %+v", accounts)
	}
	refundInput.AccountID = credit.ID
	refundInput.AmountMinor = 1500
	create(refundInput, uuid.NewString())
	request(http.MethodGet, "/accounts", nil, http.StatusOK, &accounts)
	if len(accounts.Accounts) != 2 || !accounts.Accounts[1].Archived || accounts.Accounts[1].BalanceMinor != 1500 {
		t.Fatalf("原路退款后未显示归档账户余额: %+v", accounts)
	}
	refundInput.AmountMinor = 20000
	refundInput.AccountID = bank.ID
	var jobs sync.WaitGroup
	outcomes := make(chan string, 2)
	for range 2 {
		jobs.Go(func() {
			_, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), refundInput)
			if err == nil {
				outcomes <- "ok"
				return
			}
			outcomes <- string(errs.From(err).Code)
		})
	}
	jobs.Wait()
	close(outcomes)
	count := make(map[string]int)
	for result := range outcomes {
		count[result]++
	}
	if count["ok"] != 1 || count["ledger_refund_conflict"] != 1 {
		t.Fatalf("并发退款校验错误: %+v", count)
	}
	var restored accountEnvelope
	request(http.MethodPatch, "/accounts/"+credit.ID, map[string]bool{"archived": false}, http.StatusOK, &restored)
	if restored.Account.Archived || restored.Account.BalanceMinor != 1500 {
		t.Fatalf("恢复账户未保留余额: %+v", restored)
	}
	if err := auth.NewRepo(pool).DeleteUser(ctx, userID); err != nil {
		t.Fatalf("关联退款阻止了账号级联清理: %v", err)
	}
}
