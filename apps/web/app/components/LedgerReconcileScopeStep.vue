<script setup lang="ts">
import type { LedgerAccount, LedgerCategory, LedgerCategoryKind } from '~/utils/ledger'
import { formatLedgerAccountBalance } from '~/utils/ledger'
import type { AccountSourceStream } from '~/utils/ledger-statement'
import { statementCoverage } from '~/utils/ledger-statement'
import type { AccountScopeConfig } from '~/utils/ledger-reconcile-workflow'

const props = defineProps<{
  accounts: LedgerAccount[]
  categories: LedgerCategory[]
  scopeConfigs: AccountScopeConfig[]
  scopeOpeningRiskIds: readonly string[]
  allAvailableStreams: AccountSourceStream[]
  spendCategory: string
  incomeCategory: string
  today: string
  loadingSnapshots: boolean
}>()

const emit = defineEmits<{
  'confirmOpening': [accountId: string]
  'toggleStream': [accountId: string, streamId: string]
  'addManualStream': [accountId: string, streamId: string]
  'updateScopeField': [accountId: string, field: 'startDate' | 'endDate' | 'closingInput', value: string]
  'update:spendCategory': [value: string]
  'update:incomeCategory': [value: string]
  'prev': []
  'start': []
}>()

const accountById = computed(() => new Map(props.accounts.map(a => [a.id, a])))
const categoriesOf = (kind: LedgerCategoryKind) => props.categories.filter(c => c.kind === kind && !c.archived)
const participatingCount = computed(() => props.scopeConfigs.filter(cfg => cfg.streams.some(s => s.selected)).length)

function accountName(id: string): string {
  return accountById.value.get(id)?.name || '账户'
}

function configScope(config: AccountScopeConfig): 'full' | 'partial' {
  const account = accountById.value.get(config.accountId)
  if (!account) return 'partial'
  return statementCoverage(config.sources, account.preset)
}

function availableStreamsFor(config: AccountScopeConfig): AccountSourceStream[] {
  const currency = accountById.value.get(config.accountId)?.currency
  return props.allAvailableStreams.filter(
    item => item.currency === currency && !config.streams.some(existing => existing.id === item.id),
  )
}

function onManualStreamChange(accountId: string, event: Event): void {
  if (!(event.target instanceof HTMLSelectElement) || !event.target.value) return
  const streamId = event.target.value
  event.target.value = ''
  emit('addManualStream', accountId, streamId)
}

function onScopeInput(accountId: string, field: 'startDate' | 'endDate' | 'closingInput', event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  emit('updateScopeField', accountId, field, event.target.value)
}

function onCategoryChange(target: 'spendCategory' | 'incomeCategory', event: Event): void {
  if (!(event.target instanceof HTMLSelectElement)) return
  if (target === 'spendCategory') emit('update:spendCategory', event.target.value)
  else emit('update:incomeCategory', event.target.value)
}
</script>

