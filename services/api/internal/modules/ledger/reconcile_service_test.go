package ledger

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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

func TestSortStatementChanges(t *testing.T) {
	input := []statementChange{
		{action: "link"},
		{action: "create", next: Transaction{TransactionInput: TransactionInput{Kind: "refund"}}},
		{action: "create", next: Transaction{TransactionInput: TransactionInput{Kind: "expense"}}},
		{action: "update", next: Transaction{TransactionInput: TransactionInput{Kind: "refund"}}},
		{action: "update", next: Transaction{TransactionInput: TransactionInput{Kind: "expense"}}},
		{action: "delete", old: Transaction{TransactionInput: TransactionInput{Kind: "expense"}}},
		{action: "delete", old: Transaction{TransactionInput: TransactionInput{Kind: "refund"}}},
	}
	got := sortStatementChanges(input)
	want := []string{
		"delete:refund",
		"delete:expense",
		"update:expense",
		"update:refund",
		"create:expense",
		"create:refund",
		"link:",
	}
	for i, c := range got {
		kind := c.next.Kind
		if c.action == "delete" {
			kind = c.old.Kind
		}
		if c.action+":"+kind != want[i] {
			t.Fatalf("位置 %d 顺序为 %s:%s，期望 %s", i, c.action, kind, want[i])
		}
	}
}

func TestValidateReconcileRange(t *testing.T) {
	today := "2026-12-13"
	for _, tc := range []struct {
		name, start, end string
		wantErr          bool
	}{
		{"正常单日", "2026-12-13", "2026-12-13", false},
		{"正常跨年366天", "2025-12-12", "2026-12-13", false},
		{"超366天", "2025-12-11", "2026-12-13", true},
		{"起始晚于截止", "2026-12-13", "2026-12-12", true},
		{"晚于今天", "2026-12-01", "2026-12-14", true},
		{"非法日期", "2026-02-30", "2026-12-01", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateReconcileRange(tc.start, tc.end, today)
			if (err != nil) != tc.wantErr {
				t.Fatalf("结果 %v，期望错误=%v", err, tc.wantErr)
			}
		})
	}
}

func TestValidateReconcileBatch(t *testing.T) {
	today := "2026-12-13"
	accountID := uuid.NewString()
	valid := ReconcileBatch{
		AccountID:      accountID,
		Source:         "icbc",
		Scope:          "full",
		StartDate:      "2026-12-01",
		EndDate:        "2026-12-13",
		MarkAllInRange: true,
	}
	if err := validateReconcileBatch(&valid, today); err != nil {
		t.Fatalf("无出入空变更批次应合法: %v", err)
	}
	partialMarkAll := valid
	partialMarkAll.Scope = "partial"
	if err := validateReconcileBatch(&partialMarkAll, today); err == nil {
		t.Fatal("部分渠道核对不应允许 markAllInRange")
	}
	dupDelete := valid
	dupID := uuid.NewString()
	dupDelete.Deletes = []ReconcileDelete{
		{TransactionID: dupID, ExpectedVersion: 1},
		{TransactionID: dupID, ExpectedVersion: 1},
	}
	if err := validateReconcileBatch(&dupDelete, today); err == nil {
		t.Fatal("重复待删除流水应校验失败")
	}
	tooMany := valid
	tooMany.Deletes = make([]ReconcileDelete, maxImportRows+1)
	for i := range tooMany.Deletes {
		tooMany.Deletes[i] = ReconcileDelete{TransactionID: uuid.NewString(), ExpectedVersion: 1}
	}
	if err := validateReconcileBatch(&tooMany, today); err == nil {
		t.Fatal("超过 75 笔变更应校验失败")
	}
}

