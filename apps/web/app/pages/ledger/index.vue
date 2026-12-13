<script setup lang="ts">
import type { LedgerFilters, LedgerTransaction, LedgerTransactionList } from '~/utils/ledger'
import { ledgerAccountLabel, ledgerCurrencies, ledgerCurrency, ledgerError, ledgerKindLabels, ledgerMoney, ledgerMonthLabel, ledgerTransactionAccounts, ledgerTransactionLabel, ledgerTransactionMoney } from '~/utils/ledger'

definePageMeta({ middleware: 'auth' })
useHead({ title: '流水 · Mars' })

const route = useRoute()
const api = useLedger()
const { user } = useAuth()
const recentAccountId = useState(`ledger:recent-account:${user.value?.id ?? ''}`, () => '')

const filters = computed<LedgerFilters>(() => ({
  month: typeof route.query.month === 'string' ? route.query.month : undefined,
  accountId: typeof route.query.accountId === 'string' ? route.query.accountId : undefined,
  categoryId: typeof route.query.categoryId === 'string' ? route.query.categoryId : undefined,
  kind: typeof route.query.kind === 'string' ? route.query.kind : undefined,
  currency: ledgerCurrency(route.query.currency),
}))
const reportMonth = computed(() => typeof route.query.reportMonth === 'string' ? route.query.reportMonth : undefined)

const optionsRequest = useAsyncData('ledger:entry-options', async (_app, { signal }) => {
  const [accounts, categories] = await Promise.all([api.accounts(signal), api.categories(signal)])
  return { accounts: accounts.accounts, categories: categories.categories, book: accounts.book }
})
const listRequest = useAsyncData('ledger:first-page', (_app, { signal }) => api.transactions(filters.value, signal), { watch: [filters] })
const [
  { data: options, error: optionsError, refresh: refreshOptions },
  { data: firstPage, pending, error: listError, refresh: refreshList },
] = await Promise.all([optionsRequest, listRequest])

const shown = shallowRef<LedgerTransactionList | undefined>(firstPage.value)
const extra = shallowRef<LedgerTransaction[]>([])
const nextCursor = ref<string | null>(firstPage.value?.nextCursor ?? null)
const loadingMore = ref(false)
const pageError = ref('')
const dialog = ref<{ day: string; transactionId?: string }>()
const overspending = shallowRef<{ month: string; categoryId: string; amount: number }>()
let saveSequence = 0

watch(firstPage, (page) => {
  if (page) {
    shown.value = page
    nextCursor.value = page.nextCursor
    extra.value = []
    pageError.value = ''
  }
})
watch(filters, () => {
  nextCursor.value = null
  pageError.value = ''
})

const book = computed(() => firstPage.value?.book ?? options.value?.book ?? shown.value?.book)
const activeMonth = computed(() => filters.value.month || book.value?.currentMonth || '')
const hasFilters = computed(() => Boolean(filters.value.accountId || filters.value.categoryId || filters.value.kind))
const groups = computed(() => {
  const days = new Map<string, LedgerTransaction[]>()
  for (const item of [...(shown.value?.transactions ?? []), ...extra.value]) {
    const group = days.get(item.date)
    if (group) group.push(item)
    else days.set(item.date, [item])
  }
  return [...days.entries()]
})
const accounts = computed(() => options.value?.accounts ?? [])
const categories = computed(() => options.value?.categories ?? [])
const linkedTransactionId = computed(() => typeof route.query.transactionId === 'string' ? route.query.transactionId : '')
watch([linkedTransactionId, () => Boolean(book.value)], ([id]) => {
  if (id) openTransaction(id)
}, { immediate: true })

function setFilter(key: keyof LedgerFilters, event: Event): void {
  const selected = (event.target as HTMLInputElement | HTMLSelectElement).value
  const query = { ...filters.value, reportMonth: reportMonth.value, [key]: selected || undefined }
  if (key === 'accountId' && selected) query.currency = ledgerCurrency(accounts.value.find(a => a.id === selected)?.currency)
  if (key === 'currency' && filters.value.currency !== selected) query.accountId = undefined
  void navigateTo({ path: '/ledger', query })
}

function add(day?: string): void {
  if (!book.value) return
  dialog.value = { day: day ?? book.value.today }
}

function openTransaction(transactionId: string): void {
  if (!book.value) return
  dialog.value = { day: book.value.today, transactionId }
}