<template>
  <section class="ledger-stack">
    <div v-if="scopeOpeningRiskIds.length" class="reconcile-card ledger-stack">
      <h2>核对期初余额</h2>
      <label v-for="accountId in scopeOpeningRiskIds" :key="accountId" class="reconcile-check">
        <input type="checkbox" @change="emit('confirmOpening', accountId)">
        <span>
          已核对 {{ accountName(accountId) }} 的期初余额（期初日 {{ accountById.get(accountId)?.openingDate }}）未重复包含本次对账起始日流水。
        </span>
      </label>
    </div>

    <div v-for="cfg in scopeConfigs" :key="cfg.accountId" class="reconcile-card ledger-stack">
      <div class="ledger-section-head">
        <div class="ledger-actions">
          <h2>{{ accountName(cfg.accountId) }}</h2>
          <span class="reconcile-tag" :data-tone="configScope(cfg) === 'full' ? 'accent' : 'warn'">
            {{ configScope(cfg) === 'full' ? '全量对账' : '渠道核对（部分）' }}
          </span>
          <span v-if="cfg.duplicateRemovedCount > 0" class="reconcile-tag" data-tone="success">
            多文件已合并去重 {{ cfg.duplicateRemovedCount }} 笔
          </span>
        </div>
        <span class="ledger-amount">
          当前 {{ formatLedgerAccountBalance(accountById.get(cfg.accountId)?.balanceMinor || 0, accountById.get(cfg.accountId)) }}
        </span>
      </div>

      <p v-if="configScope(cfg) === 'partial' && cfg.streams.some(s => s.selected)" class="reconcile-banner" data-tone="warn">
        未导入该账户的官方全量明细，本次采用「渠道核对（部分）」模式：仅核对账单内流水，不会将其他渠道的系统流水误判为系统多记，也不会更新账户的全量对账截止日。
      </p>

      <div class="ledger-stack">
        <div v-if="cfg.streams.length" class="stream-chips">
          <label v-for="stream in cfg.streams" :key="stream.id" class="stream-chip" :data-selected="stream.selected">
            <input type="checkbox" :checked="stream.selected" @change="emit('toggleStream', cfg.accountId, stream.id)">
            <span>
              {{ stream.fileName }} · {{ stream.funding }}（{{ stream.count }} 笔）
              <small v-if="stream.autoExcludedReason && !stream.selected" class="ledger-muted"> · {{ stream.autoExcludedReason }}</small>
            </span>
          </label>
        </div>
        <p v-else class="ledger-muted">未自动匹配到该账户的账单来源，可在下方手动关联或暂不参与本次对账。</p>

        <label class="ledger-field compact-field">
          手动添加账单来源到此账户
          <select @change="onManualStreamChange(cfg.accountId, $event)">
            <option value="">选择文件与资金来源…</option>
            <option
              v-for="s in availableStreamsFor(cfg)"
              :key="s.id"
              :value="s.id"
            >{{ s.fileName }} · {{ s.funding }}（{{ s.count }} 笔 · {{ s.minDate }}~{{ s.maxDate }}）</option>
          </select>
        </label>
      </div>

      <div v-if="cfg.streams.some(s => s.selected)" class="scope-grid">
        <label class="ledger-field">
          对账起始日
          <input
            :value="cfg.startDate"
            type="date"
            :min="accountById.get(cfg.accountId)?.openingDate"
            :max="cfg.endDate"
            @input="onScopeInput(cfg.accountId, 'startDate', $event)"
          >
        </label>
        <label class="ledger-field">
          对账截止日
          <input
            :value="cfg.endDate"
            type="date"
            :min="cfg.startDate"
            :max="today"
            @input="onScopeInput(cfg.accountId, 'endDate', $event)"
          >
        </label>
        <label class="ledger-field">
          {{ accountById.get(cfg.accountId)?.kind === 'credit' ? '截止日账单待还（可选）' : '截止日账单期末余额（可选）' }}
          <input
            :value="cfg.closingInput"
            type="text"
            inputmode="decimal"
            placeholder="留空仅核对明细"
            @input="onScopeInput(cfg.accountId, 'closingInput', $event)"
          >
        </label>
      </div>
    </div>

    <div class="reconcile-card ledger-stack">
      <h3>漏记流水默认分类（应用于全部账户）</h3>
      <div class="ledger-controls">
        <label class="ledger-field">
          默认支出分类
          <select :value="spendCategory" @change="onCategoryChange('spendCategory', $event)">
            <option v-for="c in categoriesOf('expense')" :key="c.id" :value="c.id">{{ c.name }}</option>
          </select>
        </label>
        <label class="ledger-field">
          默认收入分类
          <select :value="incomeCategory" @change="onCategoryChange('incomeCategory', $event)">
            <option v-for="c in categoriesOf('income')" :key="c.id" :value="c.id">{{ c.name }}</option>
          </select>
        </label>
      </div>
    </div>

    <div class="reconcile-footer">
      <button class="ledger-button" type="button" :disabled="loadingSnapshots" @click="emit('prev')">上一步</button>
      <button
        class="ledger-button ledger-button-primary"
        type="button"
        :disabled="loadingSnapshots || !participatingCount"
        @click="emit('start')"
      >{{ loadingSnapshots ? '正在拉取快照并比对…' : `开始双向比对（${participatingCount} 个账户）` }}</button>
    </div>
  </section>
</template>

<style scoped>
.reconcile-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 0.5rem;
}
.reconcile-card {
  min-width: 0;
  padding: clamp(0.8rem, 2.6vw, 1.15rem);
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}
.reconcile-card :is(h2, h3, p, dl) {
  margin: 0;
  overflow-wrap: anywhere;
}
.reconcile-card h2 {
  font-family: var(--font-display);
  font-size: 1.16rem;
}
.compact-field {
  max-width: 28rem;
}
.stream-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
}
.stream-chip {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.45rem 0.7rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
  font-size: 0.88rem;
  cursor: pointer;
}
.stream-chip[data-selected="true"] {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.stream-chip input {
  accent-color: var(--accent-deep);
}
.scope-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0.75rem;
}
.reconcile-banner {
  margin: 0;
  padding: 0.75rem 1rem;
  border-radius: var(--ledger-radius);
  font-size: 0.92rem;
}
.reconcile-banner[data-tone="warn"] {
  background: #faf1e1;
  border: 1px solid #e6d1a8;
  color: var(--warning);
}
.reconcile-tag {
  display: inline-flex;
  align-items: center;
  padding: 0.13rem 0.42rem;
  border-radius: 5px;
  font-size: 0.78rem;
  font-weight: 600;
  background: var(--paper-deep);
  color: var(--ink-soft);
  white-space: nowrap;
}
.reconcile-tag[data-tone="accent"] { background: var(--accent-soft); color: var(--accent-deep); }
.reconcile-tag[data-tone="success"] { background: #e7f3ed; color: var(--success); }
.reconcile-tag[data-tone="warn"] { background: #faf1e1; color: var(--warning); }
.reconcile-check {
  display: flex;
  align-items: flex-start;
  gap: 0.45rem;
}
.reconcile-check input {
  margin-top: 0.25rem;
  accent-color: var(--accent-deep);
}

@media (max-width: 760px) {
  .scope-grid {
    grid-template-columns: 1fr;
  }
}
</style>
