<script setup lang="ts">
import type { LedgerAccount, LedgerAccountKind, LedgerCategory, LedgerCategoryKind } from '~/utils/ledger'
import { ledgerError, ledgerForeignDebts, ledgerKindLabels, ledgerMoney, ledgerPresets } from '~/utils/ledger'
import type { LedgerReconciliation } from '~/utils/ledger-reconcile'

definePageMeta({ middleware: 'auth' })
useHead({ title: '账户与分类 · Mars' })

const api = useLedger()
const { data, pending, error, refresh } = await useAsyncData('ledger:management', async (_app, { signal }) => {
  const [accounts, categories] = await Promise.all([api.accounts(signal), api.categories(signal)])
  return { ...accounts, categories: categories.categories }
})

const groupLabels: Record<LedgerAccountKind, string> = { cash: '现金', bank: '银行卡', wallet: '支付余额', credit: '信用欠款' }
const accountGroups = computed(() => Object.entries(groupLabels)
  .map(([kind, label]) => ({ kind, label, accounts: data.value?.accounts.filter(a => a.kind === kind && !a.archived) ?? [] }))
  .filter(group => group.accounts.length > 0))
const archivedAccounts = computed(() => data.value?.accounts.filter(a => a.archived) ?? [])
const foreignDebts = computed(() => ledgerForeignDebts(data.value?.foreignDebtMinor))
const categoryKinds: LedgerCategoryKind[] = ['expense', 'income']
const accountDialog = ref<{ account?: LedgerAccount }>()
const viewedAccountID = ref('')
const viewedAccount = computed(() => data.value?.accounts.find(a => a.id === viewedAccountID.value))
const repaymentAccount = ref<LedgerAccount>()
const archiveError = ref('')
const accountBusy = ref(false)
const recentReconciliations = shallowRef<LedgerReconciliation[]>([])
const loadingReconciliations = ref(false)
const categoryDialog = ref<{ category?: LedgerCategory }>()
const categoryName = ref('')
const categoryKind = ref<LedgerCategoryKind>('expense')
const categoryBusy = ref(false)
const categoryError = ref('')
const categoryArchiveConflict = ref(false)

function openCategory(category?: LedgerCategory): void {
  categoryName.value = category?.name ?? ''
  categoryKind.value = category?.kind ?? 'expense'
  categoryError.value = ''
  categoryArchiveConflict.value = false
  categoryDialog.value = { category }
}

async function saveCategory(): Promise<void> {
  if (categoryBusy.value || !categoryDialog.value) return
  categoryBusy.value = true
  categoryError.value = ''
  categoryArchiveConflict.value = false
  try {
    const selected = categoryDialog.value.category
    if (selected) await api.renameCategory(selected.id, categoryName.value.trim())
    else await api.createCategory(categoryName.value.trim(), categoryKind.value)
    categoryDialog.value = undefined
    await refresh()
  } catch (error: unknown) {
    categoryError.value = ledgerError(error, '分类保存失败，请稍后重试。')
  } finally {
    categoryBusy.value = false
  }
}

async function changeCategoryArchive(): Promise<void> {
  const category = categoryDialog.value?.category
  if (!category || categoryBusy.value) return
  categoryBusy.value = true
  categoryError.value = ''
  categoryArchiveConflict.value = false
  try {
    await api.setCategoryArchived(category.id, !category.archived)
    categoryDialog.value = undefined
    await refresh()
  } catch (error: unknown) {
    categoryArchiveConflict.value = parseApiError(error).code === 'ledger_archive_conflict'
    categoryError.value = categoryArchiveConflict.value
      ? '请先处理这个分类的剩余预算或超支。'
      : ledgerError(error, '无法更新分类归档状态，请稍后重试。')
  } finally {
    categoryBusy.value = false
  }
}

async function savedAccount(): Promise<void> {
  accountDialog.value = undefined
  await refresh()
}

async function viewAccount(account: LedgerAccount): Promise<void> {
  archiveError.value = ''
  viewedAccountID.value = account.id
  recentReconciliations.value = []
  loadingReconciliations.value = true
  try {
    const res = await api.reconciliations({ accountId: account.id, limit: 5 })
    if (viewedAccountID.value === account.id) recentReconciliations.value = res.reconciliations
  } catch {
    if (viewedAccountID.value === account.id) recentReconciliations.value = []
  } finally {
    if (viewedAccountID.value === account.id) loadingReconciliations.value = false
  }
}