async function loadMore(): Promise<void> {
  if (!shown.value || !nextCursor.value || loadingMore.value || pending.value) return
  const view = shown.value
  const query = filters.value
  const cursor = nextCursor.value
  loadingMore.value = true
  pageError.value = ''
  try {
    const response = await api.transactions({ ...query, month: view.month, cursor })
    if (shown.value !== view || filters.value !== query || pending.value) return
    extra.value = [...extra.value, ...response.transactions]
    nextCursor.value = response.nextCursor
  } catch (error: unknown) {
    if (shown.value === view && filters.value === query) pageError.value = ledgerError(error, '无法加载更多流水，请重试。')
  } finally {
    loadingMore.value = false
  }
}

async function saved(accountId?: string, expense?: { month: string; categoryId: string }): Promise<void> {
  const sequence = ++saveSequence
  if (accountId) recentAccountId.value = accountId
  dialog.value = undefined
  nextCursor.value = null
  extra.value = []
  overspending.value = undefined
  await Promise.all([refreshList(), refreshOptions(), expense && api.budget(expense.month).then((budget) => {
    const category = budget.categories.find(row => row.categoryId === expense.categoryId)
    if (sequence === saveSequence && category && category.availableMinor < 0) {
      overspending.value = { ...expense, amount: -category.availableMinor }
    }
  }).catch(() => undefined)])
}
</script>

