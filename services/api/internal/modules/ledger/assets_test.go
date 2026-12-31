package ledger

import (
	"bytes"
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/testdb"
)

func TestClassifyAccountForBalanceSheet(t *testing.T) {
	// Design doc P0 example:
	// Bank 10,000, Wallet -200, Credit A +300 (deductible), Credit B -1,000
	// => Assets = 10,300, Liabilities = 1,200, Net Worth = 9,100
	snaps := []AccountSnapshot{
		{Account: Account{ID: "1", Name: "银行卡", Kind: "bank", Currency: "CNY"}, BalanceMinor: 1000000},
		{Account: Account{ID: "2", Name: "钱包", Kind: "wallet", Currency: "CNY"}, BalanceMinor: -20000},
		{Account: Account{ID: "3", Name: "信用卡A", Kind: "credit", Currency: "CNY"}, BalanceMinor: 30000},
		{Account: Account{ID: "4", Name: "信用卡B", Kind: "credit", Currency: "CNY"}, BalanceMinor: -100000},
	}
	var assets, liabilities int64
	for _, s := range snaps {
		item := ClassifyAccountForBalanceSheet(s, "2026-12-01")
		if item.Side == "asset" {
			assets += item.OriginalMinor
		} else {
			liabilities += item.OriginalMinor
		}
		if s.Account.ID == "3" && item.SubLabel != "可抵扣" {
			t.Fatalf("expected credit positive to be marked 可抵扣, got %q", item.SubLabel)
		}
		if s.Account.ID == "2" && item.SubLabel != "普通账户负余额" {
			t.Fatalf("expected normal negative to be marked 普通账户负余额, got %q", item.SubLabel)
		}
	}
	if assets != 1030000 || liabilities != 120000 || assets-liabilities != 910000 {
		t.Fatalf("unexpected totals: assets=%d liab=%d net=%d", assets, liabilities, assets-liabilities)
	}
}

func TestFXStalenessRule7Days(t *testing.T) {
	rates := []FXRate{
		{Currency: "USD", RateDate: "2026-11-27", AutoRate: "7.20", AutoSource: "ecb"},
	}
	// Day 7 (2026-12-04): valid, staleDays = 7, expired = false
	r7 := resolveFXForDate(rates, "2026-12-04")["USD"]
	if r7.Missing || r7.Expired || r7.StaleDays != 7 || r7.EffectiveRate != "7.20" {
		t.Fatalf("expected valid 7-day stale rate, got %+v", r7)
	}
	// Day 8 (2026-12-05): expired = true
	r8 := resolveFXForDate(rates, "2026-12-05")["USD"]
	if !r8.Expired || r8.StaleDays != 8 {
		t.Fatalf("expected expired on day 8, got %+v", r8)
	}
	// Manual override takes priority over auto rate
	ratesWithManual := []FXRate{
		{Currency: "USD", RateDate: "2026-12-05", AutoRate: "7.20", AutoSource: "ecb", ManualRate: "7.25"},
	}
	rm := resolveFXForDate(ratesWithManual, "2026-12-05")["USD"]
	if rm.EffectiveRate != "7.25" || rm.Source != "manual" || rm.Expired {
		t.Fatalf("expected manual override 7.25, got %+v", rm)
	}
}

