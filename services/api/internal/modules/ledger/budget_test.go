package ledger

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestBudgetMovementRules(t *testing.T) {
	source, target := "source", "target"
	for _, tc := range []struct {
		name, kind                    string
		unassigned, available, amount int64
		archived, wantConflict        bool
	}{
		{name: "reject excess allocation", kind: "allocate", unassigned: 50000, amount: 50100, wantConflict: true},
		{name: "only positive remainder consumes unassigned funds", kind: "allocate", unassigned: 200, available: -500, amount: 700},
		{name: "funding gap blocks even an allocation below zero", kind: "allocate", unassigned: -1, available: -500, amount: 400, wantConflict: true},
		{name: "overspending already reduced actual funds", kind: "cover_overspending", available: -500, amount: 500, archived: true},
		{name: "conflict when overspending amount changed", kind: "cover_overspending", available: -500, amount: 400, wantConflict: true},
		{name: "move into overspending while in funding gap", kind: "move", unassigned: -700, available: -500, amount: 500},
		{name: "no positive allocation to archived target", kind: "move", available: -500, amount: 501, archived: true, wantConflict: true},
		{name: "source does not have enough to return", kind: "return", amount: 1001, wantConflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := Budget{UnassignedMinor: tc.unassigned, Categories: []BudgetCategory{
				{CategoryID: source, AvailableMinor: 1000, Archived: true},
				{CategoryID: target, AvailableMinor: tc.available, Archived: tc.archived},
			}}
			in := BudgetMovementInput{Kind: tc.kind, AmountMinor: tc.amount}
			if tc.kind == "move" || tc.kind == "return" {
				in.FromCategoryID = &source
			}
			if tc.kind != "return" {
				in.ToCategoryID = &target
			}
			err := validateBudgetMovement(budget, in)
			if (!tc.wantConflict && err != nil) || (tc.wantConflict && (err == nil || errs.From(err).Code != "ledger_budget_conflict")) {
				t.Fatalf("validateBudgetMovement() = %v, want conflict %v", err, tc.wantConflict)
			}
		})
	}
}

func TestBudgetReplayWithCreditOffsetAndCarryover(t *testing.T) {
	note := "food"
	h := budgetHistory{
		openings: []budgetOpening{
			{accountID: "cash", date: "2026-11-01", balance: 100000},
			{accountID: "credit", credit: true, date: "2026-11-01"},
		},
		categories: []Category{{ID: note}, {ID: "transport"}},
		transactions: []Transaction{
			{ID: "purchase", TransactionInput: TransactionInput{Kind: "expense", Date: "2026-11-01", AccountID: "cash", CategoryID: "transport", AmountMinor: 6000}},
			{ID: "refund", TransactionInput: TransactionInput{Kind: "refund", Date: "2026-12-01", AccountID: "credit", CategoryID: "transport", OriginalExpenseID: "purchase", AmountMinor: 3000}},
			{ID: "creditPurchase", TransactionInput: TransactionInput{Kind: "expense", Date: "2026-12-02", AccountID: "credit", CategoryID: note, AmountMinor: 4000}},
		},
		movements: []BudgetMovement{{BudgetMovementInput: BudgetMovementInput{Month: "2026-11", ToCategoryID: &note, AmountMinor: 20000}}},
	}
	budget, entries, err := h.calculate(Budget{Month: "2026-12", AsOfDate: "2026-12-03"}, note)
	if err != nil {
		t.Fatal(err)
	}
	food, _ := budget.category(note)
	transport, _ := budget.category("transport")
	if budget.BudgetFundsMinor != 93000 || budget.UnassignedMinor != 74000 ||
		food.CarryoverMinor != 20000 || food.AvailableMinor != 19000 || transport.AvailableMinor != 0 {
		t.Fatalf("incorrect carryover, credit funds or offset: %+v", budget)
	}
	if len(entries) != 1 || entries[0].TransactionID != "creditPurchase" || entries[0].BudgetUsedMinor != 1000 {
		t.Fatalf("incorrect activity: %+v", entries)
	}
}