<template>
  <LedgerShell title="记账">
    <template #action>
      <div class="ledger-actions">
        <NuxtLink class="ledger-button" :to="{ path: '/ledger/import', query: { ...filters, reportMonth } }">导入账单</NuxtLink>
        <NuxtLink class="ledger-button" :to="{ path: '/ledger/reconcile', query: filters.accountId ? { accountId: filters.accountId } : undefined }">对账</NuxtLink>
        <button class="ledger-button ledger-button-primary ledger-quick" type="button" :disabled="!book || Boolean(optionsError)" @click="add()">＋ 记一笔</button>
      </div>
    </template>

    <div class="ledger-stack" :aria-busy="pending">
      <div v-if="overspending" class="ledger-empty ledger-section-head" role="status">
        <span>流水已保存，分类超支 {{ ledgerMoney(overspending.amount) }}。</span>
        <NuxtLink class="ledger-button" :to="{ path: '/ledger/budget', query: { month: overspending.month, categoryId: overspending.categoryId } }">
          {{ overspending.month === book?.currentMonth ? '调整预算' : '查看该月预算' }}
        </NuxtLink>
      </div>
      <div class="ledger-controls transaction-filters">
        <label class="ledger-field">
          月份
          <input type="month" :value="activeMonth" :max="book?.currentMonth" @change="setFilter('month', $event)">
        </label>
        <label class="ledger-field">
          币种
          <select :value="filters.currency" @change="setFilter('currency', $event)">
            <option v-for="(label, code) in ledgerCurrencies" :key="code" :value="code">{{ label }}（{{ code }}）</option>
          </select>
        </label>
        <label class="ledger-field">
          账户
          <select :value="filters.accountId || ''" @change="setFilter('accountId', $event)">
            <option value="">全部账户</option>
            <option v-for="item in accounts" :key="item.id" :value="item.id">{{ ledgerAccountLabel(item) }}</option>
          </select>
        </label>
        <label class="ledger-field">
          分类
          <select :value="filters.categoryId || ''" @change="setFilter('categoryId', $event)">
            <option value="">全部分类</option>
            <option v-for="item in categories" :key="item.id" :value="item.id">{{ item.name }} · {{ ledgerKindLabels[item.kind] }}<template v-if="item.archived"> · 已归档</template></option>
          </select>
        </label>
        <label class="ledger-field">
          类型
          <select :value="filters.kind || ''" @change="setFilter('kind', $event)">
            <option value="">全部类型</option>
            <option value="income">收入</option>
            <option value="expense">支出</option>
            <option value="transfer">转账与还款</option>
            <option value="refund">退款</option>
          </select>
        </label>
      </div>

      <section v-if="shown" class="ledger-stack" aria-label="流水汇总">
        <div class="ledger-section-head">
          <h2>{{ ledgerMonthLabel(shown.month) }} · {{ ledgerCurrencies[shown.currency] }}{{ hasFilters ? '筛选汇总' : '汇总' }}</h2>
          <div v-if="hasFilters || reportMonth" class="ledger-actions">
            <NuxtLink v-if="hasFilters" :to="{ path: '/ledger', query: { month: activeMonth || undefined, currency: filters.currency, reportMonth } }">清除筛选</NuxtLink>
            <NuxtLink v-if="reportMonth" :to="{ path: '/ledger/reports', query: { month: reportMonth, currency: filters.currency } }">返回统计</NuxtLink>
          </div>
        </div>
        <dl class="ledger-summary">
          <div><dt>收入</dt><dd class="ledger-income">{{ ledgerMoney(shown.summary.incomeMinor, shown.currency) }}</dd></div>
          <div><dt>净支出</dt><dd class="ledger-expense">{{ ledgerMoney(shown.summary.netExpenseMinor, shown.currency) }}</dd></div>
          <div><dt>收支结余</dt><dd>{{ ledgerMoney(shown.summary.netIncomeMinor, shown.currency) }}</dd></div>
        </dl>
      </section>

      <div v-if="optionsError || listError" class="ledger-empty" role="alert">
        <p class="ledger-error">{{ ledgerError(listError ?? optionsError, '无法读取账本，请稍后重试。') }}</p>
        <button class="ledger-button" type="button" @click="saved()">重新读取</button>
        <NuxtLink v-if="activeMonth || hasFilters" class="ledger-button" :to="{ path: '/ledger', query: { currency: filters.currency, reportMonth } }">回到本月</NuxtLink>
      </div>
      <p v-if="pending" class="ledger-muted" role="status">正在加载流水…</p>

      <p v-if="!pending && !listError && shown && groups.length === 0" class="ledger-empty">
        {{ hasFilters ? '没有符合筛选条件的流水。' : '这个月还没有流水。点击「记一笔」开始。' }}
      </p>
      <section v-for="[day, items] in groups" :key="day" class="transaction-day">
        <div class="ledger-section-head transaction-day-head">
          <h2><time :datetime="day">{{ day }}</time></h2>
          <button class="ledger-button" type="button" :disabled="pending || Boolean(listError || optionsError)" :aria-label="`补记 ${day}`" @click="add(day)">补记</button>
        </div>
        <ul class="ledger-list">
          <li v-for="item in items" :key="item.id">
            <button class="ledger-row" type="button" :disabled="pending || Boolean(listError || optionsError)" @click="openTransaction(item.id)">
              <span>
                <strong>
                  {{ ledgerTransactionLabel(item, categories, accounts) }}
                  <span v-if="item.reconciledAccountIds?.length" class="reconciled-pill">已对账</span>
                </strong>
                <small>{{ ledgerTransactionAccounts(item, accounts) }}<template v-if="item.note"> · {{ item.note }}</template></small>
              </span>
              <strong class="ledger-amount" :class="item.kind === 'refund' ? 'ledger-income' : `ledger-${item.kind}`">{{ ledgerTransactionMoney(item) }}</strong>
            </button>
            <button v-if="item.kind === 'refund'" class="original-link" type="button" :disabled="pending || Boolean(listError || optionsError)" @click="openTransaction(item.originalExpenseId)">查看原支出</button>
          </li>
        </ul>
      </section>
      <p v-if="pageError" class="ledger-error" role="alert">{{ pageError }}</p>
      <button v-if="nextCursor" class="ledger-button more-transactions" type="button" :disabled="loadingMore || pending || Boolean(listError)" @click="loadMore">
        {{ loadingMore ? '加载中…' : '加载更多' }}
      </button>
    </div>

    <LedgerTransactionDialog
      v-if="dialog && book"
      :key="dialog.transactionId ?? dialog.day"
      :book="book"
      :accounts="accounts"
      :categories="categories"
      :day="dialog.day"
      :transaction-id="dialog.transactionId"
      :recent-account-id="filters.accountId || recentAccountId"
      :recent-currency="filters.currency"
      :refresh-options="refreshOptions"
      @close="dialog = undefined"
      @saved="saved"
      @open-transaction="openTransaction"
    />
  </LedgerShell>
</template>

<style scoped>
.transaction-filters {
  grid-template-columns: repeat(5, minmax(0, 1fr));
}

.transaction-day {
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}

.transaction-day-head {
  padding: 0.45rem 1rem;
  border-bottom: 1px solid var(--line);
  background: var(--paper-deep);
}

.transaction-day-head h2 {
  font-size: 0.96rem;
  font-variant-numeric: tabular-nums;
}

.transaction-day-head .ledger-button {
  min-height: 36px;
  font-size: 0.84rem;
}

.more-transactions {
  justify-self: center;
}

.original-link {
  margin: 0 1rem 0.55rem;
  padding: 0.28rem 0;
  border: 0;
  background: transparent;
  color: var(--accent-deep);
  font-size: 0.84rem;
  text-decoration: underline;
  cursor: pointer;
}

.reconciled-pill {
  display: inline-block;
  margin-left: 0.35rem;
  padding: 0.05rem 0.35rem;
  border-radius: 5px;
  background: #e7f3ed;
  color: var(--success);
  font-size: 0.75rem;
  font-weight: 600;
  vertical-align: middle;
}

@media (max-width: 650px) {
  .transaction-filters {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
