package ledger

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/joelabx/mars/services/api/internal/errs"
)

type bankTxLinkSpec struct {
	BusinessType    string
	BusinessID      string
	TransactionID   string
	ExpectedVersion int64
	AccountID       string
	CategoryID      string
	Kind            string // "expense" or "income"
	Date            string
	AmountMinor     int64
	Currency        string
	Note            string
}

func linkOrCreateBankTx(ctx context.Context, tx pgx.Tx, bookID string, book Book, spec bankTxLinkSpec) (*string, error) {
	if spec.TransactionID != "" {
		return linkExistingBankTx(ctx, tx, bookID, spec)
	}
	if spec.AccountID == "" || spec.AmountMinor <= 0 {
		return nil, nil
	}
	return createAndLinkBankTx(ctx, tx, bookID, book, spec)
}

func linkExistingBankTx(ctx context.Context, tx pgx.Tx, bookID string, spec bankTxLinkSpec) (*string, error) {
	cid, err := canonicalID(spec.TransactionID)
	if err != nil {
		return nil, err
	}
	existing, err := findTransaction(ctx, tx, bookID, cid)
	if err != nil {
		return nil, err
	}
	if spec.ExpectedVersion > 0 && existing.Version != spec.ExpectedVersion {
		return nil, conflict("ledger_version_conflict", "关联的银行流水已有更新，请重新核对后再提交")
	}
	if existing.Kind != spec.Kind {
		return nil, conflict("ledger_link_direction_mismatch", "关联流水的收支方向与当前业务不符")
	}
	if spec.AccountID != "" {
		accID, err := canonicalID(spec.AccountID)
		if err != nil {
			return nil, err
		}
		if existing.AccountID != accID {
			return nil, conflict("ledger_link_account_mismatch", "关联流水的账户与所选账户不一致")
		}
	}
	if existing.AmountMinor != spec.AmountMinor {
		return nil, conflict("ledger_link_amount_mismatch", "关联流水金额与业务金额不一致，请核对后再保存")
	}
	if existing.Currency != spec.Currency {
		return nil, conflict("ledger_link_currency_mismatch", "关联流水币种与业务币种不一致")
	}
	if existing.Date != spec.Date {
		return nil, validation("关联流水的流水入账日须与业务日期严格同日")
	}
	if _, err := findTxBusinessLink(ctx, tx, bookID, cid); err == nil {
		return nil, conflict("ledger_tx_already_linked", "该银行流水已被其他业务关联，请先解除原关联")
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	hasRef, err := hasRefundsForTransaction(ctx, tx, bookID, cid)
	if err != nil {
		return nil, err
	}
	if hasRef {
		return nil, conflict("ledger_tx_has_refunds", "该流水已有关联退款，请先处理退款后再关联业务")
	}
	var origCat *string
	if existing.CategoryID != "" {
		c := existing.CategoryID
		origCat = &c
	}
	if err := insertTxBusinessLink(ctx, tx, bookID, txBusinessLink{
		ID:            uuid.NewString(),
		TransactionID: cid,
		BusinessType:  spec.BusinessType,
		BusinessID:    spec.BusinessID,
		OriginalKind:  existing.Kind,
		OriginalCatID: origCat,
		LinkedAmount:  spec.AmountMinor,
	}); err != nil {
		return nil, err
	}
	return &cid, nil
}

func createAndLinkBankTx(ctx context.Context, tx pgx.Tx, bookID string, book Book, spec bankTxLinkSpec) (*string, error) {
	catID := spec.CategoryID
	if catID == "" {
		cats, err := categoriesForBook(ctx, tx, bookID, spec.Kind, false)
		if err != nil {
			return nil, err
		}
		if len(cats) == 0 {
			return nil, validation("请先创建一个收支分类")
		}
		catID = cats[len(cats)-1].ID
	}

	in, err := normalizeTransaction(TransactionInput{
		Kind:        spec.Kind,
		Date:        spec.Date,
		AmountMinor: spec.AmountMinor,
		AccountID:   spec.AccountID,
		CategoryID:  catID,
		Note:        spec.Note,
	}, book.Today)
	if err != nil {
		return nil, err
	}
	if err := validateNoteLength(in.Note); err != nil {
		return nil, err
	}

	entry := Transaction{
		ID:               uuid.NewString(),
		TransactionInput: in,
	}
	if err := validateTransactionRefs(ctx, tx, bookID, &entry, Transaction{}); err != nil {
		return nil, err
	}
	if entry.Currency != spec.Currency {
		return nil, validation("收付款账户币种与业务币种不一致")
	}

	created, err := insertTransaction(ctx, tx, bookID, entry)
	if err != nil {
		return nil, err
	}
	c := entry.CategoryID
	if err := insertTxBusinessLink(ctx, tx, bookID, txBusinessLink{
		ID:            uuid.NewString(),
		TransactionID: created.ID,
		BusinessType:  spec.BusinessType,
		BusinessID:    spec.BusinessID,
		OriginalKind:  spec.Kind,
		OriginalCatID: &c,
		LinkedAmount:  spec.AmountMinor,
	}); err != nil {
		return nil, err
	}
	return &created.ID, nil
}

func validateAssetLinkPostWrite(ctx context.Context, tx pgx.Tx, bookID string, book Book, date, currency string) error {
	if err := validateBalances(ctx, tx, bookID); err != nil {
		return err
	}
	if err := validateMonthAmounts(ctx, tx, bookID, date[:7], currency); err != nil {
		return err
	}
	return validateBudget(ctx, tx, bookID, book)
}

func (s *Service) ListLinkableTransactions(ctx context.Context, userID string, filter LinkableTransactionFilter) ([]LinkableTransaction, error) {
	if filter.Kind != "" && filter.Kind != "expense" && filter.Kind != "income" {
		return nil, validation("方向须为 expense 或 income")
	}
	if filter.AccountID != "" {
		var err error
		filter.AccountID, err = canonicalID(filter.AccountID)
		if err != nil {
			return nil, err
		}
	}
	if filter.Currency != "" {
		var err error
		filter.Currency, err = normalizeAssetCurrency(filter.Currency)
		if err != nil {
			return nil, err
		}
	}
	filter.Date = strings.TrimSpace(filter.Date)
	if filter.Date != "" && !validDay(filter.Date) {
		return nil, validation("筛选日期格式无效")
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) ([]LinkableTransaction, error) {
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return []LinkableTransaction{}, nil
		}
		if err != nil {
			return nil, err
		}
		return listLinkableTransactions(ctx, tx, bookID, filter)
	})
}

