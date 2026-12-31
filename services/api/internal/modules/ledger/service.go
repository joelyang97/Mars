package ledger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

type Service struct {
	repo     *Repo
	now      func() time.Time
	fxClient *http.Client
	fxFetch  func(ctx context.Context) (resolvedFXBatch, error)
}

func NewService(repo *Repo) *Service {
	return &Service{
		repo:     repo,
		now:      time.Now,
		fxClient: httpx.NewSafeHTTPClient(fxFetchTimeout),
	}
}

func (s *Service) book() Book {
	now := s.now().In(shanghai)
	return Book{Currency: cny, TimeZone: shanghai.String(), Today: now.Format(time.DateOnly), CurrentMonth: now.Format("2006-01")}
}

func validation(message string) error {
	return errs.New(errs.CodeValidation, http.StatusBadRequest, message)
}

func conflict(code, message string) error {
	return errs.New(errs.Code(code), http.StatusConflict, message)
}

func amountOutOfRange() error {
	return conflict("ledger_amount_out_of_range", "余额或汇总超出支持的金额范围")
}

func ledgerError(action string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return errs.New(errs.CodeNotFound, http.StatusNotFound, "账本中没有此记录")
	}
	var known *errs.Error
	if errors.As(err, &known) {
		return err
	}
	return fmt.Errorf("%s: %w", action, err)
}

func ledgerTx[T any](ctx context.Context, s *Service, readOnly bool, run func(pgx.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := s.repo.begin(ctx, readOnly)
	if err != nil {
		return zero, ledgerError("开始账本事务", err)
	}
	defer tx.Rollback(ctx)
	value, err := run(tx)
	if err != nil {
		return zero, ledgerError("处理账本操作", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return zero, ledgerError("提交账本事务", err)
	}
	return value, nil
}

func writeBook[T any](ctx context.Context, s *Service, userID string, run func(pgx.Tx, string) (T, error)) (T, error) {
	return ledgerTx(ctx, s, false, func(tx pgx.Tx) (T, error) {
		var zero T
		bookID, created, err := lockBook(ctx, tx, userID, uuid.NewString())
		if err != nil {
			return zero, err
		}
		if created {
			initial := []Category{
				{Name: "餐饮", Kind: "expense"}, {Name: "交通", Kind: "expense"},
				{Name: "房租", Kind: "expense"}, {Name: "手续费与利息", Kind: "expense"},
				{Name: "其他支出", Kind: "expense"}, {Name: "工资", Kind: "income"},
				{Name: "其他收入", Kind: "income"},
			}
			for _, c := range initial {
				c.ID = uuid.NewString()
				if err := insertCategory(ctx, tx, bookID, c); err != nil {
					return zero, err
				}
			}
		}
		return run(tx, bookID)
	})
}

func canonicalID(input string) (string, error) {
	id, err := uuid.Parse(input)
	if len(input) != 36 || err != nil {
		return "", validation("记录标识无效")
	}
	return id.String(), nil
}

func validDay(value string) bool {
	day, err := time.Parse(time.DateOnly, value)
	return err == nil && day.Year() >= 1 && day.Format(time.DateOnly) == value
}

func validName(value string) bool {
	return value != "" && !strings.ContainsRune(value, '\x00')
}

func validateNameLength(name string) error {
	if utf8.RuneCountInString(name) > 100 {
		return validation("账户或分类名称不能超过 100 个字符")
	}
	return nil
}

func isCategoryKind(kind string) bool { return kind == "income" || kind == "expense" }

func isTransactionKind(kind string) bool {
	return isCategoryKind(kind) || kind == "transfer" || kind == "refund"
}

func accountKind(preset string) string {
	switch preset {
	case "cash":
		return "cash"
	case "bank_card":
		return "bank"
	case "alipay_balance", "wechat_balance", "payment_balance":
		return "wallet"
	case "credit_card", "huabei", "jd_baitiao", "personal_debt":
		return "credit"
	default:
		return ""
	}
}

func openingBalance(a Account, today string) (int64, error) {
	if !validName(a.Name) || a.Kind == "" {
		return 0, validation("请填写账户名称并选择正确的账户类型")
	}
	if !validDay(a.OpeningDate) || a.OpeningDate > today {
		return 0, validation("期初日期无效或晚于今天")
	}
	if a.OpeningAmountMinor < -maxMinor || a.OpeningAmountMinor > maxMinor {
		return 0, validation("期初金额超出支持的范围")
	}
	if a.Kind == "credit" {
		if a.OpeningAmountMinor < 0 {
			return 0, validation("期初欠款须为零或正数")
		}
		return -a.OpeningAmountMinor, nil
	}
	return a.OpeningAmountMinor, nil
}

func accountTotals(accounts []Account) (map[string]AccountTotals, error) {
	byCurrency := make(map[string]AccountTotals)
	for _, a := range accounts {
		if a.BalanceMinor > maxMinor || a.BalanceMinor < -maxMinor {
			return nil, amountOutOfRange()
		}
		totals := byCurrency[a.Currency]
		if a.BalanceMinor > 0 {
			totals.AssetTotalMinor += a.BalanceMinor
		}
		if a.Kind == "credit" && a.BalanceMinor < 0 {
			totals.CreditDebtMinor -= a.BalanceMinor
		}
		if totals.AssetTotalMinor > maxMinor || totals.CreditDebtMinor > maxMinor {
			return nil, amountOutOfRange()
		}
		byCurrency[a.Currency] = totals
	}
	return byCurrency, nil
}

func validateBalances(ctx context.Context, tx pgx.Tx, bookID string) error {
	accounts, err := accountsForBook(ctx, tx, bookID)
	if err != nil {
		return err
	}
	_, err = accountTotals(accounts)
	return err
}

func (s *Service) Accounts(ctx context.Context, userID string, includeArchived bool) (AccountList, error) {
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (AccountList, error) {
		result := AccountList{Book: s.book(), Accounts: make([]Account, 0)}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return result, nil
		}
		if err != nil {
			return result, err
		}
		result.Book.Initialized = true
		accounts, err := accountsForBook(ctx, tx, bookID)
		if err != nil {
			return result, err
		}
		totals, err := accountTotals(accounts)
		if err != nil {
			return result, err
		}
		result.Totals = totals[cny]
		result.ForeignDebtMinor = make(map[string]int64)
		for currency, amounts := range totals {
			if currency != cny && amounts.CreditDebtMinor > 0 {
				result.ForeignDebtMinor[currency] = amounts.CreditDebtMinor
			}
		}
		for _, a := range accounts {
			if includeArchived || !a.Archived || a.BalanceMinor != 0 {
				result.Accounts = append(result.Accounts, a)
			}
		}
		return result, nil
	})
}

