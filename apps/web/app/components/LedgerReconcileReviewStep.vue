<script setup lang="ts">
import type { LedgerAccount, LedgerCategory, LedgerCategoryKind, LedgerKind } from '~/utils/ledger'
import {
  formatSignedLedgerMoney,
  ledgerAccountLabel,
  ledgerKindLabels,
  ledgerTransactionAccounts,
  ledgerTransactionLabel,
  ledgerTransactionMoney,
} from '~/utils/ledger'
import type { CrossAccountTransferPair } from '~/utils/ledger-reconcile'
import { statementSignedDelta } from '~/utils/ledger-reconcile'
import type {
  AccountReviewState,
  DiscrepancyAction,
  ExtraAction,
  MissingEdit,
} from '~/utils/ledger-reconcile-workflow'
import {
  transferPairForIn as findTransferPairForIn,
  transferPairForOut as findTransferPairForOut,
} from '~/utils/ledger-reconcile-workflow'

export type ReconcileDiffTab = 'issues' | 'matched' | 'all'

const props = defineProps<{
  accounts: LedgerAccount[]
  activeAccounts: LedgerAccount[]
  categories: LedgerCategory[]
  reviewStates: AccountReviewState[]
  activeAccountId: string
  diffTab: ReconcileDiffTab
  crossTransferPairs: readonly CrossAccountTransferPair[]
  submitting: boolean
  submittingProgress: string
}>()

const emit = defineEmits<{
  'selectAccount': [accountId: string]
  'update:diffTab': [tab: ReconcileDiffTab]
  'updateMissingEdit': [billKey: string, patch: Partial<MissingEdit>]
  'setDiscrepancyAction': [id: string, action: DiscrepancyAction]
  'setExtraAction': [id: string, action: ExtraAction]
  'setUnlinkKey': [billKey: string, unlinked: boolean]
  'prev': []
  'confirmActive': []
  'confirmAll': []
  'viewDone': []
}>()

const expandedKey = ref('')

watch(() => props.activeAccountId, () => {
  expandedKey.value = ''
})

const accountById = computed(() => new Map(props.accounts.map(a => [a.id, a])))
const activeReview = computed(() => props.reviewStates.find(r => r.accountId === props.activeAccountId))
const unsettledCount = computed(() => props.reviewStates.filter(r => !r.settled).length)
const categoriesOf = (kind: LedgerCategoryKind) => props.categories.filter(c => c.kind === kind && !c.archived)

function accountName(id: string | undefined): string {
  return (id && accountById.value.get(id)?.name) || '账户'
}

function hasAccountIssues(state: AccountReviewState): boolean {
  return state.diff.discrepancies.length > 0 || state.diff.missingInSystem.length > 0 || state.diff.extraInSystem.length > 0
}

function accountIssueCount(state: AccountReviewState): number {
  return state.diff.discrepancies.length + state.diff.missingInSystem.length + state.diff.extraInSystem.length
}

function transferPairForOut(accountId: string, billKey: string): CrossAccountTransferPair | undefined {
  return findTransferPairForOut(props.crossTransferPairs, accountId, billKey)
}

function transferPairForIn(accountId: string, billKey: string): CrossAccountTransferPair | undefined {
  return findTransferPairForIn(props.crossTransferPairs, accountId, billKey)
}

function accountBalanceImpacts(state: AccountReviewState) {
  if (state.preview?.balances?.length) return state.preview.balances
  const account = accountById.value.get(state.accountId)
  if (!account) return []
  return [{
    accountId: account.id,
    currency: account.currency,
    beforeMinor: state.preview?.beforeBalanceMinor ?? account.balanceMinor,
    afterMinor: state.preview?.afterBalanceMinor ?? account.balanceMinor,
  }]
}

function accountClosingInfo(state: AccountReviewState) {
  if (!state.preview || state.preview.statementBalanceMinor === undefined) return undefined
  return {
    accountId: state.accountId,
    date: state.config.endDate,
    amountMinor: state.preview.statementBalanceMinor,
    projectedMinor: state.preview.projectedClosingMinor,
  }
}

function previewRowByKey(state: AccountReviewState, key: string) {
  return state.preview?.rows.find(r => r.key === key)
}

function previewDeleteById(state: AccountReviewState, id: string) {
  return state.preview?.deletes.find(d => d.transactionId === id)
}

