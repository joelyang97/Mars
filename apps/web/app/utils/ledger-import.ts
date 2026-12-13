import type { LedgerCurrency, LedgerKind, LedgerTransaction, LedgerTransactionInput } from './ledger'

export type ImportInput = Omit<LedgerTransactionInput, 'kind'> & {
  kind: LedgerKind
  accountId?: string
  categoryId?: string
  fromAccountId?: string
  toAccountId?: string
  originalExpenseId?: string
  exchangeRate?: string
}

export interface LedgerImportRow {
  key: string
  digest: string
  currency: LedgerCurrency
  input: ImportInput
  originalKey?: string
  action?: 'create' | 'link' | 'update'
  targetId?: string
  expectedVersion?: number
  selected: boolean
}

export interface LedgerImportClosing {
  accountId: string
  date: string
  amountMinor: number
}

export interface LedgerImportBatch {
  rows: LedgerImportRow[]
  closing?: LedgerImportClosing
}

export interface LedgerImportRowPreview {
  key: string
  status: 'new' | 'match' | 'link' | 'update' | 'duplicate' | 'blocked'
  issue?: string
  ready: boolean
  existing?: LedgerTransaction
  candidates?: LedgerTransaction[]
  originals?: LedgerTransaction[]
}

export interface LedgerImportPreview {
  rows: LedgerImportRowPreview[]
  balances: { accountId: string; currency: LedgerCurrency; beforeMinor: number; afterMinor: number }[]
  reconciliation?: LedgerImportClosing & { projectedMinor: number }
  token: string
}

export interface LedgerImportResult {
  created: number
  updated: number
  linked: number
}