// evaluateReceivableOn is the single source of truth for receivable balances & statuses as of asOfDate.
func evaluateReceivableOn(rec Receivable, events []ReceivableEvent, asOfDate string) (Receivable, bool) {
	if rec.StartDate > asOfDate {
		return rec, false
	}
	var collected, writtenOff, recovered int64
	for _, e := range events {
		if e.ReceivableID != rec.ID || e.Date > asOfDate {
			continue
		}
		switch e.Kind {
		case "collect":
			collected += e.AmountMinor
		case "writeoff":
			writtenOff += e.AmountMinor
		case "recover":
			recovered += e.AmountMinor
		}
	}
	rec.CollectedMinor = collected + recovered
	rec.WrittenOffMinor = max(int64(0), writtenOff-recovered)
	rec.RemainingMinor = max(int64(0), rec.PrincipalMinor-collected-writtenOff)
	if rec.RemainingMinor == 0 {
		rec.Status = "settled"
	} else if rec.DueDate != nil && *rec.DueDate != "" && *rec.DueDate < asOfDate {
		rec.Status = "overdue"
		rec.OverdueDays = daysBetween(*rec.DueDate, asOfDate)
	} else if rec.CollectedMinor > 0 {
		rec.Status = "partial"
	} else {
		rec.Status = "open"
	}
	return rec, true
}

// --- Loans & Receivables Listing ---