func (s *Service) CreateAccount(ctx context.Context, userID string, in AccountInput) (Account, error) {
	if in.OpeningAmountMinor == nil {
		return Account{}, validation("请填写期初金额")
	}
	currency, err := normalizeCurrency(in.Currency)
	if err != nil {
		return Account{}, err
	}
	if currency != cny && in.Preset != "credit_card" {
		return Account{}, validation("只有信用卡账户可以选择外币")
	}
	a := Account{ID: uuid.NewString(), Name: strings.TrimSpace(in.Name), Preset: in.Preset, Currency: currency,
		Institution: strings.TrimSpace(in.Institution), Kind: accountKind(in.Preset), OpeningDate: in.OpeningDate, OpeningAmountMinor: *in.OpeningAmountMinor}
	if err := validateNameLength(a.Name); err != nil {
		return Account{}, err
	}
	if utf8.RuneCountInString(a.Institution) > 100 || strings.ContainsRune(a.Institution, '\x00') {
		return Account{}, validation("机构名称无效或超过 100 个字符")
	}
	balance, err := openingBalance(a, s.book().Today)
	if err != nil {
		return Account{}, err
	}
	if in.Borrowing != nil {
		return s.createFundedPersonalDebt(ctx, userID, a, *in.Borrowing)
	}
	a.BalanceMinor = balance
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Account, error) {
		if err := insertAccount(ctx, tx, bookID, a, balance); err != nil {
			return Account{}, err
		}
		if err := validateBalances(ctx, tx, bookID); err != nil {
			return Account{}, err
		}
		return a, validateBudget(ctx, tx, bookID, s.book())
	})
}

