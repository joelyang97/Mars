package ledger

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func normalizeTransaction(in TransactionInput, today string) (TransactionInput, error) {
	if !validDay(in.Date) || in.Date > today {
		return in, validation("交易日期无效或晚于今天")
	}
	if in.AmountMinor < 1 || in.AmountMinor > maxMinor {
		return in, validation("交易金额必须为支持范围内的正数")
	}
	in.Note = strings.TrimSpace(in.Note)
	if strings.ContainsRune(in.Note, '\x00') {
		return in, validation("备注含无效字符")
	}
	var required, excluded []*string
	switch in.Kind {
	case "income", "expense":
		required = []*string{&in.AccountID, &in.CategoryID}
		excluded = []*string{&in.FromAccountID, &in.ToAccountID, &in.OriginalExpenseID, &in.ExchangeRate}
	case "transfer":
		required = []*string{&in.FromAccountID, &in.ToAccountID}
		excluded = []*string{&in.AccountID, &in.CategoryID, &in.OriginalExpenseID}
		if in.ExchangeRate != "" {
			rate, err := normalizeRate(in.ExchangeRate)
			if err != nil {
				return in, err
			}
			in.ExchangeRate = rate
		}
	case "refund":
		required = []*string{&in.AccountID, &in.OriginalExpenseID}
		excluded = []*string{&in.CategoryID, &in.FromAccountID, &in.ToAccountID, &in.ExchangeRate}
	default:
		return in, validation("交易类型无效")
	}
	for _, field := range excluded {
		if *field != "" {
			return in, validation("请求含有不适用于此交易类型的字段")
		}
	}
	for _, field := range required {
		id, err := canonicalID(*field)
		if err != nil {
			return in, err
		}
		*field = id
	}
	if in.Kind == "transfer" && in.FromAccountID == in.ToAccountID {
		return in, validation("转出和转入账户须不同")
	}
	return in, nil
}

func accountForTransaction(ctx context.Context, tx pgx.Tx, bookID, id, date string, allowArchived bool) (Account, error) {
	a, err := findAccountMetadata(ctx, tx, bookID, id)
	if err != nil {
		return a, err
	}
	if a.Archived && !allowArchived {
		return a, validation("请选择未归档的账户")
	}
	if date < a.OpeningDate {
		return a, validation("交易日期不能早于账户期初日期")
	}
	return a, nil
}

func resolveTransfer(ctx context.Context, tx pgx.Tx, bookID string, in *Transaction, old Transaction) (Account, error) {
	source, err := accountForTransaction(ctx, tx, bookID, in.FromAccountID, in.Date, in.FromAccountID == old.FromAccountID)
	if err != nil {
		return Account{}, err
	}
	target, err := accountForTransaction(ctx, tx, bookID, in.ToAccountID, in.Date, in.ToAccountID == old.ToAccountID)
	if err != nil {
		return Account{}, err
	}
	in.Currency = target.Currency
	if source.Currency == cny && target.Currency == cny {
		if in.ExchangeRate != "" {
			return Account{}, validation("人民币账户之间的转账无需填写汇率")
		}
		return target, nil
	}
	if source.Currency != cny || source.Kind == "credit" || target.Currency == cny || target.Preset != "credit_card" {
		return Account{}, validation("外币还款须从人民币资产账户转入外币信用卡")
	}
	if in.ExchangeRate == "" {
		return Account{}, validation("请填写本次还款汇率")
	}
	in.DebitAmountMinor, err = repaymentDebit(target.Currency, in.AmountMinor, in.ExchangeRate)
	return target, err
}