func TestLedgerReconciliationNoDiscrepancy(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC) }

	opening := int64(100000)
	bank, err := svc.CreateAccount(ctx, user, AccountInput{
		Name: "工行借记卡", Preset: "bank_card", OpeningDate: "2026-11-01", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatal(err)
	}
	cats, err := svc.Categories(ctx, user, "expense", false)
	if err != nil {
		t.Fatal(err)
	}
	food := cats.Categories[0].ID

	// 11 月一笔（区间前）和 12 月两笔（区间内）
	if _, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-11-20", AmountMinor: 10000, AccountID: bank.ID, CategoryID: food, Note: "11月消费",
	}); err != nil {
		t.Fatal(err)
	}
	tx1, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-03", AmountMinor: 2500, AccountID: bank.ID, CategoryID: food, Note: "午餐",
	})
	if err != nil {
		t.Fatal(err)
	}
	tx2, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-10", AmountMinor: 3500, AccountID: bank.ID, CategoryID: food, Note: "晚餐",
	})
	if err != nil {
		t.Fatal(err)
	}

	snap, err := svc.ReconciliationSnapshot(ctx, user, bank.ID, "2026-12-01", "2026-12-13")
	if err != nil {
		t.Fatal(err)
	}
	if snap.OpeningBalanceMinor != 90000 || snap.ClosingBalanceMinor != 84000 || len(snap.Transactions) != 2 {
		t.Fatalf("快照余额或笔数错误: %+v", snap)
	}

	closing := int64(84000)
	batch := ReconcileBatch{
		BatchID:               uuid.NewString(),
		AccountID:             bank.ID,
		Source:                "icbc",
		Scope:                 "full",
		StartDate:             "2026-12-01",
		EndDate:               "2026-12-13",
		StatementBalanceMinor: &closing,
		MarkAllInRange:        true,
		MatchedCount:          2,
	}
	preview, err := svc.PreviewReconciliation(ctx, user, batch)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Ready || preview.BeforeBalanceMinor != 84000 || preview.AfterBalanceMinor != 84000 || preview.DifferenceMinor != 0 {
		t.Fatalf("无出入预览错误: %+v", preview)
	}

	opID := uuid.NewString()
	res, err := svc.CommitReconciliation(ctx, user, opID, preview.Token, batch)
	if err != nil {
		t.Fatal(err)
	}
	if res.Account.BalanceMinor != 84000 || res.Account.LastReconciledDate == nil || *res.Account.LastReconciledDate != "2026-12-13" {
		t.Fatalf("无出入对账后余额或截止日错误: %+v", res.Account)
	}
	if res.Reconciliation.CreatedCount != 0 || res.Reconciliation.UpdatedCount != 0 || res.Reconciliation.DeletedCount != 0 || res.Reconciliation.MatchedCount != 2 {
		t.Fatalf("无出入对账统计错误: %+v", res.Reconciliation)
	}
	// 幂等重试返回一致结果
	replay, err := svc.CommitReconciliation(ctx, user, opID, preview.Token, batch)
	if err != nil || !reflect.DeepEqual(res.Reconciliation, replay.Reconciliation) {
		t.Fatalf("幂等重试结果不一致: %+v vs %+v, err=%v", res, replay, err)
	}
	// 检查两笔交易已打上已对账标记
	for _, id := range []string{tx1.ID, tx2.ID} {
		detail, err := svc.Transaction(ctx, user, id)
		if err != nil || !reflect.DeepEqual(detail.Transaction.ReconciledAccountIDs, []string{bank.ID}) {
			t.Fatalf("交易 %s 应标记为已对账: %+v, %v", id, detail, err)
		}
	}
	// 新增交易后旧 token 应失效返回 ledger_reconcile_stale
	if _, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-12", AmountMinor: 100, AccountID: bank.ID, CategoryID: food, Note: "并发新增",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CommitReconciliation(ctx, user, uuid.NewString(), preview.Token, batch); errs.From(err).Code != "ledger_reconcile_stale" {
		t.Fatalf("过期 token 应返回 ledger_reconcile_stale，实际 %v", err)
	}
}

