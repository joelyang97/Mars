package ledger

import "time"

// --- Multi-currency & FX ---

const fxMaxStaleDays = 7

type FXRate struct {
	ID         string    `json:"id"`
	Currency   string    `json:"currency"`
	RateDate   string    `json:"rateDate"`
	AutoRate   string    `json:"autoRate"`
	AutoSource string    `json:"autoSource"`
	ManualRate string    `json:"manualRate"`
	Effective  string    `json:"effectiveRate"`
	Source     string    `json:"source"` // "manual" | "cfets" | "ecb" | "none"
	UpdatedAt  time.Time `json:"updatedAt"`
}

type FXRateSummary struct {
	Currency      string `json:"currency"`
	EffectiveRate string `json:"effectiveRate"`
	RateDate      string `json:"rateDate"`
	Source        string `json:"source"` // "manual" | "cfets" | "ecb" | "none"
	AutoRate      string `json:"autoRate"`
	ManualRate    string `json:"manualRate"`
	StaleDays     int    `json:"staleDays"`
	Expired       bool   `json:"expired"`
	Missing       bool   `json:"missing"`
}

type FXRateList struct {
	Book      Book            `json:"book"`
	AsOfDate  string          `json:"asOfDate"`
	Summaries []FXRateSummary `json:"summaries"`
	History   []FXRate        `json:"history"`
}

type FXRateOverrideInput struct {
	Currency string `json:"currency"`
	RateDate string `json:"rateDate"`
	Rate     string `json:"rate"` // empty string clears manual override
}

type FXRejectedRate struct {
	Currency     string `json:"currency"`
	RateDate     string `json:"rateDate"`
	PrimaryRate  string `json:"primaryRate"`
	BackupRate   string `json:"backupRate"`
	DeviationPct string `json:"deviationPct"`
	Reason       string `json:"reason"`
}

type FXRefreshResult struct {
	UpdatedCount int              `json:"updatedCount"`
	RateDate     string           `json:"rateDate"`
	Source       string           `json:"source"`
	Summaries    []FXRateSummary  `json:"summaries"`
	Rejected     []FXRejectedRate `json:"rejected,omitempty"`
	Warnings     []string         `json:"warnings,omitempty"`
}

// --- Asset Overview (P0 - P2) ---

type AssetItem struct {
	ID            string `json:"id"`
	SourceType    string `json:"sourceType"` // "account" | "investment" | "receivable" | "physical" | "loan"
	Name          string `json:"name"`
	Category      string `json:"category"`    // "cash" | "bank" | "wallet" | "credit" | "investment" | "receivable" | "physical" | "loan"
	SubLabel      string `json:"subLabel"`    // e.g. "可抵扣" | "普通账户负余额" | "简单估值" | "折旧估算"
	Institution   string `json:"institution"` // "" -> displayed as "未指定"
	Side          string `json:"side"`        // "asset" | "liability"
	Currency      string `json:"currency"`
	OriginalMinor int64  `json:"originalMinor"` // positive magnitude in original currency
	CNYMinor      *int64 `json:"cnyMinor"`      // nil if unconverted or missing valuation
	ValuationDate string `json:"valuationDate"`
	FXRate        string `json:"fxRate,omitempty"`
	FXRateDate    string `json:"fxRateDate,omitempty"`
	FXSource      string `json:"fxSource,omitempty"`
	Stale         bool   `json:"stale"`
	MissingValue  bool   `json:"missingValue"`
	Unconverted   bool   `json:"unconverted"`
	StatusReason  string `json:"statusReason,omitempty"`
	AccountID     string `json:"accountId,omitempty"`
	Archived      bool   `json:"archived,omitempty"`
}

type CurrencyConversionRow struct {
	Currency       string `json:"currency"`
	AssetOrigMinor int64  `json:"assetOriginalMinor"`
	LiabOrigMinor  int64  `json:"liabilityOriginalMinor"`
	NetOrigMinor   int64  `json:"netOriginalMinor"`
	NetCNYMinor    *int64 `json:"netCnyMinor"`
	EffectiveRate  string `json:"effectiveRate"`
	RateDate       string `json:"rateDate"`
	Source         string `json:"source"`
	StaleDays      int    `json:"staleDays"`
	Expired        bool   `json:"expired"`
	Missing        bool   `json:"missing"`
	StatusReason   string `json:"statusReason,omitempty"`
}