func (s *Service) DebtsAndReceivables(ctx context.Context, userID, rawDate string) (DebtAndReceivableList, error) {
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return DebtAndReceivableList{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (DebtAndReceivableList, error) {
		res := DebtAndReceivableList{
			Book:        book,
			AsOfDate:    asOf,
			Loans:       make([]Loan, 0),
			Receivables: make([]Receivable, 0),
		}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		res.Book.Initialized = true
		loans, err := listLoans(ctx, tx, bookID)
		if err != nil {
			return res, err
		}
		reps, err := listLoanRepayments(ctx, tx, bookID, "")
		if err != nil {
			return res, err
		}
		for _, l := range loans {
			var lr []LoanRepayment
			paid := 0
			needsRev := 0
			for _, r := range reps {
				if r.LoanID == l.ID {
					lr = append(lr, r)
					if r.Date <= asOf && !r.IsPrepayment {
						paid++
					}
					if r.NeedsReview {
						needsRev++
					}
				}
			}
			l.RemainingMinor = ComputeLoanRemaining(l, lr, asOf)
			l.PaidPeriods = paid
			l.NeedsReviewCount = needsRev
			res.Loans = append(res.Loans, l)
			if l.Currency == cny {
				res.TotalLoanRemainingMinor += l.RemainingMinor
			}
		}

		recs, err := listReceivables(ctx, tx, bookID)
		if err != nil {
			return res, err
		}
		events, err := listReceivableEvents(ctx, tx, bookID, "")
		if err != nil {
			return res, err
		}
		for _, rec := range recs {
			evaluated, active := evaluateReceivableOn(rec, events, asOf)
			if !active {
				continue
			}
			if evaluated.RemainingMinor > 0 {
				res.OpenReceivableCount++
				if evaluated.Currency == cny {
					res.TotalRecRemainingMinor += evaluated.RemainingMinor
				}
				if evaluated.Status == "overdue" {
					res.OverdueReceivableCount++
				}
			}
			res.Receivables = append(res.Receivables, evaluated)
		}
		return res, nil
	})
}

// --- Loans CRUD & Repayments ---

func (s *Service) CreateLoan(ctx context.Context, userID string, in LoanInput) (Loan, error) {
	book := s.book()
	name := strings.TrimSpace(in.Name)
	if !validName(name) || validateNameLength(name) != nil {
		return Loan{}, validation("请填写有效的贷款名称")
	}
	ccy, err := normalizeAssetCurrency(in.Currency)
	if err != nil {
		return Loan{}, err
	}
	if in.Mode != "auto" && in.Mode != "manual" {
		return Loan{}, validation("还款方式须为 auto 或 manual")
	}
	method := in.RepaymentMethod
	if method == "" {
		method = "equal_installment"
	}
	if method != "equal_installment" && method != "equal_principal" {
		return Loan{}, validation("计息方式须为 equal_installment 或 equal_principal")
	}
	if !validDay(in.StartDate) || in.StartDate > book.Today {
		return Loan{}, validation("贷款起始日期无效或晚于今天")
	}
	if in.InitialPrincipalMinor < 0 || in.InitialPrincipalMinor > maxMinor {
		return Loan{}, validation("贷款本金无效")
	}
	rate := strings.TrimSpace(in.AnnualRate)
	if rate == "" {
		rate = "0"
	}
	if in.Mode == "auto" {
		if in.TotalPeriods <= 0 || in.TotalPeriods > 600 {
			return Loan{}, validation("自动计划模式需要填写 1 至 600 的剩余期数")
		}
		if in.NextDueDate != nil && *in.NextDueDate != "" && !validDay(*in.NextDueDate) {
			return Loan{}, validation("下次还款日格式无效")
		}
	}
	var catID *string
	if in.CategoryID != nil && *in.CategoryID != "" {
		cid, err := canonicalID(*in.CategoryID)
		if err != nil {
			return Loan{}, err
		}
		catID = &cid
	}
	loan := Loan{
		ID:                    uuid.NewString(),
		Name:                  name,
		Institution:           strings.TrimSpace(in.Institution),
		Currency:              ccy,
		Mode:                  in.Mode,
		RepaymentMethod:       method,
		StartDate:             in.StartDate,
		InitialPrincipalMinor: in.InitialPrincipalMinor,
		RemainingMinor:        in.InitialPrincipalMinor,
		AnnualRate:            rate,
		TotalPeriods:          in.TotalPeriods,
		NextDueDate:           in.NextDueDate,
		CategoryID:            catID,
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Loan, error) {
		if err := insertLoan(ctx, tx, bookID, loan); err != nil {
			return Loan{}, err
		}
		return loan, nil
	})
}

