package ledger

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestLedgerBudgetPlanAndApply(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	users := auth.NewRepo(pool)
	if err := users.CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	bal := int64(200000)
	if _, err := svc.CreateAccount(ctx, user, AccountInput{
		Name: "现金", Preset: "cash", OpeningDate: "2026-11-01", OpeningAmountMinor: &bal,
	}); err != nil {
		t.Fatal(err)
	}
	cats, err := svc.Categories(ctx, user, "expense", false)
	if err != nil {
		t.Fatal(err)
	}
	food, transport, rent := cats.Categories[0].ID, cats.Categories[1].ID, cats.Categories[2].ID

	// 1. 历史月计划锁定
	p1000 := int64(100000)
	if _, err := svc.UpsertBudgetPlans(ctx, user, BudgetPlanUpsertInput{
		Items: []BudgetPlanItemInput{{Month: "2026-11", CategoryID: food, AmountMinor: &p1000}},
	}); err == nil || errs.From(err).Code != "ledger_budget_plan_locked" {
		t.Fatalf("expected ledger_budget_plan_locked for past month, got %v", err)
	}

	// 2. 设置当月与下月计划（含 0 元与留空清除）
	p600, p0 := int64(60000), int64(0)
	res, err := svc.UpsertBudgetPlans(ctx, user, BudgetPlanUpsertInput{
		Items: []BudgetPlanItemInput{
			{Month: "2026-12", CategoryID: food, AmountMinor: &p1000},
			{Month: "2026-12", CategoryID: transport, AmountMinor: &p600},
			{Month: "2026-12", CategoryID: rent, AmountMinor: &p0},
		},
	})
	if err != nil || res.UpdatedCount != 3 || res.ClearedCount != 0 {
		t.Fatalf("UpsertBudgetPlans = (%+v, %v)", res, err)
	}

	// Budget 响应应包含 plannedMinor 与 plannedTotalMinor
	b, err := svc.Budget(ctx, user, "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if !b.HasPlan || b.PlannedTotalMinor != 160000 {
		t.Fatalf("unexpected budget plan summary: hasPlan=%v total=%d", b.HasPlan, b.PlannedTotalMinor)
	}
	rentRow, _ := b.category(rent)
	if rentRow.PlannedMinor == nil || *rentRow.PlannedMinor != 0 {
		t.Fatalf("expected rent plannedMinor=0, got %v", rentRow.PlannedMinor)
	}

	// 清除 rent 计划（null）
	res, err = svc.UpsertBudgetPlans(ctx, user, BudgetPlanUpsertInput{
		Items: []BudgetPlanItemInput{{Month: "2026-12", CategoryID: rent, AmountMinor: nil}},
	})
	if err != nil || res.ClearedCount != 1 {
		t.Fatalf("clear plan = (%+v, %v)", res, err)
	}

	// 3. 复制当月计划到下月 & 模板铺设到 2027 全年
	copyRes, err := svc.CopyBudgetPlans(ctx, user, BudgetPlanCopyInput{
		Mode: "from_month", SourceMonth: "2026-12", SourceType: "plan", TargetMonth: "2027-01",
	})
	if err != nil || copyRes.UpdatedCount != 2 {
		t.Fatalf("copy from_month = (%+v, %v)", copyRes, err)
	}
	tplRes, err := svc.CopyBudgetPlans(ctx, user, BudgetPlanCopyInput{
		Mode: "apply_template", TargetYear: 2027, OnlyEmptyMonths: true,
		Entries: []BudgetPlanTemplateEntry{{CategoryID: food, AmountMinor: &p1000}},
	})
	if err != nil || len(tplRes.AffectedMonths) != 11 {
		t.Fatalf("copy apply_template onlyEmpty = (%+v, %v)", tplRes, err)
	}
	yearPlan, err := svc.BudgetYearPlan(ctx, user, 2027)
	if err != nil {
		t.Fatal(err)
	}
	if yearPlan.AnnualPlannedTotalMinor != 12*100000+60000 {
		t.Fatalf("yearPlan total = %d, want %d", yearPlan.AnnualPlannedTotalMinor, 12*100000+60000)
	}

	// 4. 按计划一键拨款 + 幂等 + 资金不足原子拒绝
	opID := uuid.NewString()
	applied, err := svc.ApplyBudgetPlan(ctx, user, BudgetPlanApplyInput{
		OperationID: opID, Month: "2026-12", Mode: "top_up",
	})
	if err != nil || applied.AppliedCount != 2 || applied.TotalAllocatedMinor != 160000 {
		t.Fatalf("ApplyBudgetPlan = (%+v, %v)", applied, err)
	}
	// 幂等重放
	replayed, err := svc.ApplyBudgetPlan(ctx, user, BudgetPlanApplyInput{
		OperationID: opID, Month: "2026-12", Mode: "top_up",
	})
	if err != nil || replayed.TotalAllocatedMinor != 160000 || len(replayed.Movements) != 2 {
		t.Fatalf("idempotent replay = (%+v, %v)", replayed, err)
	}
	// 提高计划超出剩余待分配资金（40000）应原子拒绝
	p3000 := int64(300000)
	if _, err := svc.UpsertBudgetPlans(ctx, user, BudgetPlanUpsertInput{
		Items: []BudgetPlanItemInput{{Month: "2026-12", CategoryID: food, AmountMinor: &p3000}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApplyBudgetPlan(ctx, user, BudgetPlanApplyInput{
		OperationID: uuid.NewString(), Month: "2026-12", Mode: "top_up",
	}); err == nil || errs.From(err).Code != "ledger_budget_insufficient_funds" {
		t.Fatalf("expected ledger_budget_insufficient_funds, got %v", err)
	}

	// 5. 单月与年度复盘端到端校验
	monthRev, err := svc.BudgetReview(ctx, user, "month", "2026-12", 0, "plan")
	if err != nil {
		t.Fatal(err)
	}
	if monthRev.Summary.PlannedTotalMinor != 360000 || monthRev.Adjustments.Allocate.Count != 2 {
		t.Fatalf("unexpected monthRev: summary=%+v adj=%+v", monthRev.Summary, monthRev.Adjustments)
	}
	yearRev, err := svc.BudgetReview(ctx, user, "year", "", 2026, "plan")
	if err != nil {
		t.Fatal(err)
	}
	if len(yearRev.MonthlyTrend) != 12 || yearRev.Summary.YTDPlannedMinor != 360000 {
		t.Fatalf("unexpected yearRev: len=%d summary=%+v", len(yearRev.MonthlyTrend), yearRev.Summary)
	}
}