type AssetTodo struct {
	ID          string `json:"id"`
	Priority    string `json:"priority"` // "overdue" | "upcoming" | "review"
	Kind        string `json:"kind"`     // "loan_due" | "receivable_due" | "fx_expired" | "quote_stale" | "negative_balance" | "tx_review"
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Date        string `json:"date"`
	AmountMinor *int64 `json:"amountMinor,omitempty"`
	Currency    string `json:"currency,omitempty"`
	TargetPath  string `json:"targetPath"`
}

type AssetOverview struct {
	Book                  Book   `json:"book"`
	AsOfDate              string `json:"asOfDate"`
	HasAnyAccounts        bool   `json:"hasAnyAccounts"`
	BeforeEarliestOpening bool   `json:"beforeEarliestOpening"`
	EarliestOpeningDate   string `json:"earliestOpeningDate,omitempty"`
	// Primary CNY-only totals (always available)
	CNYAssetsMinor      int64 `json:"cnyAssetsMinor"`
	CNYLiabilitiesMinor int64 `json:"cnyLiabilitiesMinor"`
	CNYNetWorthMinor    int64 `json:"cnyNetWorthMinor"`
	// Consolidated CNY totals (includes converted foreign currencies)
	TotalAssetsMinor      int64 `json:"totalAssetsMinor"`
	TotalLiabilitiesMinor int64 `json:"totalLiabilitiesMinor"`
	TotalNetWorthMinor    int64 `json:"totalNetWorthMinor"`
	PartialTotal          bool  `json:"partialTotal"`
	StaleCount            int   `json:"staleCount"`
	UnconvertedCount      int   `json:"unconvertedCount"`
	MissingValuationCount int   `json:"missingValuationCount"`
	// Category breakdown (CNY converted)
	CashAssetsMinor       int64 `json:"cashAssetsMinor"`
	InvestmentAssetsMinor int64 `json:"investmentAssetsMinor"`
	ReceivableAssetsMinor int64 `json:"receivableAssetsMinor"`
	PhysicalAssetsMinor   int64 `json:"physicalAssetsMinor"`
	ShortTermDebtMinor    int64 `json:"shortTermDebtMinor"`
	LoanDebtMinor         int64 `json:"loanDebtMinor"`
	// Month-to-date delta
	MonthStartDate  string                  `json:"monthStartDate"`
	MonthDeltaMinor *int64                  `json:"monthDeltaMinor"`
	Items           []AssetItem             `json:"items"`
	Conversions     []CurrencyConversionRow `json:"conversions"`
	Todos           []AssetTodo             `json:"todos"`
}

type AssetTrendPoint struct {
	Date                  string `json:"date"`
	Label                 string `json:"label"`
	CNYNetWorthMinor      int64  `json:"cnyNetWorthMinor"`
	TotalAssetsMinor      int64  `json:"totalAssetsMinor"`
	TotalLiabilitiesMinor int64  `json:"totalLiabilitiesMinor"`
	TotalNetWorthMinor    *int64 `json:"totalNetWorthMinor"` // nil when FX expired makes consolidated total unavailable
	HasStaleQuote         bool   `json:"hasStaleQuote"`
	HasStaleFX            bool   `json:"hasStaleFx"`
	HasExpiredFX          bool   `json:"hasExpiredFx"`
}

type AssetTrend struct {
	Book        Book              `json:"book"`
	Granularity string            `json:"granularity"` // "day" | "month" | "year"
	AsOfDate    string            `json:"asOfDate"`
	Points      []AssetTrendPoint `json:"points"`
}

type NetWorthChangeItem struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	AmountMinor int64  `json:"amountMinor"`
	Detail      string `json:"detail"`
}

type NetWorthChange struct {
	Book               Book                 `json:"book"`
	StartDate          string               `json:"startDate"`
	EndDate            string               `json:"endDate"`
	StartNetWorthMinor int64                `json:"startNetWorthMinor"`
	EndNetWorthMinor   int64                `json:"endNetWorthMinor"`
	NetChangeMinor     *int64               `json:"netChangeMinor"`
	GrowthRatePct      *float64             `json:"growthRatePct"`
	Complete           bool                 `json:"complete"`
	MissingReasons     []string             `json:"missingReasons"`
	Items              []NetWorthChangeItem `json:"items"`
}

