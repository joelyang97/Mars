package ledger

import (
	"context"
	"strings"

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
		excluded = []*string{&in.FromAccountID, &in.ToAccountID, &in.OriginalExpenseID}
	case "transfer":
		required = []*string{&in.FromAccountID, &in.ToAccountID}
		excluded = []*string{&in.AccountID, &in.CategoryID, &in.OriginalExpenseID}
	case "refund":
		required = []*string{&in.AccountID, &in.OriginalExpenseID}
		excluded = []*string{&in.CategoryID, &in.FromAccountID, &in.ToAccountID}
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
	a, err := findAccount(ctx, tx, bookID, id)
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

func transferAccounts(ctx context.Context, tx pgx.Tx, bookID string, in TransactionInput, old Transaction) (Account, error) {
	if _, err := accountForTransaction(ctx, tx, bookID, in.FromAccountID, in.Date, in.FromAccountID == old.FromAccountID); err != nil {
		return Account{}, err
	}
	return accountForTransaction(ctx, tx, bookID, in.ToAccountID, in.Date, in.ToAccountID == old.ToAccountID)
}

func validateTransactionRefs(ctx context.Context, tx pgx.Tx, bookID string, in TransactionInput, old Transaction) error {
	switch in.Kind {
	case "transfer":
		_, err := transferAccounts(ctx, tx, bookID, in, old)
		return err
	case "refund":
		original, err := findTransaction(ctx, tx, bookID, in.OriginalExpenseID)
		if err != nil {
			return err
		}
		if original.Kind != "expense" || in.Date < original.Date {
			return validation("退款必须关联原支出，且日期不能早于原支出")
		}
		allowArchived := in.AccountID == original.AccountID || in.AccountID == old.AccountID
		if _, err := accountForTransaction(ctx, tx, bookID, in.AccountID, in.Date, allowArchived); err != nil {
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
		return nil
	}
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

func (s transactionSums) summary() Summary {
	netExpense := s.expense - s.refund
	return Summary{IncomeMinor: s.income, NetExpenseMinor: netExpense, NetIncomeMinor: s.income - netExpense}
}

func validateTransactionAmounts(ctx context.Context, tx pgx.Tx, bookID, month string) error {
	if err := validateBalances(ctx, tx, bookID); err != nil {
		return err
	}
	s, err := sumTransactions(ctx, tx, bookID, TransactionFilter{Month: month})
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

func (s *Service) PreviewTransfer(ctx context.Context, userID string, in TransactionInput) (TransferPreview, error) {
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
		target, err := transferAccounts(ctx, tx, bookID, in, Transaction{})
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
		return makeTransferPreview(*before, in.AmountMinor)
	})
}
