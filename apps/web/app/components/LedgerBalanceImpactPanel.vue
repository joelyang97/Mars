<script setup lang="ts">
import type { LedgerAccount, LedgerCurrency } from '~/utils/ledger'
import { ledgerMoney } from '~/utils/ledger'

export interface BalanceImpactItem {
  accountId: string
  currency: LedgerCurrency
  beforeMinor: number
  afterMinor: number
}

export interface ClosingCheckInfo {
  accountId: string
  date: string
  amountMinor: number
  projectedMinor: number
}

const props = withDefaults(defineProps<{
  accounts: LedgerAccount[]
  impacts: BalanceImpactItem[]
  reconciliation?: ClosingCheckInfo
  previewing?: boolean
  title?: string
  emptyMessage?: string
  footerNote?: string
}>(), {
  previewing: false,
  title: '账户余额影响',
  emptyMessage: '选择可处理的流水后查看余额变化。',
  footerNote: '关联已有流水或无出入确认时，账户余额不变。',
})

const accountById = computed(() => new Map(props.accounts.map(account => [account.id, account])))

function accountName(id: string): string {
  return accountById.value.get(id)?.name || '账户'
}

function formatBalance(amount: number, account: LedgerAccount | undefined): string {
  if (account?.kind === 'credit') {
    return (amount < 0 ? '待还 ' : '可抵扣 ') + ledgerMoney(Math.abs(amount), account.currency)
  }
  return ledgerMoney(amount, account?.currency)
}

function formatSigned(amount: number, currency: LedgerCurrency): string {
  if (amount === 0) return '余额不变'
  return (amount > 0 ? '+' : '') + ledgerMoney(amount, currency)
}

function formatDiff(amount: number, currency: LedgerCurrency): string {
  if (amount === 0) return ledgerMoney(0, currency) + '（已平账）'
  return (amount > 0 ? '+' : '') + ledgerMoney(amount, currency)
}
</script>

<template>
  <aside class="impact-card ledger-stack" :aria-label="title" aria-live="polite">
    <h2>{{ title }}</h2>
    <p v-if="previewing" class="ledger-muted">正在重新预览…</p>
    <p v-else-if="!impacts.length" class="ledger-muted">{{ emptyMessage }}</p>
    <div v-for="impact in impacts" :key="impact.accountId" class="impact-section">
      <div class="ledger-section-head">
        <strong>{{ accountName(impact.accountId) }}</strong>
        <span class="ledger-amount" :class="{ 'ledger-income': impact.afterMinor > impact.beforeMinor, 'ledger-expense': impact.afterMinor < impact.beforeMinor }">
          {{ formatSigned(impact.afterMinor - impact.beforeMinor, impact.currency) }}
        </span>
      </div>
      <dl class="impact-dl">
        <dt>当前余额</dt><dd>{{ formatBalance(impact.beforeMinor, accountById.get(impact.accountId)) }}</dd>
        <dt>预计余额</dt><dd>{{ formatBalance(impact.afterMinor, accountById.get(impact.accountId)) }}</dd>
      </dl>
    </div>
    <div v-if="reconciliation" class="impact-section">
      <h3>{{ reconciliation.date }} 余额核对</h3>
      <dl class="impact-dl">
        <dt>账单期末余额</dt><dd>{{ formatBalance(reconciliation.amountMinor, accountById.get(reconciliation.accountId)) }}</dd>
        <dt>预计差额</dt>
        <dd :class="reconciliation.projectedMinor === reconciliation.amountMinor ? 'ledger-income' : 'ledger-expense'">
          {{ formatDiff(reconciliation.projectedMinor - reconciliation.amountMinor, accountById.get(reconciliation.accountId)?.currency || 'CNY') }}
        </dd>
      </dl>
    </div>
    <slot name="extra" />
    <p v-if="footerNote" class="ledger-muted">{{ footerNote }}</p>
  </aside>
</template>

<style scoped>
.impact-card {
  min-width: 0;
  padding: clamp(0.8rem, 2.6vw, 1.1rem);
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}
.impact-card :is(h2, h3, p, dl) {
  margin: 0;
  overflow-wrap: anywhere;
}
.impact-card h2 {
  font-family: var(--font-display);
  font-size: 1.18rem;
}
.impact-card h3 {
  font-size: 1rem;
  margin-bottom: 0.35rem;
}
.impact-section {
  padding-top: 0.65rem;
  border-top: 1px solid var(--line);
}
.impact-dl {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 0.15rem 0.5rem;
  margin-top: 0.25rem;
}
.impact-dl dd {
  margin: 0;
  text-align: end;
  font-variant-numeric: tabular-nums;
}
</style>