type LinkableTransaction struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Date         string `json:"date"`
	AccountID    string `json:"accountId"`
	AccountName  string `json:"accountName"`
	CategoryID   string `json:"categoryId"`
	CategoryName string `json:"categoryName"`
	Currency     string `json:"currency"`
	AmountMinor  int64  `json:"amountMinor"`
	Note         string `json:"note"`
	Version      int64  `json:"version"`
}

type LinkableTransactionFilter struct {
	Kind      string
	AccountID string
	Currency  string
	Date      string
}

// --- P1 Loans ---

type Loan struct {
	ID                    string  `json:"id"`
	Name                  string  `json:"name"`
	Institution           string  `json:"institution"`
	Currency              string  `json:"currency"`
	Mode                  string  `json:"mode"`            // "auto" | "manual"
	RepaymentMethod       string  `json:"repaymentMethod"` // "equal_installment" | "equal_principal"
	StartDate             string  `json:"startDate"`
	InitialPrincipalMinor int64   `json:"initialPrincipalMinor"`
	RemainingMinor        int64   `json:"remainingPrincipalMinor"`
	AnnualRate            string  `json:"annualRate"`
	TotalPeriods          int     `json:"totalPeriods"`
	PaidPeriods           int     `json:"paidPeriods"`
	NextDueDate           *string `json:"nextDueDate,omitempty"`
	CategoryID            *string `json:"categoryId,omitempty"`
	Archived              bool    `json:"archived"`
	NeedsReviewCount      int     `json:"needsReviewCount"`
}

type LoanInput struct {
	Name                  string  `json:"name"`
	Institution           string  `json:"institution"`
	Currency              string  `json:"currency"`
	Mode                  string  `json:"mode"`
	RepaymentMethod       string  `json:"repaymentMethod"`
	StartDate             string  `json:"startDate"`
	InitialPrincipalMinor int64   `json:"initialPrincipalMinor"`
	AnnualRate            string  `json:"annualRate"`
	TotalPeriods          int     `json:"totalPeriods"`
	NextDueDate           *string `json:"nextDueDate"`
	CategoryID            *string `json:"categoryId"`
}

type LoanScheduleItem struct {
	PeriodNo       int    `json:"periodNo"`
	DueDate        string `json:"dueDate"`
	PrincipalMinor int64  `json:"principalMinor"`
	InterestMinor  int64  `json:"interestMinor"`
	TotalMinor     int64  `json:"totalMinor"`
	RemainingMinor int64  `json:"remainingMinor"`
	Paid           bool   `json:"paid"`
	RepaymentID    string `json:"repaymentId,omitempty"`
}

type LoanRepayment struct {
	ID             string  `json:"id"`
	LoanID         string  `json:"loanId"`
	Date           string  `json:"date"`
	PeriodNo       int     `json:"periodNo"`
	IsPrepayment   bool    `json:"isPrepayment"`
	PrincipalMinor int64   `json:"principalMinor"`
	InterestMinor  int64   `json:"interestMinor"`
	TotalMinor     int64   `json:"totalMinor"`
	AccountID      *string `json:"accountId,omitempty"`
	CategoryID     *string `json:"categoryId,omitempty"`
	TransactionID  *string `json:"transactionId,omitempty"`
	Note           string  `json:"note"`
	NeedsReview    bool    `json:"needsReview"`
}

type LoanRepaymentInput struct {
	Date               string `json:"date"`
	PeriodNo           int    `json:"periodNo"`
	IsPrepayment       bool   `json:"isPrepayment"`
	PrincipalMinor     int64  `json:"principalMinor"`
	InterestMinor      int64  `json:"interestMinor"`
	AccountID          string `json:"accountId"`
	CategoryID         string `json:"categoryId"`
	TransactionID      string `json:"transactionId,omitempty"`
	TransactionVersion int64  `json:"transactionVersion,omitempty"`
	Note               string `json:"note"`
}

type LoanAdjustment struct {
	ID                  string `json:"id"`
	LoanID              string `json:"loanId"`
	EffectiveDate       string `json:"effectiveDate"`
	Kind                string `json:"kind"`     // "prepayment" | "rate_change"
	Strategy            string `json:"strategy"` // "reduce_payment" | "shorten_term"
	NewAnnualRate       string `json:"newAnnualRate"`
	NewRemainingPeriods int    `json:"newRemainingPeriods"`
	PrepaymentMinor     int64  `json:"prepaymentMinor"`
	Note                string `json:"note"`
}

