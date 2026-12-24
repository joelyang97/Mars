package ledger

import "time"

const maxMinor int64 = 9_007_199_254_740_991

type Book struct {
	Initialized  bool   `json:"initialized"`
	Currency     string `json:"currency"`
	TimeZone     string `json:"timeZone"`
	Today        string `json:"today"`
	CurrentMonth string `json:"currentMonth"`
}

type Account struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	Kind               string  `json:"kind"`
	Preset             string  `json:"preset"`
	Currency           string  `json:"currency"`
	Institution        string  `json:"institution"`
	OpeningDate        string  `json:"openingDate"`
	OpeningAmountMinor int64   `json:"openingAmountMinor"`
	BalanceMinor       int64   `json:"balanceMinor"`
	Archived           bool    `json:"archived"`
	LastReconciledDate *string `json:"lastReconciledDate,omitempty"`
}

type AccountInput struct {
	Name               string                 `json:"name"`
	Preset             string                 `json:"preset"`
	Currency           string                 `json:"currency,omitempty"`
	Institution        string                 `json:"institution,omitempty"`
	OpeningDate        string                 `json:"openingDate"`
	OpeningAmountMinor *int64                 `json:"openingAmountMinor"`
	Borrowing          *AccountBorrowingInput `json:"borrowing,omitempty"`
}

type AccountBorrowingInput struct {
	ToAccountID string `json:"toAccountId"`
	AmountMinor int64  `json:"amountMinor"`
	OperationID string `json:"operationId"`
}

type AccountPatch struct {
	Name               *string `json:"name"`
	Institution        *string `json:"institution"`
	OpeningDate        *string `json:"openingDate"`
	OpeningAmountMinor *int64  `json:"openingAmountMinor"`
	Archived           *bool   `json:"archived"`
}

type AccountTotals struct {
	AssetTotalMinor int64 `json:"assetTotalMinor"`
	CreditDebtMinor int64 `json:"creditDebtMinor"`
}

type AccountList struct {
	Book             Book             `json:"book"`
	Totals           AccountTotals    `json:"totals"`
	Accounts         []Account        `json:"accounts"`
	ForeignDebtMinor map[string]int64 `json:"foreignDebtMinor,omitempty"`
}

type Category struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Archived bool   `json:"archived"`
}

type CategoryPatch struct {
	Name     *string `json:"name"`
	Archived *bool   `json:"archived"`
}

type CategoryList struct {
	Book       Book       `json:"book"`
	Categories []Category `json:"categories"`
}

type TransactionInput struct {
	Kind              string `json:"kind"`
	Date              string `json:"date"`
	AmountMinor       int64  `json:"amountMinor"`
	AccountID         string `json:"accountId,omitempty"`
	CategoryID        string `json:"categoryId,omitempty"`
	Note              string `json:"note"`
	FromAccountID     string `json:"fromAccountId,omitempty"`
	ToAccountID       string `json:"toAccountId,omitempty"`
	OriginalExpenseID string `json:"originalExpenseId,omitempty"`
	ExchangeRate      string `json:"exchangeRate,omitempty"`
}

type Transaction struct {
	ID string `json:"id"`
	TransactionInput
	Version              int64     `json:"version"`
	CreatedAt            time.Time `json:"createdAt"`
	Currency             string    `json:"currency,omitempty"`
	DebitAmountMinor     int64     `json:"debitAmountMinor,omitempty"`
	ReconciledAccountIDs []string  `json:"reconciledAccountIds,omitempty"`
}

type TransactionDetail struct {
	Transaction Transaction   `json:"transaction"`
	Refunds     []Transaction `json:"refunds"`
}

type TransferPreview struct {
	Kind              string `json:"kind"`
	DebtBeforeMinor   int64  `json:"debtBeforeMinor"`
	DebtAfterMinor    int64  `json:"debtAfterMinor"`
	OffsetBeforeMinor int64  `json:"offsetBeforeMinor"`
	OffsetAfterMinor  int64  `json:"offsetAfterMinor"`
	Currency          string `json:"currency,omitempty"`
	DebitAmountMinor  int64  `json:"debitAmountMinor,omitempty"`
}

type Summary struct {
	IncomeMinor     int64 `json:"incomeMinor"`
	NetExpenseMinor int64 `json:"netExpenseMinor"`
	NetIncomeMinor  int64 `json:"netIncomeMinor"`
}

type TransactionFilter struct {
	Month      string
	AccountID  string
	CategoryID string
	Kind       string
	Currency   string
	Cursor     string
	Limit      int
}

type TransactionList struct {
	Book         Book          `json:"book"`
	Month        string        `json:"month"`
	Currency     string        `json:"currency"`
	Summary      Summary       `json:"summary"`
	Transactions []Transaction `json:"transactions"`
	NextCursor   *string       `json:"nextCursor"`
}
