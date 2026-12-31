package ledger

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

// TestPostingsAndCashflowAttributionContract 用同一组包含外币转账及贷款、应收、投资、实物流水的真实数据，
// 统一断言账户原币余额、多日资产历史快照、收支报表、净资产归因、财务健康、预算、导入预览与转账预览口径完全一致。
func TestPostingsAndCashflowAttributionContract(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()

	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, userID+"@mars.test", "test-hash", "", "editor"); err != nil {
		t.Fatal(err)
	}

	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC) }

	// 1. 账户初始化（2026-11-01）
	bankOpening := int64(2000000)  // ¥20,000.00
	walletOpening := int64(100000) // ¥1,000.00
	usdCardOpening := int64(20000) // $200.00 欠款（信用账户带符号余额 -20,000）
	cnyBank, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "招行储蓄卡", Preset: "bank_card", Currency: "CNY",
		OpeningDate: "2026-11-01", OpeningAmountMinor: &bankOpening,
	})
	if err != nil {
		t.Fatalf("create cnyBank: %v", err)
	}
	cnyWallet, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "支付宝余额", Preset: "alipay_balance", Currency: "CNY",
		OpeningDate: "2026-11-01", OpeningAmountMinor: &walletOpening,
	})
	if err != nil {
		t.Fatalf("create cnyWallet: %v", err)
	}
	usdCard, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "美元信用卡", Preset: "credit_card", Currency: "USD",
		OpeningDate: "2026-11-01", OpeningAmountMinor: &usdCardOpening,
	})
	if err != nil {
		t.Fatalf("create usdCard: %v", err)
	}

	// 汇率：固定 7.20，避免汇兑干扰
	for _, rateDate := range []string{"2026-11-30", "2026-12-10", "2026-12-31"} {
		if _, err := svc.SetFXRateOverride(ctx, userID, FXRateOverrideInput{
			Currency: "USD", RateDate: rateDate, Rate: "7.20",
		}); err != nil {
			t.Fatalf("set FX %s: %v", rateDate, err)
		}
	}

	cats, err := svc.Categories(ctx, userID, "", false)
	if err != nil {
		t.Fatalf("list categories: %v", err)
	}
	var foodCat, housingCat, salaryCat Category
	for _, c := range cats.Categories {
		switch {
		case c.Kind == "expense" && foodCat.ID == "":
			foodCat = c
		case c.Kind == "expense" && housingCat.ID == "":
			housingCat = c
		case c.Kind == "income" && salaryCat.ID == "":
			salaryCat = c
		}
	}
	if foodCat.ID == "" || housingCat.ID == "" || salaryCat.ID == "" {
		t.Fatalf("missing default categories: %+v", cats.Categories)
	}

	// 2. 普通收支、退款、同币种转账、外币信用卡还款
	if _, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "income", Date: "2026-12-02", AmountMinor: 1200000,
		AccountID: cnyBank.ID, CategoryID: salaryCat.ID, Note: "十二月工资",
	}); err != nil {
		t.Fatalf("create salary: %v", err)
	}
	foodExp, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-05", AmountMinor: 30000,
		AccountID: cnyBank.ID, CategoryID: foodCat.ID, Note: "聚餐",
	})
	if err != nil {
		t.Fatalf("create food expense: %v", err)
	}
	if _, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "refund", Date: "2026-12-06", AmountMinor: 5000,
		AccountID: cnyBank.ID, OriginalExpenseID: foodExp.ID, Note: "聚餐部分退款",
	}); err != nil {
		t.Fatalf("create food refund: %v", err)
	}
	if _, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "transfer", Date: "2026-12-08", AmountMinor: 50000,
		FromAccountID: cnyBank.ID, ToAccountID: cnyWallet.ID, Note: "充值钱包",
	}); err != nil {
		t.Fatalf("create same-currency transfer: %v", err)
	}
	fxRepay, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "transfer", Date: "2026-12-10", AmountMinor: 10000,
		FromAccountID: cnyBank.ID, ToAccountID: usdCard.ID, ExchangeRate: "7.20", Note: "外币信用卡还款",
	})
	if err != nil {
		t.Fatalf("create foreign repayment: %v", err)
	}
	if fxRepay.DebitAmountMinor != 72000 {
		t.Fatalf("fxRepay.DebitAmountMinor = %d, want 72000", fxRepay.DebitAmountMinor)
	}

	// 3. 贷款还款（5,000 元月供 = 3,500 本金 + 1,500 利息）
	loan, err := svc.CreateLoan(ctx, userID, LoanInput{
		Name: "房贷", Institution: "招行", Currency: "CNY",
		Mode: "manual", RepaymentMethod: "equal_installment",
		StartDate: "2026-11-01", InitialPrincipalMinor: 10000000,
		AnnualRate: "3.5", TotalPeriods: 120, CategoryID: &housingCat.ID,
	})
	if err != nil {
		t.Fatalf("create loan: %v", err)
	}
	if _, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-15", PeriodNo: 1, PrincipalMinor: 350000, InterestMinor: 150000,
		AccountID: cnyBank.ID, CategoryID: housingCat.ID, Note: "十二月房贷",
	}); err != nil {
		t.Fatalf("record loan repayment: %v", err)
	}

	// 4. 应收借出（2,000）与回款（800）
	rec, err := svc.CreateReceivable(ctx, userID, ReceivableInput{
		Counterparty: "同事", Kind: "loan_out", Currency: "CNY",
		PrincipalMinor: 200000, StartDate: "2026-12-18",
		AccountID: cnyBank.ID, Note: "垫付",
	})
	if err != nil {
		t.Fatalf("create receivable: %v", err)
	}
	if _, err := svc.RecordReceivableEvent(ctx, userID, rec.ID, ReceivableEventInput{
		Kind: "collect", Date: "2026-12-20", AmountMinor: 80000,
		AccountID: cnyBank.ID, Note: "收回部分垫付",
	}); err != nil {
		t.Fatalf("collect receivable: %v", err)
	}

	// 5. 投资转入（3,000）与转出（1,000）
	invAcc, err := svc.CreateInvestmentAccount(ctx, userID, InvestmentAccountInput{
		Name: "券商账户", Institution: "华泰", Mode: "simple", Currency: "CNY",
		OpeningDate: "2026-11-01", OpeningCashMinor: 0, LiquidWithin30d: true,
	})
	if err != nil {
		t.Fatalf("create investment account: %v", err)
	}
	if _, err := svc.AddInvestmentTransfer(ctx, userID, invAcc.ID, InvestmentTransferInput{
		Direction: "in", Date: "2026-12-22", AmountMinor: 300000,
		BankAccountID: cnyBank.ID, Note: "转入证券",
	}); err != nil {
		t.Fatalf("investment transfer in: %v", err)
	}
	if _, err := svc.AddInvestmentTransfer(ctx, userID, invAcc.ID, InvestmentTransferInput{
		Direction: "out", Date: "2026-12-24", AmountMinor: 100000,
		BankAccountID: cnyBank.ID, Note: "证券转出",
	}); err != nil {
		t.Fatalf("investment transfer out: %v", err)
	}
	if _, err := svc.AddInvestmentValuation(ctx, userID, invAcc.ID, InvestmentValuationInput{
		ValuationDate: "2026-11-30", ValueMinor: 0, Note: "期初估值",
	}); err != nil {
		t.Fatalf("add opening investment valuation: %v", err)
	}
	if _, err := svc.AddInvestmentValuation(ctx, userID, invAcc.ID, InvestmentValuationInput{
		ValuationDate: "2026-12-31", ValueMinor: 200000, Note: "期末估值",
	}); err != nil {
		t.Fatalf("add closing investment valuation: %v", err)
	}

	// 6. 实物资产购入（1,500）与处置（1,200）
	phys, err := svc.CreatePhysicalAsset(ctx, userID, PhysicalAssetInput{
		Name: "笔记本电脑", Category: "electronics", Currency: "CNY",
		AcquisitionMode: "purchase", AcquiredDate: "2026-12-26",
		OwnershipRatioBps: 10000, ValuationMode: "manual",
		InitialValueMinor: 150000, PurchaseAccountID: cnyBank.ID, Note: "购入电脑",
	})
	if err != nil {
		t.Fatalf("create physical asset: %v", err)
	}
	if _, err := svc.DisposePhysicalAsset(ctx, userID, phys.ID, PhysicalDisposalInput{
		Kind: "sold", Date: "2026-12-28", ProceedsMinor: 120000,
		AccountID: cnyBank.ID, Note: "二手转出",
	}); err != nil {
		t.Fatalf("dispose physical asset: %v", err)
	}

	// --- 断言 A：账户原币余额 ---
	// cnyBank: 2,000,000 + 1,200,000 - 30,000 + 5,000 - 50,000 - 72,000 - 500,000 - 200,000 + 80,000 - 300,000 + 100,000 - 150,000 + 120,000 = 2,203,000
	// cnyWallet: 100,000 + 50,000 = 150,000
	// usdCard: -20,000 + 10,000 = -10,000
	accounts, err := svc.Accounts(ctx, userID, true)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	gotBal := make(map[string]int64, len(accounts.Accounts))
	for _, a := range accounts.Accounts {
		gotBal[a.ID] = a.BalanceMinor
	}
	if gotBal[cnyBank.ID] != 2203000 || gotBal[cnyWallet.ID] != 150000 || gotBal[usdCard.ID] != -10000 {
		t.Fatalf("account balances = %+v, want bank=2203000 wallet=150000 usdCard=-10000", gotBal)
	}

	// --- 断言 B：多日资产历史快照（2026-12-10 外币还款当日 & 2026-12-31 期末）---
	ovDec10, err := svc.AssetOverview(ctx, userID, "2026-12-10")
	if err != nil {
		t.Fatalf("AssetOverview 2026-12-10: %v", err)
	}
	itemOrig := func(ov AssetOverview, accID string) (int64, string) {
		for _, item := range ov.Items {
			if item.AccountID == accID {
				return item.OriginalMinor, item.Side
			}
		}
		t.Fatalf("account %s not found in AssetOverview(%s)", accID, ov.AsOfDate)
		return 0, ""
	}
	// 2026-12-10: cnyBank = 2,000,000 + 1,200,000 - 30,000 + 5,000 - 50,000 - 72,000 = 3,053,000; cnyWallet = 150,000; usdCard = 10,000 liability
	if amt, side := itemOrig(ovDec10, cnyBank.ID); amt != 3053000 || side != "asset" {
		t.Fatalf("Dec10 cnyBank = (%d, %s), want (3053000, asset)", amt, side)
	}
	if amt, side := itemOrig(ovDec10, cnyWallet.ID); amt != 150000 || side != "asset" {
		t.Fatalf("Dec10 cnyWallet = (%d, %s), want (150000, asset)", amt, side)
	}
	if amt, side := itemOrig(ovDec10, usdCard.ID); amt != 10000 || side != "liability" {
		t.Fatalf("Dec10 usdCard = (%d, %s), want (10000, liability)", amt, side)
	}

	ovDec31, err := svc.AssetOverview(ctx, userID, "2026-12-31")
	if err != nil {
		t.Fatalf("AssetOverview 2026-12-31: %v", err)
	}
	if amt, side := itemOrig(ovDec31, cnyBank.ID); amt != 2203000 || side != "asset" {
		t.Fatalf("Dec31 cnyBank = (%d, %s), want (2203000, asset)", amt, side)
	}
	if amt, side := itemOrig(ovDec31, cnyWallet.ID); amt != 150000 || side != "asset" {
		t.Fatalf("Dec31 cnyWallet = (%d, %s), want (150000, asset)", amt, side)
	}
	if amt, side := itemOrig(ovDec31, usdCard.ID); amt != 10000 || side != "liability" {
		t.Fatalf("Dec31 usdCard = (%d, %s), want (10000, liability)", amt, side)
	}

	// --- 断言 C：收支报表（收入 12,000，净支出 = 300 - 50 + 1,500 利息 = 1,750，结余 10,250）---
	report, err := svc.Reports(ctx, userID, "2026-12", "CNY")
	if err != nil {
		t.Fatalf("Reports: %v", err)
	}
	if report.Summary.IncomeMinor != 1200000 || report.Summary.NetExpenseMinor != 175000 || report.Summary.NetIncomeMinor != 1025000 {
		t.Fatalf("Reports summary = %+v, want income=1200000 netExpense=175000 netIncome=1025000", report.Summary)
	}

	// --- 断言 D：净资产变动归因（期间现金流与收支报表完全一致：10,250）---
	nwc, err := svc.NetWorthChange(ctx, userID, "2026-11-30", "2026-12-31")
	if err != nil {
		t.Fatalf("NetWorthChange: %v", err)
	}
	var cashflowItem *NetWorthChangeItem
	for i := range nwc.Items {
		if nwc.Items[i].Key == "cashflow" {
			cashflowItem = &nwc.Items[i]
			break
		}
	}
	if cashflowItem == nil || cashflowItem.AmountMinor != report.Summary.NetIncomeMinor {
		t.Fatalf("NetWorthChange cashflow = %+v, want %d (matching Reports)", cashflowItem, report.Summary.NetIncomeMinor)
	}

	// --- 断言 E：财务健康报表（不重复计入贷款利息：月均还贷后结余 = (12,000 - 250 - 5,000)/3 = 2,250.00 元，储蓄率 = 10,250/12,000 = 85.4%）---
	health, err := svc.FinancialHealth(ctx, userID, "2026-12-31")
	if err != nil {
		t.Fatalf("FinancialHealth: %v", err)
	}
	metricValue := func(key string) float64 {
		for _, m := range health.Metrics {
			if m.Key == key && m.NumericValue != nil {
				return *m.NumericValue
			}
		}
		t.Fatalf("metric %q missing or nil in FinancialHealth: %+v", key, health.Metrics)
		return 0
	}
	if got := metricValue("monthly_surplus"); math.Abs(got-2250.0) > 0.01 {
		t.Fatalf("FinancialHealth monthly_surplus = %.2f, want 2250.00 (loan interest must not be double-counted)", got)
	}
	if got := metricValue("savings_rate"); math.Abs(got-85.4) > 0.1 {
		t.Fatalf("FinancialHealth savings_rate = %.1f, want 85.4", got)
	}

	// --- 断言 F：预算（5,000 月供全额占 5,000 预算；外币还款仅扣人民币转出额 720 元，不把美元卡计入人民币预算资金）---
	budget, err := svc.Budget(ctx, userID, "2026-12")
	if err != nil {
		t.Fatalf("Budget: %v", err)
	}
	if budget.BudgetFundsMinor != 2353000 {
		t.Fatalf("BudgetFundsMinor = %d, want 2353000 (cnyBank 2203000 + cnyWallet 150000)", budget.BudgetFundsMinor)
	}
	if budget.ForeignDebtMinor["USD"] != 10000 {
		t.Fatalf("ForeignDebtMinor[USD] = %d, want 10000", budget.ForeignDebtMinor["USD"])
	}
	foodBudget, ok := budget.category(foodCat.ID)
	if !ok || foodBudget.NetUsedMinor != 25000 {
		t.Fatalf("food budget = %+v (ok=%v), want NetUsedMinor=25000", foodBudget, ok)
	}
	housingBudget, ok := budget.category(housingCat.ID)
	if !ok || housingBudget.NetUsedMinor != 500000 {
		t.Fatalf("housing budget = %+v (ok=%v), want NetUsedMinor=500000 (full 5000 CNY loan payment)", housingBudget, ok)
	}

	// --- 断言 G：导入预览与转账预览（与账户余额及动账事实完全一致）---
	hashHex := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	importPreview, err := svc.PreviewImport(ctx, userID, ImportBatch{
		Rows: []ImportRow{{
			Key:      hashHex("contract-fx-repay-key"),
			Digest:   hashHex("contract-fx-repay-digest"),
			Currency: "USD",
			Selected: true,
			Input: TransactionInput{
				Kind: "transfer", Date: "2026-12-31", AmountMinor: 5000,
				FromAccountID: cnyBank.ID, ToAccountID: usdCard.ID, ExchangeRate: "7.20", Note: "追加美元还款",
			},
		}},
		Closing: &ImportClosingBalance{AccountID: cnyBank.ID, Date: "2026-12-31", AmountMinor: 2167000},
	})
	if err != nil {
		t.Fatalf("PreviewImport: %v", err)
	}
	if len(importPreview.Rows) != 1 || !importPreview.Rows[0].Ready {
		t.Fatalf("importPreview row not ready: %+v", importPreview.Rows)
	}
	impactByAcc := make(map[string]ImportAccountImpact, len(importPreview.Balances))
	for _, b := range importPreview.Balances {
		impactByAcc[b.AccountID] = b
	}
	if b := impactByAcc[cnyBank.ID]; b.BeforeMinor != 2203000 || b.AfterMinor != 2167000 {
		t.Fatalf("importPreview cnyBank impact = %+v, want before=2203000 after=2167000", b)
	}
	if b := impactByAcc[usdCard.ID]; b.BeforeMinor != -10000 || b.AfterMinor != -5000 {
		t.Fatalf("importPreview usdCard impact = %+v, want before=-10000 after=-5000", b)
	}
	if importPreview.Reconciliation == nil || importPreview.Reconciliation.ProjectedMinor != 2167000 {
		t.Fatalf("importPreview reconciliation = %+v, want projected=2167000", importPreview.Reconciliation)
	}

	transferPreview, err := svc.PreviewTransfer(ctx, userID, TransactionInput{
		Kind: "transfer", Date: "2026-12-10", AmountMinor: 12000,
		FromAccountID: cnyBank.ID, ToAccountID: usdCard.ID, ExchangeRate: "7.20",
	}, fxRepay.ID)
	if err != nil {
		t.Fatalf("PreviewTransfer: %v", err)
	}
	if transferPreview.DebtBeforeMinor != 20000 || transferPreview.DebtAfterMinor != 8000 || transferPreview.DebitAmountMinor != 86400 {
		t.Fatalf("transferPreview = %+v, want debtBefore=20000 debtAfter=8000 debit=86400", transferPreview)
	}
}
