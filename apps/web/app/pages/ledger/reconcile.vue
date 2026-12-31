<script setup lang="ts">
import type { ReconcileFileQueueItem } from '~/components/LedgerReconcileSetupStep.vue'
import type { ReconcileDiffTab } from '~/components/LedgerReconcileReviewStep.vue'
import {
  formatLedgerAccountBalance,
  formatSignedLedgerMoney,
  ledgerError,
  ledgerMinorInput,
  parseLedgerMinor,
} from '~/utils/ledger'
import type {
  AccountSourceStream,
  ImportSource,
  ParsedStatementFile,
} from '~/utils/ledger-statement'
import {
  autoAssignAccountSources,
  defaultStatementCategory,
  mergeAccountStatements,
  readLedgerStatement,
  readLedgerStatementAuto,
  statementCoverage,
} from '~/utils/ledger-statement'
import type { CrossAccountTransferPair } from '~/utils/ledger-reconcile'
import { reconciliationFitsRequest } from '~/utils/ledger-reconcile'
import type {
  AccountReviewState,
  AccountScopeConfig,
  BuildBatchContext,
  DiscrepancyAction,
  ExtraAction,
  MissingEdit,
  ReconcileCommitContext,
} from '~/utils/ledger-reconcile-workflow'
import {
  buildBatchForState as buildWorkflowBatchForState,
  commitSingleAccountAndRefresh as commitWorkflowSingleAccountAndRefresh,
  detectActiveCrossTransferPairs,
  initAccountReviewState,
  pendingTransferSources as findPendingTransferSources,
} from '~/utils/ledger-reconcile-workflow'

definePageMeta({ middleware: 'auth' })
useHead({ title: '账户对账 · Mars' })

const route = useRoute()
const api = useLedger()

const { data: options, error: optionsError, refresh: refreshOptions } = await useAsyncData('ledger:reconcile-options', async (_app, { signal }) => {
  const [accounts, categories] = await Promise.all([api.accounts(signal), api.categories(signal)])
  return { accounts: accounts.accounts, categories: categories.categories, today: accounts.book.today }
})

type Step = 'setup' | 'scope' | 'review' | 'done'

const steps: { id: Step; label: string }[] = [
  { id: 'setup', label: '1. 多选账户与账单' },
  { id: 'scope', label: '2. 映射与范围' },
  { id: 'review', label: '3. 核对差异并确认' },
]

const step = ref<Step>('setup')
const preferredSource = ref<ImportSource | 'auto'>('auto')
const selectedAccountIds = reactive(new Set<string>())
const fileQueue = ref<ReconcileFileQueueItem[]>([])
const scopeConfigs = ref<AccountScopeConfig[]>([])
const spendCategory = ref('')
const incomeCategory = ref('')
const checkedOpening = reactive(new Set<string>())
const loadingSnapshots = ref(false)
const pageError = ref('')

const reviewStates = ref<AccountReviewState[]>([])
const activeAccountId = ref('')
const diffTab = ref<ReconcileDiffTab>('issues')
const submitting = ref(false)
const submittingProgress = ref('')
const sessionBatchId = ref('')

let previewGeneration = 0

const accounts = computed(() => options.value?.accounts || [])
const activeAccounts = computed(() => accounts.value.filter(a => !a.archived))
const accountById = computed(() => new Map(accounts.value.map(a => [a.id, a])))
const categories = computed(() => options.value?.categories || [])
const selectedAccountIdList = computed(() => Array.from(selectedAccountIds))
const selectedAccounts = computed(() => activeAccounts.value.filter(a => selectedAccountIds.has(a.id)))

const parsedFiles = computed<ParsedStatementFile[]>(() => fileQueue.value.flatMap(item =>
  item.status === 'ready' && item.statement && item.resolvedSource
    ? [{ id: item.id, fileName: item.fileName, source: item.resolvedSource, statement: item.statement }]
    : [],
))

const allAvailableStreams = computed(() => {
  const streams: AccountSourceStream[] = []
  for (const file of parsedFiles.value) {
    for (const item of file.statement.fundingSummary) {
      streams.push({
        id: `${file.id}::${item.currency}:${item.funding}`,
        fileId: file.id,
        fileName: file.fileName,
        source: file.source,
        funding: item.funding,
        currency: item.currency,
        count: item.count,
        minDate: item.minDate,
        maxDate: item.maxDate,
        selected: true,
      })
    }
  }
  return streams
})