function issueLabel(code: string | undefined): string {
  switch (code) {
    case 'before_opening': return '早于账户期初日，请先在账户页校准'
    case 'refund_original': return '请选择对应的原支出'
    case 'refund_limit': return '所选退款合计超过原支出金额'
    case 'currency': return '账单与账户币种不匹配'
    case 'same_target': return '同批已存在指向同一笔流水的操作'
    case 'missing_target': return '目标流水已变化，请刷新快照'
    case 'kind_changed': return '交易类型不一致，请选择「删旧建新」'
    case 'has_refunds': return '该支出已有关联退款，不能单独删除（请保留或同时删除退款）'
    case 'business_link': return '请先解除该流水的资产关联'
    case 'wrong_account': return '流水未涉及当前对账账户'
    case 'invalid_fields': return '请核对日期、账户、分类或汇率'
    case 'ledger_rules': return '不符合现有记账规则'
    default: return ''
  }
}

function onMissingSelected(billKey: string, event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  emit('updateMissingEdit', billKey, { selected: event.target.checked })
}

function onMissingAccepted(billKey: string, event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  emit('updateMissingEdit', billKey, { accepted: event.target.checked })
}

function onMissingKind(billKey: string, event: Event): void {
  if (!(event.target instanceof HTMLSelectElement)) return
  emit('updateMissingEdit', billKey, { kind: event.target.value as LedgerKind })
}

function onMissingCategory(billKey: string, event: Event): void {
  if (!(event.target instanceof HTMLSelectElement)) return
  emit('updateMissingEdit', billKey, { categoryId: event.target.value })
}

function onMissingCounter(billKey: string, event: Event): void {
  if (!(event.target instanceof HTMLSelectElement)) return
  emit('updateMissingEdit', billKey, { counterAccountId: event.target.value })
}

function onMissingOriginal(billKey: string, event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  emit('updateMissingEdit', billKey, { originalExpenseId: event.target.value })
}

function onUnlinkChecked(billKey: string, event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  emit('setUnlinkKey', billKey, !event.target.checked)
}
</script>

