package ledger

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestImportPostingDelta(t *testing.T) {
	for _, tc := range []struct {
		kind, account, from, to string
		amount, debit           int64
		want                    map[string]int64
	}{
		{"expense", "bank", "", "", 100, 0, map[string]int64{"bank": -100}},
		{"refund", "credit", "", "", 35, 0, map[string]int64{"credit": 35}},
		{"transfer", "", "bank", "credit", 100, 700, map[string]int64{"bank": -700, "credit": 100}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			entry := Transaction{TransactionInput: TransactionInput{Kind: tc.kind, AccountID: tc.account,
				FromAccountID: tc.from, ToAccountID: tc.to, AmountMinor: tc.amount}, DebitAmountMinor: tc.debit}
			got := make(map[string]int64)
			importPostingDelta(entry, func(account string, amount int64) { got[account] += amount })
			for account, amount := range tc.want {
				if got[account] != amount {
					t.Fatalf("账户 %s 变动 %d，期望 %d", account, got[account], amount)
				}
			}
		})
	}
}

func TestLedgerImportRoundTrip(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC) }
	opening := int64(350000)
	bank, err := svc.CreateAccount(ctx, user, AccountInput{
		Name: "借记卡", Preset: "bank_card", OpeningDate: "2026-11-10", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatal(err)
	}
	categories, err := svc.Categories(ctx, user, "expense", false)
	if err != nil || len(categories.Categories) < 2 {
		t.Fatalf("获取分类: %v", err)
	}
	manual, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-11-24", AmountMinor: 10000, Note: "手写备注",
		AccountID: bank.ID, CategoryID: categories.Categories[0].ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	hash := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	row := ImportRow{Key: hash("微信原单"), Digest: hash("金额100"), Currency: "CNY",
		Selected: true, Input: manual.TransactionInput}
	row.Input.Note, row.Input.CategoryID = "微信导入备注", categories.Categories[1].ID

	preview := func(batch ImportBatch) ImportPreview {
		t.Helper()
		p, err := svc.PreviewImport(ctx, user, batch)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	commit := func(batch ImportBatch, token, operation string, want ImportResult) {
		t.Helper()
		result, err := svc.CommitImport(ctx, user, operation, token, batch)
		if err != nil || result != want {
			t.Fatalf("提交结果 %+v，期望 %+v，错误 %v", result, want, err)
		}
	}
	batch := ImportBatch{Rows: []ImportRow{row}}
	p := preview(batch)
	if p.Rows[0].Status != "match" || p.Rows[0].Ready || len(p.Rows[0].Candidates) != 1 {
		t.Fatalf("手工流水应为待匹配项: %+v", p)
	}
	batch.Rows[0].Action, batch.Rows[0].TargetID, batch.Rows[0].ExpectedVersion = "link", manual.ID, manual.Version
	p = preview(batch)
	if len(p.Balances) != 1 || p.Balances[0].BeforeMinor != 340000 || p.Balances[0].AfterMinor != 340000 {
		t.Fatalf("只关联来源时余额不应变化: %+v", p.Balances)
	}
	operation := uuid.NewString()
	commit(batch, p.Token, operation, ImportResult{Linked: 1})
	commit(batch, p.Token, operation, ImportResult{Linked: 1})

	batch.Rows[0] = row
	if p := preview(batch); p.Rows[0].Status != "duplicate" {
		t.Fatalf("重传应跳过: %+v", p)
	}
	correction := manual.TransactionInput
	correction.AmountMinor = 10500
	corrected, err := svc.UpdateTransaction(ctx, user, manual.ID, manual.Version, correction)
	if err != nil {
		t.Fatal(err)
	}
	if p := preview(batch); p.Rows[0].Status != "update" || p.Rows[0].Ready {
		t.Fatalf("流水金额改变后，原账单仍应要求核对: %+v", p)
	}
	manual.Version = corrected.Version
	row.Input.AmountMinor, row.Digest = 11000, hash("金额110")
	batch.Rows[0] = row
	p = preview(batch)
	if p.Rows[0].Status != "update" || p.Rows[0].Ready {
		t.Fatalf("金额变更必须先确认: %+v", p)
	}
	batch.Rows[0].Action, batch.Rows[0].TargetID, batch.Rows[0].ExpectedVersion = "update", manual.ID, manual.Version
	batch.Closing = &ImportClosingBalance{bank.ID, "2026-11-24", 339000}
	p = preview(batch)
	if len(p.Balances) != 1 || p.Balances[0].AfterMinor != 339000 || p.Reconciliation.ProjectedMinor != 339000 {
		t.Fatalf("金额更新与银行对账应只扣差额: %+v", p)
	}
	commit(batch, p.Token, uuid.NewString(), ImportResult{Updated: 1})
	updated, err := svc.Transaction(ctx, user, manual.ID)
	if err != nil || updated.Transaction.AmountMinor != 11000 || updated.Transaction.Version != manual.Version+1 ||
		updated.Transaction.Note != manual.Note || updated.Transaction.CategoryID != manual.CategoryID {
		t.Fatalf("应在原记录保留备注和分类: %+v，错误 %v", updated, err)
	}

	refund := ImportRow{Key: hash("退款"), Digest: hash("退款金额"), Currency: cny, Selected: true, OriginalKey: row.Key,
		Input: TransactionInput{Kind: "refund", Date: "2026-12-01", AmountMinor: 3000, AccountID: bank.ID}}
	early := row
	early.Key, early.Input.Date = hash("期初前"), "2026-11-09"
	batch = ImportBatch{Rows: []ImportRow{refund, early}}
	p = preview(batch)
	if !p.Rows[0].Ready || p.Rows[1].Issue != "before_opening" || p.Balances[0].AfterMinor != 342000 {
		t.Fatalf("退款或期初校验错误: %+v", p)
	}
	added, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-05", AmountMinor: 1, AccountID: bank.ID, CategoryID: manual.CategoryID,
	})
	if err != nil || added.ID == "" {
		t.Fatal(err)
	}
	_, err = svc.CommitImport(ctx, user, uuid.NewString(), p.Token, batch)
	if errs.From(err).Code != "ledger_import_stale" {
		t.Fatalf("余额预览过期应返回冲突: %v", err)
	}
	commit(batch, preview(batch).Token, uuid.NewString(), ImportResult{Created: 1})
	detail, err := svc.Transaction(ctx, user, manual.ID)
	if err != nil || len(detail.Refunds) != 1 || detail.Refunds[0].AmountMinor != 3000 {
		t.Fatalf("应写入标准的跨月退款: %+v, %v", detail, err)
	}

	expense := ImportRow{Key: hash("同批原单"), Digest: hash("金额50"), Currency: cny, Selected: true,
		Input: TransactionInput{Kind: "expense", Date: "2026-12-06", AmountMinor: 5000, AccountID: bank.ID,
			CategoryID: manual.CategoryID}}
	firstRefund := ImportRow{Key: hash("同批退款一"), Digest: hash("同批退款一金额"), Currency: cny, Selected: true,
		OriginalKey: expense.Key, Input: TransactionInput{Kind: "refund", Date: "2026-12-07", AmountMinor: 3000, AccountID: bank.ID}}
	secondRefund := firstRefund
	secondRefund.Key = hash("同批退款二")
	batch = ImportBatch{Rows: []ImportRow{firstRefund, secondRefund, expense}}
	p = preview(batch)
	if !p.Rows[0].Ready || p.Rows[1].Issue != "refund_limit" || p.Rows[1].Ready || !p.Rows[2].Ready {
		t.Fatalf("应先匹配同批原支出并拦截累计超额退款: %+v", p)
	}
	commit(batch, p.Token, uuid.NewString(), ImportResult{Created: 2})
	list, err := svc.Transactions(ctx, user, TransactionFilter{Month: "2026-12"})
	if err != nil || list.Summary.NetExpenseMinor != -999 || len(list.Transactions) != 4 {
		t.Fatalf("导入后汇总未沿用现有交易规则: %+v, %v", list, err)
	}

	lastRefund, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "refund", Date: "2026-12-08", AmountMinor: 8000, OriginalExpenseID: manual.ID, AccountID: bank.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bankRefund := ImportRow{Key: hash("同一笔退款银行流水"), Digest: hash("银行退款金额"), Currency: cny,
		Selected: true, Input: lastRefund.TransactionInput}
	bankRefund.Input.CategoryID = ""
	batch = ImportBatch{Rows: []ImportRow{bankRefund}}
	p = preview(batch)
	if p.Rows[0].Status != "match" || len(p.Rows[0].Candidates) != 1 {
		t.Fatalf("已全额退款时仍可将已有退款关联到银行来源: %+v", p)
	}
	batch.Rows[0].Action, batch.Rows[0].TargetID, batch.Rows[0].ExpectedVersion = "link", lastRefund.ID, lastRefund.Version
	p = preview(batch)
	if len(p.Balances) != 1 || p.Balances[0].BeforeMinor != p.Balances[0].AfterMinor {
		t.Fatalf("关联退款不能重复增加余额: %+v", p.Balances)
	}
	commit(batch, p.Token, uuid.NewString(), ImportResult{Linked: 1})
}

