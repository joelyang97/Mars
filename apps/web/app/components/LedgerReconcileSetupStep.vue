<script setup lang="ts">
import type { LedgerAccount, LedgerAccountKind } from '~/utils/ledger'
import { formatLedgerAccountBalance, ledgerAccountLabel } from '~/utils/ledger'
import type { ImportSource, Statement } from '~/utils/ledger-statement'
import { importSources } from '~/utils/ledger-statement'

export interface ReconcileFileQueueItem {
  id: string
  file: File
  fileName: string
  source: ImportSource | 'auto'
  resolvedSource?: ImportSource
  password: string
  status: 'parsing' | 'ready' | 'needs_input' | 'error'
  error?: string
  statement?: Statement
}

const props = defineProps<{
  activeAccounts: LedgerAccount[]
  selectedAccountIds: readonly string[]
  preferredSource: ImportSource | 'auto'
  fileQueue: ReconcileFileQueueItem[]
  parsedFileCount: number
  submitting: boolean
  hasOptionsError: boolean
}>()

const emit = defineEmits<{
  'update:preferredSource': [value: ImportSource | 'auto']
  'toggleAccount': [id: string]
  'toggleAllAccounts': []
  'selectFiles': [files: File[]]
  'changeFileSource': [id: string, source: ImportSource | 'auto']
  'updateFilePassword': [id: string, password: string]
  'retryParseFile': [id: string]
  'removeFile': [id: string]
  'next': []
}>()

const groupLabels: Record<LedgerAccountKind, string> = {
  bank: '银行卡',
  wallet: '支付余额',
  credit: '信用欠款',
  cash: '现金',
}

const selectedSet = computed(() => new Set(props.selectedAccountIds))

const accountGroups = computed(() => (Object.entries(groupLabels) as [LedgerAccountKind, string][])
  .map(([kind, label]) => ({ kind, label, accounts: props.activeAccounts.filter(a => a.kind === kind) }))
  .filter(g => g.accounts.length > 0))

function onFileSourceChange(id: string, event: Event): void {
  if (!(event.target instanceof HTMLSelectElement)) return
  emit('changeFileSource', id, event.target.value as ImportSource | 'auto')
}

function onFilePasswordInput(id: string, event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  emit('updateFilePassword', id, event.target.value)
}
</script>