// 初始化预选账户（支持从账户页 ?accountId=... 跳转）和默认分类
watch(options, (value) => {
  if (!value) return
  if (!spendCategory.value) spendCategory.value = defaultStatementCategory(value.categories, 'expense', '其他支出')
  if (!incomeCategory.value) incomeCategory.value = defaultStatementCategory(value.categories, 'income', '其他收入')
  if (selectedAccountIds.size === 0) {
    const queryAccount = typeof route.query.accountId === 'string' ? route.query.accountId : ''
    if (queryAccount && value.accounts.some(a => a.id === queryAccount && !a.archived)) {
      selectedAccountIds.add(queryAccount)
    } else if (activeAccounts.value[0]) {
      selectedAccountIds.add(activeAccounts.value[0].id)
    }
  }
}, { immediate: true })

function accountName(id: string | undefined): string {
  return (id && accountById.value.get(id)?.name) || '账户'
}

function toggleAccount(id: string): void {
  if (selectedAccountIds.has(id)) selectedAccountIds.delete(id)
  else selectedAccountIds.add(id)
}

function toggleAllAccounts(): void {
  if (selectedAccountIds.size === activeAccounts.value.length) {
    selectedAccountIds.clear()
    if (activeAccounts.value[0]) selectedAccountIds.add(activeAccounts.value[0].id)
  } else {
    for (const account of activeAccounts.value) selectedAccountIds.add(account.id)
  }
}

async function parseQueueItem(item: ReconcileFileQueueItem): Promise<void> {
  item.status = 'parsing'
  item.error = undefined
  try {
    if (item.source === 'auto') {
      const result = await readLedgerStatementAuto(item.file, undefined, item.password)
      item.resolvedSource = result.source
      item.statement = result.statement
    } else {
      const statement = await readLedgerStatement(item.file, item.source, item.password)
      item.resolvedSource = item.source
      item.statement = statement
    }
    item.password = ''
    item.status = 'ready'
  } catch (cause) {
    const message = cause instanceof Error ? cause.message : '无法读取该账单文件。'
    item.error = message
    item.status = /密码|渠道/.test(message) ? 'needs_input' : 'error'
  }
}

async function handleSelectFiles(files: File[]): Promise<void> {
  pageError.value = ''
  for (const file of files) {
    const item: ReconcileFileQueueItem = reactive({
      id: crypto.randomUUID(),
      file,
      fileName: file.name,
      source: preferredSource.value,
      password: '',
      status: 'parsing',
    })
    fileQueue.value.push(item)
    await parseQueueItem(item)
  }
}

function removeFile(id: string): void {
  fileQueue.value = fileQueue.value.filter(item => item.id !== id)
}

async function changeFileSource(id: string, source: ImportSource | 'auto'): Promise<void> {
  const item = fileQueue.value.find(entry => entry.id === id)
  if (!item) return
  item.source = source
  await parseQueueItem(item)
}

function updateFilePassword(id: string, password: string): void {
  const item = fileQueue.value.find(entry => entry.id === id)
  if (item) item.password = password
}

async function retryParseFile(id: string): Promise<void> {
  const item = fileQueue.value.find(entry => entry.id === id)
  if (item) await parseQueueItem(item)
}

function recomputeConfig(config: AccountScopeConfig): void {
  const account = accountById.value.get(config.accountId)
  const merged = mergeAccountStatements(parsedFiles.value, config.streams)
  config.rows = merged.rows
  config.duplicateRemovedCount = merged.duplicateRemovedCount
  config.sources = merged.sources
  const today = options.value?.today || ''
  if (merged.dateRange) {
    const opening = account?.openingDate || ''
    const start = opening && merged.dateRange.start < opening ? opening : merged.dateRange.start
    const end = today && merged.dateRange.end > today ? today : merged.dateRange.end
    config.startDate = start <= end ? start : end
    config.endDate = end
  }
  if (merged.closing && account) {
    config.closingInput = account.kind === 'credit'
      ? ledgerMinorInput(Math.max(0, -merged.closing.amountMinor), account.currency)
      : ledgerMinorInput(merged.closing.amountMinor, account.currency)
  }
}

