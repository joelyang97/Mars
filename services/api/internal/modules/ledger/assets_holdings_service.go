package ledger

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var validInvestmentAssetClasses = map[string]bool{
	"cn_stock": true, "hk_stock": true, "us_stock": true, "etf": true,
	"mutual_fund": true, "bond": true, "bank_wealth": true, "time_deposit": true,
	"gold": true, "crypto": true,
}

var validPhysicalCategories = map[string]bool{
	"property": true, "vehicle": true, "electronics": true, "valuables": true, "other": true,
}

// --- P2 Investments Service ---

func (s *Service) Investments(ctx context.Context, userID, rawDate string) (InvestmentOverview, error) {
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return InvestmentOverview{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (InvestmentOverview, error) {
		res := InvestmentOverview{Book: book, AsOfDate: asOf, Accounts: make([]InvestmentAccount, 0)}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		res.Book.Initialized = true
		var data bookAssetData
		var batch pgx.Batch
		fxRatesQuery(bookID).queue(&batch, &data.fxRates)
		data.queueInvestments(&batch, bookID)
		if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
			return res, err
		}
		data.indexInvestments()
		fxMap := resolveFXForDate(data.fxRates, asOf)
		for _, acc := range data.invAccounts {
			eval, _ := evaluateInvestmentAccountOn(acc, asOf, data.investmentHistory)
			res.Accounts = append(res.Accounts, eval)
			if acc.Mode == "detailed" {
				res.DetailedAccountCount++
			} else {
				res.SimpleAccountCount++
			}
			if eval.TotalValueMinor != nil {
				if acc.Currency == cny {
					res.TotalMarketCNYMinor += *eval.TotalValueMinor
				} else if fx := fxMap[acc.Currency]; !fx.Missing && !fx.Expired {
					if c, e := convertToCNYMinor(acc.Currency, *eval.TotalValueMinor, fx.EffectiveRate); e == nil {
						res.TotalMarketCNYMinor += c
					}
				}
			}
			if acc.Mode == "detailed" {
				pnl := eval.RealizedPnLMinor + eval.UnrealizedPnLMinor
				if acc.Currency == cny {
					res.DetailedPnLCNYMinor += pnl
				} else if fx := fxMap[acc.Currency]; !fx.Missing && !fx.Expired {
					if c, e := convertToCNYMinor(acc.Currency, pnl, fx.EffectiveRate); e == nil {
						res.DetailedPnLCNYMinor += c
					}
				}
			}
		}
		return res, nil
	})
}

func (s *Service) CreateInvestmentAccount(ctx context.Context, userID string, in InvestmentAccountInput) (InvestmentAccount, error) {
	book := s.book()
	name := strings.TrimSpace(in.Name)
	if !validName(name) || validateNameLength(name) != nil {
		return InvestmentAccount{}, validation("请填写有效的投资账户名称")
	}
	if in.Mode != "simple" && in.Mode != "detailed" {
		return InvestmentAccount{}, validation("模式须为 simple 或 detailed")
	}
	ccy, err := normalizeAssetCurrency(in.Currency)
	if err != nil {
		return InvestmentAccount{}, err
	}
	if !validDay(in.OpeningDate) || in.OpeningDate > book.Today {
		return InvestmentAccount{}, validation("开户/期初日期无效或晚于今天")
	}
	if in.OpeningCashMinor < 0 || in.OpeningCashMinor > maxMinor {
		return InvestmentAccount{}, validation("期初闲置现金无效")
	}
	acc := InvestmentAccount{
		ID:               uuid.NewString(),
		Name:             name,
		Institution:      strings.TrimSpace(in.Institution),
		Mode:             in.Mode,
		Currency:         ccy,
		OpeningDate:      in.OpeningDate,
		OpeningCashMinor: in.OpeningCashMinor,
		CashMinor:        in.OpeningCashMinor,
		LiquidWithin30d:  in.LiquidWithin30d,
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (InvestmentAccount, error) {
		if err := insertInvestmentAccount(ctx, tx, bookID, acc); err != nil {
			return InvestmentAccount{}, err
		}
		return acc, nil
	})
}