type LoanAdjustmentInput struct {
	EffectiveDate       string `json:"effectiveDate"`
	Kind                string `json:"kind"`
	Strategy            string `json:"strategy"`
	NewAnnualRate       string `json:"newAnnualRate"`
	NewRemainingPeriods int    `json:"newRemainingPeriods"`
	PrepaymentMinor     int64  `json:"prepaymentMinor"`
	AccountID           string `json:"accountId,omitempty"`
	CategoryID          string `json:"categoryId,omitempty"`
	TransactionID       string `json:"transactionId,omitempty"`
	Note                string `json:"note"`
}

type LoanDetail struct {
	Book        Book               `json:"book"`
	Loan        Loan               `json:"loan"`
	Schedule    []LoanScheduleItem `json:"schedule"`
	Repayments  []LoanRepayment    `json:"repayments"`
	Adjustments []LoanAdjustment   `json:"adjustments"`
}

// --- P1 Receivables ---

type Receivable struct {
	ID               string  `json:"id"`
	Counterparty     string  `json:"counterparty"`
	Kind             string  `json:"kind"` // "loan_out" | "deposit" | "advance"
	Currency         string  `json:"currency"`
	PrincipalMinor   int64   `json:"principalMinor"`
	CollectedMinor   int64   `json:"collectedMinor"`
	WrittenOffMinor  int64   `json:"writtenOffMinor"`
	RemainingMinor   int64   `json:"remainingMinor"`
	StartDate        string  `json:"startDate"`
	DueDate          *string `json:"dueDate,omitempty"`
	IsOpening        bool    `json:"isOpening"`
	AccountID        *string `json:"accountId,omitempty"`
	BudgetCategoryID *string `json:"budgetCategoryId,omitempty"`
	TransactionID    *string `json:"transactionId,omitempty"`
	Status           string  `json:"status"` // "open" | "partial" | "settled" | "overdue"
	OverdueDays      int     `json:"overdueDays"`
	Note             string  `json:"note"`
}

type ReceivableInput struct {
	Counterparty       string  `json:"counterparty"`
	Kind               string  `json:"kind"`
	Currency           string  `json:"currency"`
	PrincipalMinor     int64   `json:"principalMinor"`
	StartDate          string  `json:"startDate"`
	DueDate            *string `json:"dueDate"`
	IsOpening          bool    `json:"isOpening"`
	AccountID          string  `json:"accountId,omitempty"`
	BudgetCategoryID   string  `json:"budgetCategoryId,omitempty"`
	TransactionID      string  `json:"transactionId,omitempty"`
	TransactionVersion int64   `json:"transactionVersion,omitempty"`
	Note               string  `json:"note"`
}

type ReceivableEvent struct {
	ID             string  `json:"id"`
	ReceivableID   string  `json:"receivableId"`
	Kind           string  `json:"kind"` // "collect" | "writeoff" | "recover"
	Date           string  `json:"date"`
	AmountMinor    int64   `json:"amountMinor"`
	AccountID      *string `json:"accountId,omitempty"`
	LossCategoryID *string `json:"lossCategoryId,omitempty"`
	TransactionID  *string `json:"transactionId,omitempty"`
	Note           string  `json:"note"`
}

type ReceivableEventInput struct {
	Kind               string `json:"kind"`
	Date               string `json:"date"`
	AmountMinor        int64  `json:"amountMinor"`
	AccountID          string `json:"accountId,omitempty"`
	LossCategoryID     string `json:"lossCategoryId,omitempty"`
	TransactionID      string `json:"transactionId,omitempty"`
	TransactionVersion int64  `json:"transactionVersion,omitempty"`
	Note               string `json:"note"`
}

type ReceivableDetail struct {
	Book       Book              `json:"book"`
	Receivable Receivable        `json:"receivable"`
	Events     []ReceivableEvent `json:"events"`
}

type DebtAndReceivableList struct {
	Book                    Book         `json:"book"`
	AsOfDate                string       `json:"asOfDate"`
	Loans                   []Loan       `json:"loans"`
	Receivables             []Receivable `json:"receivables"`
	TotalLoanRemainingMinor int64        `json:"totalLoanRemainingMinor"`
	TotalRecRemainingMinor  int64        `json:"totalReceivableRemainingMinor"`
	OpenReceivableCount     int          `json:"openReceivableCount"`
	OverdueReceivableCount  int          `json:"overdueReceivableCount"`
}

