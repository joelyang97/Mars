package ledger

import (
	"slices"
	"testing"
)

func TestAccountPostings(t *testing.T) {
	tests := []struct {
		name     string
		tx       Transaction
		want     []AccountPosting
		probeAcc string
		wantAcc  int64
	}{
		{
			name: "expense debits account",
			tx: Transaction{
				TransactionInput: TransactionInput{
					Kind:        "expense",
					AccountID:   "cny-bank",
					AmountMinor: 30000,
				},
			},
			want:     []AccountPosting{{AccountID: "cny-bank", DeltaMinor: -30000}},
			probeAcc: "cny-bank",
			wantAcc:  -30000,
		},
		{
			name: "income credits account",
			tx: Transaction{
				TransactionInput: TransactionInput{
					Kind:        "income",
					AccountID:   "cny-bank",
					AmountMinor: 1200000,
				},
			},
			want:     []AccountPosting{{AccountID: "cny-bank", DeltaMinor: 1200000}},
			probeAcc: "cny-bank",
			wantAcc:  1200000,
		},
		{
			name: "refund credits account",
			tx: Transaction{
				TransactionInput: TransactionInput{
					Kind:        "refund",
					AccountID:   "cny-bank",
					AmountMinor: 5000,
				},
			},
			want:     []AccountPosting{{AccountID: "cny-bank", DeltaMinor: 5000}},
			probeAcc: "cny-bank",
			wantAcc:  5000,
		},
		{
			name: "same-currency transfer debits source and credits target by amountMinor",
			tx: Transaction{
				TransactionInput: TransactionInput{
					Kind:          "transfer",
					FromAccountID: "cny-bank",
					ToAccountID:   "cny-wallet",
					AmountMinor:   50000,
				},
			},
			want: []AccountPosting{
				{AccountID: "cny-bank", DeltaMinor: -50000},
				{AccountID: "cny-wallet", DeltaMinor: 50000},
			},
			probeAcc: "cny-wallet",
			wantAcc:  50000,
		},
		{
			name: "foreign-currency transfer debits source by debitAmountMinor and credits target by amountMinor",
			tx: Transaction{
				TransactionInput: TransactionInput{
					Kind:          "transfer",
					FromAccountID: "cny-bank",
					ToAccountID:   "usd-card",
					AmountMinor:   10000,
				},
				DebitAmountMinor: 72000,
			},
			want: []AccountPosting{
				{AccountID: "cny-bank", DeltaMinor: -72000},
				{AccountID: "usd-card", DeltaMinor: 10000},
			},
			probeAcc: "cny-bank",
			wantAcc:  -72000,
		},
		{
			name: "unrelated account gets zero delta",
			tx: Transaction{
				TransactionInput: TransactionInput{
					Kind:          "transfer",
					FromAccountID: "cny-bank",
					ToAccountID:   "usd-card",
					AmountMinor:   10000,
				},
				DebitAmountMinor: 72000,
			},
			want: []AccountPosting{
				{AccountID: "cny-bank", DeltaMinor: -72000},
				{AccountID: "usd-card", DeltaMinor: 10000},
			},
			probeAcc: "cny-wallet",
			wantAcc:  0,
		},
		{
			name:     "empty transaction produces no postings",
			tx:       Transaction{},
			want:     nil,
			probeAcc: "cny-bank",
			wantAcc:  0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := accountPostings(tc.tx)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("accountPostings() = %+v, want %+v", got, tc.want)
			}
			if gotAcc := accountPostingDelta(tc.tx, tc.probeAcc); gotAcc != tc.wantAcc {
				t.Fatalf("accountPostingDelta(%q) = %d, want %d", tc.probeAcc, gotAcc, tc.wantAcc)
			}
		})
	}
}