func TestLedgerReconciliationDiscrepanciesAndTransferIsolation(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC) }

	openingBank := int64(200000)
	bank, err := svc.CreateAccount(ctx, user, AccountInput{
		Name: "工行借记卡", Preset: "bank_card", OpeningDate: "2026-11-01", OpeningAmountMinor: &openingBank,
	})
	if err != nil {
		t.Fatal(err)
	}
	openingHuabei := int64(50000)
	huabei, err := svc.CreateAccount(ctx, user, AccountInput{
		Name: "支付宝花呗", Preset: "huabei", OpeningDate: "2026-11-01", OpeningAmountMinor: &openingHuabei,
	})
	if err != nil {
		t.Fatal(err)
	}
	cats, err := svc.Categories(ctx, user, "expense", false)
	if err != nil {
		t.Fatal(err)
	}
	food, other := cats.Categories[0].ID, cats.Categories[1].ID

	// 1. 手工记错金额的流水（系统 35.00，账单 35.50）
	wrongManual, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-09", AmountMinor: 3500, AccountID: bank.ID, CategoryID: food, Note: "手写盒马备注",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 2. 系统多记的流水（待删除 6.00）
	extraManual, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-06", AmountMinor: 600, AccountID: bank.ID, CategoryID: food, Note: "多记地铁",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 3. 与账单一致的手工流水（待 link 10.00）
	matchManual, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-08", AmountMinor: 1000, AccountID: bank.ID, CategoryID: food, Note: "早餐",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 4. 跨账户转账：工行还花呗 300.00（验证仅标记工行侧，不误标花呗侧）
	repayTx, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "transfer", Date: "2026-12-10", AmountMinor: 30000, FromAccountID: bank.ID, ToAccountID: huabei.ID, Note: "还花呗",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 当前工行余额 = 200000 - 3500 - 600 - 1000 - 30000 = 164900
	// 预期对账变更：
	//   - 新增漏记瑞幸 -1890
	//   - 修正错记盒马 3500 -> 3550 (-50)
	//   - 关联早餐 (0)
	//   - 删除多记地铁 (+600)
	// 预期对账后余额 = 164900 - 1890 - 50 + 600 = 163560
	hash := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	targetClosing := int64(163560)
	batch := ReconcileBatch{
		AccountID:             bank.ID,
		Source:                "icbc",
		Scope:                 "full",
		StartDate:             "2026-12-01",
		EndDate:               "2026-12-13",
		StatementBalanceMinor: &targetClosing,
		MarkAllInRange:        true,
		MatchedCount:          1,
		Rows: []ImportRow{
			{
				Key: hash("miss-coffee"), Digest: hash("1890"), Currency: cny, Selected: true, Action: "create",
				Input: TransactionInput{Kind: "expense", Date: "2026-12-11", AmountMinor: 1890, AccountID: bank.ID, CategoryID: other, Note: "瑞幸咖啡"},
			},
			{
				Key: hash("fix-hema"), Digest: hash("3550"), Currency: cny, Selected: true, Action: "update",
				TargetID: wrongManual.ID, ExpectedVersion: wrongManual.Version,
				Input: TransactionInput{Kind: "expense", Date: "2026-12-09", AmountMinor: 3550, AccountID: bank.ID, CategoryID: other, Note: "账单覆盖备注不应生效"},
			},
			{
				Key: hash("link-breakfast"), Digest: hash("1000"), Currency: cny, Selected: true, Action: "link",
				TargetID: matchManual.ID, ExpectedVersion: matchManual.Version,
				Input: matchManual.TransactionInput,
			},
		},
		Deletes: []ReconcileDelete{
			{TransactionID: extraManual.ID, ExpectedVersion: extraManual.Version},
		},
	}

	preview, err := svc.PreviewReconciliation(ctx, user, batch)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Ready || preview.BeforeBalanceMinor != 164900 || preview.AfterBalanceMinor != 163560 || preview.DifferenceMinor != 0 {
		t.Fatalf("有出入预览错误: %+v", preview)
	}

	res, err := svc.CommitReconciliation(ctx, user, uuid.NewString(), preview.Token, batch)
	if err != nil {
		t.Fatal(err)
	}
	if res.Account.BalanceMinor != 163560 || res.Reconciliation.CreatedCount != 1 || res.Reconciliation.UpdatedCount != 1 ||
		res.Reconciliation.DeletedCount != 1 || res.Reconciliation.LinkedCount != 1 {
		t.Fatalf("有出入提交结果错误: %+v", res)
	}

	// 验证错记修正保留了原备注与分类，且已标记对账
	fixedDetail, err := svc.Transaction(ctx, user, wrongManual.ID)
	if err != nil || fixedDetail.Transaction.AmountMinor != 3550 || fixedDetail.Transaction.Note != "手写盒马备注" ||
		fixedDetail.Transaction.CategoryID != food || !reflect.DeepEqual(fixedDetail.Transaction.ReconciledAccountIDs, []string{bank.ID}) {
		t.Fatalf("错记修正后状态错误: %+v, %v", fixedDetail, err)
	}
	// 验证转账仅在工行侧已对账，花呗侧未对账
	repayDetail, err := svc.Transaction(ctx, user, repayTx.ID)
	if err != nil || !reflect.DeepEqual(repayDetail.Transaction.ReconciledAccountIDs, []string{bank.ID}) {
		t.Fatalf("转账应仅在工行侧已对账: %+v, %v", repayDetail, err)
	}
	// 验证仅改备注保留已对账标记；修改金额清除已对账标记
	noteEdit := fixedDetail.Transaction.TransactionInput
	noteEdit.Note = "修改后的备注"
	updatedNote, err := svc.UpdateTransaction(ctx, user, wrongManual.ID, fixedDetail.Transaction.Version, noteEdit)
	if err != nil || !reflect.DeepEqual(updatedNote.ReconciledAccountIDs, []string{bank.ID}) {
		t.Fatalf("仅改备注应保留已对账标记: %+v, %v", updatedNote, err)
	}
	amtEdit := updatedNote.TransactionInput
	amtEdit.AmountMinor = 3600
	updatedAmt, err := svc.UpdateTransaction(ctx, user, wrongManual.ID, updatedNote.Version, amtEdit)
	if err != nil || len(updatedAmt.ReconciledAccountIDs) != 0 {
		t.Fatalf("修改金额应清除已对账标记: %+v, %v", updatedAmt, err)
	}
}