func (s *Service) LoanDetail(ctx context.Context, userID, rawID string) (LoanDetail, error) {
	id, err := canonicalID(rawID)
	if err != nil {
		return LoanDetail{}, err
	}
	book := s.book()
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (LoanDetail, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return LoanDetail{}, err
		}
		book.Initialized = true
		loan, err := findLoan(ctx, tx, bookID, id)
		if err != nil {
			return LoanDetail{}, err
		}
		reps, err := listLoanRepayments(ctx, tx, bookID, id)
		if err != nil {
			return LoanDetail{}, err
		}
		adjs, err := listLoanAdjustments(ctx, tx, bookID, id)
		if err != nil {
			return LoanDetail{}, err
		}
		loan.RemainingMinor = ComputeLoanRemaining(loan, reps, book.Today)
		for _, r := range reps {
			if !r.IsPrepayment {
				loan.PaidPeriods++
			}
			if r.NeedsReview {
				loan.NeedsReviewCount++
			}
		}
		schedule := BuildLoanSchedule(loan, reps, adjs)
		return LoanDetail{
			Book:        book,
			Loan:        loan,
			Schedule:    schedule,
			Repayments:  reps,
			Adjustments: adjs,
		}, nil
	})
}

func (s *Service) RecordLoanRepayment(ctx context.Context, userID, rawLoanID string, in LoanRepaymentInput) (LoanDetail, error) {
	loanID, err := canonicalID(rawLoanID)
	if err != nil {
		return LoanDetail{}, err
	}
	book := s.book()
	if !validDay(in.Date) || in.Date > book.Today {
		return LoanDetail{}, validation("还款日期无效或晚于今天")
	}
	if in.PrincipalMinor < 0 || in.InterestMinor < 0 || in.PrincipalMinor+in.InterestMinor <= 0 {
		return LoanDetail{}, validation("本金与利息不能为负，且合计须大于零")
	}
	total := in.PrincipalMinor + in.InterestMinor

	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		loan, err := findLoan(ctx, tx, bookID, loanID)
		if err != nil {
			return struct{}{}, err
		}
		reps, err := listLoanRepayments(ctx, tx, bookID, loanID)
		if err != nil {
			return struct{}{}, err
		}
		if loan.Mode == "auto" && !in.IsPrepayment && in.PeriodNo > 0 {
			for _, existing := range reps {
				if !existing.IsPrepayment && existing.PeriodNo == in.PeriodNo {
					return struct{}{}, conflict("ledger_loan_period_paid", "该期还款已确认，请勿重复提交；如需修改请先撤销原记录")
				}
			}
		}
		rem := ComputeLoanRemaining(loan, reps, book.Today)
		if in.PrincipalMinor > rem {
			return struct{}{}, conflict("ledger_loan_overpay", "归还本金超过当前剩余贷款本金")
		}
		repID := uuid.NewString()
		note := strings.TrimSpace(in.Note)
		if note == "" {
			note = loan.Name + " 还款"
		}
		catID := in.CategoryID
		if catID == "" && loan.CategoryID != nil {
			catID = *loan.CategoryID
		}
		txIDPtr, err := linkOrCreateBankTx(ctx, tx, bookID, book, bankTxLinkSpec{
			BusinessType:    "loan_repayment",
			BusinessID:      repID,
			TransactionID:   in.TransactionID,
			ExpectedVersion: in.TransactionVersion,
			AccountID:       in.AccountID,
			CategoryID:      catID,
			Kind:            "expense",
			Date:            in.Date,
			AmountMinor:     total,
			Currency:        loan.Currency,
			Note:            note,
		})
		if err != nil {
			return struct{}{}, err
		}
		var accPtr, catPtr *string
		if in.AccountID != "" {
			if cid, e := canonicalID(in.AccountID); e == nil {
				accPtr = &cid
			}
		}
		if catID != "" {
			if cid, e := canonicalID(catID); e == nil {
				catPtr = &cid
			}
		}
		rep := LoanRepayment{
			ID:             repID,
			LoanID:         loanID,
			Date:           in.Date,
			PeriodNo:       in.PeriodNo,
			IsPrepayment:   in.IsPrepayment,
			PrincipalMinor: in.PrincipalMinor,
			InterestMinor:  in.InterestMinor,
			TotalMinor:     total,
			AccountID:      accPtr,
			CategoryID:     catPtr,
			TransactionID:  txIDPtr,
			Note:           note,
		}
		if err := insertLoanRepayment(ctx, tx, bookID, rep); err != nil {
			return struct{}{}, err
		}
		if txIDPtr != nil {
			if err := validateAssetLinkPostWrite(ctx, tx, bookID, book, in.Date, loan.Currency); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		return LoanDetail{}, err
	}
	return s.LoanDetail(ctx, userID, loanID)
}