func (s *Service) InvestmentAccountDetail(ctx context.Context, userID, rawID, rawDate string) (InvestmentAccountDetail, error) {
	id, err := canonicalID(rawID)
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (InvestmentAccountDetail, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return InvestmentAccountDetail{}, err
		}
		book.Initialized = true
		acc, err := findInvestmentAccount(ctx, tx, bookID, id)
		if err != nil {
			return InvestmentAccountDetail{}, err
		}
		vals, err := listInvestmentValuations(ctx, tx, bookID, id)
		if err != nil {
			return InvestmentAccountDetail{}, err
		}
		transfers, err := listInvestmentTransfers(ctx, tx, bookID, id)
		if err != nil {
			return InvestmentAccountDetail{}, err
		}
		holdings, err := listInvestmentHoldings(ctx, tx, bookID, id)
		if err != nil {
			return InvestmentAccountDetail{}, err
		}
		accTrades, err := investmentTradesQuery(bookID, "", id).read(ctx, tx)
		if err != nil {
			return InvestmentAccountDetail{}, err
		}
		quotes, err := investmentQuotesQuery(bookID, id).read(ctx, tx)
		if err != nil {
			return InvestmentAccountDetail{}, err
		}
		history := indexInvestmentHistory(vals, transfers, holdings, accTrades, quotes)
		eval, evalHoldings := evaluateInvestmentAccountOn(acc, asOf, history)
		if evalHoldings == nil {
			evalHoldings = []InvestmentHolding{}
		}
		return InvestmentAccountDetail{
			Book:       book,
			AsOfDate:   asOf,
			Account:    eval,
			Valuations: vals,
			Transfers:  transfers,
			Holdings:   evalHoldings,
			Trades:     accTrades,
		}, nil
	})
}