function repay(account: LedgerAccount): void {
  viewedAccountID.value = ''
  repaymentAccount.value = account
}

async function savedRepayment(): Promise<void> {
  repaymentAccount.value = undefined
  await refresh()
}

async function changeArchive(account: LedgerAccount): Promise<void> {
  if (accountBusy.value) return
  accountBusy.value = true
  archiveError.value = ''
  try {
    await api.setAccountArchived(account.id, !account.archived)
    await refresh()
  } catch (error: unknown) {
    archiveError.value = ledgerError(error, '无法更新账户归档状态，请稍后重试。')
  } finally {
    accountBusy.value = false
  }
}

function balanceLabel(account: LedgerAccount): string {
  if (account.kind !== 'credit') return ledgerMoney(account.balanceMinor, account.currency)
  if (account.balanceMinor > 0) return `可抵扣 ${ledgerMoney(account.balanceMinor, account.currency)}`
  return `待还 ${ledgerMoney(Math.abs(account.balanceMinor), account.currency)}`
}

function accountFlow(account: LedgerAccount) {
  return { path: '/ledger', query: { accountId: account.id, currency: account.currency === 'CNY' ? undefined : account.currency } }
}

function presetLabel(account: LedgerAccount): string {
  const label = ledgerPresets[account.preset].label
  return account.currency && account.currency !== 'CNY' ? `${label} · ${account.currency}` : label
}
</script>