// --- P2 Investments ---

type InvestmentAccount struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Institution        string `json:"institution"`
	Mode               string `json:"mode"` // "simple" | "detailed"
	Currency           string `json:"currency"`
	OpeningDate        string `json:"openingDate"`
	OpeningCashMinor   int64  `json:"openingCashMinor"`
	CashMinor          int64  `json:"cashMinor"`
	HoldingsValueMinor int64  `json:"holdingsValueMinor"`
	TotalValueMinor    *int64 `json:"totalValueMinor"` // nil when simple has no valuation or detailed has missing quote
	RealizedPnLMinor   int64  `json:"realizedPnlMinor"`
	UnrealizedPnLMinor int64  `json:"unrealizedPnlMinor"`
	ValuationDate      string `json:"valuationDate,omitempty"`
	LiquidWithin30d    bool   `json:"liquidWithin30d"`
	Archived           bool   `json:"archived"`
	MissingQuoteCount  int    `json:"missingQuoteCount"`
	StaleQuoteCount    int    `json:"staleQuoteCount"`
}

type InvestmentAccountInput struct {
	Name             string `json:"name"`
	Institution      string `json:"institution"`
	Mode             string `json:"mode"`
	Currency         string `json:"currency"`
	OpeningDate      string `json:"openingDate"`
	OpeningCashMinor int64  `json:"openingCashMinor"`
	LiquidWithin30d  bool   `json:"liquidWithin30d"`
}

type InvestmentValuation struct {
	ID                  string   `json:"id"`
	AccountID           string   `json:"accountId"`
	ValuationDate       string   `json:"valuationDate"`
	ValueMinor          int64    `json:"valueMinor"`
	IncludedTransferIDs []string `json:"includedTransferIds"`
	Note                string   `json:"note"`
}

type InvestmentValuationInput struct {
	ValuationDate       string   `json:"valuationDate"`
	ValueMinor          int64    `json:"valueMinor"`
	IncludedTransferIDs []string `json:"includedTransferIds"`
	Note                string   `json:"note"`
}

type InvestmentTransfer struct {
	ID                  string  `json:"id"`
	InvestmentAccountID string  `json:"investmentAccountId"`
	Direction           string  `json:"direction"` // "in" | "out"
	Date                string  `json:"date"`
	AmountMinor         int64   `json:"amountMinor"`
	BankAccountID       *string `json:"bankAccountId,omitempty"`
	TransactionID       *string `json:"transactionId,omitempty"`
	Note                string  `json:"note"`
}

type InvestmentTransferInput struct {
	Direction          string `json:"direction"`
	Date               string `json:"date"`
	AmountMinor        int64  `json:"amountMinor"`
	BankAccountID      string `json:"bankAccountId"`
	TransactionID      string `json:"transactionId,omitempty"`
	TransactionVersion int64  `json:"transactionVersion,omitempty"`
	Note               string `json:"note"`
}

type InvestmentHolding struct {
	ID                 string         `json:"id"`
	AccountID          string         `json:"accountId"`
	AssetClass         string         `json:"assetClass"`
	Symbol             string         `json:"symbol"`
	Name               string         `json:"name"`
	Market             string         `json:"market"`
	ShareClass         string         `json:"shareClass"`
	Currency           string         `json:"currency"`
	Unit               string         `json:"unit"`
	Metadata           map[string]any `json:"metadata,omitempty"`
	Quantity           string         `json:"quantity"`
	AvgCost            string         `json:"avgCost"`
	CostBasisMinor     int64          `json:"costBasisMinor"`
	LatestPrice        string         `json:"latestPrice"`
	QuoteDate          string         `json:"quoteDate"`
	QuoteSource        string         `json:"quoteSource"` // "manual" | "auto" | "none"
	QuoteStaleDays     int            `json:"quoteStaleDays"`
	QuoteStatus        string         `json:"quoteStatus"` // "fresh" | "pending" | "stale" | "missing"
	MarketValueMinor   *int64         `json:"marketValueMinor"`
	RealizedPnLMinor   int64          `json:"realizedPnlMinor"`
	UnrealizedPnLMinor *int64         `json:"unrealizedPnlMinor"`
	DividendTotalMinor int64          `json:"dividendTotalMinor"`
}