func (s *Service) createFundedPersonalDebt(ctx context.Context, userID string, a Account, borrowing AccountBorrowingInput) (Account, error) {
	if a.Preset != "personal_debt" || a.OpeningAmountMinor != 0 {
		return Account{}, validation("借款到账只能用于期初欠款为零的个人欠账账户")
	}
	operationID, err := canonicalID(borrowing.OperationID)
	if err != nil {
		return Account{}, err
	}
	book := s.book()
	entry, err := normalizeTransaction(TransactionInput{
		Kind: "transfer", Date: a.OpeningDate, AmountMinor: borrowing.AmountMinor,
		FromAccountID: a.ID, ToAccountID: borrowing.ToAccountID, Note: "借款到账",
	}, book.Today)
	if err != nil {
		return Account{}, err
	}
	// The generated account ID changes on retry and is excluded from the request hash.
	request := struct {
		Name, Preset, Date, ToAccountID string
		AmountMinor                     int64
	}{a.Name, a.Preset, entry.Date, entry.ToAccountID, entry.AmountMinor}

	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Account, error) {
		result, err := runBookOperation(ctx, tx, bookID, operationID, request, func() (Account, error) {
			target, err := accountForTransaction(ctx, tx, bookID, entry.ToAccountID, entry.Date, false)
			if err != nil {
				return Account{}, err
			}
			if target.Kind == "credit" {
				return Account{}, validation("请选择银行卡、支付余额或现金账户收款")
			}
			if err := insertAccount(ctx, tx, bookID, a, 0); err != nil {
				return Account{}, err
			}
			if _, err := insertTransaction(ctx, tx, bookID, Transaction{
				ID: uuid.NewString(), TransactionInput: entry, Currency: cny,
			}); err != nil {
				return Account{}, err
			}
			if err := validateBalances(ctx, tx, bookID); err != nil {
				return Account{}, err
			}
			a.BalanceMinor = -entry.AmountMinor
			return a, validateBudget(ctx, tx, bookID, book)
		})
		if err == nil && result.Currency == "" {
			result.Currency = cny
		}
		return result, err
	})
}

func (s *Service) UpdateAccount(ctx context.Context, userID, rawID string, in AccountPatch) (Account, error) {
	id, err := canonicalID(rawID)
	if err != nil {
		return Account{}, err
	}
	if in.Name == nil && in.Institution == nil && in.OpeningDate == nil && in.OpeningAmountMinor == nil && in.Archived == nil {
		return Account{}, validation("请提供要修改的账户字段")
	}
	today := s.book().Today
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Account, error) {
		a, err := findAccount(ctx, tx, bookID, id)
		if err != nil {
			return Account{}, err
		}
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name != a.Name {
				if err := validateNameLength(name); err != nil {
					return Account{}, err
				}
			}
			a.Name = name
		}
		if in.Institution != nil {
			inst := strings.TrimSpace(*in.Institution)
			if utf8.RuneCountInString(inst) > 100 || strings.ContainsRune(inst, '\x00') {
				return Account{}, validation("机构名称无效或超过 100 个字符")
			}
			a.Institution = inst
		}
		if in.OpeningDate != nil {
			a.OpeningDate = *in.OpeningDate
		}
		if in.OpeningAmountMinor != nil {
			a.OpeningAmountMinor = *in.OpeningAmountMinor
		}
		if in.Archived != nil {
			a.Archived = *in.Archived
		}
		balance, err := openingBalance(a, today)
		if err != nil {
			return Account{}, err
		}
		if in.OpeningDate != nil {
			earlier, err := transactionsBefore(ctx, tx, bookID, id, a.OpeningDate)
			if err != nil {
				return Account{}, err
			}
			if earlier {
				return Account{}, validation("期初日期不能晚于账户最早一笔流水")
			}
		}
		if err := updateAccount(ctx, tx, bookID, a, balance); err != nil {
			return Account{}, err
		}
		if err := validateBalances(ctx, tx, bookID); err != nil {
			return Account{}, err
		}
		if in.OpeningDate != nil || in.OpeningAmountMinor != nil {
			if err := validateBudget(ctx, tx, bookID, s.book()); err != nil {
				return Account{}, err
			}
		}
		a, err = findAccount(ctx, tx, bookID, id)
		if err == nil && in.Archived != nil && *in.Archived && a.BalanceMinor != 0 {
			return Account{}, conflict("ledger_archive_conflict", "账户结清后才能归档")
		}
		return a, err
	})
}