function enterScopeStep(): void {
  pageError.value = ''
  if (selectedAccounts.value.length === 0 || parsedFiles.value.length === 0) {
    pageError.value = '请至少选择一个账户并导入至少一份已解析的账单文件。'
    return
  }
  const assigned = autoAssignAccountSources(selectedAccounts.value, parsedFiles.value)
  const configs: AccountScopeConfig[] = []
  for (const account of selectedAccounts.value) {
    const streams = (assigned.get(account.id) || []).map(s => ({ ...s }))
    const cfg: AccountScopeConfig = {
      accountId: account.id,
      streams,
      startDate: account.openingDate,
      endDate: options.value?.today || account.openingDate,
      closingInput: '',
      duplicateRemovedCount: 0,
      rows: [],
      sources: [],
    }
    recomputeConfig(cfg)
    configs.push(cfg)
  }
  scopeConfigs.value = configs
  checkedOpening.clear()
  step.value = 'scope'
}

function addManualStream(accountId: string, streamId: string): void {
  const config = scopeConfigs.value.find(cfg => cfg.accountId === accountId)
  if (!config || config.streams.some(s => s.id === streamId)) return
  const found = allAvailableStreams.value.find(s => s.id === streamId)
  if (!found) return
  config.streams.push({ ...found, selected: true })
  recomputeConfig(config)
}

function toggleStream(accountId: string, streamId: string): void {
  const config = scopeConfigs.value.find(cfg => cfg.accountId === accountId)
  const stream = config?.streams.find(s => s.id === streamId)
  if (!config || !stream) return
  stream.selected = !stream.selected
  recomputeConfig(config)
}

function updateScopeField(accountId: string, field: 'startDate' | 'endDate' | 'closingInput', value: string): void {
  const config = scopeConfigs.value.find(cfg => cfg.accountId === accountId)
  if (config) config[field] = value
}

function configScope(config: AccountScopeConfig): 'full' | 'partial' {
  const account = accountById.value.get(config.accountId)
  if (!account) return 'partial'
  return statementCoverage(config.sources, account.preset)
}

const participatingConfigs = computed(() => scopeConfigs.value.filter(cfg => cfg.streams.some(s => s.selected)))

const scopeOpeningRiskIds = computed(() => participatingConfigs.value
  .filter(cfg => {
    const account = accountById.value.get(cfg.accountId)
    return Boolean(account && account.openingAmountMinor !== 0 && cfg.startDate === account.openingDate && !checkedOpening.has(cfg.accountId))
  })
  .map(cfg => cfg.accountId))

function parseClosingMinor(config: AccountScopeConfig): number | undefined {
  const raw = config.closingInput.trim()
  if (!raw) return undefined
  const account = accountById.value.get(config.accountId)
  if (!account) return undefined
  const minor = parseLedgerMinor(raw, account.currency)
  if (minor === null) return undefined
  return account.kind === 'credit' ? -Math.abs(minor) : minor
}

function hasAccountIssues(state: AccountReviewState): boolean {
  return state.diff.discrepancies.length > 0 || state.diff.missingInSystem.length > 0 || state.diff.extraInSystem.length > 0
}

async function startReconcile(): Promise<void> {
  if (loadingSnapshots.value) return
  pageError.value = ''
  const targets = participatingConfigs.value
  if (targets.length === 0) {
    pageError.value = '请至少为一个账户勾选对应的账单来源。'
    return
  }
  if (scopeOpeningRiskIds.value.length > 0) {
    pageError.value = '请先确认涉及账户期初日的核对勾选。'
    return
  }
  for (const cfg of targets) {
    const account = accountById.value.get(cfg.accountId)
    if (!cfg.startDate || !cfg.endDate || cfg.startDate > cfg.endDate) {
      pageError.value = `${account?.name || '账户'} 的对账日期区间无效。`
      return
    }
    if (account && cfg.startDate < account.openingDate) {
      pageError.value = `${account.name} 的对账起始日不能早于账户期初日（${account.openingDate}）。`
      return
    }
    if (cfg.closingInput.trim() && parseClosingMinor(cfg) === undefined) {
      pageError.value = `${account?.name || '账户'} 的期末余额格式无效。`
      return
    }
  }
  loadingSnapshots.value = true
  try {
    const snapshots = await Promise.all(targets.map(cfg =>
      api.reconciliationSnapshot({ accountId: cfg.accountId, startDate: cfg.startDate, endDate: cfg.endDate }),
    ))
    reviewStates.value = targets.map((cfg, idx) => initAccountReviewState(cfg, snapshots[idx]!, configScope(cfg)))
    sessionBatchId.value = crypto.randomUUID()
    activeAccountId.value = reviewStates.value[0]?.accountId || ''
    const first = reviewStates.value[0]
    diffTab.value = first && hasAccountIssues(first) ? 'issues' : 'matched'
    step.value = 'review'
  } catch (cause) {
    pageError.value = ledgerError(cause, '无法拉取账户对账快照，请重试。')
  } finally {
    loadingSnapshots.value = false
  }
}