<template>
  <LedgerShell title="账户与分类">
    <template #action>
      <div class="ledger-actions">
        <NuxtLink class="ledger-button" to="/ledger/reconcile">批量对账</NuxtLink>
        <button class="ledger-button ledger-button-primary" type="button" :disabled="!data" @click="accountDialog = {}">＋ 新建账户</button>
      </div>
    </template>

    <div class="ledger-stack" :aria-busy="pending">
      <div v-if="error" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(error, '无法读取账户与分类，请稍后重试。') }}</p>
        <button class="ledger-button" type="button" @click="refresh()">重新读取</button>
      </div>
      <p v-if="pending" class="ledger-muted" role="status">正在加载账户与分类…</p>

      <template v-if="data">
        <dl class="ledger-summary ledger-summary-two">
          <div><dt>人民币资产</dt><dd>{{ ledgerMoney(data.totals.assetTotalMinor) }}</dd></div>
          <div><dt>人民币信用欠款</dt><dd class="ledger-expense">{{ ledgerMoney(data.totals.creditDebtMinor) }}</dd></div>
        </dl>
        <section v-if="foreignDebts.length" class="management-group" aria-labelledby="foreign-debt-heading">
          <h2 id="foreign-debt-heading">外币待还</h2>
          <dl class="foreign-debts">
            <div v-for="item in foreignDebts" :key="item.currency">
              <dt>{{ item.label }}</dt>
              <dd class="ledger-amount ledger-expense">{{ ledgerMoney(item.amount, item.currency) }}</dd>
            </div>
          </dl>
        </section>
        <p v-if="data.accounts.length === 0" class="ledger-empty">还没有账户。创建账户时可以填写期初余额或期初欠款。</p>
        <section v-for="group in accountGroups" :key="group.kind" class="management-group">
          <h2>{{ group.label }}</h2>
          <ul class="ledger-list">
            <li v-for="account in group.accounts" :key="account.id" class="ledger-row">
              <div>
                <strong>{{ account.name }}</strong>
                <small>{{ presetLabel(account) }}<template v-if="account.lastReconciledDate"> · 上次对账至 {{ account.lastReconciledDate }}</template></small>
              </div>
              <div class="account-row-end">
                <strong class="ledger-amount" :class="{ 'ledger-expense': account.kind === 'credit' && account.balanceMinor < 0 }">{{ balanceLabel(account) }}</strong>
                <div class="row-actions">
                  <NuxtLink class="ledger-button" :to="accountFlow(account)">流水</NuxtLink>
                  <NuxtLink class="ledger-button" :to="{ path: '/ledger/reconcile', query: { accountId: account.id } }">对账</NuxtLink>
                  <button class="ledger-button" type="button" :aria-label="`账户详情 ${account.name}`" @click="viewAccount(account)">详情</button>
                  <button class="ledger-button" type="button" :aria-label="`编辑账户 ${account.name}`" @click="accountDialog = { account }">编辑</button>
                </div>
              </div>
            </li>
          </ul>
        </section>
        <section v-if="archivedAccounts.length" class="management-group">
          <h2>已归档</h2>
          <ul class="ledger-list">
            <li v-for="account in archivedAccounts" :key="account.id" class="ledger-row">
              <div><strong>{{ account.name }}</strong><small>{{ presetLabel(account) }} · {{ balanceLabel(account) }}</small></div>
              <button class="ledger-button" type="button" :aria-label="`账户详情 ${account.name}`" @click="viewAccount(account)">详情</button>
            </li>
          </ul>
        </section>

        <section class="ledger-stack category-section" aria-labelledby="ledger-category-heading">
          <div class="ledger-section-head">
            <h2 id="ledger-category-heading">分类</h2>
            <button class="ledger-button" type="button" @click="openCategory()">＋ 新建分类</button>
          </div>
          <p v-if="!data.book.initialized" class="ledger-empty">首次添加账户或分类后，账本会提供常用收支分类。</p>
          <div v-else class="ledger-controls category-columns">
            <section v-for="kind in categoryKinds" :key="kind" class="management-group">
              <h3>{{ ledgerKindLabels[kind] }}分类</h3>
              <ul class="ledger-list">
                <li v-for="category in data.categories.filter(c => c.kind === kind)" :key="category.id" class="ledger-row">
                  <span>{{ category.name }}<small v-if="category.archived">已归档</small></span>
                  <button class="ledger-button" type="button" :aria-label="`编辑分类 ${category.name}`" @click="openCategory(category)">编辑</button>
                </li>
              </ul>
            </section>
          </div>
        </section>
      </template>
    </div>

    <LedgerDialog v-if="accountDialog && data" :title="accountDialog.account ? '编辑账户' : '新建账户'" :busy="accountBusy" @close="accountDialog = undefined">
      <LedgerAccountForm :today="data.book.today" :account="accountDialog.account" :accounts="data.accounts" @busy="accountBusy = $event" @saved="savedAccount" @cancel="accountDialog = undefined" />
    </LedgerDialog>

    <LedgerDialog v-if="viewedAccount" :title="viewedAccount.name" :busy="accountBusy" @close="viewedAccountID = ''">
      <div class="ledger-stack">
        <div>
          <p class="ledger-muted account-detail-meta">{{ presetLabel(viewedAccount) }}<template v-if="viewedAccount.archived"> · 已归档</template></p>
          <p class="ledger-amount account-detail-balance">{{ balanceLabel(viewedAccount) }}</p>
          <p class="ledger-muted account-detail-meta">
            期初日期 {{ viewedAccount.openingDate }}
            <template v-if="viewedAccount.lastReconciledDate"> · 上次全量对账至 {{ viewedAccount.lastReconciledDate }}</template>
          </p>
        </div>
        <p v-if="archiveError" class="ledger-error" role="alert">{{ archiveError }}</p>
        <div class="ledger-actions">
          <NuxtLink class="ledger-button" :to="accountFlow(viewedAccount)">查看流水</NuxtLink>
          <NuxtLink v-if="!viewedAccount.archived" class="ledger-button" :to="{ path: '/ledger/reconcile', query: { accountId: viewedAccount.id } }">对账</NuxtLink>
          <button class="ledger-button" type="button" :disabled="accountBusy || (!viewedAccount.archived && viewedAccount.balanceMinor !== 0)" @click="changeArchive(viewedAccount)">{{ viewedAccount.archived ? '恢复账户' : '归档账户' }}</button>
          <button v-if="viewedAccount.kind === 'credit' && !viewedAccount.archived" class="ledger-button ledger-button-primary" type="button" :disabled="accountBusy" @click="repay(viewedAccount)">还款</button>
        </div>
        <p v-if="!viewedAccount.archived && viewedAccount.balanceMinor !== 0" class="ledger-muted account-detail-meta">余额归零后可归档。</p>
        <section v-if="loadingReconciliations || recentReconciliations.length" class="reconcile-history">
          <h3>最近对账记录</h3>
          <p v-if="loadingReconciliations" class="ledger-muted account-detail-meta">正在读取对账记录…</p>
          <ul v-else class="ledger-list">
            <li v-for="rec in recentReconciliations" :key="rec.id" class="ledger-row">
              <div>
                <strong>{{ rec.startDate }} ~ {{ rec.endDate }} · {{ rec.scope === 'full' ? '全量对账' : '渠道核对' }}</strong>
                <small>
                  <template v-if="rec.createdCount + rec.updatedCount + rec.deletedCount === 0">无出入 · 余额未变动</template>
                  <template v-else>新增 {{ rec.createdCount }} · 修正 {{ rec.updatedCount }} · 删除 {{ rec.deletedCount }}</template>
                  <template v-if="rec.statementBalanceMinor !== undefined"> · {{ rec.differenceMinor === 0 ? '已平账' : '差额 ' + ledgerMoney(rec.differenceMinor, viewedAccount.currency) }}</template>
                </small>
              </div>
              <strong class="ledger-amount">{{ ledgerMoney(rec.bookBalanceMinor, viewedAccount.currency) }}</strong>
            </li>
          </ul>
        </section>
      </div>
    </LedgerDialog>

    <LedgerTransactionDialog
      v-if="repaymentAccount && data"
      :book="data.book"
      :accounts="data.accounts"
      :categories="data.categories"
      :day="data.book.today"
      :repayment-account-id="repaymentAccount.id"
      recent-account-id=""
      :refresh-options="refresh"
      @close="repaymentAccount = undefined"
      @saved="savedRepayment"
    />

    <LedgerDialog v-if="categoryDialog" :title="categoryDialog.category ? '编辑分类' : '新建分类'" :busy="categoryBusy" @close="categoryDialog = undefined">
      <form class="ledger-form-grid" @submit.prevent="saveCategory">
        <label class="ledger-field">
          分类名称
          <input v-model="categoryName" type="text" required :disabled="categoryBusy">
        </label>
        <label class="ledger-field">
          类型
          <select v-model="categoryKind" :disabled="categoryBusy || Boolean(categoryDialog.category)">
            <option value="expense">支出</option>
            <option value="income">收入</option>
          </select>
        </label>
        <p v-if="categoryError" class="ledger-error ledger-span" role="alert">{{ categoryError }}</p>
        <NuxtLink v-if="categoryArchiveConflict && categoryDialog.category" class="ledger-span"
          :to="{ path: '/ledger/budget', query: { categoryId: categoryDialog.category.id } }">处理该分类预算</NuxtLink>
        <div class="ledger-actions ledger-span">
          <button v-if="categoryDialog.category" class="ledger-button" type="button" :disabled="categoryBusy" @click="changeCategoryArchive">
            {{ categoryDialog.category.archived ? '恢复分类' : '归档分类' }}
          </button>
          <button v-else class="ledger-button" type="button" :disabled="categoryBusy" @click="categoryDialog = undefined">取消</button>
          <button class="ledger-button ledger-button-primary" type="submit" :disabled="categoryBusy">{{ categoryBusy ? '保存中…' : '保存分类' }}</button>
        </div>
      </form>
    </LedgerDialog>
  </LedgerShell>