func (s *Service) AddInvestmentValuation(ctx context.Context, userID, rawAccID string, in InvestmentValuationInput) (InvestmentAccountDetail, error) {
	accID, err := canonicalID(rawAccID)
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	book := s.book()
	if !validDay(in.ValuationDate) || in.ValuationDate > book.Today {
		return InvestmentAccountDetail{}, validation("估值日期无效或晚于今天")
	}
	if in.ValueMinor < 0 || in.ValueMinor > maxMinor {
		return InvestmentAccountDetail{}, validation("市值金额无效")
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		acc, err := findInvestmentAccount(ctx, tx, bookID, accID)
		if err != nil {
			return struct{}{}, err
		}
		if acc.Mode != "simple" {
			return struct{}{}, validation("只有简单估值账户可以直接更新总市值")
		}
		if err := insertInvestmentValuation(ctx, tx, bookID, InvestmentValuation{
			ID:                  uuid.NewString(),
			AccountID:           accID,
			ValuationDate:       in.ValuationDate,
			ValueMinor:          in.ValueMinor,
			IncludedTransferIDs: in.IncludedTransferIDs,
			Note:                strings.TrimSpace(in.Note),
		}); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	return s.InvestmentAccountDetail(ctx, userID, accID, book.Today)
}

func (s *Service) AddInvestmentTransfer(ctx context.Context, userID, rawAccID string, in InvestmentTransferInput) (InvestmentAccountDetail, error) {
	accID, err := canonicalID(rawAccID)
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	book := s.book()
	if in.Direction != "in" && in.Direction != "out" {
		return InvestmentAccountDetail{}, validation("转账方向须为 in 或 out")
	}
	if !validDay(in.Date) || in.Date > book.Today {
		return InvestmentAccountDetail{}, validation("转账日期无效或晚于今天")
	}
	if in.AmountMinor <= 0 || in.AmountMinor > maxMinor {
		return InvestmentAccountDetail{}, validation("转账金额须大于零")
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		acc, err := findInvestmentAccount(ctx, tx, bookID, accID)
		if err != nil {
			return struct{}{}, err
		}
		trID := uuid.NewString()
		note := strings.TrimSpace(in.Note)
		bType := "investment_transfer_in"
		txKind := "expense"
		if in.Direction == "out" {
			bType = "investment_transfer_out"
			txKind = "income"
			if note == "" {
				note = "从 " + acc.Name + " 转回银行卡"
			}
		} else if note == "" {
			note = "转入 " + acc.Name
		}
		txIDPtr, err := linkOrCreateBankTx(ctx, tx, bookID, book, bankTxLinkSpec{
			BusinessType:    bType,
			BusinessID:      trID,
			TransactionID:   in.TransactionID,
			ExpectedVersion: in.TransactionVersion,
			AccountID:       in.BankAccountID,
			Kind:            txKind,
			Date:            in.Date,
			AmountMinor:     in.AmountMinor,
			Currency:        acc.Currency,
			Note:            note,
		})
		if err != nil {
			return struct{}{}, err
		}
		var bankPtr *string
		if in.BankAccountID != "" {
			if cid, e := canonicalID(in.BankAccountID); e == nil {
				bankPtr = &cid
			}
		}
		if err := insertInvestmentTransfer(ctx, tx, bookID, InvestmentTransfer{
			ID:                  trID,
			InvestmentAccountID: accID,
			Direction:           in.Direction,
			Date:                in.Date,
			AmountMinor:         in.AmountMinor,
			BankAccountID:       bankPtr,
			TransactionID:       txIDPtr,
			Note:                note,
		}); err != nil {
			return struct{}{}, err
		}
		if txIDPtr != nil {
			if err := validateAssetLinkPostWrite(ctx, tx, bookID, book, in.Date, acc.Currency); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	return s.InvestmentAccountDetail(ctx, userID, accID, book.Today)
}

func (s *Service) AddInvestmentHolding(ctx context.Context, userID, rawAccID string, in InvestmentHoldingInput) (InvestmentAccountDetail, error) {
	accID, err := canonicalID(rawAccID)
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	if !validInvestmentAssetClasses[in.AssetClass] {
		return InvestmentAccountDetail{}, validation("不支持的投资品种")
	}
	name := strings.TrimSpace(in.Name)
	if !validName(name) || validateNameLength(name) != nil {
		return InvestmentAccountDetail{}, validation("请填写有效的标的名称")
	}
	ccy, err := normalizeAssetCurrency(in.Currency)
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	unit := strings.TrimSpace(in.Unit)
	if unit == "" {
		unit = "份"
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		acc, err := findInvestmentAccount(ctx, tx, bookID, accID)
		if err != nil {
			return struct{}{}, err
		}
		if acc.Mode != "detailed" {
			return struct{}{}, validation("只有详细持仓账户可以添加标的")
		}
		holdingCcy := ccy
		if strings.TrimSpace(in.Currency) == "" {
			holdingCcy = acc.Currency
		}
		if holdingCcy != acc.Currency {
			return struct{}{}, validation("持仓标的计价币种须与所属投资账户币种一致，外币持仓请建对应币种投资账户")
		}
		if err := insertInvestmentHolding(ctx, tx, bookID, InvestmentHolding{
			ID:         uuid.NewString(),
			AccountID:  accID,
			AssetClass: in.AssetClass,
			Symbol:     strings.TrimSpace(in.Symbol),
			Name:       name,
			Market:     strings.TrimSpace(in.Market),
			ShareClass: strings.TrimSpace(in.ShareClass),
			Currency:   holdingCcy,
			Unit:       unit,
			Metadata:   in.Metadata,
		}); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	return s.InvestmentAccountDetail(ctx, userID, accID, s.book().Today)
}

func (s *Service) AddInvestmentTrade(ctx context.Context, userID, rawHoldingID string, in InvestmentTradeInput) (InvestmentAccountDetail, error) {
	holdingID, err := canonicalID(rawHoldingID)
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	book := s.book()
	if in.Kind != "buy" && in.Kind != "sell" && in.Kind != "dividend" && in.Kind != "split" {
		return InvestmentAccountDetail{}, validation("交易类型须为 buy、sell、dividend 或 split")
	}
	if !validDay(in.Date) || in.Date > book.Today {
		return InvestmentAccountDetail{}, validation("交易日期无效或晚于今天")
	}
	if in.AmountMinor < 0 || in.FeeMinor < 0 {
		return InvestmentAccountDetail{}, validation("金额与费用不能为负")
	}
	var accID string
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		holding, err := findInvestmentHolding(ctx, tx, bookID, holdingID)
		if err != nil {
			return struct{}{}, err
		}
		accID = holding.AccountID
		existingTrades, err := listInvestmentTrades(ctx, tx, bookID, holdingID)
		if err != nil {
			return struct{}{}, err
		}
		createdAt := time.Now().UTC()
		for _, et := range existingTrades {
			if !et.CreatedAt.Before(createdAt) {
				createdAt = et.CreatedAt.Add(time.Microsecond)
			}
		}
		newTrade := InvestmentTrade{
			ID:          uuid.NewString(),
			HoldingID:   holdingID,
			Kind:        in.Kind,
			Date:        in.Date,
			Quantity:    strings.TrimSpace(in.Quantity),
			Price:       strings.TrimSpace(in.Price),
			AmountMinor: in.AmountMinor,
			FeeMinor:    in.FeeMinor,
			Note:        strings.TrimSpace(in.Note),
			CreatedAt:   createdAt,
		}
		if newTrade.Quantity == "" {
			newTrade.Quantity = "0"
		}
		if newTrade.Price == "" {
			newTrade.Price = "0"
		}
		// Validate full timeline against oversell!
		all := append(existingTrades, newTrade)
		if _, err := ReplayHoldingTrades(all, "9999-12-31"); err != nil {
			return struct{}{}, err
		}
		if err := insertInvestmentTrade(ctx, tx, bookID, newTrade); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	return s.InvestmentAccountDetail(ctx, userID, accID, book.Today)
}

func (s *Service) SetInvestmentQuote(ctx context.Context, userID, rawHoldingID string, in InvestmentQuoteInput) (InvestmentAccountDetail, error) {
	holdingID, err := canonicalID(rawHoldingID)
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	book := s.book()
	if !validDay(in.QuoteDate) || in.QuoteDate > book.Today {
		return InvestmentAccountDetail{}, validation("报价日期无效或晚于今天")
	}
	price := strings.TrimSpace(in.Price)
	if price != "" {
		price, err = normalizeRate(price)
		if err != nil {
			return InvestmentAccountDetail{}, validation("请输入大于零的报价")
		}
	}
	var accID string
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		holding, err := findInvestmentHolding(ctx, tx, bookID, holdingID)
		if err != nil {
			return struct{}{}, err
		}
		accID = holding.AccountID
		if err := upsertManualInvestmentQuote(ctx, tx, bookID, uuid.NewString(), holdingID, in.QuoteDate, price); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	if err != nil {
		return InvestmentAccountDetail{}, err
	}
	return s.InvestmentAccountDetail(ctx, userID, accID, book.Today)
}

func (s *Service) RefreshInvestmentQuotes(ctx context.Context, userID string) (map[string]any, error) {
	// Unified refresh endpoint: currently no paid external market feed is configured,
	// so it returns a structured summary prompting manual update where needed.
	ov, err := s.Investments(ctx, userID, "")
	if err != nil {
		return nil, err
	}
	staleOrMissing := 0
	for _, a := range ov.Accounts {
		staleOrMissing += a.MissingQuoteCount + a.StaleQuoteCount
	}
	return map[string]any{
		"refreshedCount": 0,
		"pendingManual":  staleOrMissing,
		"message":        "当前未配置自动行情源，请在持仓列表中手动更新或修正报价",
	}, nil
}

// --- P2 Physical Assets Service ---

func (s *Service) PhysicalAssets(ctx context.Context, userID, rawDate string) (PhysicalAssetList, error) {
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return PhysicalAssetList{}, err
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (PhysicalAssetList, error) {
		res := PhysicalAssetList{
			Book:           book,
			AsOfDate:       asOf,
			ActiveAssets:   make([]PhysicalAsset, 0),
			DisposedAssets: make([]PhysicalAsset, 0),
		}
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		res.Book.Initialized = true
		var data bookAssetData
		var batch pgx.Batch
		fxRatesQuery(bookID).queue(&batch, &data.fxRates)
		loansQuery(bookID).queue(&batch, &data.loans)
		loanRepaymentsQuery(bookID, "").queue(&batch, &data.loanRepayments)
		data.queuePhysicalAssets(&batch, bookID)
		if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
			return res, err
		}
		data.indexAssets()
		loanByID := make(map[string]Loan, len(data.loans))
		for _, l := range data.loans {
			loanByID[l.ID] = l
		}
		fxMap := resolveFXForDate(data.fxRates, asOf)

		for _, pa := range data.physicalAssets {
			pVals := data.physicalValsByAsset[pa.ID]
			full, owned, valDate, valSource, active := ComputePhysicalValue(pa, pVals, asOf)
			pa.CurrentValueMinor = full
			pa.OwnedValueMinor = owned
			pa.ValuationDate = valDate
			pa.ValuationSource = valSource

			if pa.LinkedLoanID != nil && *pa.LinkedLoanID != "" {
				if loan, ok := loanByID[*pa.LinkedLoanID]; ok {
					pa.LinkedLoanName = loan.Name
					pa.LinkedLoanDebtMinor = ComputeLoanRemaining(loan, data.loanRepaymentsByLoan[loan.ID], asOf)
				}
			}
			pa.NetEquityMinor = pa.OwnedValueMinor - pa.LinkedLoanDebtMinor

			if pa.DisposalDate != nil && *pa.DisposalDate != "" && *pa.DisposalDate <= asOf {
				// Compute pre-disposal valuation (day before disposal)
				_, preOwned, _, _, _ := ComputePhysicalValue(PhysicalAsset{
					AcquiredDate:       pa.AcquiredDate,
					OwnershipRatioBps:  pa.OwnershipRatioBps,
					ValuationMode:      pa.ValuationMode,
					InitialValueMinor:  pa.InitialValueMinor,
					ResidualValueMinor: pa.ResidualValueMinor,
					DepreciationMonths: pa.DepreciationMonths,
				}, pVals, *pa.DisposalDate)
				pa.DisposalGainLossMinor = (pa.DisposalProceedsMinor - pa.DisposalFeeMinor) - preOwned
				res.DisposedAssets = append(res.DisposedAssets, pa)
				continue
			}
			if !active {
				continue
			}
			res.ActiveAssets = append(res.ActiveAssets, pa)
			if pa.Currency == cny {
				res.TotalOwnedCNYMinor += pa.OwnedValueMinor
			} else if fx := fxMap[pa.Currency]; !fx.Missing && !fx.Expired {
				if c, e := convertToCNYMinor(pa.Currency, pa.OwnedValueMinor, fx.EffectiveRate); e == nil {
					res.TotalOwnedCNYMinor += c
				}
			}
		}
		return res, nil
	})
}

func (s *Service) PhysicalAssetDetail(ctx context.Context, userID, rawID, rawDate string) (PhysicalAssetDetail, error) {
	id, err := canonicalID(rawID)
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	book := s.book()
	asOf, err := s.normalizeAsOfDate(rawDate, book)
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	list, err := s.PhysicalAssets(ctx, userID, asOf)
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	var found *PhysicalAsset
	for i := range list.ActiveAssets {
		if list.ActiveAssets[i].ID == id {
			found = &list.ActiveAssets[i]
			break
		}
	}
	if found == nil {
		for i := range list.DisposedAssets {
			if list.DisposedAssets[i].ID == id {
				found = &list.DisposedAssets[i]
				break
			}
		}
	}
	if found == nil {
		return PhysicalAssetDetail{}, ledgerError("查询实物资产", ErrNotFound)
	}
	vals, err := ledgerTx(ctx, s, true, func(tx pgx.Tx) ([]PhysicalValuation, error) {
		bookID, err := findBook(ctx, tx, userID)
		if err != nil {
			return nil, err
		}
		return listPhysicalValuations(ctx, tx, bookID, id)
	})
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	return PhysicalAssetDetail{Book: list.Book, AsOfDate: asOf, Asset: *found, Valuations: vals}, nil
}

func (s *Service) CreatePhysicalAsset(ctx context.Context, userID string, in PhysicalAssetInput) (PhysicalAsset, error) {
	book := s.book()
	name := strings.TrimSpace(in.Name)
	if !validName(name) || validateNameLength(name) != nil {
		return PhysicalAsset{}, validation("请填写有效的实物资产名称")
	}
	if !validPhysicalCategories[in.Category] {
		return PhysicalAsset{}, validation("实物分类无效")
	}
	ccy, err := normalizeAssetCurrency(in.Currency)
	if err != nil {
		return PhysicalAsset{}, err
	}
	acqMode := in.AcquisitionMode
	if acqMode == "" {
		acqMode = "opening"
	}
	if acqMode != "opening" && acqMode != "purchase" {
		return PhysicalAsset{}, validation("取得方式须为 opening 或 purchase")
	}
	if !validDay(in.AcquiredDate) || in.AcquiredDate > book.Today {
		return PhysicalAsset{}, validation("取得日期无效或晚于今天")
	}
	if in.ValuationMode != "manual" && in.ValuationMode != "depreciation" {
		return PhysicalAsset{}, validation("估值方式须为 manual 或 depreciation")
	}
	if in.InitialValueMinor < 0 || in.InitialValueMinor > maxMinor || in.ResidualValueMinor < 0 {
		return PhysicalAsset{}, validation("估值金额无效")
	}
	ratio := in.OwnershipRatioBps
	if ratio <= 0 {
		ratio = 10000
	}
	if ratio > 10000 {
		return PhysicalAsset{}, validation("持有比例不能超过 100%")
	}
	var loanPtr *string
	if in.LinkedLoanID != nil && *in.LinkedLoanID != "" {
		cid, err := canonicalID(*in.LinkedLoanID)
		if err != nil {
			return PhysicalAsset{}, err
		}
		loanPtr = &cid
	}
	assetID := uuid.NewString()
	pa := PhysicalAsset{
		ID:                 assetID,
		Name:               name,
		Category:           in.Category,
		Currency:           ccy,
		AcquisitionMode:    acqMode,
		AcquiredDate:       in.AcquiredDate,
		OwnershipRatioBps:  ratio,
		ValuationMode:      in.ValuationMode,
		InitialValueMinor:  in.InitialValueMinor,
		ResidualValueMinor: in.ResidualValueMinor,
		DepreciationMonths: in.DepreciationMonths,
		LinkedLoanID:       loanPtr,
		Note:               strings.TrimSpace(in.Note),
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (PhysicalAsset, error) {
		var accPtr, txPtr *string
		if acqMode == "purchase" && (in.PurchaseTxID != "" || in.PurchaseAccountID != "") {
			payAmount := roundMinor(float64(in.InitialValueMinor) * float64(ratio) / 10000.0)
			if in.DownPaymentMinor != nil {
				if *in.DownPaymentMinor < 0 || *in.DownPaymentMinor > maxMinor {
					return PhysicalAsset{}, validation("实际自付金额无效")
				}
				payAmount = *in.DownPaymentMinor
			}
			if payAmount > 0 {
				if in.PurchaseAccountID != "" {
					if cid, e := canonicalID(in.PurchaseAccountID); e == nil {
						accPtr = &cid
					}
				}
				note := pa.Note
				if note == "" {
					note = "购入 " + pa.Name
				}
				txPtr, err = linkOrCreateBankTx(ctx, tx, bookID, book, bankTxLinkSpec{
					BusinessType:    "physical_purchase",
					BusinessID:      assetID,
					TransactionID:   in.PurchaseTxID,
					ExpectedVersion: in.PurchaseTxVersion,
					AccountID:       in.PurchaseAccountID,
					Kind:            "expense",
					Date:            in.AcquiredDate,
					AmountMinor:     payAmount,
					Currency:        ccy,
					Note:            note,
				})
				if err != nil {
					return PhysicalAsset{}, err
				}
			}
		}
		if err := insertPhysicalAsset(ctx, tx, bookID, pa, accPtr, txPtr); err != nil {
			return PhysicalAsset{}, err
		}
		if txPtr != nil {
			if err := validateAssetLinkPostWrite(ctx, tx, bookID, book, in.AcquiredDate, ccy); err != nil {
				return PhysicalAsset{}, err
			}
		}
		return pa, nil
	})
}

func (s *Service) AddPhysicalValuation(ctx context.Context, userID, rawAssetID string, in PhysicalValuationInput) (PhysicalAssetDetail, error) {
	assetID, err := canonicalID(rawAssetID)
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	book := s.book()
	if !validDay(in.ValuationDate) || in.ValuationDate > book.Today {
		return PhysicalAssetDetail{}, validation("估值日期无效或晚于今天")
	}
	if in.ValueMinor < 0 || in.ValueMinor > maxMinor {
		return PhysicalAssetDetail{}, validation("估值金额无效")
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		if _, err := findPhysicalAsset(ctx, tx, bookID, assetID); err != nil {
			return struct{}{}, err
		}
		if err := insertPhysicalValuation(ctx, tx, bookID, PhysicalValuation{
			ID:                 uuid.NewString(),
			AssetID:            assetID,
			ValuationDate:      in.ValuationDate,
			ValueMinor:         in.ValueMinor,
			ResidualValueMinor: in.ResidualValueMinor,
			RemainingMonths:    in.RemainingMonths,
			Source:             "manual",
			Note:               strings.TrimSpace(in.Note),
		}); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	return s.PhysicalAssetDetail(ctx, userID, assetID, book.Today)
}

func (s *Service) DisposePhysicalAsset(ctx context.Context, userID, rawAssetID string, in PhysicalDisposalInput) (PhysicalAssetDetail, error) {
	assetID, err := canonicalID(rawAssetID)
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	book := s.book()
	if in.Kind != "sold" && in.Kind != "scrapped" && in.Kind != "gifted" && in.Kind != "lost" {
		return PhysicalAssetDetail{}, validation("处置方式须为 sold、scrapped、gifted 或 lost")
	}
	if !validDay(in.Date) || in.Date > book.Today {
		return PhysicalAssetDetail{}, validation("处置日期无效或晚于今天")
	}
	if in.ProceedsMinor < 0 || in.FeeMinor < 0 {
		return PhysicalAssetDetail{}, validation("收款与费用不能为负")
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		pa, err := findPhysicalAsset(ctx, tx, bookID, assetID)
		if err != nil {
			return struct{}{}, err
		}
		if pa.DisposalKind != "" {
			return struct{}{}, conflict("ledger_already_disposed", "该实物资产已处置，请先撤销处置")
		}
		var accPtr, txPtr *string
		netProceeds := in.ProceedsMinor - in.FeeMinor
		if netProceeds > 0 && (in.TransactionID != "" || in.AccountID != "") {
			if in.AccountID != "" {
				if cid, e := canonicalID(in.AccountID); e == nil {
					accPtr = &cid
				}
			}
			note := strings.TrimSpace(in.Note)
			if note == "" {
				note = "处置 " + pa.Name
			}
			txPtr, err = linkOrCreateBankTx(ctx, tx, bookID, book, bankTxLinkSpec{
				BusinessType:    "physical_disposal",
				BusinessID:      assetID,
				TransactionID:   in.TransactionID,
				ExpectedVersion: in.TransactionVersion,
				AccountID:       in.AccountID,
				Kind:            "income",
				Date:            in.Date,
				AmountMinor:     netProceeds,
				Currency:        pa.Currency,
				Note:            note,
			})
			if err != nil {
				return struct{}{}, err
			}
		}
		d := in.Date
		if err := updatePhysicalDisposal(ctx, tx, bookID, assetID, in.Kind, &d, in.ProceedsMinor, in.FeeMinor, accPtr, txPtr); err != nil {
			return struct{}{}, err
		}
		if txPtr != nil {
			if err := validateAssetLinkPostWrite(ctx, tx, bookID, book, in.Date, pa.Currency); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	return s.PhysicalAssetDetail(ctx, userID, assetID, book.Today)
}

func (s *Service) UndoPhysicalDisposal(ctx context.Context, userID, rawAssetID string) (PhysicalAssetDetail, error) {
	assetID, err := canonicalID(rawAssetID)
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	_, err = writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (struct{}, error) {
		if _, err := findPhysicalAsset(ctx, tx, bookID, assetID); err != nil {
			return struct{}{}, err
		}
		if err := deleteTxBusinessLinkByBusiness(ctx, tx, bookID, "physical_disposal", assetID); err != nil {
			return struct{}{}, err
		}
		if err := updatePhysicalDisposal(ctx, tx, bookID, assetID, "", nil, 0, 0, nil, nil); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	if err != nil {
		return PhysicalAssetDetail{}, err
	}
	return s.PhysicalAssetDetail(ctx, userID, assetID, s.book().Today)
}