const crossTransferPairs = computed<CrossAccountTransferPair[]>(() => detectActiveCrossTransferPairs(reviewStates.value))
const activeReview = computed(() => reviewStates.value.find(r => r.accountId === activeAccountId.value))

function buildBatchContext(): BuildBatchContext {
  return {
    reviewStates: reviewStates.value,
    crossTransferPairs: crossTransferPairs.value,
    spendCategoryId: spendCategory.value,
    incomeCategoryId: incomeCategory.value,
    sessionBatchId: sessionBatchId.value || undefined,
    parseClosingMinor,
  }
}

function buildBatchForState(state: AccountReviewState) {
  return buildWorkflowBatchForState(state, buildBatchContext())
}

async function refreshPreviewForState(state: AccountReviewState, signal?: AbortSignal): Promise<void> {
  if (state.settled) return
  const { batch } = buildBatchForState(state)
  if (batch.rows.length + batch.deletes.length > 75) {
    state.preview = undefined
    state.previewError = '当前非新增变更超过 75 笔，请先减少部分操作分次处理。'
    return
  }
  if (!reconciliationFitsRequest(batch)) {
    state.previewing = false
    state.preview = undefined
    state.previewError = '对账范围超过单次请求上限，请缩短对账日期区间。'
    return
  }
  state.previewing = true
  state.previewError = ''
  try {
    const result = await api.previewReconciliation(batch, signal)
    if (!signal?.aborted) state.preview = result
  } catch (cause) {
    if (!signal?.aborted) {
      state.preview = undefined
      state.previewError = ledgerError(cause, '无法预览对账结果，请重试。')
    }
  } finally {
    if (!signal?.aborted) state.previewing = false
  }
}

watch(
  () => {
    const current = activeReview.value
    if (step.value !== 'review' || !current || current.settled) return ''
    return JSON.stringify(buildBatchForState(current).batch)
  },
  (serialized, _old, onCleanup) => {
    const current = activeReview.value
    if (!serialized || !current || current.settled || submitting.value) return
    const generation = ++previewGeneration
    const controller = new AbortController()
    onCleanup(() => controller.abort())
    void (async () => {
      if (generation !== previewGeneration) return
      await refreshPreviewForState(current, controller.signal)
    })()
  },
)

const workflowCommitContext: ReconcileCommitContext = {
  api,
  getReviewStates: () => reviewStates.value,
  getCrossTransferPairs: () => crossTransferPairs.value,
  spendCategoryId: () => spendCategory.value,
  incomeCategoryId: () => incomeCategory.value,
  sessionBatchId: () => sessionBatchId.value,
  resolveScope: configScope,
  parseClosingMinor,
  accountName,
  formatError: ledgerError,
  onProgress: message => { submittingProgress.value = message },
  onError: message => { pageError.value = message },
  onAfterConflictReload: state => refreshPreviewForState(state),
}

function pendingTransferSources(accountId: string): string[] {
  return findPendingTransferSources(crossTransferPairs.value, reviewStates.value, accountId)
}

function commitSingleAccountAndRefresh(state: AccountReviewState): Promise<boolean> {
  return commitWorkflowSingleAccountAndRefresh(state, workflowCommitContext)
}

async function confirmActiveAccount(): Promise<void> {
  const current = activeReview.value
  if (!current || current.settled || submitting.value) return
  submitting.value = true
  try {
    const ok = await commitSingleAccountAndRefresh(current)
    if (ok) {
      await refreshOptions()
      const nextUnsettled = reviewStates.value.find(r => !r.settled)
      if (!nextUnsettled) {
        step.value = 'done'
      } else {
        activeAccountId.value = nextUnsettled.accountId
        diffTab.value = hasAccountIssues(nextUnsettled) ? 'issues' : 'matched'
      }
    }
  } finally {
    submitting.value = false
    submittingProgress.value = ''
  }
}