func (s *Service) DeleteLoanRepayment(ctx context.Context, userID, rawLoanID, rawRepID string) (LoanDetail, error) {
	loanID, err := canonicalID(rawLoanID)
	if err != nil {
		return LoanDetail{}, err
	}
	repID, err := canonicalID(rawRepID)
	if err != nil {
		return LoanDetail{}, err
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		if _, err := findLoan(ctx, tx, bookID, loanID); err != nil {
			return struct{}{}, err
		}
		if err := deleteLoanRepayment(ctx, tx, bookID, loanID, repID); err != nil {
			return struct{}{}, err
		}
		if err := deleteTxBusinessLinkByBusiness(ctx, tx, bookID, "loan_repayment", repID); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	if err != nil {
		return LoanDetail{}, err
	}
	return s.LoanDetail(ctx, userID, loanID)
}

func (s *Service) AdjustLoan(ctx context.Context, userID, rawLoanID string, in LoanAdjustmentInput) (LoanDetail, error) {
	loanID, err := canonicalID(rawLoanID)
	if err != nil {
		return LoanDetail{}, err
	}
	book := s.book()
	if !validDay(in.EffectiveDate) {
		return LoanDetail{}, validation("生效日期无效")
	}
	if in.Kind != "prepayment" && in.Kind != "rate_change" {
		return LoanDetail{}, validation("调整类型须为 prepayment 或 rate_change")
	}
	if in.Strategy != "" && in.Strategy != "reduce_payment" && in.Strategy != "shorten_term" {
		return LoanDetail{}, validation("调整方式须为 reduce_payment 或 shorten_term")
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		loan, err := findLoan(ctx, tx, bookID, loanID)
		if err != nil {
			return struct{}{}, err
		}
		if in.Kind == "prepayment" && in.PrepaymentMinor > 0 {
			reps, err := listLoanRepayments(ctx, tx, bookID, loanID)
			if err != nil {
				return struct{}{}, err
			}
			rem := ComputeLoanRemaining(loan, reps, book.Today)
			if in.PrepaymentMinor > rem {
				return struct{}{}, conflict("ledger_loan_overpay", "提前还款金额超过剩余本金")
			}
			repID := uuid.NewString()
			note := strings.TrimSpace(in.Note)
			if note == "" {
				note = loan.Name + " 提前还款"
			}
			catID := in.CategoryID
			if catID == "" && loan.CategoryID != nil {
				catID = *loan.CategoryID
			}
			txIDPtr, err := linkOrCreateBankTx(ctx, tx, bookID, book, bankTxLinkSpec{
				BusinessType:  "loan_repayment",
				BusinessID:    repID,
				TransactionID: in.TransactionID,
				AccountID:     in.AccountID,
				CategoryID:    catID,
				Kind:          "expense",
				Date:          in.EffectiveDate,
				AmountMinor:   in.PrepaymentMinor,
				Currency:      loan.Currency,
				Note:          note,
			})
			if err != nil {
				return struct{}{}, err
			}
			var accPtr, catPtr *string
			if in.AccountID != "" {
				if cid, e := canonicalID(in.AccountID); e == nil {
					accPtr = &cid
				}
			}
			if catID != "" {
				if cid, e := canonicalID(catID); e == nil {
					catPtr = &cid
				}
			}
			if err := insertLoanRepayment(ctx, tx, bookID, LoanRepayment{
				ID:             repID,
				LoanID:         loanID,
				Date:           in.EffectiveDate,
				IsPrepayment:   true,
				PrincipalMinor: in.PrepaymentMinor,
				InterestMinor:  0,
				TotalMinor:     in.PrepaymentMinor,
				AccountID:      accPtr,
				CategoryID:     catPtr,
				TransactionID:  txIDPtr,
				Note:           note,
			}); err != nil {
				return struct{}{}, err
			}
			if txIDPtr != nil {
				if err := validateAssetLinkPostWrite(ctx, tx, bookID, book, in.EffectiveDate, loan.Currency); err != nil {
					return struct{}{}, err
				}
			}
		}
		adj := LoanAdjustment{
			ID:                  uuid.NewString(),
			LoanID:              loanID,
			EffectiveDate:       in.EffectiveDate,
			Kind:                in.Kind,
			Strategy:            in.Strategy,
			NewAnnualRate:       strings.TrimSpace(in.NewAnnualRate),
			NewRemainingPeriods: in.NewRemainingPeriods,
			PrepaymentMinor:     in.PrepaymentMinor,
			Note:                strings.TrimSpace(in.Note),
		}
		if err := insertLoanAdjustment(ctx, tx, bookID, adj); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	if err != nil {
		return LoanDetail{}, err
	}
	return s.LoanDetail(ctx, userID, loanID)
}

// --- Receivables CRUD & Events ---

func (s *Service) CreateReceivable(ctx context.Context, userID string, in ReceivableInput) (Receivable, error) {
	book := s.book()
	cp := strings.TrimSpace(in.Counterparty)
	if !validName(cp) || validateNameLength(cp) != nil {
		return Receivable{}, validation("请填写应收对象名称")
	}
	if in.Kind != "loan_out" && in.Kind != "deposit" && in.Kind != "advance" {
		return Receivable{}, validation("应收类型须为 loan_out、deposit 或 advance")
	}
	ccy, err := normalizeAssetCurrency(in.Currency)
	if err != nil {
		return Receivable{}, err
	}
	if in.PrincipalMinor <= 0 || in.PrincipalMinor > maxMinor {
		return Receivable{}, validation("应收金额须大于零")
	}
	if !validDay(in.StartDate) || in.StartDate > book.Today {
		return Receivable{}, validation("发生日期无效或晚于今天")
	}
	if in.DueDate != nil && *in.DueDate != "" && !validDay(*in.DueDate) {
		return Receivable{}, validation("到期日格式无效")
	}
	recID := uuid.NewString()
	var accPtr, catPtr *string
	if in.AccountID != "" {
		cid, err := canonicalID(in.AccountID)
		if err != nil {
			return Receivable{}, err
		}
		accPtr = &cid
	}
	if in.BudgetCategoryID != "" {
		cid, err := canonicalID(in.BudgetCategoryID)
		if err != nil {
			return Receivable{}, err
		}
		catPtr = &cid
	}
	rec := Receivable{
		ID:               recID,
		Counterparty:     cp,
		Kind:             in.Kind,
		Currency:         ccy,
		PrincipalMinor:   in.PrincipalMinor,
		RemainingMinor:   in.PrincipalMinor,
		StartDate:        in.StartDate,
		DueDate:          in.DueDate,
		IsOpening:        in.IsOpening,
		AccountID:        accPtr,
		BudgetCategoryID: catPtr,
		Status:           "open",
		Note:             strings.TrimSpace(in.Note),
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (Receivable, error) {
		if !in.IsOpening {
			note := rec.Note
			if note == "" {
				note = receivableKindLabel(rec.Kind) + " · " + rec.Counterparty
			}
			txIDPtr, err := linkOrCreateBankTx(ctx, tx, bookID, book, bankTxLinkSpec{
				BusinessType:    "receivable_create",
				BusinessID:      recID,
				TransactionID:   in.TransactionID,
				ExpectedVersion: in.TransactionVersion,
				AccountID:       in.AccountID,
				CategoryID:      in.BudgetCategoryID,
				Kind:            "expense",
				Date:            in.StartDate,
				AmountMinor:     in.PrincipalMinor,
				Currency:        ccy,
				Note:            note,
			})
			if err != nil {
				return Receivable{}, err
			}
			rec.TransactionID = txIDPtr
		}
		if err := insertReceivable(ctx, tx, bookID, rec); err != nil {
			return Receivable{}, err
		}
		if rec.TransactionID != nil {
			if err := validateAssetLinkPostWrite(ctx, tx, bookID, book, in.StartDate, ccy); err != nil {
				return Receivable{}, err
			}
		}
		return rec, nil
	})
}

func (s *Service) ReceivableDetail(ctx context.Context, userID, rawID string) (ReceivableDetail, error) {
	id, err := canonicalID(rawID)
	if err != nil {
		return ReceivableDetail{}, err
	}
	book := s.book()
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (ReceivableDetail, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return ReceivableDetail{}, err
		}
		book.Initialized = true
		rec, err := findReceivable(ctx, tx, bookID, id)
		if err != nil {
			return ReceivableDetail{}, err
		}
		events, err := listReceivableEvents(ctx, tx, bookID, id)
		if err != nil {
			return ReceivableDetail{}, err
		}
		evaluated, _ := evaluateReceivableOn(rec, events, book.Today)
		return ReceivableDetail{Book: book, Receivable: evaluated, Events: events}, nil
	})
}