func TestLedgerBudgetMovementHistoryAndArchive(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	users := auth.NewRepo(pool)
	if err := users.CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	openAccount := func(preset string, balance int64) Account {
		t.Helper()
		a, err := svc.CreateAccount(ctx, user, AccountInput{Name: preset, Preset: preset,
			OpeningDate: "2026-11-01", OpeningAmountMinor: &balance})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	cash := openAccount("cash", 100000)
	credit := openAccount("huabei", 0)
	categories, err := svc.Categories(ctx, user, "expense", false)
	if err != nil {
		t.Fatal(err)
	}
	food, transport, rent := categories.Categories[0].ID, categories.Categories[1].ID, categories.Categories[2].ID
	read := func(month string) Budget {
		t.Helper()
		b, err := svc.Budget(ctx, user, month)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	move := func(operation, month, kind string, amount int64, from, to *string) BudgetMovement {
		t.Helper()
		m, err := svc.CreateBudgetMovement(ctx, user, operation, BudgetMovementInput{
			Month: month, Kind: kind, AmountMinor: amount, FromCategoryID: from, ToCategoryID: to})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	create := func(in TransactionInput) Transaction {
		t.Helper()
		txn, err := svc.CreateTransaction(ctx, user, uuid.NewString(), in)
		if err != nil {
			t.Fatal(err)
		}
		return txn
	}
	assertCode := func(err error, code errs.Code) {
		t.Helper()
		if err == nil || errs.From(err).Code != code {
			t.Fatalf("want %s, got %v", code, err)
		}
	}

	originalOperation := uuid.NewString()
	original := move(originalOperation, "2026-11", "allocate", 20000, nil, &food)
	novExpense := create(TransactionInput{Kind: "expense", Date: "2026-11-30", AccountID: cash.ID, CategoryID: transport, AmountMinor: 6000})
	now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	retried := move(originalOperation, "2026-11", "allocate", 20000, nil, &food)
	if retried.ID != original.ID || !retried.CreatedAt.Equal(original.CreatedAt) {
		t.Fatalf("retry across month changed movement: %+v, %+v", original, retried)
	}
	_, err = svc.CreateBudgetMovement(ctx, user, originalOperation, BudgetMovementInput{
		Month: "2026-11", Kind: "allocate", AmountMinor: 20001, ToCategoryID: &food})
	assertCode(err, "ledger_operation_conflict")
	_, err = svc.CreateBudgetMovement(ctx, user, uuid.NewString(), BudgetMovementInput{
		Month: "2026-11", Kind: "allocate", AmountMinor: 20000, ToCategoryID: &food})
	assertCode(err, "ledger_budget_conflict")
	if b := read("2026-11"); b.CanEdit || b.AsOfDate != "2026-11-30" || b.Categories[1].AvailableMinor != -6000 {
		t.Fatalf("incorrect historic budget: %+v", b)
	}
	if b := read(""); b.UnassignedMinor != 74000 || b.Categories[0].CarryoverMinor != 20000 || b.Categories[1].AvailableMinor != 0 {
		t.Fatalf("incorrect carryover: %+v", b)
	}

	move(uuid.NewString(), "2026-12", "allocate", 24000, nil, &rent)
	rejected := BudgetMovementInput{Month: "2026-12", Kind: "allocate", AmountMinor: 50100, ToCategoryID: &rent}
	_, err = svc.CreateBudgetMovement(ctx, user, uuid.NewString(), rejected)
	assertCode(err, "ledger_budget_conflict")
	competing := rejected
	competing.AmountMinor = 40000
	var writers sync.WaitGroup
	outcomes := make(chan error, 2)
	for range 2 {
		writers.Go(func() {
			_, err := svc.CreateBudgetMovement(ctx, user, uuid.NewString(), competing)
			outcomes <- err
		})
	}
	writers.Wait()
	close(outcomes)
	successes := 0
	for err := range outcomes {
		if err == nil {
			successes++
		} else {
			assertCode(err, "ledger_budget_conflict")
		}
	}
	if successes != 1 || read("").UnassignedMinor != 10000 {
		t.Fatalf("competing assignments overcommitted budget, successes: %d", successes)
	}
	move(uuid.NewString(), "2026-12", "return", 40000, &rent, nil)
	move(uuid.NewString(), "2026-12", "allocate", 10000, nil, &transport)
	input := TransactionInput{Kind: "expense", Date: "2026-12-01", AccountID: cash.ID, CategoryID: food, AmountMinor: 25000}
	preview, err := svc.PreviewExpense(ctx, user, input)
	if err != nil || preview.AvailableBeforeMinor != 20000 || preview.AvailableAfterMinor != -5000 || preview.BudgetUsedMinor != 25000 {
		t.Fatalf("incorrect expense preview: %+v, %v", preview, err)
	}
	decExpense := create(input)
	archived := true
	_, err = svc.UpdateCategory(ctx, user, food, CategoryPatch{Archived: &archived})
	assertCode(err, "ledger_archive_conflict")
	move(uuid.NewString(), "2026-12", "move", 5000, &transport, &food)
	if _, err := svc.UpdateCategory(ctx, user, food, CategoryPatch{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	create(TransactionInput{Kind: "refund", Date: "2026-12-02", AccountID: cash.ID, OriginalExpenseID: decExpense.ID, AmountMinor: 2000})
	create(TransactionInput{Kind: "refund", Date: "2026-12-02", AccountID: cash.ID, OriginalExpenseID: novExpense.ID, AmountMinor: 3000})
	if b := read(""); b.Categories[0].AvailableMinor != 2000 || !b.Categories[0].Archived || b.Categories[1].NetUsedMinor != -3000 {
		t.Fatalf("incorrect archived or cross-month refund balance: %+v", b)
	}
	activity, err := svc.BudgetActivity(ctx, user, food, TransactionFilter{Limit: 1})
	if err != nil || len(activity.Entries) != 1 || activity.Entries[0].BudgetUsedMinor != -2000 ||
		activity.NetUsedMinor != 23000 || activity.NextCursor == nil {
		t.Fatalf("incorrect activity page: %+v, %v", activity, err)
	}
	activity, err = svc.BudgetActivity(ctx, user, food, TransactionFilter{Limit: 1, Cursor: *activity.NextCursor})
	if err != nil || len(activity.Entries) != 1 || activity.Entries[0].TransactionID != decExpense.ID || activity.NextCursor != nil {
		t.Fatalf("incorrect next activity page: %+v, %v", activity, err)
	}
	move(uuid.NewString(), "2026-12", "return", 2000, &food, nil)
	create(TransactionInput{Kind: "refund", Date: "2026-12-02", AccountID: credit.ID, OriginalExpenseID: decExpense.ID, AmountMinor: 3000})
	creditExpense := TransactionInput{Kind: "expense", Date: "2026-12-03", AccountID: credit.ID, CategoryID: transport, AmountMinor: 4000}
	preview, err = svc.PreviewExpense(ctx, user, creditExpense)
	if err != nil || preview.BudgetUsedMinor != 1000 {
		t.Fatalf("incorrect credit expense preview: %+v, %v", preview, err)
	}
	create(creditExpense)
	if b := read(""); b.Categories[1].NetUsedMinor != -2000 {
		t.Fatalf("incorrect budget usage after credit offset: %+v", b)
	}

	historical := novExpense.TransactionInput
	historical.AmountMinor = 8000
	if _, err := svc.UpdateTransaction(ctx, user, novExpense.ID, novExpense.Version, historical); err != nil {
		t.Fatal(err)
	}
	if b := read(""); b.BudgetFundsMinor != 71000 || b.Categories[0].NetAssignedMinor != 3000 || b.Categories[1].CarryoverMinor != 0 {
		t.Fatalf("historical edit did not rebase current budget and preserve movements: %+v", b)
	}
	if err := users.DeleteUser(ctx, user); err != nil {
		t.Fatalf("budget movements blocked account deletion: %v", err)
	}
}