type InvestmentHoldingInput struct {
	AssetClass string         `json:"assetClass"`
	Symbol     string         `json:"symbol"`
	Name       string         `json:"name"`
	Market     string         `json:"market"`
	ShareClass string         `json:"shareClass"`
	Currency   string         `json:"currency"`
	Unit       string         `json:"unit"`
	Metadata   map[string]any `json:"metadata,omitempty"`
}

type InvestmentTrade struct {
	ID          string    `json:"id"`
	HoldingID   string    `json:"holdingId"`
	Kind        string    `json:"kind"` // "buy" | "sell" | "dividend" | "split"
	Date        string    `json:"date"`
	Quantity    string    `json:"quantity"`
	Price       string    `json:"price"`
	AmountMinor int64     `json:"amountMinor"`
	FeeMinor    int64     `json:"feeMinor"`
	Note        string    `json:"note"`
	CreatedAt   time.Time `json:"createdAt"`
}

type InvestmentTradeInput struct {
	Kind        string `json:"kind"`
	Date        string `json:"date"`
	Quantity    string `json:"quantity"`
	Price       string `json:"price"`
	AmountMinor int64  `json:"amountMinor"`
	FeeMinor    int64  `json:"feeMinor"`
	Note        string `json:"note"`
}

type InvestmentQuoteInput struct {
	QuoteDate string `json:"quoteDate"`
	Price     string `json:"price"` // empty string clears manual override
}

type InvestmentOverview struct {
	Book                 Book                `json:"book"`
	AsOfDate             string              `json:"asOfDate"`
	TotalMarketCNYMinor  int64               `json:"totalMarketCnyMinor"`
	DetailedPnLCNYMinor  int64               `json:"detailedPnlCnyMinor"`
	DetailedAccountCount int                 `json:"detailedAccountCount"`
	SimpleAccountCount   int                 `json:"simpleAccountCount"`
	Accounts             []InvestmentAccount `json:"accounts"`
}

type InvestmentAccountDetail struct {
	Book       Book                  `json:"book"`
	AsOfDate   string                `json:"asOfDate"`
	Account    InvestmentAccount     `json:"account"`
	Valuations []InvestmentValuation `json:"valuations"`
	Transfers  []InvestmentTransfer  `json:"transfers"`
	Holdings   []InvestmentHolding   `json:"holdings"`
	Trades     []InvestmentTrade     `json:"trades"`
}

// --- P2 Physical Assets ---

type PhysicalAsset struct {
	ID                    string  `json:"id"`
	Name                  string  `json:"name"`
	Category              string  `json:"category"` // "property" | "vehicle" | "electronics" | "valuables" | "other"
	Currency              string  `json:"currency"`
	AcquisitionMode       string  `json:"acquisitionMode"` // "opening" | "purchase"
	AcquiredDate          string  `json:"acquiredDate"`
	OwnershipRatioBps     int     `json:"ownershipRatioBps"`
	ValuationMode         string  `json:"valuationMode"` // "manual" | "depreciation"
	InitialValueMinor     int64   `json:"initialValueMinor"`
	ResidualValueMinor    int64   `json:"residualValueMinor"`
	DepreciationMonths    int     `json:"depreciationMonths"`
	CurrentValueMinor     int64   `json:"currentValueMinor"` // full valuation before ownership ratio
	OwnedValueMinor       int64   `json:"ownedValueMinor"`   // current value * ownership ratio
	ValuationDate         string  `json:"valuationDate"`
	ValuationSource       string  `json:"valuationSource"` // "manual" | "depreciation"
	LinkedLoanID          *string `json:"linkedLoanId,omitempty"`
	LinkedLoanName        string  `json:"linkedLoanName,omitempty"`
	LinkedLoanDebtMinor   int64   `json:"linkedLoanDebtMinor"`
	NetEquityMinor        int64   `json:"netEquityMinor"` // display only
	DisposalKind          string  `json:"disposalKind,omitempty"`
	DisposalDate          *string `json:"disposalDate,omitempty"`
	DisposalProceedsMinor int64   `json:"disposalProceedsMinor,omitempty"`
	DisposalFeeMinor      int64   `json:"disposalFeeMinor,omitempty"`
	DisposalGainLossMinor int64   `json:"disposalGainLossMinor,omitempty"`
	Note                  string  `json:"note"`
}