func TestImportRefundUsesUpdatedExpense(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, userID+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC) }
	opening := int64(0)
	bank, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "借记卡", Preset: "bank_card", OpeningDate: "2026-11-10", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatal(err)
	}
	cats, err := svc.Categories(ctx, userID, "expense", false)
	if err != nil {
		t.Fatal(err)
	}
	hash := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	for _, tc := range []struct {
		name, refundDate string
		amount           int64
		wantReady        bool
		useID            bool
	}{
		{"updated amount", "2026-11-23", 150, true, false},
		{"updated date", "2026-11-21", 50, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := ImportRow{Key: hash(tc.name), Digest: hash("before"), Currency: cny, Selected: true, Action: "create",
				Input: TransactionInput{Kind: "expense", Date: "2026-11-20", AmountMinor: 100, AccountID: bank.ID,
					CategoryID: cats.Categories[0].ID}}
			initial := ImportBatch{Rows: []ImportRow{row}}
			p, err := svc.PreviewImport(ctx, userID, initial)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.CommitImport(ctx, userID, uuid.NewString(), p.Token, initial); err != nil {
				t.Fatal(err)
			}

			row.Digest, row.Input.Date, row.Input.AmountMinor = hash("after"), "2026-11-22", 200
			row.Action = ""
			batch := ImportBatch{Rows: []ImportRow{row}}
			p, err = svc.PreviewImport(ctx, userID, batch)
			if err != nil || p.Rows[0].Existing == nil {
				t.Fatalf("预览待更新原单: %+v, %v", p, err)
			}
			existing := p.Rows[0].Existing
			row.Action, row.TargetID, row.ExpectedVersion = "update", existing.ID, existing.Version

			refund := ImportRow{Key: hash(tc.name + " refund"), Digest: hash("refund"), Currency: cny,
				Selected: true, OriginalKey: row.Key, Input: TransactionInput{
					Kind: "refund", Date: tc.refundDate, AccountID: bank.ID, AmountMinor: tc.amount,
				}}
			if tc.useID {
				refund.OriginalKey, refund.Input.OriginalExpenseID = "", existing.ID
			}
			batch.Rows = []ImportRow{refund, row}
			p, err = svc.PreviewImport(ctx, userID, batch)
			if err != nil || p.Rows[0].Ready != tc.wantReady || !p.Rows[1].Ready {
				t.Fatalf("退款应使用同批原单更新，预览 %+v, %v", p, err)
			}
			result, err := svc.CommitImport(ctx, userID, uuid.NewString(), p.Token, batch)
			want := ImportResult{Updated: 1}
			if tc.wantReady {
				want.Created = 1
			}
			if err != nil || result != want {
				t.Fatalf("提交 %+v, %v，期望 %+v", result, err, want)
			}
		})
	}
}