func (s *Service) Categories(ctx context.Context, userID, kind string, includeArchived bool) (CategoryList, error) {
	if kind != "" && !isCategoryKind(kind) {
		return CategoryList{}, validation("分类类型无效")
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (CategoryList, error) {
		result := CategoryList{Book: s.book(), Categories: make([]Category, 0)}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return result, nil
		}
		if err != nil {
			return result, err
		}
		result.Book.Initialized = true
		result.Categories, err = categoriesForBook(ctx, tx, bookID, kind, includeArchived)
		return result, err
	})
}

func (s *Service) CreateCategory(ctx context.Context, userID, name, kind string) (Category, error) {
	c := Category{ID: uuid.NewString(), Name: strings.TrimSpace(name), Kind: kind}
	if err := validateNameLength(c.Name); err != nil {
		return Category{}, err
	}
	if !validName(c.Name) || !isCategoryKind(c.Kind) {
		return Category{}, validation("请填写分类名称并选择收入或支出")
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Category, error) {
		return c, insertCategory(ctx, tx, bookID, c)
	})
}

func (s *Service) UpdateCategory(ctx context.Context, userID, rawID string, in CategoryPatch) (Category, error) {
	id, err := canonicalID(rawID)
	if err != nil {
		return Category{}, err
	}
	if in.Name == nil && in.Archived == nil {
		return Category{}, validation("请提供要修改的分类字段")
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Category, error) {
		c, err := findCategory(ctx, tx, bookID, id)
		if err != nil {
			return Category{}, err
		}
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name != c.Name {
				if err := validateNameLength(name); err != nil {
					return Category{}, err
				}
			}
			c.Name = name
			if !validName(c.Name) {
				return Category{}, validation("请填写分类名称")
			}
		}
		if in.Archived != nil && *in.Archived && !c.Archived && c.Kind == "expense" {
			month, err := budgetMonth(s.book(), "")
			if err != nil {
				return Category{}, err
			}
			budget, err := readBudget(ctx, tx, bookID, month)
			if err != nil {
				return Category{}, err
			}
			row, _ := budget.category(id)
			if row.AvailableMinor != 0 {
				return Category{}, conflict("ledger_archive_conflict", "请先处理该分类的剩余预算或超支")
			}
		}
		if in.Archived != nil {
			c.Archived = *in.Archived
		}
		return updateCategory(ctx, tx, bookID, c)
	})
}

type pageCursor struct {
	Scope     string    `json:"scope"`
	Date      string    `json:"day"`
	CreatedAt time.Time `json:"createdAt"`
	ID        string    `json:"id"`
}