type PhysicalAssetInput struct {
	Name               string  `json:"name"`
	Category           string  `json:"category"`
	Currency           string  `json:"currency"`
	AcquisitionMode    string  `json:"acquisitionMode"`
	AcquiredDate       string  `json:"acquiredDate"`
	OwnershipRatioBps  int     `json:"ownershipRatioBps"`
	ValuationMode      string  `json:"valuationMode"`
	InitialValueMinor  int64   `json:"initialValueMinor"`
	DownPaymentMinor   *int64  `json:"downPaymentMinor,omitempty"`
	ResidualValueMinor int64   `json:"residualValueMinor"`
	DepreciationMonths int     `json:"depreciationMonths"`
	LinkedLoanID       *string `json:"linkedLoanId"`
	PurchaseAccountID  string  `json:"purchaseAccountId,omitempty"`
	PurchaseTxID       string  `json:"purchaseTxId,omitempty"`
	PurchaseTxVersion  int64   `json:"purchaseTxVersion,omitempty"`
	Note               string  `json:"note"`
}

type PhysicalValuation struct {
	ID                 string `json:"id"`
	AssetID            string `json:"assetId"`
	ValuationDate      string `json:"valuationDate"`
	ValueMinor         int64  `json:"valueMinor"`
	ResidualValueMinor *int64 `json:"residualValueMinor,omitempty"`
	RemainingMonths    *int   `json:"remainingMonths,omitempty"`
	Source             string `json:"source"`
	Note               string `json:"note"`
}

type PhysicalValuationInput struct {
	ValuationDate      string `json:"valuationDate"`
	ValueMinor         int64  `json:"valueMinor"`
	ResidualValueMinor *int64 `json:"residualValueMinor,omitempty"`
	RemainingMonths    *int   `json:"remainingMonths,omitempty"`
	Note               string `json:"note"`
}

type PhysicalDisposalInput struct {
	Kind               string `json:"kind"` // "sold" | "scrapped" | "gifted" | "lost"
	Date               string `json:"date"`
	ProceedsMinor      int64  `json:"proceedsMinor"`
	FeeMinor           int64  `json:"feeMinor"`
	AccountID          string `json:"accountId,omitempty"`
	TransactionID      string `json:"transactionId,omitempty"`
	TransactionVersion int64  `json:"transactionVersion,omitempty"`
	Note               string `json:"note"`
}

type PhysicalAssetList struct {
	Book               Book            `json:"book"`
	AsOfDate           string          `json:"asOfDate"`
	ActiveAssets       []PhysicalAsset `json:"activeAssets"`
	DisposedAssets     []PhysicalAsset `json:"disposedAssets"`
	TotalOwnedCNYMinor int64           `json:"totalOwnedCnyMinor"`
}

type PhysicalAssetDetail struct {
	Book       Book                `json:"book"`
	AsOfDate   string              `json:"asOfDate"`
	Asset      PhysicalAsset       `json:"asset"`
	Valuations []PhysicalValuation `json:"valuations"`
}

// --- P2 Financial Health (9 metrics) ---

type HealthMetric struct {
	Key          string   `json:"key"`
	Title        string   `json:"title"`
	Core         bool     `json:"core"` // true for the 4 first-screen metrics
	DisplayValue string   `json:"displayValue"`
	NumericValue *float64 `json:"numericValue,omitempty"`
	Unit         string   `json:"unit"`   // "months" | "cny" | "pct" | "breakdown"
	Status       string   `json:"status"` // "healthy" | "watch" | "warning" | "unavailable"
	Formula      string   `json:"formula"`
	DateRange    string   `json:"dateRange"`
	Explanation  string   `json:"explanation"`
	Unavailable  string   `json:"unavailableReason,omitempty"`
}

type AssetClassShare struct {
	Key         string  `json:"key"`
	Label       string  `json:"label"`
	AmountMinor int64   `json:"amountMinor"`
	SharePct    float64 `json:"sharePct"`
}

type FinancialHealth struct {
	Book              Book              `json:"book"`
	AsOfDate          string            `json:"asOfDate"`
	WindowStart       string            `json:"windowStart"`
	WindowEnd         string            `json:"windowEnd"`
	PrepaymentMinor   int64             `json:"prepaymentMinor"`
	ShortTermDueMinor int64             `json:"shortTermDueMinor"`
	Metrics           []HealthMetric    `json:"metrics"`
	AssetBreakdown    []AssetClassShare `json:"assetBreakdown"`
	Warnings          []string          `json:"warnings"`
}