func (s *Service) RecordReceivableEvent(ctx context.Context, userID, rawRecID string, in ReceivableEventInput) (ReceivableDetail, error) {
	recID, err := canonicalID(rawRecID)
	if err != nil {
		return ReceivableDetail{}, err
	}
	book := s.book()
	if in.Kind != "collect" && in.Kind != "writeoff" && in.Kind != "recover" {
		return ReceivableDetail{}, validation("操作类型须为 collect、writeoff 或 recover")
	}
	if !validDay(in.Date) || in.Date > book.Today {
		return ReceivableDetail{}, validation("日期无效或晚于今天")
	}
	if in.AmountMinor <= 0 || in.AmountMinor > maxMinor {
		return ReceivableDetail{}, validation("金额须大于零")
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		rec, err := findReceivable(ctx, tx, bookID, recID)
		if err != nil {
			return struct{}{}, err
		}
		events, err := listReceivableEvents(ctx, tx, bookID, recID)
		if err != nil {
			return struct{}{}, err
		}
		var collected, writtenOff, recovered int64
		for _, e := range events {
			switch e.Kind {
			case "collect":
				collected += e.AmountMinor
			case "writeoff":
				writtenOff += e.AmountMinor
			case "recover":
				recovered += e.AmountMinor
			}
		}
		remaining := rec.PrincipalMinor - collected - writtenOff
		netWrittenOff := writtenOff - recovered

		switch in.Kind {
		case "collect", "writeoff":
			if in.AmountMinor > remaining {
				return struct{}{}, errs.New("ledger_receivable_exceeded", http.StatusConflict, "金额超过当前剩余应收本金")
			}
		case "recover":
			if in.AmountMinor > netWrittenOff {
				return struct{}{}, errs.New("ledger_receivable_exceeded", http.StatusConflict, "追回金额超过当前未冲回的核销金额")
			}
		}

		evID := uuid.NewString()
		note := strings.TrimSpace(in.Note)
		var accPtr, lossCatPtr, txIDPtr *string
		if in.AccountID != "" {
			if cid, e := canonicalID(in.AccountID); e == nil {
				accPtr = &cid
			}
		}
		if in.LossCategoryID != "" {
			if cid, e := canonicalID(in.LossCategoryID); e == nil {
				lossCatPtr = &cid
			}
		}
		if in.Kind == "collect" || in.Kind == "recover" {
			if note == "" {
				note = "收回 · " + rec.Counterparty
			}
			txIDPtr, err = linkOrCreateBankTx(ctx, tx, bookID, book, bankTxLinkSpec{
				BusinessType:    "receivable_collect",
				BusinessID:      evID,
				TransactionID:   in.TransactionID,
				ExpectedVersion: in.TransactionVersion,
				AccountID:       in.AccountID,
				Kind:            "income",
				Date:            in.Date,
				AmountMinor:     in.AmountMinor,
				Currency:        rec.Currency,
				Note:            note,
			})
			if err != nil {
				return struct{}{}, err
			}
		}
		if err := insertReceivableEvent(ctx, tx, bookID, ReceivableEvent{
			ID:             evID,
			ReceivableID:   recID,
			Kind:           in.Kind,
			Date:           in.Date,
			AmountMinor:    in.AmountMinor,
			AccountID:      accPtr,
			LossCategoryID: lossCatPtr,
			TransactionID:  txIDPtr,
			Note:           note,
		}); err != nil {
			return struct{}{}, err
		}
		if txIDPtr != nil {
			if err := validateAssetLinkPostWrite(ctx, tx, bookID, book, in.Date, rec.Currency); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		return ReceivableDetail{}, err
	}
	return s.ReceivableDetail(ctx, userID, recID)
}

// unused time import guard
var _ = time.DateOnly