func validateTransactionRefs(ctx context.Context, tx pgx.Tx, bookID string, in *Transaction, old Transaction) error {
	switch in.Kind {
	case "transfer":
		_, err := resolveTransfer(ctx, tx, bookID, in, old)
		return err
	case "refund":
		original, err := findTransaction(ctx, tx, bookID, in.OriginalExpenseID)
		if err != nil {
			return err
		}
		if err := validateRefundReference(ctx, tx, bookID, in, old, original); err != nil {
			return err
		}
		refunds, err := refundsForExpense(ctx, tx, bookID, original.ID)
		if err != nil {
			return err
		}
		return checkRefundLimits(original.TransactionInput, refunds, old.ID, in.AmountMinor)
	default:
		a, err := accountForTransaction(ctx, tx, bookID, in.AccountID, in.Date, in.AccountID == old.AccountID)
		if err != nil {
			return err
		}
		c, err := findCategory(ctx, tx, bookID, in.CategoryID)
		if err != nil {
			return err
		}
		if c.Kind != in.Kind || c.Archived && c.ID != old.CategoryID || in.Kind == "income" && a.Kind == "credit" {
			return validation("账户或分类不适用于这笔交易")
		}
		in.Currency = a.Currency
		return nil
	}
}

func validateRefundReference(ctx context.Context, tx pgx.Tx, bookID string, in *Transaction, old, original Transaction) error {
	if original.Kind != "expense" || in.Date < original.Date {
		return validation("退款必须关联原支出，且日期不能早于原支出")
	}
	if old.ID == "" && original.ID != "" {
		if _, err := findTxBusinessLink(ctx, tx, bookID, original.ID); err == nil {
			return conflict("ledger_business_link_conflict", "请解除原支出的资产关联后再登记退款")
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	allowArchived := in.AccountID == original.AccountID || in.AccountID == old.AccountID
	a, err := accountForTransaction(ctx, tx, bookID, in.AccountID, in.Date, allowArchived)
	if err != nil {
		return err
	}
	if original.Currency != a.Currency {
		return validation("退款账户须使用原支出的币种")
	}
	in.Currency = a.Currency
	return nil
}

// excludingID 只在编辑退款时使用，旧金额替换成新金额，避免重复计算。
func checkRefundLimits(expense TransactionInput, refunds []Transaction, excludingID string, amount int64) error {
	total := amount
	for _, r := range refunds {
		if r.ID == excludingID {
			continue
		}
		if r.Date < expense.Date {
			return conflict("ledger_refund_conflict", "修改会使关联退款早于原支出")
		}
		total += r.AmountMinor
	}
	if total > expense.AmountMinor {
		return conflict("ledger_refund_conflict", "累计退款不能超过原支出金额")
	}
	return nil
}

func validateNoteLength(note string) error {
	if utf8.RuneCountInString(note) > 500 {
		return validation("备注不能超过 500 个字符")
	}
	return nil
}

func validateTransactionUpdate(old Transaction, in TransactionInput) error {
	if in.Note != strings.TrimSpace(old.Note) {
		if err := validateNoteLength(in.Note); err != nil {
			return err
		}
	}
	if old.Kind != in.Kind {
		return validation("交易类型创建后不可修改")
	}
	if old.OriginalExpenseID != in.OriginalExpenseID {
		return validation("退款关联的原支出不可修改")
	}
	if old.Version == maxMinor {
		return conflict("ledger_version_conflict", "这笔交易的版本已达上限")
	}
	return nil
}

func prepareTransactionUpdate(ctx context.Context, tx pgx.Tx, bookID string, old Transaction, in TransactionInput) (Transaction, error) {
	if err := validateTransactionUpdate(old, in); err != nil {
		return Transaction{}, err
	}
	entry := Transaction{ID: old.ID, TransactionInput: in}
	if err := validateTransactionRefs(ctx, tx, bookID, &entry, old); err != nil {
		return Transaction{}, err
	}
	if !equalImportPosting(old, entry) {
		link, err := findTxBusinessLink(ctx, tx, bookID, old.ID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Transaction{}, err
		}
		if err == nil {
			// Loan repayment amount corrections are shown as pending review.
			onlyAmountChanged := old.Date == entry.Date && old.AccountID == entry.AccountID && old.Currency == entry.Currency
			if link.BusinessType != "loan_repayment" || !onlyAmountChanged {
				return Transaction{}, conflict("ledger_business_link_conflict", "请解除资产关联后再修改流水")
			}
		}
	}
	if old.Kind == "expense" && (in.Date > old.Date || in.AmountMinor < old.AmountMinor || entry.Currency != old.Currency) {
		refunds, err := refundsForExpense(ctx, tx, bookID, old.ID)
		if err != nil {
			return Transaction{}, err
		}
		if len(refunds) > 0 && entry.Currency != old.Currency {
			return Transaction{}, conflict("ledger_refund_conflict", "已有退款的支出须保留原币种")
		}
		if err := checkRefundLimits(in, refunds, "", 0); err != nil {
			return Transaction{}, err
		}
	}
	return entry, nil
}

func (s transactionSums) summary() Summary {
	netExpense := s.expense - s.refund
	return Summary{IncomeMinor: s.income, NetExpenseMinor: netExpense, NetIncomeMinor: s.income - netExpense}
}

func validateTransactionAmounts(ctx context.Context, tx pgx.Tx, bookID string, t Transaction) error {
	if err := validateBalances(ctx, tx, bookID); err != nil {
		return err
	}
	if t.Kind == "transfer" {
		return nil
	}
	return validateMonthAmounts(ctx, tx, bookID, t.Date[:7], t.Currency)
}

func validateMonthAmounts(ctx context.Context, tx pgx.Tx, bookID, month, currency string) error {
	s, err := sumTransactions(ctx, tx, bookID, TransactionFilter{Month: month, Currency: currency})
	if err != nil {
		return err
	}
	// 任何筛选子集的收入加退款及支出均不会大于全月对应的合计。
	if s.income+s.refund > maxMinor || s.expense > maxMinor {
		return amountOutOfRange()
	}
	return nil
}

func makeTransferPreview(before, amount int64) (TransferPreview, error) {
	after := before + amount
	if after > maxMinor {
		return TransferPreview{}, amountOutOfRange()
	}
	return TransferPreview{
		Kind: "transfer", DebtBeforeMinor: max(0, -before), DebtAfterMinor: max(0, -after),
		OffsetBeforeMinor: max(0, before), OffsetAfterMinor: max(0, after),
	}, nil
}

func (s *Service) PreviewTransfer(ctx context.Context, userID string, in TransactionInput, replacingID string) (TransferPreview, error) {
	if in.Kind != "transfer" {
		return TransferPreview{}, validation("当前仅支持信用账户还款预览")
	}
	in, err := normalizeTransaction(in, s.book().Today)
	if err != nil {
		return TransferPreview{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (TransferPreview, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return TransferPreview{}, err
		}
		var old Transaction
		if replacingID != "" {
			id, err := canonicalID(replacingID)
			if err != nil {
				return TransferPreview{}, err
			}
			old, err = findTransaction(ctx, tx, bookID, id)
			if err != nil {
				return TransferPreview{}, err
			}
			if old.Kind != "transfer" {
				return TransferPreview{}, validation("请选择一笔还款或转账流水")
			}
		}
		candidate := Transaction{TransactionInput: in}
		target, err := resolveTransfer(ctx, tx, bookID, &candidate, old)
		if err != nil {
			return TransferPreview{}, err
		}
		if target.Kind != "credit" {
			return TransferPreview{}, validation("请选择信用账户作为还款目标")
		}
		before, err := accountBalanceOn(ctx, tx, bookID, target.ID, in.Date)
		if err != nil {
			return TransferPreview{}, err
		}
		if before == nil {
			return TransferPreview{}, amountOutOfRange()
		}
		balance := *before
		if old.Date <= in.Date && old.Kind == "transfer" {
			switch target.ID {
			case old.ToAccountID:
				balance -= old.AmountMinor
			case old.FromAccountID:
				debit := old.DebitAmountMinor
				if debit == 0 {
					debit = old.AmountMinor
				}
				balance += debit
			}
		}
		if !budgetAmountInRange(balance) {
			return TransferPreview{}, amountOutOfRange()
		}
		result, err := makeTransferPreview(balance, in.AmountMinor)
		result.Currency, result.DebitAmountMinor = target.Currency, candidate.DebitAmountMinor
		return result, err
	})
}