</template>

<style scoped>
.management-group {
  min-width: 0;
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.management-group h2,
.management-group h3 {
  margin: 0;
  padding: 0.55rem 1rem;
  border-bottom: 1px solid var(--line);
  background: var(--paper-deep);
  font-size: 0.95rem;
}

.account-row-end {
  min-width: 0;
  text-align: right;
}

.foreign-debts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 9rem), 1fr));
  gap: 0.6rem 1rem;
  margin: 0;
  padding: 0.65rem 1rem;
}

.foreign-debts dt {
  color: var(--ink-soft);
  font-size: 0.85rem;
}

.row-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 0.35rem;
  margin-top: 0.3rem;
}

.row-actions .ledger-button,
.category-columns .ledger-button {
  min-height: 36px;
  padding: 0.3rem 0.6rem;
  font-size: 0.82rem;
}

.category-section {
  margin-top: 1rem;
}

.account-detail-meta {
  margin: 0;
}

.account-detail-balance {
  font-size: 1.45rem;
}

.reconcile-history {
  border-top: 1px solid var(--line);
  padding-top: 0.7rem;
}

.reconcile-history h3 {
  margin: 0 0 0.35rem;
  font-size: 0.92rem;
}

.category-columns {
  align-items: start;
}

@media (max-width: 540px) {
  .category-columns {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