func TestParseECBDailyXML(t *testing.T) {
	xmlData := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
  <Cube>
    <Cube time="2026-12-01">
      <Cube currency="USD" rate="1.0500"/>
      <Cube currency="JPY" rate="160.00"/>
      <Cube currency="HKD" rate="8.1600"/>
      <Cube currency="CNY" rate="7.5600"/>
    </Cube>
  </Cube>
</gesmes:Envelope>`)
	parsed, err := ParseECBDailyXML(xmlData)
	if err != nil {
		t.Fatalf("ParseECBDailyXML error: %v", err)
	}
	if parsed.Date != "2026-12-01" {
		t.Fatalf("unexpected date: %s", parsed.Date)
	}
	if parsed.Rates["EUR"] != "7.56" {
		t.Fatalf("expected EUR=7.56, got %s", parsed.Rates["EUR"])
	}
	if parsed.Rates["USD"] != "7.2" {
		t.Fatalf("expected USD=7.2, got %s", parsed.Rates["USD"])
	}
}

func TestParseCFETSDailyJSON(t *testing.T) {
	t.Run("valid payload with 100JPY conversion", func(t *testing.T) {
		body := []byte(`{
			"data": {"lastDate": "2026-12-28 9:15", "lastDateEn": "28/12/2026 9:15"},
			"records": [
				{"vrtEName": "USD/CNY", "price": "6.7017", "foreignCName": "USD"},
				{"vrtEName": "EUR/CNY", "price": "7.1628", "foreignCName": "EUR"},
				{"vrtEName": "100JPY/CNY", "price": "4.1350", "foreignCName": "JPY"},
				{"vrtEName": "HKD/CNY", "price": "0.85507", "foreignCName": "HKD"},
				{"vrtEName": "GBP/CNY", "price": "8.5586", "foreignCName": "GBP"}
			]
		}`)
		parsed, err := ParseCFETSDailyJSON(body)
		if err != nil {
			t.Fatalf("ParseCFETSDailyJSON error: %v", err)
		}
		if parsed.Date != "2026-12-28" {
			t.Fatalf("expected 2026-12-28, got %s", parsed.Date)
		}
		want := map[string]string{
			"USD": "6.7017",
			"EUR": "7.1628",
			"JPY": "0.04135",
			"HKD": "0.85507",
		}
		for ccy, exp := range want {
			if got := parsed.Rates[ccy]; got != exp {
				t.Fatalf("currency %s: expected %s, got %s", ccy, exp, got)
			}
		}
		if _, exists := parsed.Rates["GBP"]; exists {
			t.Fatalf("unexpected non-target currency GBP in parsed rates")
		}
	})

	t.Run("fallback to lastDateEn", func(t *testing.T) {
		body := []byte(`{
			"data": {"lastDate": "", "lastDateEn": "28/12/2026 9:15"},
			"records": [{"vrtEName": "USD/CNY", "price": "7.1234"}]
		}`)
		parsed, err := ParseCFETSDailyJSON(body)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if parsed.Date != "2026-12-28" || parsed.Rates["USD"] != "7.1234" {
			t.Fatalf("unexpected parsed result: %+v", parsed)
		}
	})

	t.Run("invalid date or empty rates", func(t *testing.T) {
		if _, err := ParseCFETSDailyJSON([]byte(`{"data":{"lastDate":"bad"},"records":[]}`)); err == nil {
			t.Fatalf("expected error for invalid date")
		}
		if _, err := ParseCFETSDailyJSON([]byte(`{"data":{"lastDate":"2026-12-28 9:15"},"records":[]}`)); err == nil {
			t.Fatalf("expected error for empty records")
		}
	})
}

func TestResolveDualSourceFX(t *testing.T) {
	baseCFETS := func(date string) *parsedECBRates {
		return &parsedECBRates{
			Date: date,
			Rates: map[string]string{
				"USD": "7.0000",
				"EUR": "7.5000",
				"JPY": "0.0450",
				"HKD": "0.9000",
			},
		}
	}
	baseECB := func(date string) *parsedECBRates {
		return &parsedECBRates{
			Date: date,
			Rates: map[string]string{
				"USD": "7.0700", // 1.00% diff
				"EUR": "7.5500", // 0.67% diff
				"JPY": "0.0455", // 1.11% diff
				"HKD": "0.9050", // 0.56% diff
			},
		}
	}

	t.Run("EU holiday: CFETS newer date wins", func(t *testing.T) {
		batch, err := resolveDualSourceFX(baseCFETS("2026-12-28"), nil, baseECB("2026-12-24"), nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if batch.Date != "2026-12-28" || batch.Items["USD"].Source != fxSourceCFETS || batch.Items["USD"].Rate != "7.0000" {
			t.Fatalf("expected CFETS 2026-12-28, got %+v", batch)
		}
		if len(batch.Rejected) != 0 || len(batch.Warnings) != 0 {
			t.Fatalf("expected no rejections/warnings, got rejected=%+v warnings=%+v", batch.Rejected, batch.Warnings)
		}
	})

	t.Run("CN holiday: ECB newer date wins", func(t *testing.T) {
		batch, err := resolveDualSourceFX(baseCFETS("2026-09-30"), nil, baseECB("2026-10-03"), nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if batch.Date != "2026-10-03" || batch.Items["USD"].Source != fxSourceECB || batch.Items["USD"].Rate != "7.0700" {
			t.Fatalf("expected ECB 2026-10-03, got %+v", batch)
		}
	})

	t.Run("same date within 5% threshold uses CFETS", func(t *testing.T) {
		batch, err := resolveDualSourceFX(baseCFETS("2026-12-28"), nil, baseECB("2026-12-28"), nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if batch.Date != "2026-12-28" || len(batch.Items) != 4 || len(batch.Rejected) != 0 {
			t.Fatalf("expected 4 accepted items and 0 rejected, got %+v", batch)
		}
		if batch.Items["USD"].Source != fxSourceCFETS || batch.Items["USD"].Rate != "7.0000" {
			t.Fatalf("expected CFETS primary rate, got %+v", batch.Items["USD"])
		}
	})

	t.Run("same date partial deviation > 5% rejects only abnormal currency (Plan A)", func(t *testing.T) {
		cfets := baseCFETS("2026-12-28")
		ecb := baseECB("2026-12-28")
		cfets.Rates["JPY"] = "0.0450"
		ecb.Rates["JPY"] = "0.0500" // 11.11% > 5%

		batch, err := resolveDualSourceFX(cfets, nil, ecb, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(batch.Items) != 3 {
			t.Fatalf("expected 3 passing currencies, got %+v", batch.Items)
		}
		if _, hasJPY := batch.Items["JPY"]; hasJPY {
			t.Fatalf("expected JPY to be rejected from Items")
		}
		if len(batch.Rejected) != 1 || batch.Rejected[0].Currency != "JPY" {
			t.Fatalf("expected 1 rejected JPY, got %+v", batch.Rejected)
		}
	})

	t.Run("same date all currencies exceed 5% rejects all", func(t *testing.T) {
		cfets := baseCFETS("2026-12-28")
		ecb := &parsedECBRates{
			Date: "2026-12-28",
			Rates: map[string]string{
				"USD": "7.5000",
				"EUR": "8.1000",
				"JPY": "0.0500",
				"HKD": "0.9800",
			},
		}
		batch, err := resolveDualSourceFX(cfets, nil, ecb, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(batch.Items) != 0 || len(batch.Rejected) != 4 {
			t.Fatalf("expected 0 items and 4 rejected, got items=%d rejected=%d", len(batch.Items), len(batch.Rejected))
		}
	})

	t.Run("single source fallback", func(t *testing.T) {
		b1, err := resolveDualSourceFX(baseCFETS("2026-12-28"), nil, nil, errors.New("timeout"))
		if err != nil || b1.Items["USD"].Source != fxSourceCFETS || len(b1.Warnings) == 0 {
			t.Fatalf("expected CFETS fallback with warning, got batch=%+v err=%v", b1, err)
		}
		b2, err := resolveDualSourceFX(nil, errors.New("503"), baseECB("2026-12-24"), nil)
		if err != nil || b2.Items["USD"].Source != fxSourceECB || len(b2.Warnings) == 0 {
			t.Fatalf("expected ECB fallback with warning, got batch=%+v err=%v", b2, err)
		}
	})

	t.Run("both sources failed", func(t *testing.T) {
		if _, err := resolveDualSourceFX(nil, errors.New("cfets err"), nil, errors.New("ecb err")); err == nil {
			t.Fatalf("expected error when both sources fail")
		}
	})
}

func TestReplayHoldingTradesMovingAverageAndSplit(t *testing.T) {
	// Design doc P2 example:
	// Buy 100 @ 10 + fee 2 => cost 1002
	// Buy 100 @ 12 + fee 2 => cost 2204 (avg 11.02)
	// Sell 50 @ 13 - fee 1 => net 649, cost out 551, remaining 150 cost 1653, realized 98
	trades := []InvestmentTrade{
		{ID: "1", Kind: "buy", Date: "2026-01-01", Quantity: "100", Price: "10", AmountMinor: 100000, FeeMinor: 200},
		{ID: "2", Kind: "buy", Date: "2026-02-01", Quantity: "100", Price: "12", AmountMinor: 120000, FeeMinor: 200},
		{ID: "3", Kind: "sell", Date: "2026-03-01", Quantity: "50", Price: "13", AmountMinor: 65000, FeeMinor: 100},
	}
	pos, err := ReplayHoldingTrades(trades, "2026-12-31")
	if err != nil {
		t.Fatalf("ReplayHoldingTrades failed: %v", err)
	}
	if formatDecimalRat(pos.Quantity, 2) != "150" {
		t.Fatalf("expected qty 150, got %s", formatDecimalRat(pos.Quantity, 2))
	}
	if pos.CostBasisMinor != 165300 {
		t.Fatalf("expected remaining cost 165300, got %d", pos.CostBasisMinor)
	}
	if pos.RealizedPnLMinor != 9800 {
		t.Fatalf("expected realized PnL 9800, got %d", pos.RealizedPnLMinor)
	}

	// Split 2-for-1: qty doubles to 300, total cost unchanged at 165300
	trades = append(trades, InvestmentTrade{ID: "4", Kind: "split", Date: "2026-04-01", Quantity: "2"})
	posSplit, err := ReplayHoldingTrades(trades, "2026-12-31")
	if err != nil {
		t.Fatalf("split failed: %v", err)
	}
	if formatDecimalRat(posSplit.Quantity, 2) != "300" || posSplit.CostBasisMinor != 165300 {
		t.Fatalf("unexpected post-split: qty=%s cost=%d", formatDecimalRat(posSplit.Quantity, 2), posSplit.CostBasisMinor)
	}

	// Oversell should be rejected
	oversell := append(trades, InvestmentTrade{ID: "5", Kind: "sell", Date: "2026-05-01", Quantity: "301", AmountMinor: 100000})
	if _, err := ReplayHoldingTrades(oversell, "2026-12-31"); err == nil {
		t.Fatalf("expected oversell error, got nil")
	}
}

func TestPhysicalDepreciationAndDisposal(t *testing.T) {
	// Design doc P2 car example:
	// 120,000 -> residual 30,000 over 60 months => 1,500/month
	// After 12 months: 102,000
	car := PhysicalAsset{
		ID:                 "car-1",
		AcquiredDate:       "2026-01-01",
		OwnershipRatioBps:  10000,
		ValuationMode:      "depreciation",
		InitialValueMinor:  12000000,
		ResidualValueMinor: 3000000,
		DepreciationMonths: 60,
	}
	full, owned, _, src, active := ComputePhysicalValue(car, nil, "2027-01-01")
	if !active || src != "depreciation" || full != 10200000 || owned != 10200000 {
		t.Fatalf("expected 10200000 after 12m, got full=%d owned=%d src=%s active=%v", full, owned, src, active)
	}
	// Disposed on 2026-07-01 => inactive on 2026-07-01 and later
	disp := "2026-07-01"
	car.DisposalDate = &disp
	_, _, _, _, activeAfter := ComputePhysicalValue(car, nil, "2026-07-01")
	if activeAfter {
		t.Fatalf("expected disposed asset to be inactive on disposal date")
	}
}

func TestLoanSchedulePrepayment(t *testing.T) {
	// Design doc P1 example: 600,000 principal, 180 periods, 3% annual rate
	// Monthly payment ~ 4,143.49
	due := "2026-01-15"
	loan := Loan{
		ID:                    "loan-1",
		Mode:                  "auto",
		RepaymentMethod:       "equal_installment",
		StartDate:             "2026-01-01",
		InitialPrincipalMinor: 60000000,
		AnnualRate:            "3",
		TotalPeriods:          180,
		NextDueDate:           &due,
	}
	sched := BuildLoanSchedule(loan, nil, nil)
	if len(sched) != 180 {
		t.Fatalf("expected 180 periods, got %d", len(sched))
	}
	// First payment should be ~414349 fen
	if sched[0].TotalMinor < 414300 || sched[0].TotalMinor > 414400 {
		t.Fatalf("expected monthly payment ~414349, got %d", sched[0].TotalMinor)
	}

	// Prepayment of 100,000 with shorten_term
	reps := []LoanRepayment{
		{ID: "p1", LoanID: "loan-1", Date: "2026-01-15", IsPrepayment: true, PrincipalMinor: 10000000, TotalMinor: 10000000},
	}
	adjs := []LoanAdjustment{
		{ID: "a1", LoanID: "loan-1", EffectiveDate: "2026-01-15", Kind: "prepayment", Strategy: "shorten_term", PrepaymentMinor: 10000000},
	}
	shortSched := BuildLoanSchedule(loan, reps, adjs)
	if len(shortSched) < 140 || len(shortSched) > 150 {
		t.Fatalf("expected shortened term ~144 periods, got %d", len(shortSched))
	}
}

func TestSameDayTradeOrderByCreatedAt(t *testing.T) {
	// S04: Sell UUID "0000..." sorts before Buy UUID "ffff...", but CreatedAt puts Buy first.
	t0 := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	trades := []InvestmentTrade{
		{ID: "00000000-0000-0000-0000-000000000001", Kind: "sell", Date: "2026-12-01", Quantity: "50", AmountMinor: 55000, CreatedAt: t0.Add(time.Minute)},
		{ID: "ffffffff-ffff-ffff-ffff-ffffffffffff", Kind: "buy", Date: "2026-12-01", Quantity: "100", AmountMinor: 100000, CreatedAt: t0},
	}
	pos, err := ReplayHoldingTrades(trades, "2026-12-01")
	if err != nil {
		t.Fatalf("expected same-day buy then sell to succeed, got %v", err)
	}
	if formatDecimalRat(pos.Quantity, 2) != "50" || pos.CostBasisMinor != 50000 || pos.RealizedPnLMinor != 5000 {
		t.Fatalf("unexpected pos: qty=%s cost=%d realized=%d", formatDecimalRat(pos.Quantity, 2), pos.CostBasisMinor, pos.RealizedPnLMinor)
	}
}

func TestComputeInvestmentTWR(t *testing.T) {
	// F06 design doc example:
	// Start 10,000 -> grows to 11,000 (+2,000 inflow at end of seg 1 => end value 13,000) -> grows to 14,300
	// Two segments of +10% each => 1.10 * 1.10 - 1 = 21%
	pct, ok := ComputeInvestmentTWR([]TWRSegment{
		{StartValueMinor: 1000000, EndValueMinor: 1300000, NetFlowEndMinor: 200000},
		{StartValueMinor: 1300000, EndValueMinor: 1430000, NetFlowEndMinor: 0},
	})
	if !ok || pct != 21.0 {
		t.Fatalf("expected TWR 21.0%%, got %.2f%% (ok=%v)", pct, ok)
	}
}

func TestAssetTrendUsesBalanceAsOfEachDate(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, "asset_trend_user", "Asset Trend", "hash", "owner"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, shanghai) }

	opening := int64(100000)
	bank, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "主账户", Preset: "bank_card", OpeningDate: "2026-11-29", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondOpening := int64(10000)
	if _, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "次账户", Preset: "bank_card", OpeningDate: "2026-12-02", OpeningAmountMinor: &secondOpening,
	}); err != nil {
		t.Fatal(err)
	}
	category, err := svc.CreateCategory(ctx, userID, "趋势测试支出", "expense")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-01", AmountMinor: 2500, AccountID: bank.ID, CategoryID: category.ID,
	}); err != nil {
		t.Fatal(err)
	}

	trend, err := svc.AssetTrend(ctx, userID, "day", "2026-12-03")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		date  string
		minor int64
	}{
		{"2026-11-28", 0},
		{"2026-11-29", 100000},
		{"2026-11-30", 100000},
		{"2026-12-01", 97500},
		{"2026-12-02", 107500},
		{"2026-12-03", 107500},
	}
	if len(trend.Points) != 14 {
		t.Fatalf("expected 14 daily points, got %d", len(trend.Points))
	}
	for i, day := range want {
		point := trend.Points[len(trend.Points)-len(want)+i]
		if point.Date != day.date || point.TotalNetWorthMinor == nil || *point.TotalNetWorthMinor != day.minor {
			t.Errorf("unexpected trend point for %s: %+v, want %d", day.date, point, day.minor)
		}
	}
	overview, err := svc.AssetOverview(ctx, userID, "2026-12-03")
	if err != nil {
		t.Fatal(err)
	}
	if overview.TotalNetWorthMinor != 107500 || overview.MonthDeltaMinor == nil || *overview.MonthDeltaMinor != 7500 {
		t.Fatalf("unexpected current or month-start assets: %+v", overview)
	}

	firstDay, err := svc.AssetOverview(ctx, userID, "0001-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if !firstDay.BeforeEarliestOpening || firstDay.TotalNetWorthMinor != 0 {
		t.Fatalf("unexpected assets on the first supported date: %+v", firstDay)
	}
}

func TestAssetsReviewFixesIntegration(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, "assets_review_user", "Assets Review", "hash", "owner"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	user := struct{ ID string }{ID: userID}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai) }

	// 1. Setup bank account (100,000 CNY) and loan category
	opening := int64(10000000)
	bank, err := svc.CreateAccount(ctx, user.ID, AccountInput{
		Name: "工资卡", Preset: "bank_card", Institution: "招商银行",
		OpeningDate: "2026-10-01", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatalf("create bank: %v", err)
	}
	loanCat, err := svc.CreateCategory(ctx, user.ID, "房贷", "expense")
	if err != nil {
		t.Fatalf("create loan cat: %v", err)
	}
	incCat, err := svc.CreateCategory(ctx, user.ID, "奖金", "income")
	if err != nil {
		t.Fatalf("create inc cat: %v", err)
	}

	// 2. Imported 5,000 expense + 5,000 income
	expTx, err := svc.CreateTransaction(ctx, user.ID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-10", AmountMinor: 500000,
		AccountID: bank.ID, CategoryID: loanCat.ID, Note: "房贷扣款",
	})
	if err != nil {
		t.Fatalf("create expense tx: %v", err)
	}
	incTx, err := svc.CreateTransaction(ctx, user.ID, uuid.NewString(), TransactionInput{
		Kind: "income", Date: "2026-12-10", AmountMinor: 500000,
		AccountID: bank.ID, CategoryID: incCat.ID, Note: "工资",
	})
	if err != nil {
		t.Fatalf("create income tx: %v", err)
	}

	// Create Loan A and Loan B
	due := "2026-12-10"
	loanA, err := svc.CreateLoan(ctx, user.ID, LoanInput{
		Name: "房贷A", Mode: "auto", RepaymentMethod: "equal_installment",
		StartDate: "2026-11-01", InitialPrincipalMinor: 60000000, AnnualRate: "3.0",
		TotalPeriods: 180, NextDueDate: &due, CategoryID: &loanCat.ID,
	})
	if err != nil {
		t.Fatalf("create loan A: %v", err)
	}
	loanB, err := svc.CreateLoan(ctx, user.ID, LoanInput{
		Name: "车贷B", Mode: "manual", StartDate: "2026-11-01", InitialPrincipalMinor: 10000000,
	})
	if err != nil {
		t.Fatalf("create loan B: %v", err)
	}

	// S02: Linking an income tx to loan repayment must fail (direction mismatch)
	if _, err := svc.RecordLoanRepayment(ctx, user.ID, loanA.ID, LoanRepaymentInput{
		Date: "2026-12-10", PeriodNo: 1, PrincipalMinor: 350000, InterestMinor: 150000,
		AccountID: bank.ID, CategoryID: loanCat.ID, TransactionID: incTx.ID, TransactionVersion: incTx.Version,
	}); err == nil {
		t.Fatalf("S02 failed: expected direction mismatch error when linking income tx to loan repayment")
	}

	// F01 & S03: Link existing 5,000 expense to Loan A period 1 (3,500 principal + 1,500 interest)
	detA, err := svc.RecordLoanRepayment(ctx, user.ID, loanA.ID, LoanRepaymentInput{
		Date: "2026-12-10", PeriodNo: 1, PrincipalMinor: 350000, InterestMinor: 150000,
		AccountID: bank.ID, CategoryID: loanCat.ID, TransactionID: expTx.ID, TransactionVersion: expTx.Version,
	})
	if err != nil {
		t.Fatalf("link repayment: %v", err)
	}
	if len(detA.Repayments) != 1 || detA.Loan.RemainingMinor != 59650000 {
		t.Fatalf("unexpected loan A after repayment: %+v", detA.Loan)
	}
	// F07: Duplicate confirmation of period 1 must fail
	if _, err := svc.RecordLoanRepayment(ctx, user.ID, loanA.ID, LoanRepaymentInput{
		Date: "2026-12-10", PeriodNo: 1, PrincipalMinor: 350000, InterestMinor: 150000,
		AccountID: bank.ID, CategoryID: loanCat.ID,
	}); err == nil {
		t.Fatalf("F07 failed: expected duplicate period error")
	}
	// S01: Deleting Loan A's repayment via Loan B's ID must fail and preserve Loan A's repayment
	if _, err := svc.DeleteLoanRepayment(ctx, user.ID, loanB.ID, detA.Repayments[0].ID); err == nil {
		t.Fatalf("S01 failed: expected error when deleting Loan A repayment via Loan B ID")
	}
	// S03: Reports must count only 1,500 interest as expense, while Budget counts full 5,000!
	rep, err := svc.Reports(ctx, user.ID, "2026-12", "CNY")
	if err != nil {
		t.Fatalf("reports: %v", err)
	}
	if rep.Summary.NetExpenseMinor != 150000 {
		t.Fatalf("S03 failed: expected report net expense 150000 (interest only), got %d", rep.Summary.NetExpenseMinor)
	}
	bud, err := svc.Budget(ctx, user.ID, "2026-12")
	if err != nil {
		t.Fatalf("budget: %v", err)
	}
	if catRow, ok := bud.category(loanCat.ID); !ok || catRow.NetUsedMinor != 500000 {
		t.Fatalf("expected loan category budget used 500000, got %+v (ok=%v)", catRow, ok)
	}
	// S06: Deleting a linked bank transaction directly must return conflict (not 500)
	if err := svc.DeleteTransaction(ctx, user.ID, expTx.ID, expTx.Version); err == nil {
		t.Fatalf("S06 failed: expected conflict when deleting linked transaction")
	}

	// F02 & S07: Receivable from expense category, partial collection restores same category, and historical date excludes future receivable
	recCat, err := svc.CreateCategory(ctx, user.ID, "押金预算", "expense")
	if err != nil {
		t.Fatalf("create rec cat: %v", err)
	}
	rec, err := svc.CreateReceivable(ctx, user.ID, ReceivableInput{
		Counterparty: "房东押金", Kind: "deposit", Currency: "CNY",
		PrincipalMinor: 200000, StartDate: "2026-12-05", AccountID: bank.ID, BudgetCategoryID: recCat.ID,
	})
	if err != nil {
		t.Fatalf("create receivable: %v", err)
	}
	// S07: Querying debts on 2026-11-30 must NOT include 2026-12-05 receivable
	novDebts, err := svc.DebtsAndReceivables(ctx, user.ID, "2026-11-30")
	if err != nil {
		t.Fatalf("nov debts: %v", err)
	}
	if len(novDebts.Receivables) != 0 {
		t.Fatalf("S07 failed: expected 0 receivables on 2026-11-30, got %d", len(novDebts.Receivables))
	}
	// Collect 1,800 and writeoff 200 -> budget category netUsed should be 2,000 - 1,800 = 200
	if _, err := svc.RecordReceivableEvent(ctx, user.ID, rec.ID, ReceivableEventInput{
		Kind: "collect", Date: "2026-12-15", AmountMinor: 180000, AccountID: bank.ID,
	}); err != nil {
		t.Fatalf("collect receivable: %v", err)
	}
	if _, err := svc.RecordReceivableEvent(ctx, user.ID, rec.ID, ReceivableEventInput{
		Kind: "writeoff", Date: "2026-12-15", AmountMinor: 20000, LossCategoryID: recCat.ID,
	}); err != nil {
		t.Fatalf("writeoff receivable: %v", err)
	}
	budAfterRec, err := svc.Budget(ctx, user.ID, "2026-12")
	if err != nil {
		t.Fatalf("budget after rec: %v", err)
	}
	if catRow, ok := budAfterRec.category(recCat.ID); !ok || catRow.NetUsedMinor != 20000 {
		t.Fatalf("F02 failed: expected rec category netUsed 20000 (2000 out - 1800 restored), got %+v", catRow)
	}

	// F05: Physical asset purchase with downPayment 50,000 on 200,000 car only deducts 50,000 from bank
	accountsBefore, _ := svc.Accounts(ctx, user.ID, true)
	var bankBalBefore int64
	for _, a := range accountsBefore.Accounts {
		if a.ID == bank.ID {
			bankBalBefore = a.BalanceMinor
		}
	}
	downPay := int64(5000000)
	if _, err := svc.CreatePhysicalAsset(ctx, user.ID, PhysicalAssetInput{
		Name: "家用车", Category: "vehicle", Currency: "CNY", AcquisitionMode: "purchase",
		AcquiredDate: "2026-12-18", OwnershipRatioBps: 10000, ValuationMode: "manual",
		InitialValueMinor: 20000000, DownPaymentMinor: &downPay, PurchaseAccountID: bank.ID,
	}); err != nil {
		t.Fatalf("create car: %v", err)
	}
	accountsAfter, _ := svc.Accounts(ctx, user.ID, true)
	var bankBalAfter int64
	for _, a := range accountsAfter.Accounts {
		if a.ID == bank.ID {
			bankBalAfter = a.BalanceMinor
		}
	}
	if bankBalBefore-bankBalAfter != downPay {
		t.Fatalf("F05 failed: expected bank deducted by %d (down payment), got %d", downPay, bankBalBefore-bankBalAfter)
	}

	// S05: Cross-currency holding inside CNY investment account must be rejected
	invAcc, err := svc.CreateInvestmentAccount(ctx, user.ID, InvestmentAccountInput{
		Name: "A股账户", Mode: "detailed", Currency: "CNY", OpeningDate: "2026-12-01",
	})
	if err != nil {
		t.Fatalf("create inv acc: %v", err)
	}
	if _, err := svc.AddInvestmentHolding(ctx, user.ID, invAcc.ID, InvestmentHoldingInput{
		AssetClass: "us_stock", Symbol: "AAPL", Name: "Apple", Currency: "USD", Unit: "股",
	}); err == nil {
		t.Fatalf("S05 failed: expected error when adding USD holding to CNY investment account")
	}
}

func TestInvestmentTransferRemainsConsistentWithLinkedBankPosting(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC) }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(auth.NewRepo(pool).CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"))
	bank, err := svc.CreateAccount(ctx, user, AccountInput{
		Name: "人民币银行卡", Preset: "bank_card", OpeningDate: "2026-01-01", OpeningAmountMinor: new(int64),
	})
	must(err)
	cats, err := svc.Categories(ctx, user, "expense", false)
	must(err)
	cnyInvestment, err := svc.CreateInvestmentAccount(ctx, user, InvestmentAccountInput{
		Name: "人民币投资", Mode: "detailed", OpeningDate: "2026-01-01",
	})
	must(err)
	in := TransactionInput{Kind: "expense", Date: "2026-12-09", AmountMinor: 10000, AccountID: bank.ID, CategoryID: cats.Categories[0].ID}
	bankTx, err := svc.CreateTransaction(ctx, user, uuid.NewString(), in)
	must(err)
	_, err = svc.AddInvestmentTransfer(ctx, user, cnyInvestment.ID, InvestmentTransferInput{
		Date: in.Date, Direction: "in", AmountMinor: in.AmountMinor, BankAccountID: bank.ID,
		TransactionID: bankTx.ID, TransactionVersion: bankTx.Version,
	})
	must(err)
	in.AmountMinor = 1
	if _, err := svc.UpdateTransaction(ctx, user, bankTx.ID, bankTx.Version, in); err == nil {
		t.Fatal("accepted a change to the linked transfer amount")
	}
	if _, err := svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
		Kind: "refund", Date: in.Date, AmountMinor: 1, AccountID: bank.ID, OriginalExpenseID: bankTx.ID,
	}); err == nil {
		t.Fatal("accepted a refund without resolving the existing asset link")
	}
	stored, err := svc.Transaction(ctx, user, bankTx.ID)
	must(err)
	if stored.Transaction.AmountMinor != 10000 || len(stored.Refunds) != 0 {
		t.Fatalf("linked posting changed: %+v", stored)
	}

	_, err = svc.SetFXRateOverride(ctx, user, FXRateOverrideInput{Currency: "USD", RateDate: "2026-12-07", Rate: "7"})
	must(err)
	usdInvestment, err := svc.CreateInvestmentAccount(ctx, user, InvestmentAccountInput{
		Name: "美元投资", Currency: "USD", Mode: "detailed", OpeningDate: "2026-01-01", OpeningCashMinor: 10000,
	})
	must(err)
	_, err = svc.AddInvestmentTransfer(ctx, user, usdInvestment.ID, InvestmentTransferInput{
		Direction: "in", Date: "2026-12-09", AmountMinor: 10000,
	})
	must(err)
	change, err := svc.NetWorthChange(ctx, user, "2026-12-07", "2026-12-09")
	must(err)
	if !change.Complete {
		t.Fatalf("expected complete attribution: %+v", change)
	}
	for _, item := range change.Items {
		if item.Key == "investment" && item.AmountMinor != 0 {
			t.Fatalf("a transfer at a constant rate is not investment profit: %+v", item)
		}
	}
}

func TestLoanScheduleClampsShortMonthsToLastDay(t *testing.T) {
	for _, tc := range []struct{ first, second, third string }{
		{"2026-01-31", "2026-02-28", "2026-03-31"},
		{"2028-01-31", "2028-02-29", "2028-03-31"},
		{"2026-12-31", "2027-01-31", "2027-02-28"},
	} {
		schedule := BuildLoanSchedule(Loan{
			StartDate: tc.first, Mode: "auto", RepaymentMethod: "equal_principal",
			InitialPrincipalMinor: 30000, TotalPeriods: 3,
		}, nil, nil)
		if len(schedule) != 3 || schedule[1].DueDate != tc.second || schedule[2].DueDate != tc.third {
			t.Errorf("start %s: unexpected schedule %+v", tc.first, schedule)
		}
	}
}

func TestInvestmentAverageCostUsesYenAsMajorUnit(t *testing.T) {
	account := InvestmentAccount{ID: "a", Mode: "detailed", Currency: "JPY"}
	holdings := []InvestmentHolding{{ID: "h", AccountID: "a", Currency: "JPY"}}
	trades := []InvestmentTrade{{HoldingID: "h", Kind: "buy", Date: "2026-12-01", Quantity: "1", AmountMinor: 12000}}
	_, result := evaluateInvestmentAccountOn(account, "2026-12-01", indexInvestmentHistory(nil, nil, holdings, trades, nil))
	if len(result) != 1 || result[0].AvgCost != "12000" {
		t.Fatalf("unexpected JPY average cost: %+v", result)
	}
}

func TestFinancialHealthDoesNotSubtractUnlinkedLoanInterestFromDailyExpenses(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	user := uuid.NewString()
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC) }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(auth.NewRepo(pool).CreateUser(ctx, user, user+"@mars.test", "test-hash", "", "editor"))
	account, err := svc.CreateAccount(ctx, user, AccountInput{
		Name: "银行卡", Preset: "bank_card", OpeningDate: "2026-09-01", OpeningAmountMinor: new(int64),
	})
	must(err)
	for kind, amount := range map[string]int64{"expense": 100000, "income": 300000} {
		categories, err := svc.Categories(ctx, user, kind, false)
		must(err)
		_, err = svc.CreateTransaction(ctx, user, uuid.NewString(), TransactionInput{
			Kind: kind, Date: "2026-10-01", AmountMinor: amount, AccountID: account.ID, CategoryID: categories.Categories[0].ID,
		})
		must(err)
	}
	for _, currency := range []string{"CNY", "USD"} {
		loan, err := svc.CreateLoan(ctx, user, LoanInput{
			Name: currency, Currency: currency, Mode: "manual", StartDate: "2026-09-01", InitialPrincipalMinor: 100000,
		})
		must(err)
		_, err = svc.RecordLoanRepayment(ctx, user, loan.ID, LoanRepaymentInput{
			Date: "2026-10-05", PrincipalMinor: 50000, InterestMinor: 10000,
		})
		must(err)
	}
	health, err := svc.FinancialHealth(ctx, user, "")
	must(err)
	for _, metric := range health.Metrics {
		if metric.Key == "monthly_surplus" {
			// (3,000 income - 1,000 expense - 600 CNY repayment) / 3 months.
			if metric.NumericValue == nil || math.Abs(*metric.NumericValue-466.67) > 0.01 {
				t.Fatalf("unexpected surplus: %+v", metric)
			}
			return
		}
	}
	t.Fatal("missing monthly surplus")
}

func TestFXRatesAndOverrideBehavior(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, "fx_behavior_user", "FX Behavior", "hash", "owner"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai) }

	// Uninitialized book returns 4 missing summaries and empty history.
	emptyList, err := svc.FXRates(ctx, userID, "")
	if err != nil {
		t.Fatalf("FXRates on empty book: %v", err)
	}
	if emptyList.Book.Initialized || emptyList.AsOfDate != "2026-12-20" || len(emptyList.History) != 0 || len(emptyList.Summaries) != 4 {
		t.Fatalf("unexpected empty FXRates: %+v", emptyList)
	}
	for i, ccy := range []string{"USD", "EUR", "JPY", "HKD"} {
		s := emptyList.Summaries[i]
		if s.Currency != ccy || !s.Missing || s.Source != "none" {
			t.Fatalf("unexpected empty summary[%d]: %+v", i, s)
		}
	}

	// Future date rejected with validation_failed.
	var apiErr *errs.Error
	if _, err := svc.FXRates(ctx, userID, "2026-12-21"); !errors.As(err, &apiErr) || apiErr.Code != errs.CodeValidation {
		t.Fatalf("expected validation error for future FXRates date, got %v", err)
	}
	if _, err := svc.SetFXRateOverride(ctx, userID, FXRateOverrideInput{Currency: "GBP", RateDate: "2026-12-10", Rate: "9.0"}); !errors.As(err, &apiErr) || apiErr.Code != errs.CodeValidation {
		t.Fatalf("expected validation error for unsupported currency, got %v", err)
	}
	if _, err := svc.SetFXRateOverride(ctx, userID, FXRateOverrideInput{Currency: "USD", RateDate: "2026-12-21", Rate: "7.25"}); !errors.As(err, &apiErr) || apiErr.Code != errs.CodeValidation {
		t.Fatalf("expected validation error for future override date, got %v", err)
	}

	// Manual override persists and enforces 7-day staleness relative to asOfDate.
	overridden, err := svc.SetFXRateOverride(ctx, userID, FXRateOverrideInput{
		Currency: "USD",
		RateDate: "2026-12-10",
		Rate:     "7.25",
	})
	if err != nil {
		t.Fatalf("SetFXRateOverride: %v", err)
	}
	if !overridden.Book.Initialized || overridden.AsOfDate != "2026-12-20" {
		t.Fatalf("unexpected override metadata: %+v", overridden)
	}
	usdToday := overridden.Summaries[0]
	if usdToday.Currency != "USD" || usdToday.EffectiveRate != "7.25" || usdToday.Source != "manual" || usdToday.StaleDays != 10 || !usdToday.Expired || usdToday.Missing {
		t.Fatalf("unexpected USD summary on 2026-12-20: %+v", usdToday)
	}

	// Querying on 2026-12-15: 5 days stale, not expired.
	midList, err := svc.FXRates(ctx, userID, "2026-12-15")
	if err != nil {
		t.Fatalf("FXRates 2026-12-15: %v", err)
	}
	if midList.Summaries[0].EffectiveRate != "7.25" || midList.Summaries[0].StaleDays != 5 || midList.Summaries[0].Expired {
		t.Fatalf("unexpected USD summary on 2026-12-15: %+v", midList.Summaries[0])
	}

	// Querying before 2026-12-10: missing.
	beforeList, err := svc.FXRates(ctx, userID, "2026-12-09")
	if err != nil {
		t.Fatalf("FXRates 2026-12-09: %v", err)
	}
	if !beforeList.Summaries[0].Missing {
		t.Fatalf("expected missing USD rate before 2026-12-10, got %+v", beforeList.Summaries[0])
	}

	// Clearing manual override reverts to missing when no auto rate exists.
	cleared, err := svc.SetFXRateOverride(ctx, userID, FXRateOverrideInput{
		Currency: "USD",
		RateDate: "2026-12-10",
		Rate:     "",
	})
	if err != nil {
		t.Fatalf("clear manual override: %v", err)
	}
	if !cleared.Summaries[0].Missing || cleared.Summaries[0].Source != "none" {
		t.Fatalf("expected cleared USD override to revert to missing, got %+v", cleared.Summaries[0])
	}
}

func TestFetchFXBodySafeClientAndLimit(t *testing.T) {
	svc := NewService(nil)
	if svc.fxClient == nil {
		t.Fatal("expected NewService to initialize a reusable fxClient")
	}

	// Default production fxClient must block loopback and previously-missed reserved IPv6 addresses.
	for _, blockedURL := range []string{
		"http://127.0.0.1:80/test",
		"http://[2001:db8::1]/test",
		"http://[2002::1]/test",
		"http://[fec0::1]/test",
	} {
		if _, err := fetchFXBody(t.Context(), svc.fxClient, blockedURL, "", "测试源"); err == nil {
			t.Fatalf("expected production fxClient to block %s", blockedURL)
		}
	}

	// Local httptest server verifies headers, status handling, and fxMaxBodyBytes limit using an injected client.
	var gotUA, gotReferer, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			gotUA = r.Header.Get("User-Agent")
			gotReferer = r.Header.Get("Referer")
			gotAccept = r.Header.Get("Accept")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/status":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/large":
			_, _ = w.Write(bytes.Repeat([]byte("a"), fxMaxBodyBytes+1))
		}
	}))
	defer srv.Close()

	body, err := fetchFXBody(t.Context(), srv.Client(), srv.URL+"/ok", "https://example.test/", "测试源")
	if err != nil {
		t.Fatalf("fetchFXBody /ok: %v", err)
	}
	if string(body) != `{"ok":true}` {
		t.Fatalf("unexpected body: %q", string(body))
	}
	if gotUA != "MarsLedgerFX/1.0" || gotReferer != "https://example.test/" || gotAccept != "application/json" {
		t.Fatalf("unexpected headers: ua=%q referer=%q accept=%q", gotUA, gotReferer, gotAccept)
	}

	if _, err := fetchFXBody(t.Context(), srv.Client(), srv.URL+"/status", "", "测试源"); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("expected HTTP 503 error, got %v", err)
	}

	if _, err := fetchFXBody(t.Context(), srv.Client(), srv.URL+"/large", "", "测试源"); err == nil || !strings.Contains(err.Error(), "响应体过大") {
		t.Fatalf("expected body too large error, got %v", err)
	}
}

func TestRefreshFXRates(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, "fx_refresh_user", "FX Refresh", "hash", "owner"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, shanghai) }

	// Seed a manual override for USD on 2026-12-28; auto refresh must preserve it.
	if _, err := svc.SetFXRateOverride(ctx, userID, FXRateOverrideInput{
		Currency: "USD",
		RateDate: "2026-12-28",
		Rate:     "7.30",
	}); err != nil {
		t.Fatalf("seed manual override: %v", err)
	}

	t.Run("normal upsert preserves manual override", func(t *testing.T) {
		svc.fxFetch = func(context.Context) (resolvedFXBatch, error) {
			return resolvedFXBatch{
				Date:       "2026-12-28",
				SourceText: "中国外汇交易中心中间价（已与欧洲央行交叉校验）",
				Items: map[string]resolvedFXItem{
					"USD": {Rate: "7.01", Source: fxSourceCFETS},
					"EUR": {Rate: "7.60", Source: fxSourceCFETS},
					"JPY": {Rate: "0.045", Source: fxSourceCFETS},
					"HKD": {Rate: "0.90", Source: fxSourceCFETS},
				},
			}, nil
		}
		res, err := svc.RefreshFXRates(ctx, userID)
		if err != nil {
			t.Fatalf("RefreshFXRates: %v", err)
		}
		if res.UpdatedCount != 4 || res.RateDate != "2026-12-28" || len(res.Rejected) != 0 {
			t.Fatalf("unexpected refresh result: %+v", res)
		}
		// USD keeps manual override 7.3 while AutoRate is updated to 7.01.
		if res.Summaries[0].Currency != "USD" || res.Summaries[0].EffectiveRate != "7.3" || res.Summaries[0].Source != "manual" || res.Summaries[0].AutoRate != "7.01" {
			t.Fatalf("expected USD manual override preserved with auto rate 7.01, got %+v", res.Summaries[0])
		}
		// EUR uses auto rate 7.60 from cfets.
		if res.Summaries[1].Currency != "EUR" || res.Summaries[1].EffectiveRate != "7.60" || res.Summaries[1].Source != fxSourceCFETS {
			t.Fatalf("unexpected EUR summary: %+v", res.Summaries[1])
		}
	})

	t.Run("all currencies rejected returns ledger_fx_cross_check_failed", func(t *testing.T) {
		svc.fxFetch = func(context.Context) (resolvedFXBatch, error) {
			return resolvedFXBatch{
				Date: "2026-12-28",
				Rejected: []FXRejectedRate{
					{Currency: "USD", RateDate: "2026-12-28", PrimaryRate: "7.0", BackupRate: "7.8", DeviationPct: "11.43%", Reason: "deviation too high"},
				},
				Warnings: []string{"USD 同日双源偏差超过 5%"},
			}, nil
		}
		var apiErr *errs.Error
		if _, err := svc.RefreshFXRates(ctx, userID); !errors.As(err, &apiErr) || apiErr.Code != errs.Code("ledger_fx_cross_check_failed") || apiErr.Status != http.StatusConflict {
			t.Fatalf("expected 409 ledger_fx_cross_check_failed, got %v", err)
		}
	})

	t.Run("fetch failure returns ledger_fx_fetch_failed", func(t *testing.T) {
		svc.fxFetch = func(context.Context) (resolvedFXBatch, error) {
			return resolvedFXBatch{}, errors.New("双源获取汇率均失败")
		}
		var apiErr *errs.Error
		if _, err := svc.RefreshFXRates(ctx, userID); !errors.As(err, &apiErr) || apiErr.Code != errs.Code("ledger_fx_fetch_failed") || apiErr.Status != http.StatusConflict {
			t.Fatalf("expected 409 ledger_fx_fetch_failed, got %v", err)
		}
	})
}

func TestRefreshAllBooksFXRates(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userA := uuid.NewString()
	userB := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userA, "fx_all_a", "FX All A", "hash", "owner"); err != nil {
		t.Fatalf("create userA: %v", err)
	}
	if err := auth.NewRepo(pool).CreateUser(ctx, userB, "fx_all_b", "FX All B", "hash", "editor"); err != nil {
		t.Fatalf("create userB: %v", err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 28, 12, 0, 0, 0, shanghai) }

	// Initialize both books (userA with a manual override, userB via an account).
	if _, err := svc.SetFXRateOverride(ctx, userA, FXRateOverrideInput{
		Currency: "USD",
		RateDate: "2026-12-28",
		Rate:     "7.35",
	}); err != nil {
		t.Fatalf("init userA book: %v", err)
	}
	if _, err := svc.CreateAccount(ctx, userB, AccountInput{
		Name: "B银行卡", Preset: "bank_card", OpeningDate: "2026-12-01", OpeningAmountMinor: new(int64),
	}); err != nil {
		t.Fatalf("init userB book: %v", err)
	}

	fetchCalls := 0
	svc.fxFetch = func(context.Context) (resolvedFXBatch, error) {
		fetchCalls++
		return resolvedFXBatch{
			Date: "2026-12-28",
			Items: map[string]resolvedFXItem{
				"USD": {Rate: "7.05", Source: fxSourceCFETS},
				"EUR": {Rate: "7.65", Source: fxSourceCFETS},
			},
		}, nil
	}

	updated, err := svc.RefreshAllBooksFXRates(ctx)
	if err != nil {
		t.Fatalf("RefreshAllBooksFXRates: %v", err)
	}
	if updated != 2 || fetchCalls != 1 {
		t.Fatalf("expected updated=2 fetchCalls=1, got updated=%d fetchCalls=%d", updated, fetchCalls)
	}

	ratesA, err := svc.FXRates(ctx, userA, "2026-12-28")
	if err != nil {
		t.Fatalf("FXRates userA: %v", err)
	}
	if ratesA.Summaries[0].EffectiveRate != "7.35" || ratesA.Summaries[0].Source != "manual" || ratesA.Summaries[0].AutoRate != "7.05" {
		t.Fatalf("expected userA manual override preserved, got %+v", ratesA.Summaries[0])
	}
	if ratesA.Summaries[1].EffectiveRate != "7.65" || ratesA.Summaries[1].Source != fxSourceCFETS {
		t.Fatalf("expected userA EUR auto rate 7.65, got %+v", ratesA.Summaries[1])
	}

	ratesB, err := svc.FXRates(ctx, userB, "2026-12-28")
	if err != nil {
		t.Fatalf("FXRates userB: %v", err)
	}
	if ratesB.Summaries[0].EffectiveRate != "7.05" || ratesB.Summaries[0].Source != fxSourceCFETS {
		t.Fatalf("expected userB USD auto rate 7.05, got %+v", ratesB.Summaries[0])
	}

	// Fetch failure propagates error with 0 books updated.
	svc.fxFetch = func(context.Context) (resolvedFXBatch, error) {
		return resolvedFXBatch{}, errors.New("network down")
	}
	if count, err := svc.RefreshAllBooksFXRates(ctx); err == nil || count != 0 {
		t.Fatalf("expected error and 0 updated on fetch failure, got count=%d err=%v", count, err)
	}
}

func TestBookAssetDataIndexAssets(t *testing.T) {
	t.Run("groups asset child slices by foreign key and preserves flat slices", func(t *testing.T) {
		data := bookAssetData{
			loanRepayments: []LoanRepayment{
				{ID: "r1", LoanID: "loan-1", Date: "2026-01-15"},
				{ID: "r2", LoanID: "loan-2", Date: "2026-01-20"},
				{ID: "r3", LoanID: "loan-1", Date: "2026-02-15"},
			},
			loanAdjustments: []LoanAdjustment{
				{ID: "a1", LoanID: "loan-1", EffectiveDate: "2026-02-01"},
				{ID: "a2", LoanID: "loan-2", EffectiveDate: "2026-03-01"},
			},
			receivableEvents: []ReceivableEvent{
				{ID: "e1", ReceivableID: "rec-1", Kind: "collect", AmountMinor: 100},
				{ID: "e2", ReceivableID: "rec-2", Kind: "writeoff", AmountMinor: 200},
				{ID: "e3", ReceivableID: "rec-1", Kind: "collect", AmountMinor: 300},
			},
			physicalVals: []PhysicalValuation{
				{ID: "v1", AssetID: "pa-1", ValuationDate: "2026-01-01", ValueMinor: 1000},
				{ID: "v2", AssetID: "pa-2", ValuationDate: "2026-02-01", ValueMinor: 2000},
				{ID: "v3", AssetID: "pa-1", ValuationDate: "2026-03-01", ValueMinor: 1500},
			},
			invValuations: []InvestmentValuation{
				{ID: "iv1", AccountID: "inv-1", ValuationDate: "2026-03-01", ValueMinor: 5000},
			},
		}

		data.indexAssets()

		if len(data.loanRepayments) != 3 || len(data.loanAdjustments) != 2 || len(data.receivableEvents) != 3 || len(data.physicalVals) != 3 {
			t.Fatalf("expected original flat slices to be preserved")
		}
		if got := data.loanRepaymentsByLoan["loan-1"]; len(got) != 2 || got[0].ID != "r1" || got[1].ID != "r3" {
			t.Fatalf("unexpected loan-1 repayments: %+v", got)
		}
		if got := data.loanRepaymentsByLoan["loan-2"]; len(got) != 1 || got[0].ID != "r2" {
			t.Fatalf("unexpected loan-2 repayments: %+v", got)
		}
		if got := data.loanAdjustmentsByLoan["loan-1"]; len(got) != 1 || got[0].ID != "a1" {
			t.Fatalf("unexpected loan-1 adjustments: %+v", got)
		}
		if got := data.loanAdjustmentsByLoan["loan-2"]; len(got) != 1 || got[0].ID != "a2" {
			t.Fatalf("unexpected loan-2 adjustments: %+v", got)
		}
		if got := data.receivableEventsByRec["rec-1"]; len(got) != 2 || got[0].ID != "e1" || got[1].ID != "e3" {
			t.Fatalf("unexpected rec-1 events: %+v", got)
		}
		if got := data.receivableEventsByRec["rec-2"]; len(got) != 1 || got[0].ID != "e2" {
			t.Fatalf("unexpected rec-2 events: %+v", got)
		}
		if got := data.physicalValsByAsset["pa-1"]; len(got) != 2 || got[0].ID != "v1" || got[1].ID != "v3" {
			t.Fatalf("unexpected pa-1 valuations: %+v", got)
		}
		if got := data.physicalValsByAsset["pa-2"]; len(got) != 1 || got[0].ID != "v2" {
			t.Fatalf("unexpected pa-2 valuations: %+v", got)
		}
		if got := data.investmentHistory.valuations["inv-1"]; len(got) != 1 || got[0].ID != "iv1" {
			t.Fatalf("unexpected investment history valuations: %+v", got)
		}
	})

	t.Run("empty data is safe", func(t *testing.T) {
		var data bookAssetData
		data.indexAssets()

		if data.loanRepaymentsByLoan == nil || len(data.loanRepaymentsByLoan) != 0 {
			t.Fatalf("expected non-nil empty loanRepaymentsByLoan, got %#v", data.loanRepaymentsByLoan)
		}
		if data.loanAdjustmentsByLoan == nil || len(data.loanAdjustmentsByLoan) != 0 {
			t.Fatalf("expected non-nil empty loanAdjustmentsByLoan, got %#v", data.loanAdjustmentsByLoan)
		}
		if data.receivableEventsByRec == nil || len(data.receivableEventsByRec) != 0 {
			t.Fatalf("expected non-nil empty receivableEventsByRec, got %#v", data.receivableEventsByRec)
		}
		if data.physicalValsByAsset == nil || len(data.physicalValsByAsset) != 0 {
			t.Fatalf("expected non-nil empty physicalValsByAsset, got %#v", data.physicalValsByAsset)
		}
		if len(data.loanRepaymentsByLoan["missing"]) != 0 ||
			len(data.loanAdjustmentsByLoan["missing"]) != 0 ||
			len(data.receivableEventsByRec["missing"]) != 0 ||
			len(data.physicalValsByAsset["missing"]) != 0 {
			t.Fatalf("expected missing key lookups to be empty")
		}
	})
}

func TestLinkOrCreateBankTxNoopPaths(t *testing.T) {
	ctx := t.Context()
	book := Book{Today: "2026-12-20"}
	cases := []struct {
		name string
		spec bankTxLinkSpec
	}{
		{
			name: "empty transaction and empty account",
			spec: bankTxLinkSpec{
				BusinessType: "loan_repayment",
				BusinessID:   uuid.NewString(),
				Kind:         "expense",
				Date:         "2026-12-20",
				AmountMinor:  10000,
				Currency:     "CNY",
			},
		},
		{
			name: "empty transaction and zero amount",
			spec: bankTxLinkSpec{
				BusinessType: "loan_repayment",
				BusinessID:   uuid.NewString(),
				AccountID:    uuid.NewString(),
				Kind:         "expense",
				Date:         "2026-12-20",
				AmountMinor:  0,
				Currency:     "CNY",
			},
		},
		{
			name: "empty transaction and negative amount",
			spec: bankTxLinkSpec{
				BusinessType: "loan_repayment",
				BusinessID:   uuid.NewString(),
				AccountID:    uuid.NewString(),
				Kind:         "expense",
				Date:         "2026-12-20",
				AmountMinor:  -100,
				Currency:     "CNY",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			txID, err := linkOrCreateBankTx(ctx, nil, uuid.NewString(), book, tc.spec)
			if err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
			if txID != nil {
				t.Fatalf("expected nil txID, got %q", *txID)
			}
		})
	}
}

func TestBankTxLinkSpecBoundariesIntegration(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, "bank_tx_link_user", "Bank Tx Link", "hash", "owner"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai) }

	assertErrCode := func(t *testing.T, err error, want errs.Code) {
		t.Helper()
		var apiErr *errs.Error
		if !errors.As(err, &apiErr) || apiErr.Code != want {
			t.Fatalf("expected error code %q, got %v", want, err)
		}
	}

	opening := int64(10000000)
	bankA, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "银行卡A", Preset: "bank_card", OpeningDate: "2026-10-01", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatalf("create bankA: %v", err)
	}
	bankB, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "银行卡B", Preset: "bank_card", OpeningDate: "2026-10-01", OpeningAmountMinor: &opening,
	})
	if err != nil {
		t.Fatalf("create bankB: %v", err)
	}
	usdBank, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "美元信用卡", Preset: "credit_card", Currency: "USD", OpeningDate: "2026-10-01", OpeningAmountMinor: new(int64),
	})
	if err != nil {
		t.Fatalf("create usdBank: %v", err)
	}
	expCat, err := svc.CreateCategory(ctx, userID, "房贷支出", "expense")
	if err != nil {
		t.Fatalf("create expCat: %v", err)
	}
	incCat, err := svc.CreateCategory(ctx, userID, "回款收入", "income")
	if err != nil {
		t.Fatalf("create incCat: %v", err)
	}

	expTx, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-10", AmountMinor: 100000, AccountID: bankA.ID, CategoryID: expCat.ID, Note: "支出流水",
	})
	if err != nil {
		t.Fatalf("create expTx: %v", err)
	}
	incTx, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "income", Date: "2026-12-10", AmountMinor: 100000, AccountID: bankA.ID, CategoryID: incCat.ID, Note: "收入流水",
	})
	if err != nil {
		t.Fatalf("create incTx: %v", err)
	}
	usdExpTx, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-10", AmountMinor: 100000, AccountID: usdBank.ID, CategoryID: expCat.ID, Note: "美元支出",
	})
	if err != nil {
		t.Fatalf("create usdExpTx: %v", err)
	}
	refundedExpTx, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-10", AmountMinor: 100000, AccountID: bankA.ID, CategoryID: expCat.ID, Note: "已退款支出",
	})
	if err != nil {
		t.Fatalf("create refundedExpTx: %v", err)
	}
	if _, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "refund", Date: "2026-12-11", AmountMinor: 10000, AccountID: bankA.ID, OriginalExpenseID: refundedExpTx.ID,
	}); err != nil {
		t.Fatalf("create refund: %v", err)
	}

	loan, err := svc.CreateLoan(ctx, userID, LoanInput{
		Name: "测试贷款", Mode: "manual", StartDate: "2026-11-01", InitialPrincipalMinor: 5000000,
	})
	if err != nil {
		t.Fatalf("create loan: %v", err)
	}

	// 1. Existing-tx link conflict checks
	_, err = svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-10", PrincipalMinor: 100000, AccountID: bankA.ID,
		TransactionID: expTx.ID, TransactionVersion: expTx.Version + 1,
	})
	assertErrCode(t, err, "ledger_version_conflict")

	_, err = svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-10", PrincipalMinor: 100000, AccountID: bankA.ID,
		TransactionID: incTx.ID, TransactionVersion: incTx.Version,
	})
	assertErrCode(t, err, "ledger_link_direction_mismatch")

	_, err = svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-10", PrincipalMinor: 100000, AccountID: bankB.ID,
		TransactionID: expTx.ID, TransactionVersion: expTx.Version,
	})
	assertErrCode(t, err, "ledger_link_account_mismatch")

	_, err = svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-10", PrincipalMinor: 90000, AccountID: bankA.ID,
		TransactionID: expTx.ID, TransactionVersion: expTx.Version,
	})
	assertErrCode(t, err, "ledger_link_amount_mismatch")

	_, err = svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-10", PrincipalMinor: 100000, AccountID: usdBank.ID,
		TransactionID: usdExpTx.ID, TransactionVersion: usdExpTx.Version,
	})
	assertErrCode(t, err, "ledger_link_currency_mismatch")

	_, err = svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-10", PrincipalMinor: 100000, AccountID: bankA.ID,
		TransactionID: refundedExpTx.ID, TransactionVersion: refundedExpTx.Version,
	})
	assertErrCode(t, err, "ledger_tx_has_refunds")

	// Link expTx once successfully, then verify duplicate linking fails.
	if _, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-10", PrincipalMinor: 100000, AccountID: bankA.ID,
		TransactionID: expTx.ID, TransactionVersion: expTx.Version,
	}); err != nil {
		t.Fatalf("first link repayment: %v", err)
	}
	_, err = svc.AdjustLoan(ctx, userID, loan.ID, LoanAdjustmentInput{
		EffectiveDate: "2026-12-10", Kind: "prepayment", PrepaymentMinor: 100000,
		AccountID: bankA.ID, TransactionID: expTx.ID,
	})
	assertErrCode(t, err, "ledger_tx_already_linked")

	// 2. Create-and-link path: currency mismatch rejected
	_, err = svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
		Date: "2026-12-12", PrincipalMinor: 50000, AccountID: usdBank.ID,
	})
	assertErrCode(t, err, errs.CodeValidation)

	// 3. Create-and-link path: physical asset disposal without CategoryID auto-creates income tx with default category
	pa, err := svc.CreatePhysicalAsset(ctx, userID, PhysicalAssetInput{
		Name: "旧相机", Category: "electronics", Currency: "CNY", AcquisitionMode: "opening",
		AcquiredDate: "2026-11-01", OwnershipRatioBps: 10000, ValuationMode: "manual",
		InitialValueMinor: 500000,
	})
	if err != nil {
		t.Fatalf("create physical asset: %v", err)
	}
	disposed, err := svc.DisposePhysicalAsset(ctx, userID, pa.ID, PhysicalDisposalInput{
		Kind: "sold", Date: "2026-12-15", ProceedsMinor: 320000, FeeMinor: 20000, AccountID: bankA.ID,
	})
	if err != nil {
		t.Fatalf("dispose physical asset: %v", err)
	}
	if disposed.Asset.DisposalKind != "sold" || disposed.Asset.DisposalProceedsMinor != 320000 {
		t.Fatalf("unexpected disposed asset: %+v", disposed.Asset)
	}
}

func TestComputeNetWorthChange(t *testing.T) {
	book := Book{Initialized: true, Today: "2026-12-31"}
	disposalDate := "2026-12-15"

	itemByKey := func(items []NetWorthChangeItem) map[string]NetWorthChangeItem {
		out := make(map[string]NetWorthChangeItem, len(items))
		for _, item := range items {
			out[item.Key] = item
		}
		return out
	}

	cases := []struct {
		name           string
		startDate      string
		endDate        string
		data           bookAssetData
		cashflow       periodCashflow
		wantComplete   bool
		wantStartNW    int64
		wantEndNW      int64
		wantNetChange  *int64
		wantGrowthPct  *float64
		wantItems      map[string]int64
		wantNoKeys     []string
		wantMinMissing int
	}{
		{
			name:      "complete attribution with cashflow, scope, physical depreciation, and disposal",
			startDate: "2026-11-30",
			endDate:   "2026-12-31",
			data: bookAssetData{
				earliestOpeningDate: "2026-01-01",
				accountSnapshots: map[string][]AccountSnapshot{
					"2026-11-30": {
						{
							Account:      Account{ID: "bank-a", Name: "主卡", Kind: "bank", Currency: "CNY", OpeningDate: "2026-01-01", OpeningAmountMinor: 1000000},
							BalanceMinor: 1000000,
						},
					},
					"2026-12-31": {
						{
							Account:      Account{ID: "bank-a", Name: "主卡", Kind: "bank", Currency: "CNY", OpeningDate: "2026-01-01", OpeningAmountMinor: 1000000},
							BalanceMinor: 1380000,
						},
						{
							Account:      Account{ID: "bank-b", Name: "新开卡", Kind: "bank", Currency: "CNY", OpeningDate: "2026-12-10", OpeningAmountMinor: 500000},
							BalanceMinor: 500000,
						},
					},
				},
				physicalAssets: []PhysicalAsset{
					{
						ID:                 "car-1",
						Name:               "家用车",
						Category:           "vehicle",
						Currency:           "CNY",
						AcquisitionMode:    "purchase",
						AcquiredDate:       "2026-01-01",
						OwnershipRatioBps:  10000,
						ValuationMode:      "depreciation",
						InitialValueMinor:  12000000,
						ResidualValueMinor: 3000000,
						DepreciationMonths: 60,
					},
					{
						ID:                    "phone-1",
						Name:                  "旧手机",
						Category:              "electronics",
						Currency:              "CNY",
						AcquisitionMode:       "purchase",
						AcquiredDate:          "2026-01-01",
						OwnershipRatioBps:     10000,
						ValuationMode:         "manual",
						InitialValueMinor:     100000,
						DisposalDate:          &disposalDate,
						DisposalKind:          "sold",
						DisposalProceedsMinor: 90000,
						DisposalFeeMinor:      10000,
					},
				},
			},
			cashflow:      periodCashflow{IncomeMinor: 500000, ExpenseMinor: 200000},
			wantComplete:  true,
			wantStartNW:   11600000,
			wantEndNW:     12230000,
			wantNetChange: func() *int64 { v := int64(630000); return &v }(),
			wantGrowthPct: func() *float64 { v := 5.43; return &v }(),
			wantItems: map[string]int64{
				"cashflow":     300000,
				"investment":   0,
				"fx":           0,
				"depreciation": -150000,
				"valuation":    -20000,
				"scope":        500000,
			},
			wantNoKeys: []string{"unreconciled", "receivable_loss"},
		},
		{
			name:      "investment gain and fx impact exclude period capital transfer",
			startDate: "2026-11-30",
			endDate:   "2026-12-31",
			data: bookAssetData{
				earliestOpeningDate: "2026-01-01",
				fxRates: []FXRate{
					{Currency: "USD", RateDate: "2026-11-30", AutoRate: "7.00", AutoSource: "cfets"},
					{Currency: "USD", RateDate: "2026-12-31", AutoRate: "7.20", AutoSource: "cfets"},
				},
				invAccounts: []InvestmentAccount{
					{ID: "inv-usd", Name: "美股账户", Mode: "simple", Currency: "USD", OpeningDate: "2026-01-01"},
				},
				invValuations: []InvestmentValuation{
					{ID: "v1", AccountID: "inv-usd", ValuationDate: "2026-11-30", ValueMinor: 100000},
					{ID: "v2", AccountID: "inv-usd", ValuationDate: "2026-12-31", ValueMinor: 170000},
				},
				invTransfers: []InvestmentTransfer{
					{ID: "t1", InvestmentAccountID: "inv-usd", Date: "2026-12-10", Direction: "in", AmountMinor: 50000},
				},
			},
			cashflow:      periodCashflow{},
			wantComplete:  true,
			wantStartNW:   700000,
			wantEndNW:     1224000,
			wantNetChange: func() *int64 { v := int64(524000); return &v }(),
			wantGrowthPct: func() *float64 { v := 74.86; return &v }(),
			wantItems: map[string]int64{
				"cashflow":     0,
				"investment":   140000,
				"fx":           34000,
				"depreciation": 0,
				"valuation":    0,
				"unreconciled": 350000,
			},
		},
		{
			name:      "missing FX rate marks Complete=false and clears net change",
			startDate: "2026-11-30",
			endDate:   "2026-12-31",
			data: bookAssetData{
				earliestOpeningDate: "2026-01-01",
				accountSnapshots: map[string][]AccountSnapshot{
					"2026-11-30": {
						{
							Account:      Account{ID: "usd-1", Name: "美元卡", Kind: "bank", Currency: "USD", OpeningDate: "2026-01-01"},
							BalanceMinor: 10000,
						},
					},
					"2026-12-31": {
						{
							Account:      Account{ID: "usd-1", Name: "美元卡", Kind: "bank", Currency: "USD", OpeningDate: "2026-01-01"},
							BalanceMinor: 12000,
						},
					},
				},
			},
			cashflow:       periodCashflow{},
			wantComplete:   false,
			wantStartNW:    0,
			wantEndNW:      0,
			wantNetChange:  nil,
			wantGrowthPct:  nil,
			wantMinMissing: 2,
			wantNoKeys:     []string{"unreconciled"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.data
			data.indexAssets()

			got := computeNetWorthChange(book, tc.startDate, tc.endDate, data, tc.cashflow)
			if got.Complete != tc.wantComplete {
				t.Fatalf("Complete = %v, want %v (reasons=%v)", got.Complete, tc.wantComplete, got.MissingReasons)
			}
			if got.StartNetWorthMinor != tc.wantStartNW || got.EndNetWorthMinor != tc.wantEndNW {
				t.Fatalf("net worth = (%d -> %d), want (%d -> %d)", got.StartNetWorthMinor, got.EndNetWorthMinor, tc.wantStartNW, tc.wantEndNW)
			}
			if tc.wantNetChange == nil {
				if got.NetChangeMinor != nil {
					t.Fatalf("NetChangeMinor = %d, want nil", *got.NetChangeMinor)
				}
			} else if got.NetChangeMinor == nil || *got.NetChangeMinor != *tc.wantNetChange {
				t.Fatalf("NetChangeMinor = %v, want %d", got.NetChangeMinor, *tc.wantNetChange)
			}
			if tc.wantGrowthPct == nil {
				if got.GrowthRatePct != nil {
					t.Fatalf("GrowthRatePct = %v, want nil", *got.GrowthRatePct)
				}
			} else if got.GrowthRatePct == nil || math.Abs(*got.GrowthRatePct-*tc.wantGrowthPct) > 0.001 {
				t.Fatalf("GrowthRatePct = %v, want %.2f", got.GrowthRatePct, *tc.wantGrowthPct)
			}
			if len(got.MissingReasons) < tc.wantMinMissing {
				t.Fatalf("MissingReasons len = %d, want >= %d (%v)", len(got.MissingReasons), tc.wantMinMissing, got.MissingReasons)
			}

			items := itemByKey(got.Items)
			for key, wantAmt := range tc.wantItems {
				item, ok := items[key]
				if !ok {
					t.Fatalf("missing attribution item %q in %+v", key, got.Items)
				}
				if item.AmountMinor != wantAmt {
					t.Fatalf("item %q AmountMinor = %d, want %d", key, item.AmountMinor, wantAmt)
				}
			}
			for _, key := range tc.wantNoKeys {
				if item, ok := items[key]; ok {
					t.Fatalf("unexpected attribution item %q: %+v", key, item)
				}
			}
		})
	}
}

func TestComputeFinancialHealth(t *testing.T) {
	book := Book{Initialized: true, Today: "2026-12-15"}
	asOf := "2026-12-15"
	window := buildFinancialHealthWindow(asOf)
	if window.StartPrev != "2026-08-31" || window.Start != "2026-09-01" || window.End != "2026-11-30" {
		t.Fatalf("unexpected financial health window: %+v", window)
	}

	metricByKey := func(metrics []HealthMetric) map[string]HealthMetric {
		out := make(map[string]HealthMetric, len(metrics))
		for _, m := range metrics {
			out[m.Key] = m
		}
		return out
	}

	type metricExpect struct {
		status       string
		value        *float64
		displayValue string
	}
	f64 := func(v float64) *float64 { return &v }

	cases := []struct {
		name             string
		data             bookAssetData
		cashflow3m       periodCashflow
		wantShortTermDue int64
		wantPrepayment   int64
		wantMetrics      map[string]metricExpect
	}{
		{
			name: "usable cash deducts short-term debt and excludes credit deductible",
			data: bookAssetData{
				earliestOpeningDate: "2026-01-01",
				accountSnapshots: map[string][]AccountSnapshot{
					asOf: {
						{Account: Account{ID: "bank", Name: "工资卡", Kind: "bank", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: 100000},
						{Account: Account{ID: "cc-pos", Name: "信用卡溢缴款", Kind: "credit", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: 50000},
						{Account: Account{ID: "cc-debt", Name: "信用卡账单", Kind: "credit", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: -120000},
					},
				},
			},
			cashflow3m:       periodCashflow{IncomeMinor: 900000, ExpenseMinor: 600000},
			wantShortTermDue: 120000,
			wantMetrics: map[string]metricExpect{
				"cash_runway":     {status: "warning", value: f64(0.0), displayValue: "0 个月"},
				"monthly_surplus": {status: "healthy", value: f64(1000.0)},
				"dti_ratio":       {status: "healthy", value: f64(0.0)},
				"savings_rate":    {status: "healthy", value: f64(33.3)},
			},
		},
		{
			name: "zero expense base makes cash_runway unavailable",
			data: bookAssetData{
				earliestOpeningDate: "2026-01-01",
				accountSnapshots: map[string][]AccountSnapshot{
					asOf: {
						{Account: Account{ID: "bank", Name: "工资卡", Kind: "bank", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: 500000},
					},
				},
			},
			cashflow3m: periodCashflow{IncomeMinor: 0, ExpenseMinor: 0},
			wantMetrics: map[string]metricExpect{
				"cash_runway":     {status: "unavailable", displayValue: "暂无支出基数"},
				"monthly_surplus": {status: "watch", value: f64(0.0)},
				"dti_ratio":       {status: "unavailable"},
				"savings_rate":    {status: "unavailable"},
			},
		},
		{
			name: "regular loan payment separated from prepayment",
			data: bookAssetData{
				earliestOpeningDate: "2026-01-01",
				accountSnapshots: map[string][]AccountSnapshot{
					asOf: {
						{Account: Account{ID: "bank", Name: "工资卡", Kind: "bank", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: 1800000},
					},
				},
				loans: []Loan{
					{ID: "loan-1", Name: "房贷", Currency: "CNY", Mode: "manual", StartDate: "2026-01-01", InitialPrincipalMinor: 10000000},
				},
				loanRepayments: []LoanRepayment{
					{ID: "r1", LoanID: "loan-1", Date: "2026-10-05", IsPrepayment: false, PrincipalMinor: 200000, InterestMinor: 100000, TotalMinor: 300000},
					{ID: "r2", LoanID: "loan-1", Date: "2026-11-05", IsPrepayment: true, PrincipalMinor: 900000, InterestMinor: 0, TotalMinor: 900000},
				},
			},
			cashflow3m:     periodCashflow{IncomeMinor: 1500000, ExpenseMinor: 600000},
			wantPrepayment: 900000,
			wantMetrics: map[string]metricExpect{
				"cash_runway":     {status: "healthy", value: f64(6.0)},
				"monthly_surplus": {status: "warning", value: f64(-1000.0)},
				"dti_ratio":       {status: "healthy", value: f64(20.0)},
				"savings_rate":    {status: "healthy", value: f64(53.3)},
			},
		},
		{
			name: "watch tier thresholds across runway, dti, debt_to_asset, and savings_rate",
			data: bookAssetData{
				earliestOpeningDate: "2026-01-01",
				accountSnapshots: map[string][]AccountSnapshot{
					asOf: {
						{Account: Account{ID: "bank", Name: "工资卡", Kind: "bank", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: 1400000},
						{Account: Account{ID: "cc", Name: "信用卡", Kind: "credit", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: -100000},
					},
				},
				loans: []Loan{
					{ID: "loan-1", Name: "车贷", Currency: "CNY", Mode: "manual", StartDate: "2026-01-01", InitialPrincipalMinor: 900000},
				},
				loanRepayments: []LoanRepayment{
					{ID: "r1", LoanID: "loan-1", Date: "2026-10-10", IsPrepayment: false, PrincipalMinor: 300000, InterestMinor: 60000, TotalMinor: 360000},
				},
			},
			cashflow3m:       periodCashflow{IncomeMinor: 900000, ExpenseMinor: 640000},
			wantShortTermDue: 100000,
			wantMetrics: map[string]metricExpect{
				"cash_runway":   {status: "watch", value: f64(3.9)},
				"dti_ratio":     {status: "watch", value: f64(40.0)},
				"debt_to_asset": {status: "watch", value: f64(50.0)},
				"savings_rate":  {status: "watch", value: f64(22.2)},
			},
		},
		{
			name: "warning tier thresholds across runway, dti, debt_to_asset, and savings_rate",
			data: bookAssetData{
				earliestOpeningDate: "2026-01-01",
				accountSnapshots: map[string][]AccountSnapshot{
					asOf: {
						{Account: Account{ID: "bank", Name: "工资卡", Kind: "bank", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: 500000},
						{Account: Account{ID: "cc", Name: "信用卡", Kind: "credit", Currency: "CNY", OpeningDate: "2026-01-01"}, BalanceMinor: -100000},
					},
				},
				loans: []Loan{
					{ID: "loan-1", Name: "消费贷", Currency: "CNY", Mode: "manual", StartDate: "2026-01-01", InitialPrincipalMinor: 1000000},
				},
				loanRepayments: []LoanRepayment{
					{ID: "r1", LoanID: "loan-1", Date: "2026-10-10", IsPrepayment: false, PrincipalMinor: 500000, InterestMinor: 100000, TotalMinor: 600000},
				},
			},
			cashflow3m:       periodCashflow{IncomeMinor: 1000000, ExpenseMinor: 850000},
			wantShortTermDue: 100000,
			wantMetrics: map[string]metricExpect{
				"cash_runway":   {status: "warning", value: f64(0.8)},
				"dti_ratio":     {status: "warning", value: f64(60.0)},
				"debt_to_asset": {status: "warning", value: f64(120.0)},
				"savings_rate":  {status: "warning", value: f64(5.0)},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.data
			data.indexAssets()

			got := computeFinancialHealth(book, asOf, window, data, tc.cashflow3m)
			if len(got.Metrics) != 9 {
				t.Fatalf("expected 9 metrics, got %d", len(got.Metrics))
			}
			if got.ShortTermDueMinor != tc.wantShortTermDue {
				t.Fatalf("ShortTermDueMinor = %d, want %d", got.ShortTermDueMinor, tc.wantShortTermDue)
			}
			if got.PrepaymentMinor != tc.wantPrepayment {
				t.Fatalf("PrepaymentMinor = %d, want %d", got.PrepaymentMinor, tc.wantPrepayment)
			}
			metrics := metricByKey(got.Metrics)
			for key, want := range tc.wantMetrics {
				m, ok := metrics[key]
				if !ok {
					t.Fatalf("missing metric %q", key)
				}
				if m.Status != want.status {
					t.Fatalf("metric %q status = %q, want %q (metric=%+v)", key, m.Status, want.status, m)
				}
				if want.displayValue != "" && m.DisplayValue != want.displayValue {
					t.Fatalf("metric %q DisplayValue = %q, want %q", key, m.DisplayValue, want.displayValue)
				}
				if want.value != nil {
					if m.NumericValue == nil || math.Abs(*m.NumericValue-*want.value) > 0.01 {
						t.Fatalf("metric %q NumericValue = %v, want %.2f", key, m.NumericValue, *want.value)
					}
				} else if want.status == "unavailable" && m.NumericValue != nil {
					t.Fatalf("metric %q NumericValue = %.2f, want nil for unavailable", key, *m.NumericValue)
				}
			}
		})
	}
}

func TestAssetLinkCreditAccountRulesIntegration(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, "asset_credit_rule_user", "Asset Credit Rule", "hash", "owner"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai) }

	assertValidationErr := func(t *testing.T, err error) {
		t.Helper()
		var apiErr *errs.Error
		if !errors.As(err, &apiErr) || apiErr.Code != errs.CodeValidation || apiErr.Status != http.StatusBadRequest {
			t.Fatalf("expected 400 validation_failed, got %v", err)
		}
	}

	zero := int64(0)
	creditAcc, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "招商信用卡", Preset: "credit_card", OpeningDate: "2026-10-01", OpeningAmountMinor: &zero,
	})
	if err != nil {
		t.Fatalf("create creditAcc: %v", err)
	}

	// Setup assets for income and expense tests.
	rec, err := svc.CreateReceivable(ctx, userID, ReceivableInput{
		Counterparty: "老王", Kind: "loan_out", Currency: "CNY",
		PrincipalMinor: 100000, StartDate: "2026-12-01", IsOpening: false,
		AccountID: creditAcc.ID,
	})
	if err != nil {
		t.Fatalf("create receivable on credit account should succeed: %v", err)
	}
	if rec.TransactionID == nil || *rec.TransactionID == "" {
		t.Fatalf("expected receivable creation to create expense transaction")
	}

	// Write off part of receivable so we can also test recover.
	if _, err := svc.RecordReceivableEvent(ctx, userID, rec.ID, ReceivableEventInput{
		Kind: "writeoff", Date: "2026-12-02", AmountMinor: 20000,
	}); err != nil {
		t.Fatalf("writeoff receivable: %v", err)
	}

	invAcc, err := svc.CreateInvestmentAccount(ctx, userID, InvestmentAccountInput{
		Name: "证券账户", Mode: "simple", Currency: "CNY", OpeningDate: "2026-11-01", OpeningCashMinor: 0,
	})
	if err != nil {
		t.Fatalf("create investment account: %v", err)
	}

	paOpening, err := svc.CreatePhysicalAsset(ctx, userID, PhysicalAssetInput{
		Name: "笔记本", Category: "electronics", Currency: "CNY", AcquisitionMode: "opening",
		AcquiredDate: "2026-11-01", OwnershipRatioBps: 10000, ValuationMode: "manual",
		InitialValueMinor: 500000,
	})
	if err != nil {
		t.Fatalf("create opening physical asset: %v", err)
	}

	loan, err := svc.CreateLoan(ctx, userID, LoanInput{
		Name: "消费贷", Mode: "manual", StartDate: "2026-11-01", InitialPrincipalMinor: 500000,
	})
	if err != nil {
		t.Fatalf("create loan: %v", err)
	}

	// 1. Income paths MUST reject credit account with 400 validation_failed.
	t.Run("reject credit account on receivable collect", func(t *testing.T) {
		_, err := svc.RecordReceivableEvent(ctx, userID, rec.ID, ReceivableEventInput{
			Kind: "collect", Date: "2026-12-05", AmountMinor: 30000, AccountID: creditAcc.ID,
		})
		assertValidationErr(t, err)
	})

	t.Run("reject credit account on receivable recover", func(t *testing.T) {
		_, err := svc.RecordReceivableEvent(ctx, userID, rec.ID, ReceivableEventInput{
			Kind: "recover", Date: "2026-12-05", AmountMinor: 10000, AccountID: creditAcc.ID,
		})
		assertValidationErr(t, err)
	})

	t.Run("reject credit account on investment transfer out", func(t *testing.T) {
		_, err := svc.AddInvestmentTransfer(ctx, userID, invAcc.ID, InvestmentTransferInput{
			Direction: "out", Date: "2026-12-05", AmountMinor: 50000, BankAccountID: creditAcc.ID,
		})
		assertValidationErr(t, err)
	})

	t.Run("reject credit account on physical asset disposal with positive proceeds", func(t *testing.T) {
		_, err := svc.DisposePhysicalAsset(ctx, userID, paOpening.ID, PhysicalDisposalInput{
			Kind: "sold", Date: "2026-12-05", ProceedsMinor: 300000, FeeMinor: 10000, AccountID: creditAcc.ID,
		})
		assertValidationErr(t, err)
	})

	// 2. Expense paths MUST continue allowing credit account.
	t.Run("allow credit account on loan repayment", func(t *testing.T) {
		detail, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
			Date: "2026-12-06", PrincipalMinor: 50000, InterestMinor: 5000, AccountID: creditAcc.ID,
		})
		if err != nil {
			t.Fatalf("loan repayment on credit account: %v", err)
		}
		if len(detail.Repayments) != 1 || detail.Repayments[0].TransactionID == nil {
			t.Fatalf("expected repayment with transaction, got %+v", detail.Repayments)
		}
	})

	t.Run("allow credit account on loan adjustment prepayment", func(t *testing.T) {
		detail, err := svc.AdjustLoan(ctx, userID, loan.ID, LoanAdjustmentInput{
			EffectiveDate: "2026-12-07", Kind: "prepayment", PrepaymentMinor: 40000, AccountID: creditAcc.ID,
		})
		if err != nil {
			t.Fatalf("loan adjustment prepayment on credit account: %v", err)
		}
		if len(detail.Repayments) != 2 {
			t.Fatalf("expected 2 repayments, got %d", len(detail.Repayments))
		}
	})

	t.Run("allow credit account on physical asset purchase", func(t *testing.T) {
		down := int64(80000)
		pa, err := svc.CreatePhysicalAsset(ctx, userID, PhysicalAssetInput{
			Name: "显示器", Category: "electronics", Currency: "CNY", AcquisitionMode: "purchase",
			AcquiredDate: "2026-12-08", OwnershipRatioBps: 10000, ValuationMode: "manual",
			InitialValueMinor: 80000, DownPaymentMinor: &down, PurchaseAccountID: creditAcc.ID,
		})
		if err != nil {
			t.Fatalf("physical asset purchase on credit account: %v", err)
		}
		if pa.ID == "" {
			t.Fatalf("expected created physical asset ID")
		}
	})

	t.Run("allow credit account on investment transfer in", func(t *testing.T) {
		detail, err := svc.AddInvestmentTransfer(ctx, userID, invAcc.ID, InvestmentTransferInput{
			Direction: "in", Date: "2026-12-09", AmountMinor: 60000, BankAccountID: creditAcc.ID,
		})
		if err != nil {
			t.Fatalf("investment transfer in on credit account: %v", err)
		}
		if len(detail.Transfers) != 1 || detail.Transfers[0].TransactionID == nil {
			t.Fatalf("expected transfer in with transaction, got %+v", detail.Transfers)
		}
	})
}

func TestAssetLinkNoteAndMonthBoundsIntegration(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, "asset_bounds_user", "Asset Bounds", "hash", "owner"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai) }

	assertErrCode := func(t *testing.T, err error, want errs.Code, wantStatus int) {
		t.Helper()
		var apiErr *errs.Error
		if !errors.As(err, &apiErr) || apiErr.Code != want || apiErr.Status != wantStatus {
			t.Fatalf("expected %d %q, got %v", wantStatus, want, err)
		}
	}

	openA := maxMinor - 1000
	bankA, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "大额卡A", Preset: "bank_card", OpeningDate: "2026-10-01", OpeningAmountMinor: &openA,
	})
	if err != nil {
		t.Fatalf("create bankA: %v", err)
	}
	openB := int64(1000)
	bankB, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "日常卡B", Preset: "bank_card", OpeningDate: "2026-10-01", OpeningAmountMinor: &openB,
	})
	if err != nil {
		t.Fatalf("create bankB: %v", err)
	}
	catA, err := svc.CreateCategory(ctx, userID, "大额支出", "expense")
	if err != nil {
		t.Fatalf("create catA: %v", err)
	}
	catB, err := svc.CreateCategory(ctx, userID, "贷款还款类", "expense")
	if err != nil {
		t.Fatalf("create catB: %v", err)
	}
	loan, err := svc.CreateLoan(ctx, userID, LoanInput{
		Name: "边界贷款", Mode: "manual", StartDate: "2026-11-01", InitialPrincipalMinor: 5000,
	})
	if err != nil {
		t.Fatalf("create loan: %v", err)
	}

	// 1. Note exceeding 500 runes must be rejected with 400 validation_failed.
	t.Run("reject note longer than 500 runes", func(t *testing.T) {
		_, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
			Date: "2026-12-10", PrincipalMinor: 100, AccountID: bankB.ID, CategoryID: catB.ID,
			Note: strings.Repeat("注", 501),
		})
		assertErrCode(t, err, errs.CodeValidation, http.StatusBadRequest)
		detail, err := svc.LoanDetail(ctx, userID, loan.ID)
		if err != nil {
			t.Fatalf("loan detail: %v", err)
		}
		if len(detail.Repayments) != 0 {
			t.Fatalf("expected 0 repayments after note length rejection, got %d", len(detail.Repayments))
		}
	})

	// 2. Monthly expense sum exceeding maxMinor must be rejected with 409 ledger_amount_out_of_range.
	t.Run("reject monthly expense sum exceeding maxMinor", func(t *testing.T) {
		if _, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
			Kind: "expense", Date: "2026-12-05", AmountMinor: maxMinor - 100,
			AccountID: bankA.ID, CategoryID: catA.ID, Note: "近上限支出",
		}); err != nil {
			t.Fatalf("create near-max expense: %v", err)
		}
		_, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
			Date: "2026-12-10", PrincipalMinor: 0, InterestMinor: 200, AccountID: bankB.ID, CategoryID: catB.ID,
		})
		assertErrCode(t, err, "ledger_amount_out_of_range", http.StatusConflict)
		detail, err := svc.LoanDetail(ctx, userID, loan.ID)
		if err != nil {
			t.Fatalf("loan detail: %v", err)
		}
		if len(detail.Repayments) != 0 {
			t.Fatalf("expected 0 repayments after monthly bound rejection, got %d", len(detail.Repayments))
		}
	})
}

func TestAssetLinkFinalStateBudgetValidationIntegration(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()

	assertOutOfRange := func(t *testing.T, err error) {
		t.Helper()
		var apiErr *errs.Error
		if !errors.As(err, &apiErr) || apiErr.Code != "ledger_amount_out_of_range" || apiErr.Status != http.StatusConflict {
			t.Fatalf("expected 409 ledger_amount_out_of_range, got %v", err)
		}
	}

	newUserSvc := func(t *testing.T, username string, now time.Time) (*Service, string) {
		t.Helper()
		uid := uuid.NewString()
		if err := auth.NewRepo(pool).CreateUser(ctx, uid, username, username, "hash", "owner"); err != nil {
			t.Fatalf("create user %s: %v", username, err)
		}
		svc := NewService(NewRepo(pool))
		svc.now = func() time.Time { return now }
		return svc, uid
	}

	t.Run("receivable collect create and link validate final budget state and rollback atomically", func(t *testing.T) {
		nov := time.Date(2026, 11, 15, 12, 0, 0, 0, shanghai)
		dec := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai)
		svc, userID := newUserSvc(t, "asset_budget_rec_user", nov)

		openA := maxMinor - 100
		bankA, err := svc.CreateAccount(ctx, userID, AccountInput{
			Name: "主卡", Preset: "bank_card", OpeningDate: "2026-11-01", OpeningAmountMinor: &openA,
		})
		if err != nil {
			t.Fatalf("create bankA: %v", err)
		}
		catRec, err := svc.CreateCategory(ctx, userID, "应收预算类", "expense")
		if err != nil {
			t.Fatalf("create catRec: %v", err)
		}
		catOther, err := svc.CreateCategory(ctx, userID, "日常消费", "expense")
		if err != nil {
			t.Fatalf("create catOther: %v", err)
		}
		if _, err := svc.CreateBudgetMovement(ctx, userID, uuid.NewString(), BudgetMovementInput{
			Month: "2026-11", Kind: "allocate", AmountMinor: maxMinor - 100, ToCategoryID: &catRec.ID,
		}); err != nil {
			t.Fatalf("allocate nov budget: %v", err)
		}

		// Advance to December so catRec carries over maxMinor-100.
		svc.now = func() time.Time { return dec }

		// Spend 500 in another category so bankA balance has room for 200 income without account-balance overflow.
		if _, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
			Kind: "expense", Date: "2026-12-05", AmountMinor: 500,
			AccountID: bankA.ID, CategoryID: catOther.ID, Note: "腾出余额空间",
		}); err != nil {
			t.Fatalf("create dec expense: %v", err)
		}

		rec, err := svc.CreateReceivable(ctx, userID, ReceivableInput{
			Counterparty: "客户甲", Kind: "advance", Currency: "CNY",
			PrincipalMinor: 500, StartDate: "2026-12-01", IsOpening: true,
			BudgetCategoryID: catRec.ID,
		})
		if err != nil {
			t.Fatalf("create opening receivable: %v", err)
		}

		// 1. Create-new-tx path: collecting 200 reduces catRec NetUsedMinor by 200 => AvailableMinor = maxMinor+100.
		_, err = svc.RecordReceivableEvent(ctx, userID, rec.ID, ReceivableEventInput{
			Kind: "collect", Date: "2026-12-10", AmountMinor: 200, AccountID: bankA.ID,
		})
		assertOutOfRange(t, err)

		detail, err := svc.ReceivableDetail(ctx, userID, rec.ID)
		if err != nil {
			t.Fatalf("receivable detail after failed create-tx: %v", err)
		}
		if len(detail.Events) != 0 || detail.Receivable.RemainingMinor != 500 {
			t.Fatalf("expected atomic rollback of receivable event, got events=%d remaining=%d",
				len(detail.Events), detail.Receivable.RemainingMinor)
		}
		txs, err := svc.Transactions(ctx, userID, TransactionFilter{Month: "2026-12"})
		if err != nil {
			t.Fatalf("list dec transactions: %v", err)
		}
		if txs.Summary.IncomeMinor != 0 {
			t.Fatalf("expected no income tx persisted after rollback, got income=%d", txs.Summary.IncomeMinor)
		}
		if _, err := svc.Budget(ctx, userID, "2026-12"); err != nil {
			t.Fatalf("budget must remain valid after rollback: %v", err)
		}

		// 2. Link-existing-tx path: create ordinary income tx first (valid because ordinary income doesn't touch catRec),
		// then linking it to receivable_collect pushes catRec AvailableMinor to maxMinor+100 and must fail + rollback.
		cats, err := svc.Categories(ctx, userID, "income", false)
		if err != nil || len(cats.Categories) == 0 {
			t.Fatalf("list income categories: %v", err)
		}
		incTx, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
			Kind: "income", Date: "2026-12-10", AmountMinor: 200,
			AccountID: bankA.ID, CategoryID: cats.Categories[0].ID, Note: "普通收入流水",
		})
		if err != nil {
			t.Fatalf("create ordinary income tx: %v", err)
		}
		_, err = svc.RecordReceivableEvent(ctx, userID, rec.ID, ReceivableEventInput{
			Kind: "collect", Date: "2026-12-10", AmountMinor: 200,
			AccountID: bankA.ID, TransactionID: incTx.ID, TransactionVersion: incTx.Version,
		})
		assertOutOfRange(t, err)

		detail, err = svc.ReceivableDetail(ctx, userID, rec.ID)
		if err != nil {
			t.Fatalf("receivable detail after failed link-tx: %v", err)
		}
		if len(detail.Events) != 0 || detail.Receivable.RemainingMinor != 500 {
			t.Fatalf("expected atomic rollback of linked receivable event, got events=%d remaining=%d",
				len(detail.Events), detail.Receivable.RemainingMinor)
		}
		linkable, err := svc.ListLinkableTransactions(ctx, userID, LinkableTransactionFilter{
			Kind:      "income",
			AccountID: bankA.ID,
			Currency:  "CNY",
		})
		if err != nil {
			t.Fatalf("list linkable transactions: %v", err)
		}
		foundInc := false
		for _, lt := range linkable {
			if lt.ID == incTx.ID {
				foundInc = true
				break
			}
		}
		if !foundInc {
			t.Fatalf("expected incTx to remain unlinked after rollback")
		}
		if _, err := svc.Budget(ctx, userID, "2026-12"); err != nil {
			t.Fatalf("budget must remain valid after link rollback: %v", err)
		}
	})

	t.Run("link existing expense to investment transfer validates final budget unassigned range", func(t *testing.T) {
		nov := time.Date(2026, 11, 15, 12, 0, 0, 0, shanghai)
		dec := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai)
		svc, userID := newUserSvc(t, "asset_budget_inv_user", nov)

		openBank := int64(300)
		bankA, err := svc.CreateAccount(ctx, userID, AccountInput{
			Name: "银行卡", Preset: "bank_card", OpeningDate: "2026-11-01", OpeningAmountMinor: &openBank,
		})
		if err != nil {
			t.Fatalf("create bankA: %v", err)
		}
		catA, err := svc.CreateCategory(ctx, userID, "分类A", "expense")
		if err != nil {
			t.Fatalf("create catA: %v", err)
		}
		catOther, err := svc.CreateCategory(ctx, userID, "大额其他", "expense")
		if err != nil {
			t.Fatalf("create catOther: %v", err)
		}
		if _, err := svc.CreateBudgetMovement(ctx, userID, uuid.NewString(), BudgetMovementInput{
			Month: "2026-11", Kind: "allocate", AmountMinor: 300, ToCategoryID: &catA.ID,
		}); err != nil {
			t.Fatalf("allocate nov budget: %v", err)
		}

		svc.now = func() time.Time { return dec }

		openDebt := int64(100)
		creditAcc, err := svc.CreateAccount(ctx, userID, AccountInput{
			Name: "信用卡", Preset: "credit_card", OpeningDate: "2026-12-01", OpeningAmountMinor: &openDebt,
		})
		if err != nil {
			t.Fatalf("create creditAcc: %v", err)
		}

		// Spend 300 in catA (Available -> 0) and maxMinor-300 on creditAcc (funds -> -(maxMinor-200), unassigned -> -(maxMinor-200)).
		expT1, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
			Kind: "expense", Date: "2026-12-10", AmountMinor: 300,
			AccountID: bankA.ID, CategoryID: catA.ID, Note: "转投资流水",
		})
		if err != nil {
			t.Fatalf("create expT1: %v", err)
		}
		if _, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
			Kind: "expense", Date: "2026-12-10", AmountMinor: maxMinor - 300,
			AccountID: creditAcc.ID, CategoryID: catOther.ID, Note: "近上限信用卡支出",
		}); err != nil {
			t.Fatalf("create expT2: %v", err)
		}

		invAcc, err := svc.CreateInvestmentAccount(ctx, userID, InvestmentAccountInput{
			Name: "券商", Mode: "simple", Currency: "CNY", OpeningDate: "2026-11-01", OpeningCashMinor: 0,
		})
		if err != nil {
			t.Fatalf("create invAcc: %v", err)
		}

		// Linking expT1 to investment_transfer_in removes it from catA usage => catA Available jumps to 300 => unassigned = -(maxMinor+100).
		_, err = svc.AddInvestmentTransfer(ctx, userID, invAcc.ID, InvestmentTransferInput{
			Direction: "in", Date: "2026-12-10", AmountMinor: 300,
			BankAccountID: bankA.ID, TransactionID: expT1.ID, TransactionVersion: expT1.Version,
		})
		assertOutOfRange(t, err)

		invDetail, err := svc.InvestmentAccountDetail(ctx, userID, invAcc.ID, "2026-12-20")
		if err != nil {
			t.Fatalf("investment detail: %v", err)
		}
		if len(invDetail.Transfers) != 0 {
			t.Fatalf("expected 0 transfers after rollback, got %d", len(invDetail.Transfers))
		}
		if _, err := svc.Budget(ctx, userID, "2026-12"); err != nil {
			t.Fatalf("budget must remain valid after link rollback: %v", err)
		}
	})

	t.Run("budget overspending does not block loan repayment", func(t *testing.T) {
		dec := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai)
		svc, userID := newUserSvc(t, "asset_budget_overspend_user", dec)

		openBank := int64(1000000)
		bankA, err := svc.CreateAccount(ctx, userID, AccountInput{
			Name: "工资卡", Preset: "bank_card", OpeningDate: "2026-11-01", OpeningAmountMinor: &openBank,
		})
		if err != nil {
			t.Fatalf("create bankA: %v", err)
		}
		catLoan, err := svc.CreateCategory(ctx, userID, "房贷月供", "expense")
		if err != nil {
			t.Fatalf("create catLoan: %v", err)
		}
		loan, err := svc.CreateLoan(ctx, userID, LoanInput{
			Name: "房贷", Mode: "manual", StartDate: "2026-11-01", InitialPrincipalMinor: 5000000,
			CategoryID: &catLoan.ID,
		})
		if err != nil {
			t.Fatalf("create loan: %v", err)
		}

		// catLoan has 0 budget allocated, yet 5,000 CNY repayment must succeed.
		detail, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
			Date: "2026-12-10", PrincipalMinor: 350000, InterestMinor: 150000, AccountID: bankA.ID,
		})
		if err != nil {
			t.Fatalf("loan repayment exceeding budget should succeed: %v", err)
		}
		if len(detail.Repayments) != 1 {
			t.Fatalf("expected 1 repayment, got %d", len(detail.Repayments))
		}
		budget, err := svc.Budget(ctx, userID, "2026-12")
		if err != nil {
			t.Fatalf("read budget: %v", err)
		}
		row, ok := budget.category(catLoan.ID)
		if !ok || row.NetUsedMinor != 500000 || row.AvailableMinor != -500000 {
			t.Fatalf("expected catLoan NetUsedMinor=500000 AvailableMinor=-500000, got %+v (ok=%v)", row, ok)
		}
	})
}

func TestAssetLinkExistingTransactionSameDayValidation(t *testing.T) {
	pool := testdb.Open(t)
	ctx := t.Context()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghai)
	userID := uuid.NewString()
	if err := auth.NewRepo(pool).CreateUser(ctx, userID, "asset_same_day_user", "asset_same_day_user", "hash", "owner"); err != nil {
		t.Fatalf("create user: %v", err)
	}
	svc := NewService(NewRepo(pool))
	svc.now = func() time.Time { return now }

	openBank := int64(2000000)
	bankA, err := svc.CreateAccount(ctx, userID, AccountInput{
		Name: "工资卡", Preset: "bank_card", OpeningDate: "2026-11-01", OpeningAmountMinor: &openBank,
	})
	if err != nil {
		t.Fatalf("create bankA: %v", err)
	}
	expCats, err := svc.Categories(ctx, userID, "expense", false)
	if err != nil || len(expCats.Categories) == 0 {
		t.Fatalf("list expense categories: %v", err)
	}
	incCats, err := svc.Categories(ctx, userID, "income", false)
	if err != nil || len(incCats.Categories) == 0 {
		t.Fatalf("list income categories: %v", err)
	}

	assertValidationFailed := func(t *testing.T, err error) {
		t.Helper()
		var appErr *errs.Error
		if !errors.As(err, &appErr) {
			t.Fatalf("expected *errs.Error, got %v", err)
		}
		if appErr.Status != http.StatusBadRequest || appErr.Code != "validation_failed" {
			t.Fatalf("expected 400 validation_failed, got status=%d code=%q msg=%q", appErr.Status, appErr.Code, appErr.Message)
		}
		if strings.TrimSpace(appErr.Message) == "" {
			t.Fatalf("expected non-empty Chinese validation message")
		}
	}

	loan, err := svc.CreateLoan(ctx, userID, LoanInput{
		Name: "车贷", Mode: "manual", StartDate: "2026-11-01", InitialPrincipalMinor: 1000000,
		CategoryID: &expCats.Categories[0].ID,
	})
	if err != nil {
		t.Fatalf("create loan: %v", err)
	}

	txSameMonthDiffDay, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-09", AmountMinor: 100000,
		AccountID: bankA.ID, CategoryID: expCats.Categories[0].ID, Note: "同月跨日扣款",
	})
	if err != nil {
		t.Fatalf("create txSameMonthDiffDay: %v", err)
	}
	txCrossMonth, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-11-30", AmountMinor: 100000,
		AccountID: bankA.ID, CategoryID: expCats.Categories[0].ID, Note: "跨月扣款",
	})
	if err != nil {
		t.Fatalf("create txCrossMonth: %v", err)
	}
	txSameDay, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
		Kind: "expense", Date: "2026-12-10", AmountMinor: 100000,
		AccountID: bankA.ID, CategoryID: expCats.Categories[0].ID, Note: "同日扣款",
	})
	if err != nil {
		t.Fatalf("create txSameDay: %v", err)
	}

	t.Run("rejects same-month different-day linking and rolls back", func(t *testing.T) {
		_, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
			Date: "2026-12-10", PrincipalMinor: 80000, InterestMinor: 20000,
			AccountID: bankA.ID, TransactionID: txSameMonthDiffDay.ID, TransactionVersion: txSameMonthDiffDay.Version,
		})
		assertValidationFailed(t, err)

		detail, err := svc.LoanDetail(ctx, userID, loan.ID)
		if err != nil {
			t.Fatalf("loan detail: %v", err)
		}
		if len(detail.Repayments) != 0 {
			t.Fatalf("expected rollback with 0 repayments, got %d", len(detail.Repayments))
		}
	})

	t.Run("rejects cross-month linking and rolls back", func(t *testing.T) {
		_, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
			Date: "2026-12-10", PrincipalMinor: 80000, InterestMinor: 20000,
			AccountID: bankA.ID, TransactionID: txCrossMonth.ID, TransactionVersion: txCrossMonth.Version,
		})
		assertValidationFailed(t, err)

		detail, err := svc.LoanDetail(ctx, userID, loan.ID)
		if err != nil {
			t.Fatalf("loan detail: %v", err)
		}
		if len(detail.Repayments) != 0 {
			t.Fatalf("expected rollback with 0 repayments, got %d", len(detail.Repayments))
		}
	})

	t.Run("allows exact same-day linking", func(t *testing.T) {
		detail, err := svc.RecordLoanRepayment(ctx, userID, loan.ID, LoanRepaymentInput{
			Date: "2026-12-10", PrincipalMinor: 80000, InterestMinor: 20000,
			AccountID: bankA.ID, TransactionID: txSameDay.ID, TransactionVersion: txSameDay.Version,
		})
		if err != nil {
			t.Fatalf("expected same-day link to succeed, got %v", err)
		}
		if len(detail.Repayments) != 1 || detail.Repayments[0].TransactionID == nil || *detail.Repayments[0].TransactionID != txSameDay.ID {
			t.Fatalf("unexpected repayment detail: %+v", detail.Repayments)
		}
	})

	t.Run("enforces same-day rule on receivable collect linking", func(t *testing.T) {
		rec, err := svc.CreateReceivable(ctx, userID, ReceivableInput{
			Counterparty: "朋友甲", Kind: "loan_out", Currency: "CNY",
			PrincipalMinor: 50000, StartDate: "2026-11-10", IsOpening: true,
		})
		if err != nil {
			t.Fatalf("create receivable: %v", err)
		}
		incDiffDay, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
			Kind: "income", Date: "2026-12-11", AmountMinor: 50000,
			AccountID: bankA.ID, CategoryID: incCats.Categories[0].ID, Note: "跨日回款",
		})
		if err != nil {
			t.Fatalf("create incDiffDay: %v", err)
		}
		incSameDay, err := svc.CreateTransaction(ctx, userID, uuid.NewString(), TransactionInput{
			Kind: "income", Date: "2026-12-12", AmountMinor: 50000,
			AccountID: bankA.ID, CategoryID: incCats.Categories[0].ID, Note: "同日回款",
		})
		if err != nil {
			t.Fatalf("create incSameDay: %v", err)
		}

		_, err = svc.RecordReceivableEvent(ctx, userID, rec.ID, ReceivableEventInput{
			Kind: "collect", Date: "2026-12-12", AmountMinor: 50000,
			AccountID: bankA.ID, TransactionID: incDiffDay.ID, TransactionVersion: incDiffDay.Version,
		})
		assertValidationFailed(t, err)

		recDetail, err := svc.ReceivableDetail(ctx, userID, rec.ID)
		if err != nil {
			t.Fatalf("receivable detail: %v", err)
		}
		if len(recDetail.Events) != 0 {
			t.Fatalf("expected rollback with 0 receivable events, got %d", len(recDetail.Events))
		}

		recDetail, err = svc.RecordReceivableEvent(ctx, userID, rec.ID, ReceivableEventInput{
			Kind: "collect", Date: "2026-12-12", AmountMinor: 50000,
			AccountID: bankA.ID, TransactionID: incSameDay.ID, TransactionVersion: incSameDay.Version,
		})
		if err != nil {
			t.Fatalf("expected same-day receivable collect link to succeed, got %v", err)
		}
		if len(recDetail.Events) != 1 || recDetail.Receivable.RemainingMinor != 0 {
			t.Fatalf("unexpected receivable detail: %+v", recDetail)
		}
	})
}