<template>
  <section class="ledger-stack">
    <div class="reconcile-card ledger-stack">
      <div class="ledger-section-head">
        <div>
          <h2>选择要对账的账户（可多选）</h2>
          <p class="ledger-muted">支持同时勾选多个账户联合对账，各账户独立追踪对账截止日与余额。</p>
        </div>
        <div class="ledger-actions">
          <span class="reconcile-tag" data-tone="accent">已选 {{ selectedSet.size }} 个账户</span>
          <button v-if="activeAccounts.length > 1" class="ledger-button" type="button" @click="emit('toggleAllAccounts')">
            {{ selectedSet.size === activeAccounts.length ? '仅留 1 个' : '全选' }}
          </button>
        </div>
      </div>

      <p v-if="!activeAccounts.length" class="ledger-empty">
        还没有未归档账户。<NuxtLink to="/ledger/accounts">去账户与分类新建账户</NuxtLink>
      </p>

      <div v-for="group in accountGroups" :key="group.kind" class="ledger-stack">
        <h3 class="group-heading">{{ group.label }}</h3>
        <div class="account-check-grid">
          <label
            v-for="account in group.accounts"
            :key="account.id"
            class="account-check-card"
            :data-checked="selectedSet.has(account.id)"
          >
            <input
              type="checkbox"
              :checked="selectedSet.has(account.id)"
              @change="emit('toggleAccount', account.id)"
            >
            <div class="account-check-body">
              <div class="ledger-section-head">
                <strong>{{ ledgerAccountLabel(account) }}</strong>
                <span class="ledger-amount">{{ formatLedgerAccountBalance(account.balanceMinor, account) }}</span>
              </div>
              <small class="ledger-muted">
                {{ account.lastReconciledDate ? `上次全量对账至 ${account.lastReconciledDate}` : '尚未完成全量对账' }}
              </small>
            </div>
          </label>
        </div>
      </div>
    </div>

    <LedgerStatementPicker
      :source="preferredSource"
      heading="导入外部账单文件（支持多文件）"
      multiple
      :disabled="submitting"
      @update:source="emit('update:preferredSource', $event)"
      @select-files="emit('selectFiles', $event)"
    />

    <div v-if="fileQueue.length" class="reconcile-card ledger-stack">
      <div class="ledger-section-head">
        <h2>已添加账单文件（{{ fileQueue.length }}）</h2>
        <span class="ledger-muted">已成功解析 {{ parsedFileCount }} 份 · 同渠道多月重叠流水将自动去重</span>
      </div>
      <article v-for="item in fileQueue" :key="item.id" class="file-row">
        <div class="file-row-head">
          <div>
            <strong>{{ item.fileName }}</strong>
            <p v-if="item.status === 'ready' && item.statement" class="ledger-muted">
              共 {{ item.statement.rows.length }} 行
              <template v-if="item.statement.dateRange"> · {{ item.statement.dateRange.start }} ~ {{ item.statement.dateRange.end }}</template>
              <template v-if="item.statement.fundingSummary.length"> · {{ item.statement.fundingSummary.map(f => `${f.funding}(${f.count}笔)`).join('、') }}</template>
            </p>
            <p v-else-if="item.status === 'parsing'" class="ledger-muted">正在浏览器本地解析…</p>
            <p v-else class="ledger-error">{{ item.error }}</p>
          </div>
          <div class="ledger-actions">
            <span
              class="reconcile-tag"
              :data-tone="item.status === 'ready' ? 'success' : item.status === 'parsing' ? 'neutral' : 'warn'"
            >{{ item.status === 'ready' ? '已解析' : item.status === 'parsing' ? '解析中' : '待处理' }}</span>
            <select
              class="compact-select"
              aria-label="选择渠道"
              :value="item.resolvedSource || item.source"
              @change="onFileSourceChange(item.id, $event)"
            >
              <option value="auto">自动识别</option>
              <option v-for="(info, key) in importSources" :key="key" :value="key">{{ info.label }}</option>
            </select>
            <button class="ledger-button ledger-button-danger" type="button" @click="emit('removeFile', item.id)">移除</button>
          </div>
        </div>
        <div v-if="item.status === 'needs_input' && (item.source === 'bocom' || item.fileName.toLowerCase().endsWith('.pdf'))" class="ledger-actions">
          <input
            :value="item.password"
            class="compact-input"
            type="password"
            placeholder="输入交行 PDF 打开密码"
            autocomplete="off"
            @input="onFilePasswordInput(item.id, $event)"
          >
          <button class="ledger-button" type="button" @click="emit('retryParseFile', item.id)">解锁解析</button>
        </div>
      </article>
    </div>

    <div class="reconcile-footer">
      <p class="ledger-muted">文件仅在浏览器本地读取解析。</p>
      <button
        class="ledger-button ledger-button-primary"
        type="button"
        :disabled="!selectedSet.size || !parsedFileCount || hasOptionsError"
        @click="emit('next')"
      >下一步：映射来源与范围</button>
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
.group-heading {
  font-size: 0.9rem;
  color: var(--ink-soft);
}
.account-check-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.65rem;
}
.account-check-card {
  display: flex;
  align-items: flex-start;
  gap: 0.55rem;
  padding: 0.7rem 0.8rem;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--paper);
  cursor: pointer;
}
.account-check-card[data-checked="true"] {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.account-check-card input {
  margin-top: 0.25rem;
  accent-color: var(--accent-deep);
}
.account-check-body {
  min-width: 0;
  flex: 1;
}
.file-row {
  padding-top: 0.7rem;
  border-top: 1px solid var(--line);
  display: grid;
  gap: 0.5rem;
}
.file-row-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 0.6rem;
}
.compact-select,
.compact-input {
  min-height: 36px;
  padding: 0.3rem 0.55rem;
  border: 1px solid var(--line-strong);
  border-radius: 8px;
  background: var(--paper-raised);
  color: var(--ink);
  font-size: 0.88rem;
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

@media (max-width: 760px) {
  .account-check-grid {
    grid-template-columns: 1fr;
  }
}
</style>