async function confirmAllAccounts(): Promise<void> {
  if (submitting.value) return
  submitting.value = true
  pageError.value = ''
  try {
    const pending = reviewStates.value.filter(state => !state.settled)
    while (pending.length) {
      const index = pending.findIndex(state => state.snapshotStale || !pendingTransferSources(state.accountId).length)
      if (index < 0) {
        pageError.value = '这些账户互有待确认转账。请按日期分段核对，先完成一侧的转出。'
        return
      }
      const [state] = pending.splice(index, 1)
      if (!state) break
      activeAccountId.value = state.accountId
      const ok = await commitSingleAccountAndRefresh(state)
      if (!ok) {
        await refreshOptions()
        return
      }
    }
    await refreshOptions()
    step.value = 'done'
  } finally {
    submitting.value = false
    submittingProgress.value = ''
  }
}

function selectReviewAccount(accountId: string): void {
  activeAccountId.value = accountId
  const target = reviewStates.value.find(item => item.accountId === accountId)
  if (target) diffTab.value = hasAccountIssues(target) ? 'issues' : 'matched'
}

function updateMissingEdit(billKey: string, patch: Partial<MissingEdit>): void {
  const edit = activeReview.value?.missingEdits[billKey]
  if (edit) Object.assign(edit, patch)
}

function setDiscrepancyAction(id: string, action: DiscrepancyAction): void {
  if (activeReview.value) activeReview.value.discrepancyActions[id] = action
}

function setExtraAction(id: string, action: ExtraAction): void {
  if (activeReview.value) activeReview.value.extraActions[id] = action
}

function setUnlinkKey(billKey: string, unlinked: boolean): void {
  if (activeReview.value) activeReview.value.unlinkKeys[billKey] = unlinked
}

function resetAll(): void {
  fileQueue.value = []
  scopeConfigs.value = []
  reviewStates.value = []
  activeAccountId.value = ''
  pageError.value = ''
  step.value = 'setup'
}

const settledResults = computed(() => reviewStates.value.flatMap(r => (r.settled ? [{ state: r, result: r.settled }] : [])))
const changedAccountCount = computed(() => settledResults.value.filter(({ result }) =>
  result.reconciliation.createdCount + result.reconciliation.updatedCount + result.reconciliation.deletedCount > 0,
).length)
const unchangedAccountCount = computed(() => settledResults.value.length - changedAccountCount.value)
</script>

