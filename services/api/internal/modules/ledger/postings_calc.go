package ledger

// AccountPosting 表示一笔账本流水对单个账户原币余额产生的动账事实。
type AccountPosting struct {
	AccountID  string
	DeltaMinor int64
}

// accountPostings 返回单笔账本流水对所涉账户原币余额的动账事实。
// 外币转账时转出账户按 debitAmountMinor（非零）扣减，转入账户按 amountMinor 增加。
func accountPostings(t Transaction) []AccountPosting {
	switch t.Kind {
	case "transfer":
		debit := t.DebitAmountMinor
		if debit == 0 {
			debit = t.AmountMinor
		}
		var out []AccountPosting
		if t.FromAccountID != "" {
			out = append(out, AccountPosting{AccountID: t.FromAccountID, DeltaMinor: -debit})
		}
		if t.ToAccountID != "" {
			out = append(out, AccountPosting{AccountID: t.ToAccountID, DeltaMinor: t.AmountMinor})
		}
		return out
	case "expense":
		if t.AccountID == "" {
			return nil
		}
		return []AccountPosting{{AccountID: t.AccountID, DeltaMinor: -t.AmountMinor}}
	case "income", "refund":
		if t.AccountID == "" {
			return nil
		}
		return []AccountPosting{{AccountID: t.AccountID, DeltaMinor: t.AmountMinor}}
	default:
		return nil
	}
}

// accountPostingDelta 返回单笔账本流水对指定账户原币余额的净增减。
func accountPostingDelta(t Transaction, accountID string) int64 {
	if accountID == "" {
		return 0
	}
	var delta int64
	for _, p := range accountPostings(t) {
		if p.AccountID == accountID {
			delta += p.DeltaMinor
		}
	}
	return delta
}