func cursorScope(bookID string, f TransactionFilter) string {
	parts := []string{bookID, f.Month, f.AccountID, f.CategoryID, f.Kind}
	if f.Currency != "" && f.Currency != cny {
		parts = append(parts, f.Currency)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\n"))))
}

func encodeCursor(scope string, t Transaction) (string, error) {
	data, err := json.Marshal(pageCursor{Scope: scope, Date: t.Date, CreatedAt: t.CreatedAt, ID: t.ID})
	return base64.RawURLEncoding.EncodeToString(data), err
}

func decodeCursor(token, scope, month string) (*pageCursor, error) {
	if token == "" {
		return nil, nil
	}
	if len(token) > 512 {
		return nil, validation("分页游标无效")
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	var c pageCursor
	if err != nil || json.Unmarshal(data, &c) != nil || c.CreatedAt.IsZero() ||
		c.Scope != scope || !validDay(c.Date) || c.Date[:7] != month {
		return nil, validation("分页游标无效或筛选条件已变化")
	}
	if _, err := canonicalID(c.ID); err != nil {
		return nil, validation("分页游标无效")
	}
	return &c, nil
}

func normalizeFilter(f TransactionFilter, book Book) (TransactionFilter, error) {
	currency, err := normalizeCurrency(f.Currency)
	if err != nil {
		return f, err
	}
	f.Currency = currency
	if f.Month == "" {
		f.Month = book.CurrentMonth
	}
	if !validDay(f.Month+"-01") || f.Month > book.CurrentMonth {
		return f, validation("月份无效或晚于当前月")
	}
	if f.Kind != "" && !isTransactionKind(f.Kind) {
		return f, validation("交易类型无效")
	}
	if f.Limit == 0 {
		f.Limit = 50
	}
	if f.Limit < 1 || f.Limit > 100 {
		return f, validation("每页条数须介于 1 和 100")
	}
	for _, id := range []*string{&f.AccountID, &f.CategoryID} {
		if *id != "" {
			var err error
			*id, err = canonicalID(*id)
			if err != nil {
				return f, err
			}
		}
	}
	return f, nil
}

func (s *Service) Transactions(ctx context.Context, userID string, f TransactionFilter) (TransactionList, error) {
	book := s.book()
	f, err := normalizeFilter(f, book)
	if err != nil {
		return TransactionList{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (TransactionList, error) {
		result := TransactionList{Book: book, Month: f.Month, Currency: f.Currency, Transactions: make([]Transaction, 0)}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			if f.AccountID != "" || f.CategoryID != "" {
				return result, ErrNotFound
			}
			if f.Cursor != "" {
				return result, validation("分页游标无效")
			}
			return result, nil
		}
		if err != nil {
			return result, err
		}
		result.Book.Initialized = true
		if f.AccountID != "" {
			if _, err := findAccount(ctx, tx, bookID, f.AccountID); err != nil {
				return result, err
			}
		}
		if f.CategoryID != "" {
			if _, err := findCategory(ctx, tx, bookID, f.CategoryID); err != nil {
				return result, err
			}
		}
		scope := cursorScope(bookID, f)
		after, err := decodeCursor(f.Cursor, scope, f.Month)
		if err != nil {
			return result, err
		}
		sums, err := sumTransactions(ctx, tx, bookID, f)
		if err != nil {
			return result, err
		}
		result.Summary = sums.summary()
		result.Transactions, err = transactionPage(ctx, tx, bookID, f, after)
		if err != nil {
			return result, err
		}
		if len(result.Transactions) > f.Limit {
			cursor, err := encodeCursor(scope, result.Transactions[f.Limit-1])
			if err != nil {
				return result, err
			}
			result.Transactions = result.Transactions[:f.Limit]
			result.NextCursor = &cursor
		}
		return result, nil
	})
}

func (s *Service) Transaction(ctx context.Context, userID, rawID string) (TransactionDetail, error) {
	id, err := canonicalID(rawID)
	if err != nil {
		return TransactionDetail{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (TransactionDetail, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return TransactionDetail{}, err
		}
		t, err := findTransaction(ctx, tx, bookID, id)
		detail := TransactionDetail{Transaction: t, Refunds: make([]Transaction, 0)}
		if err != nil || t.Kind != "expense" {
			return detail, err
		}
		detail.Refunds, err = refundsForExpense(ctx, tx, bookID, id)
		return detail, err
	})
}

func (s *Service) CreateTransaction(ctx context.Context, userID, rawOperationID string, in TransactionInput) (Transaction, error) {
	operationID, err := canonicalID(rawOperationID)
	if err != nil {
		return Transaction{}, err
	}
	in, err = normalizeTransaction(in, s.book().Today)
	if err != nil {
		return Transaction{}, err
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Transaction, error) {
		result, err := runBookOperation(ctx, tx, bookID, operationID, in, func() (Transaction, error) {
			if err := validateNoteLength(in.Note); err != nil {
				return Transaction{}, err
			}
			entry := Transaction{ID: uuid.NewString(), TransactionInput: in}
			if err := validateTransactionRefs(ctx, tx, bookID, &entry, Transaction{}); err != nil {
				return Transaction{}, err
			}
			result, err := insertTransaction(ctx, tx, bookID, entry)
			if err != nil {
				return result, err
			}
			if err := validateTransactionAmounts(ctx, tx, bookID, result); err != nil {
				return result, err
			}
			return result, validateBudget(ctx, tx, bookID, s.book())
		})
		if err == nil && result.Currency == "" {
			result.Currency = cny
		}
		return result, err
	})
}

func runBookOperation[T any](ctx context.Context, tx pgx.Tx, bookID, operationID string, input any, run func() (T, error)) (T, error) {
	var result T
	body, err := json.Marshal(input)
	if err != nil {
		return result, fmt.Errorf("生成操作请求摘要: %w", err)
	}
	hash := sha256.Sum256(body)
	storedHash, saved, err := findOperation(ctx, tx, bookID, operationID)
	if err == nil {
		if !bytes.Equal(storedHash, hash[:]) {
			return result, conflict("ledger_operation_conflict", "同一个提交标识已用于不同的操作")
		}
		err := json.Unmarshal(saved, &result)
		return result, err
	}
	if !errors.Is(err, ErrNotFound) {
		return result, err
	}
	result, err = run()
	if err != nil {
		return result, err
	}
	response, err := json.Marshal(result)
	if err != nil {
		return result, fmt.Errorf("编码操作响应: %w", err)
	}
	return result, recordOperation(ctx, tx, bookID, operationID, hash[:], response)
}

func checkVersion(current, expected int64) error {
	if expected < 1 || expected > maxMinor {
		return validation("交易版本无效")
	}
	if current != expected {
		return conflict("ledger_version_conflict", "这笔交易已有更新，请重新读取")
	}
	return nil
}

func (s *Service) UpdateTransaction(ctx context.Context, userID, rawID string, expected int64, in TransactionInput) (Transaction, error) {
	id, err := canonicalID(rawID)
	if err != nil {
		return Transaction{}, err
	}
	in, err = normalizeTransaction(in, s.book().Today)
	if err != nil {
		return Transaction{}, err
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Transaction, error) {
		old, err := findTransaction(ctx, tx, bookID, id)
		if err != nil {
			return Transaction{}, err
		}
		if err := checkVersion(old.Version, expected); err != nil {
			return Transaction{}, err
		}
		entry, err := prepareTransactionUpdate(ctx, tx, bookID, old, in)
		if err != nil {
			return Transaction{}, err
		}
		if !equalImportPosting(old, entry) {
			if err := clearTransactionReconciliations(ctx, tx, bookID, old.ID, touchedAccountIDs(old, entry)); err != nil {
				return Transaction{}, err
			}
		}
		t, err := updateTransaction(ctx, tx, bookID, entry)
		if err != nil {
			return Transaction{}, err
		}
		if err := validateTransactionAmounts(ctx, tx, bookID, t); err != nil {
			return t, err
		}
		return t, validateBudget(ctx, tx, bookID, s.book())
	})
}

func (s *Service) DeleteTransaction(ctx context.Context, userID, rawID string, expected int64) error {
	id, err := canonicalID(rawID)
	if err != nil {
		return err
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		var result struct{}
		t, err := findTransaction(ctx, tx, bookID, id)
		if err != nil {
			return result, err
		}
		if err := checkVersion(t.Version, expected); err != nil {
			return result, err
		}
		if _, err := findTxBusinessLink(ctx, tx, bookID, id); err == nil {
			return result, conflict("ledger_business_link_conflict", "该流水已关联贷款、应收、投资或实物资产，请先在对应资产模块解除关联后再删除")
		} else if !errors.Is(err, ErrNotFound) {
			return result, err
		}
		if t.Kind == "expense" {
			refunds, err := refundsForExpense(ctx, tx, bookID, id)
			if err != nil {
				return result, err
			}
			if len(refunds) != 0 {
				return result, conflict("ledger_refund_conflict", "请先处理这笔支出的关联退款")
			}
		}
		if err := deleteTransaction(ctx, tx, bookID, id); err != nil {
			return result, err
		}
		if err := validateBalances(ctx, tx, bookID); err != nil {
			return result, err
		}
		return result, validateBudget(ctx, tx, bookID, s.book())
	})
	return err
}