<template>
  <section v-if="activeReview" class="ledger-stack" :aria-busy="submitting">
    <!-- 顶部多账户切换条 -->
    <div class="acct-switcher" role="tablist" aria-label="对账账户切换">
      <button
        v-for="item in reviewStates"
        :key="item.accountId"
        type="button"
        role="tab"
        class="acct-pill"
        :aria-selected="item.accountId === activeAccountId"
        @click="emit('selectAccount', item.accountId)"
      >
        <div class="ledger-section-head">
          <strong>{{ accountName(item.accountId) }}</strong>
          <span
            class="reconcile-tag"
            :data-tone="item.settled ? 'success' : hasAccountIssues(item) ? 'warn' : 'success'"
          >
            {{ item.settled ? '已确认 ✓' : hasAccountIssues(item) ? `有出入 ${accountIssueCount(item)}` : '无出入 ✓' }}
          </span>
        </div>
        <div class="ledger-section-head">
          <small class="ledger-muted">{{ item.scope === 'full' ? '全量' : '部分' }} · {{ item.config.startDate }} ~ {{ item.config.endDate }}</small>
          <small v-if="item.preview" class="ledger-amount">
            {{ formatSignedLedgerMoney(item.preview.afterBalanceMinor - item.preview.beforeBalanceMinor, accountById.get(item.accountId)?.currency, '余额不变') }}
          </small>
        </div>
      </button>
    </div>

    <!-- 当前账户状态横幅 -->
    <div v-if="activeReview.settled" class="reconcile-banner" data-tone="success">
      「{{ accountName(activeReview.accountId) }}」已完成对账确认。
    </div>
    <div v-else-if="!hasAccountIssues(activeReview)" class="reconcile-banner" data-tone="success">
      <strong>账单与系统流水完全一致，无出入。</strong>
      经你确认后将完成本次对账并标记已对账，<strong>账户余额保持不变</strong>。
    </div>
    <div v-else class="reconcile-banner" data-tone="warn">
      <strong>发现 {{ accountIssueCount(activeReview) }} 笔有出入的账单</strong>
      （漏记 {{ activeReview.diff.missingInSystem.length }} · 疑似错记 {{ activeReview.diff.discrepancies.length }} · 系统多记 {{ activeReview.diff.extraInSystem.length }}）。
      请核对处理方式，确认后将同步入账并更新余额。
    </div>

    <p v-if="activeReview.previewError" class="ledger-error" role="alert">{{ activeReview.previewError }}</p>
    <p v-if="submittingProgress" class="ledger-muted" role="status">{{ submittingProgress }}</p>

    <div class="reconcile-review">
      <!-- 左侧差异核对明细 -->
      <div class="reconcile-card">
        <div class="ledger-section-head">
          <h2>{{ accountName(activeReview.accountId) }} · 核对明细</h2>
          <span class="ledger-muted">{{ activeReview.config.startDate }} ~ {{ activeReview.config.endDate }}</span>
        </div>

        <div class="reconcile-tabs" role="group" aria-label="明细筛选">
          <button class="ledger-button" type="button" :aria-pressed="diffTab === 'issues'" @click="emit('update:diffTab', 'issues')">
            有出入 {{ accountIssueCount(activeReview) }}
          </button>
          <button class="ledger-button" type="button" :aria-pressed="diffTab === 'matched'" @click="emit('update:diffTab', 'matched')">
            已一致 {{ activeReview.diff.matched.length + activeReview.diff.matchedUnlinked.length }}
          </button>
          <button class="ledger-button" type="button" :aria-pressed="diffTab === 'all'" @click="emit('update:diffTab', 'all')">
            全部
          </button>
        </div>

        <!-- 有出入：漏记 / 错记 / 多记 -->
        <template v-if="diffTab === 'issues' || diffTab === 'all'">
          <!-- 漏记 -->
          <article v-for="bill in activeReview.diff.missingInSystem" :key="'miss-' + bill.key" class="diff-row">
            <div class="diff-row-main">
              <input
                type="checkbox"
                :checked="Boolean(activeReview.missingEdits[bill.key]?.selected)"
                :disabled="Boolean(activeReview.settled) || submitting || Boolean(transferPairForIn(activeReview.accountId, bill.key))"
                @change="onMissingSelected(bill.key, $event)"
              >
              <div>
                <strong>{{ bill.note || '账单流水' }}</strong>
                <p class="ledger-muted">
                  {{ bill.date }} · {{ bill.sourceFileName || '导出账单' }} · 漏记（账单有、系统无）
                </p>
                <p v-if="transferPairForOut(activeReview.accountId, bill.key)" class="reconcile-hint">
                  跨账户联动转账：将向「{{ accountName(transferPairForOut(activeReview.accountId, bill.key)?.toAccountId) }}」创建 1 笔转账，对端自动关联防重。
                </p>
                <p v-else-if="transferPairForIn(activeReview.accountId, bill.key)" class="reconcile-hint">
                  跨账户联动转账：将由「{{ accountName(transferPairForIn(activeReview.accountId, bill.key)?.fromAccountId) }}」侧创建，本侧随后自动关联。
                </p>
                <p v-if="bill.issue && !activeReview.missingEdits[bill.key]?.accepted" class="ledger-error">{{ bill.issue }}</p>
                <p v-if="previewRowByKey(activeReview, bill.key)?.issue" class="ledger-error">
                  {{ issueLabel(previewRowByKey(activeReview, bill.key)?.issue) }}
                </p>
              </div>
              <div class="diff-row-end">
                <strong class="ledger-amount" :class="statementSignedDelta(bill) < 0 ? 'ledger-expense' : 'ledger-income'">
                  {{ formatSignedLedgerMoney(statementSignedDelta(bill), bill.currency, '余额不变') }}
                </strong>
                <div class="ledger-actions">
                  <span
                    class="reconcile-tag"
                    :data-tone="transferPairForIn(activeReview.accountId, bill.key) ? 'accent' : activeReview.missingEdits[bill.key]?.selected ? 'success' : 'neutral'"
                  >
                    {{ transferPairForIn(activeReview.accountId, bill.key) ? '对端联动' : activeReview.missingEdits[bill.key]?.selected ? '将导入' : '跳过' }}
                  </span>
                  <button
                    v-if="!activeReview.settled && !transferPairForIn(activeReview.accountId, bill.key)"
                    class="text-link-button"
                    type="button"
                    @click="expandedKey = expandedKey === bill.key ? '' : bill.key"
                  >{{ expandedKey === bill.key ? '收起' : '调整' }}</button>
                </div>
              </div>
            </div>

            <div v-if="expandedKey === bill.key && activeReview.missingEdits[bill.key]" class="diff-detail ledger-stack">
              <label v-if="bill.reviewable" class="reconcile-check">
                <input
                  :checked="Boolean(activeReview.missingEdits[bill.key]?.accepted)"
                  type="checkbox"
                  @change="onMissingAccepted(bill.key, $event)"
                >
                <span>已核对这笔流水的金额与方向</span>
              </label>
              <div class="ledger-controls">
                <label class="ledger-field">
                  类型
                  <select :value="activeReview.missingEdits[bill.key]?.kind || ''" @change="onMissingKind(bill.key, $event)">
                    <option v-for="(label, k) in ledgerKindLabels" :key="k" :value="k">{{ label }}</option>
                  </select>
                </label>
                <label v-if="(activeReview.missingEdits[bill.key]?.kind || bill.kind) === 'expense' || (activeReview.missingEdits[bill.key]?.kind || bill.kind) === 'income'" class="ledger-field">
                  分类
                  <select :value="activeReview.missingEdits[bill.key]?.categoryId || ''" @change="onMissingCategory(bill.key, $event)">
                    <option value="">使用默认分类</option>
                    <option
                      v-for="cat in categoriesOf((activeReview.missingEdits[bill.key]?.kind || bill.kind) === 'income' ? 'income' : 'expense')"
                      :key="cat.id"
                      :value="cat.id"
                    >{{ cat.name }}</option>
                  </select>
                </label>
                <label v-if="(activeReview.missingEdits[bill.key]?.kind || bill.kind) === 'transfer'" class="ledger-field">
                  对方账户
                  <select :value="activeReview.missingEdits[bill.key]?.counterAccountId || ''" @change="onMissingCounter(bill.key, $event)">
                    <option value="">请选择对方账户</option>
                    <option v-for="acc in activeAccounts.filter(a => a.id !== activeAccountId)" :key="acc.id" :value="acc.id">
                      {{ ledgerAccountLabel(acc) }}
                    </option>
                  </select>
                </label>
                <label v-if="(activeReview.missingEdits[bill.key]?.kind || bill.kind) === 'refund'" class="ledger-field">
                  原支出 ID（可选）
                  <input
                    :value="activeReview.missingEdits[bill.key]?.originalExpenseId || ''"
                    type="text"
                    placeholder="留空按原单号自动关联"
                    @input="onMissingOriginal(bill.key, $event)"
                  >
                </label>
              </div>
            </div>
          </article>

          <!-- 疑似错记 -->
          <article v-for="disc in activeReview.diff.discrepancies" :key="disc.id" class="diff-row">
            <div class="diff-row-main">
              <span class="diff-icon" data-tone="warn">!</span>
              <div class="ledger-stack">
                <div>
                  <strong>{{ disc.bill.note || ledgerTransactionLabel(disc.system, categories, accounts) }}</strong>
                  <p class="ledger-muted">
                    {{ disc.reason === 'reference_changed' ? '同单号资金信息有变化' : '疑似手工错记（金额或日期有出入）' }}
                  </p>
                </div>
                <div class="compare-grid">
                  <div class="compare-box">
                    <small class="ledger-muted">系统已有流水</small>
                    <div>{{ disc.system.date }} · {{ ledgerTransactionLabel(disc.system, categories, accounts) }}</div>
                    <strong class="ledger-amount">{{ ledgerTransactionMoney(disc.system) }}</strong>
                    <small v-if="disc.system.note" class="ledger-muted">备注：{{ disc.system.note }}</small>
                  </div>
                  <div class="compare-box" data-highlight="true">
                    <small class="ledger-muted">导出账单记录</small>
                    <div>{{ disc.bill.date }} · {{ disc.bill.sourceFileName || '账单' }}</div>
                    <strong class="ledger-amount">{{ formatSignedLedgerMoney(statementSignedDelta(disc.bill), disc.bill.currency, '余额不变') }}</strong>
                    <small v-if="disc.bill.note" class="ledger-muted">{{ disc.bill.note }}</small>
                  </div>
                </div>
                <p v-if="previewRowByKey(activeReview, disc.bill.key)?.issue" class="ledger-error">
                  {{ issueLabel(previewRowByKey(activeReview, disc.bill.key)?.issue) }}
                </p>
                <p v-if="(disc.bill.kind === 'refund' || disc.bill.kind === 'transfer') && disc.bill.kind !== disc.system.kind" class="ledger-muted">
                  请保留现有流水，并在流水页核实退款原单或转账对端后处理。
                </p>
                <div v-if="!activeReview.settled" class="ledger-actions">
                  <button
                    v-if="!disc.bill.kind || disc.bill.kind === disc.system.kind"
                    class="ledger-button"
                    type="button"
                    :aria-pressed="activeReview.discrepancyActions[disc.id] === 'update'"
                    @click="emit('setDiscrepancyAction', disc.id, 'update')"
                  >以账单修正系统</button>
                  <button
                    v-if="disc.bill.kind !== 'refund' && disc.bill.kind !== 'transfer'"
                    class="ledger-button"
                    type="button"
                    :aria-pressed="activeReview.discrepancyActions[disc.id] === 'replace'"
                    @click="emit('setDiscrepancyAction', disc.id, 'replace')"
                  >删旧建新</button>
                  <button
                    v-if="disc.bill.kind !== 'refund' && disc.bill.kind !== 'transfer'"
                    class="ledger-button"
                    type="button"
                    :aria-pressed="activeReview.discrepancyActions[disc.id] === 'split'"
                    @click="emit('setDiscrepancyAction', disc.id, 'split')"
                  >拆开另记</button>
                  <button
                    class="ledger-button"
                    type="button"
                    :aria-pressed="activeReview.discrepancyActions[disc.id] === 'keep'"
                    @click="emit('setDiscrepancyAction', disc.id, 'keep')"
                  >保留系统</button>
                </div>
              </div>
              <div class="diff-row-end">
                <span class="reconcile-tag" data-tone="warn">
                  {{ activeReview.discrepancyActions[disc.id] === 'update' ? '将修正' : activeReview.discrepancyActions[disc.id] === 'replace' ? '删旧建新' : activeReview.discrepancyActions[disc.id] === 'split' ? '拆开另记' : '保留系统' }}
                </span>
              </div>
            </div>
          </article>

          <!-- 系统多记 -->
          <article v-for="sys in activeReview.diff.extraInSystem" :key="'extra-' + sys.id" class="diff-row">
            <div class="diff-row-main">
              <span class="diff-icon" data-tone="danger">−</span>
              <div>
                <strong>{{ ledgerTransactionLabel(sys, categories, accounts) }}<template v-if="sys.note"> · {{ sys.note }}</template></strong>
                <p class="ledger-muted">
                  {{ sys.date }} · {{ ledgerTransactionAccounts(sys, accounts) }} · 系统多记（导出账单中无对应记录）
                </p>
                <p v-if="sys.hasRefunds" class="ledger-error">该支出有关联退款，不能单独删除。</p>
                <p v-if="previewDeleteById(activeReview, sys.id)?.issue" class="ledger-error">
                  {{ issueLabel(previewDeleteById(activeReview, sys.id)?.issue) }}
                </p>
                <div v-if="!activeReview.settled" class="ledger-actions">
                  <button
                    class="ledger-button ledger-button-danger"
                    type="button"
                    :disabled="sys.hasRefunds"
                    :aria-pressed="activeReview.extraActions[sys.id] === 'delete'"
                    @click="emit('setExtraAction', sys.id, 'delete')"
                  >删除该多记流水</button>
                  <button
                    class="ledger-button"
                    type="button"
                    :aria-pressed="activeReview.extraActions[sys.id] === 'keep'"
                    @click="emit('setExtraAction', sys.id, 'keep')"
                  >保留（暂不对账）</button>
                </div>
              </div>
              <div class="diff-row-end">
                <strong class="ledger-amount">{{ ledgerTransactionMoney(sys) }}</strong>
                <span class="reconcile-tag" :data-tone="activeReview.extraActions[sys.id] === 'delete' ? 'danger' : 'neutral'">
                  {{ activeReview.extraActions[sys.id] === 'delete' ? '将删除' : '保留' }}
                </span>
              </div>
            </div>
          </article>

          <p v-if="diffTab === 'issues' && !hasAccountIssues(activeReview)" class="ledger-muted">
            当前账户没有出入项。
          </p>
        </template>

        <!-- 已一致：待关联手工流水 + 已核平流水 -->
        <template v-if="diffTab === 'matched' || diffTab === 'all'">
          <article v-for="pair in activeReview.diff.matchedUnlinked" :key="'link-' + pair.bill.key" class="diff-row">
            <div class="diff-row-main">
              <input
                type="checkbox"
                :checked="!activeReview.unlinkKeys[pair.bill.key]"
                :disabled="Boolean(activeReview.settled) || submitting"
                @change="onUnlinkChecked(pair.bill.key, $event)"
              >
              <div>
                <strong>{{ pair.system.note || ledgerTransactionLabel(pair.system, categories, accounts) }}</strong>
                <p class="ledger-muted">
                  {{ pair.system.date }} · 一致待关联（确认后仅补充账单来源并标记已对账，不改余额）
                  <template v-if="pair.boundary"> · 跨边界匹配</template>
                </p>
              </div>
              <div class="diff-row-end">
                <strong class="ledger-amount">{{ ledgerTransactionMoney(pair.system) }}</strong>
                <span class="reconcile-tag" data-tone="success">一致关联</span>
              </div>
            </div>
          </article>

          <article v-for="pair in activeReview.diff.matched" :key="'match-' + pair.bill.key" class="diff-row">
            <div class="diff-row-main">
              <span class="diff-icon" data-tone="success">✓</span>
              <div>
                <strong>{{ pair.system.note || ledgerTransactionLabel(pair.system, categories, accounts) }}</strong>
                <p class="ledger-muted">
                  {{ pair.system.date }} · 已核平
                  <template v-if="pair.boundary"> · 跨边界匹配</template>
                </p>
              </div>
              <div class="diff-row-end">
                <strong class="ledger-amount">{{ ledgerTransactionMoney(pair.system) }}</strong>
                <span class="reconcile-tag" data-tone="neutral">已核平</span>
              </div>
            </div>
          </article>

          <p v-if="activeReview.diff.otherChannel.length" class="ledger-muted other-channel-note">
            另有 {{ activeReview.diff.otherChannel.length }} 笔其他渠道系统流水已自动保留（渠道核对模式不计为多记）。
          </p>
        </template>
      </div>

      <!-- 右侧共享余额影响面板 -->
      <LedgerBalanceImpactPanel
        :accounts="accounts"
        :impacts="accountBalanceImpacts(activeReview)"
        :reconciliation="accountClosingInfo(activeReview)"
        :previewing="activeReview.previewing"
        footer-note="无出入或仅关联流水时，账户余额保持不变。"
      >
        <template v-if="reviewStates.length > 1" #extra>
          <div class="all-accounts-summary">
            <h3>全部已选账户变动总览</h3>
            <dl class="impact-dl">
              <template v-for="item in reviewStates" :key="item.accountId">
                <dt>{{ accountName(item.accountId) }}</dt>
                <dd>
                  <template v-if="item.settled">已确认 ✓</template>
                  <template v-else-if="item.preview">
                    {{ formatSignedLedgerMoney(item.preview.afterBalanceMinor - item.preview.beforeBalanceMinor, accountById.get(item.accountId)?.currency, '余额不变') }}
                  </template>
                  <template v-else>{{ hasAccountIssues(item) ? '待核对' : '余额不变' }}</template>
                </dd>
              </template>
            </dl>
          </div>
        </template>
      </LedgerBalanceImpactPanel>
    </div>

    <!-- 底部确认操作栏 -->
    <div class="reconcile-footer">
      <button class="ledger-button" type="button" :disabled="submitting" @click="emit('prev')">上一步</button>
      <div class="ledger-actions">
        <button
          v-if="!activeReview.settled"
          class="ledger-button"
          type="button"
          :disabled="submitting || activeReview.previewing || Boolean(activeReview.preview && !activeReview.preview.ready)"
          @click="emit('confirmActive')"
        >
          {{
            activeReview.retryCommit
              ? '重试当前账户提交'
              : activeReview.preview && activeReview.preview.afterBalanceMinor !== activeReview.preview.beforeBalanceMinor
                ? `确认「${accountName(activeReview.accountId)}」（更新余额）`
                : `确认「${accountName(activeReview.accountId)}」（不更新余额）`
          }}
        </button>
        <button
          v-if="unsettledCount > 0"
          class="ledger-button ledger-button-primary"
          type="button"
          :disabled="submitting"
          @click="emit('confirmAll')"
        >
          {{ submitting ? '正在提交…' : unsettledCount === 1 ? '确认完成对账' : `一键确认全部账户（${unsettledCount}）` }}
        </button>
        <button v-else class="ledger-button ledger-button-primary" type="button" @click="emit('viewDone')">查看对账汇总</button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.reconcile-footer,