<template>
  <LedgerShell title="账户对账">
    <template #action>
      <div class="ledger-actions">
        <NuxtLink class="ledger-button" to="/ledger/accounts">账户与分类</NuxtLink>
        <NuxtLink class="ledger-button" :to="{ path: '/ledger', query: route.query }">返回流水</NuxtLink>
      </div>
    </template>

    <nav class="reconcile-steps" aria-label="对账步骤">
      <button
        v-for="item in steps"
        :key="item.id"
        class="ledger-button"
        type="button"
        :aria-current="step === item.id ? 'step' : undefined"
        :disabled="step === 'done' || submitting || loadingSnapshots || (item.id === 'scope' && !scopeConfigs.length) || (item.id === 'review' && !reviewStates.length)"
        @click="step = item.id"
      >{{ item.label }}</button>
    </nav>

    <p v-if="pageError" class="ledger-error" role="alert">{{ pageError }}</p>
    <p v-if="optionsError" class="ledger-error" role="alert">
      {{ ledgerError(optionsError, '无法加载账户和分类。') }}
      <button class="ledger-button" type="button" @click="refreshOptions()">重试</button>
    </p>

    <LedgerReconcileSetupStep
      v-if="step === 'setup'"
      v-model:preferred-source="preferredSource"
      :active-accounts="activeAccounts"
      :selected-account-ids="selectedAccountIdList"
      :file-queue="fileQueue"
      :parsed-file-count="parsedFiles.length"
      :submitting="submitting"
      :has-options-error="Boolean(optionsError)"
      @toggle-account="toggleAccount"
      @toggle-all-accounts="toggleAllAccounts"
      @select-files="handleSelectFiles"
      @change-file-source="changeFileSource"
      @update-file-password="updateFilePassword"
      @retry-parse-file="retryParseFile"
      @remove-file="removeFile"
      @next="enterScopeStep"
    />

    <LedgerReconcileScopeStep
      v-else-if="step === 'scope'"
      v-model:spend-category="spendCategory"
      v-model:income-category="incomeCategory"
      :accounts="accounts"
      :categories="categories"
      :scope-configs="scopeConfigs"
      :scope-opening-risk-ids="scopeOpeningRiskIds"
      :all-available-streams="allAvailableStreams"
      :today="options?.today || ''"
      :loading-snapshots="loadingSnapshots"
      @confirm-opening="checkedOpening.add($event)"
      @toggle-stream="toggleStream"
      @add-manual-stream="addManualStream"
      @update-scope-field="updateScopeField"
      @prev="step = 'setup'"
      @start="startReconcile"
    />

    <LedgerReconcileReviewStep
      v-else-if="step === 'review' && activeReview"
      v-model:diff-tab="diffTab"
      :accounts="accounts"
      :active-accounts="activeAccounts"
      :categories="categories"
      :review-states="reviewStates"
      :active-account-id="activeAccountId"
      :cross-transfer-pairs="crossTransferPairs"
      :submitting="submitting"
      :submitting-progress="submittingProgress"
      @select-account="selectReviewAccount"
      @update-missing-edit="updateMissingEdit"
      @set-discrepancy-action="setDiscrepancyAction"
      @set-extra-action="setExtraAction"
      @set-unlink-key="setUnlinkKey"
      @prev="step = 'scope'"
      @confirm-active="confirmActiveAccount"
      @confirm-all="confirmAllAccounts"
      @view-done="step = 'done'"
    />

    <!-- STEP 4: 多账户对账完成汇总 -->
    <section v-else-if="step === 'done'" class="reconcile-card ledger-stack" aria-live="polite">
      <div class="ledger-section-head">
        <h2>已完成 {{ settledResults.length }} 个账户的对账</h2>
        <span class="reconcile-tag" data-tone="success">
          {{ changedAccountCount }} 个有出入已更新余额 · {{ unchangedAccountCount }} 个无出入余额不变
        </span>
      </div>

      <article v-for="{ state: item, result } in settledResults" :key="item.accountId" class="done-row">
        <div>
          <div class="ledger-actions">
            <strong>{{ result.account.name }}</strong>
            <span class="reconcile-tag" :data-tone="result.reconciliation.scope === 'full' ? 'accent' : 'warn'">
              {{ result.reconciliation.scope === 'full' ? '全量对账' : '渠道核对' }}
            </span>
          </div>
          <p class="ledger-muted">
            区间 {{ result.reconciliation.startDate }} ~ {{ result.reconciliation.endDate }} ·
            新增 {{ result.reconciliation.createdCount }} ·
            修正 {{ result.reconciliation.updatedCount }} ·
            删除 {{ result.reconciliation.deletedCount }} ·
            关联 {{ result.reconciliation.linkedCount }} ·
            已核平 {{ result.reconciliation.matchedCount }}
            <template v-if="result.reconciliation.keptExtraCount"> · 保留 {{ result.reconciliation.keptExtraCount }}</template>
          </p>
        </div>
        <div class="diff-row-end">
          <strong class="ledger-amount">{{ formatLedgerAccountBalance(result.account.balanceMinor, result.account) }}</strong>
          <small class="ledger-muted">
            {{
              result.reconciliation.statementBalanceMinor !== undefined
                ? (result.reconciliation.differenceMinor === 0 ? '期末余额已平账' : `期末差额 ${formatSignedLedgerMoney(result.reconciliation.differenceMinor, result.account.currency)}`)
                : '仅明细核对'
            }}
          </small>
        </div>
      </article>

      <div class="ledger-actions">
        <button class="ledger-button" type="button" @click="resetAll">继续对账</button>
        <NuxtLink class="ledger-button" to="/ledger">查看流水</NuxtLink>
        <NuxtLink class="ledger-button ledger-button-primary" to="/ledger/accounts">返回账户与分类</NuxtLink>
      </div>
    </section>
  </LedgerShell>
</template>

<style scoped>
.reconcile-steps {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 0.5rem;
  margin-bottom: 1.2rem;
}
.reconcile-steps [aria-current] {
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
.diff-row-end {
  text-align: end;
  display: grid;
  justify-items: end;
  gap: 0.25rem;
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
.done-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 0.75rem;
  padding: 0.75rem 0.85rem;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--paper);
}
</style>