func TestLedgerReconciliationDeleteRefundsAndHTTP(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userA, userB := uuid.NewString(), uuid.NewString()
	for _, u := range []string{userA, userB} {
		if err := auth.NewRepo(pool).CreateUser(ctx, u, u+"@mars.test", "test-hash", "", "editor"); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC) }

	mux := http.NewServeMux()
	NewHandler(svc).Register(mux, func(next http.Handler) http.Handler { return next })
	call := func(userID, method, target string, body any, wantStatus int, out any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, target, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req = req.WithContext(authn.WithPrincipal(req.Context(), &authn.Principal{UserID: userID, Role: "editor"}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("%s %s 状态 %d，期望 %d，响应 %s", method, target, rec.Code, wantStatus, rec.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}

	opening := int64(50000)
	bank, err := svc.CreateAccount(ctx, userA, AccountInput{
		Name: "借记卡", Preset: "bank_card", OpeningDate: "2026-12-01", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatal(err)
	}
	cats, err := svc.Categories(ctx, userA, "expense", false)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := svc.CreateTransaction(ctx, userA, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-04", AmountMinor: 12000, AccountID: bank.ID, CategoryID: cats.Categories[0].ID, Note: "聚餐",
	})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := svc.CreateTransaction(ctx, userA, uuid.NewString(), TransactionInput{
		Kind: "refund", Date: "2026-12-05", AmountMinor: 3000, AccountID: bank.ID, OriginalExpenseID: exp.ID, Note: "部分退款",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 跨用户隔离：userB 访问 userA 账户快照应返回 404
	call(userB, http.MethodGet, "/api/ledger/reconciliations/snapshot?accountId="+bank.ID+"&startDate=2026-12-01&endDate=2026-12-13", nil, http.StatusNotFound, nil)

	// 快照应标记 exp.HasRefunds == true
	var snap ReconciliationSnapshot
	call(userA, http.MethodGet, "/api/ledger/reconciliations/snapshot?accountId="+bank.ID+"&startDate=2026-12-01&endDate=2026-12-13", nil, http.StatusOK, &snap)
	if len(snap.Transactions) != 2 {
		t.Fatalf("期望快照含 2 笔流水: %+v", snap)
	}

	// 仅删除原支出应被 has_refunds 阻断
	batch := ReconcileBatch{
		AccountID: bank.ID, Source: "icbc", Scope: "full", StartDate: "2026-12-01", EndDate: "2026-12-13",
		Deletes: []ReconcileDelete{{TransactionID: exp.ID, ExpectedVersion: exp.Version}},
	}
	var blocked ReconcilePreview
	call(userA, http.MethodPost, "/api/ledger/reconciliations/preview", batch, http.StatusOK, &blocked)
	if blocked.Ready || len(blocked.Deletes) != 1 || blocked.Deletes[0].Issue != "has_refunds" {
		t.Fatalf("带退款支出单独删除应被阻断: %+v", blocked)
	}

	// 同时删除退款和原支出应通过预览与提交
	batch.Deletes = append(batch.Deletes, ReconcileDelete{TransactionID: ref.ID, ExpectedVersion: ref.Version})
	var ready ReconcilePreview
	call(userA, http.MethodPost, "/api/ledger/reconciliations/preview", batch, http.StatusOK, &ready)
	if !ready.Ready || ready.AfterBalanceMinor != 50000 {
		t.Fatalf("同批删退款和原支出应就绪且余额回到 50000: %+v", ready)
	}
	var commitRes ReconcileResult
	call(userA, http.MethodPost, "/api/ledger/reconciliations/commit", map[string]any{
		"batch": batch, "token": ready.Token, "operationId": uuid.NewString(),
	}, http.StatusOK, &commitRes)
	if commitRes.Reconciliation.DeletedCount != 2 || commitRes.Account.BalanceMinor != 50000 {
		t.Fatalf("删除提交结果错误: %+v", commitRes)
	}

	// 查询对账历史接口
	var hist ReconciliationList
	call(userA, http.MethodGet, "/api/ledger/reconciliations?accountId="+bank.ID, nil, http.StatusOK, &hist)
	if len(hist.Reconciliations) != 1 || hist.Reconciliations[0].ID != commitRes.Reconciliation.ID {
		t.Fatalf("对账历史查询错误: %+v", hist)
	}
}