.reconcile-tabs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 0.5rem;
}
.reconcile-footer { justify-content: space-between; }
.reconcile-tabs [aria-pressed="true"],
.diff-row [aria-pressed="true"] {
  background: var(--accent-soft);
  border-color: var(--accent);
  color: var(--accent-deep);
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
.acct-switcher {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr));
  gap: 0.65rem;
}
.acct-pill {
  display: grid;
  gap: 0.35rem;
  padding: 0.7rem 0.85rem;
  border: 1px solid var(--line-strong);
  border-radius: 10px;
  background: var(--paper-raised);
  text-align: left;
  cursor: pointer;
}
.acct-pill[aria-selected="true"] {
  border-color: var(--accent-deep);
  background: var(--accent-soft);
}
.reconcile-banner {
  margin: 0;
  padding: 0.75rem 1rem;
  border-radius: var(--ledger-radius);
  font-size: 0.92rem;
}
.reconcile-banner[data-tone="success"] {
  background: #e7f3ed;
  border: 1px solid #b9dec9;
  color: var(--success);
}
.reconcile-banner[data-tone="warn"] {
  background: #faf1e1;
  border: 1px solid #e6d1a8;
  color: var(--warning);
}
.reconcile-review {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: 0.9rem;
  align-items: start;
}
.reconcile-tabs {
  margin: 0.75rem 0;
}
.diff-row {
  padding: 0.75rem 0;
  border-top: 1px solid var(--line);
}
.diff-row-main {
  display: grid;
  grid-template-columns: 1.3rem minmax(0, 1fr) auto;
  gap: 0.55rem;
  align-items: start;
}
.diff-row-main input[type="checkbox"] {
  margin-top: 0.25rem;
  accent-color: var(--accent-deep);
}
.diff-icon {
  font-weight: 700;
  text-align: center;
}
.diff-icon[data-tone="warn"] { color: var(--warning); }
.diff-icon[data-tone="danger"] { color: var(--danger); }
.diff-icon[data-tone="success"] { color: var(--success); }
.diff-row-end {
  text-align: end;
  display: grid;
  justify-items: end;
  gap: 0.25rem;
}
.diff-detail {
  margin: 0.6rem 0 0 1.85rem;
  padding: 0.7rem 0.85rem;
  border-radius: 8px;
  background: var(--paper);
}
.compare-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.6rem;
}
.compare-box {
  display: grid;
  gap: 0.15rem;
  padding: 0.6rem 0.7rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
  font-size: 0.88rem;
}
.compare-box[data-highlight="true"] {
  border-color: var(--accent);
  background: var(--paper-raised);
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
.reconcile-tag[data-tone="danger"] { background: #faeeec; color: var(--danger); }
.reconcile-hint {
  color: var(--accent-deep);
  font-size: 0.84rem;
}
.text-link-button {
  padding: 0.2rem 0.15rem;
  border: 0;
  background: transparent;
  color: var(--accent-deep);
  text-decoration: underline;
  cursor: pointer;
}
.reconcile-check {
  display: flex;
  align-items: flex-start;
  gap: 0.45rem;
}
.reconcile-check input {
  margin-top: 0.25rem;
  accent-color: var(--accent-deep);
}
.other-channel-note {
  padding-top: 0.7rem;
  border-top: 1px solid var(--line);
}
.all-accounts-summary {
  padding-top: 0.65rem;
  border-top: 1px solid var(--line);
}
.all-accounts-summary h3 {
  font-size: 0.92rem;
  margin-bottom: 0.35rem;
}
.impact-dl {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 0.2rem 0.5rem;
  font-size: 0.86rem;
}
.impact-dl dd {
  margin: 0;
  text-align: end;
  font-variant-numeric: tabular-nums;
}

@media (max-width: 760px) {
  .reconcile-review,
  .compare-grid {
    grid-template-columns: 1fr;
  }
  .diff-detail {
    margin-left: 0;
  }
}
</style>
