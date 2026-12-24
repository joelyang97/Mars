<script setup lang="ts">
import type { LedgerAccount, LedgerAccountInput, LedgerCurrency, LedgerPreset } from '~/utils/ledger'
import { ledgerCurrencies, ledgerError, ledgerMinorInput, ledgerMoney, ledgerPresets, parseLedgerMinor } from '~/utils/ledger'

const props = defineProps<{
  today: string
  defaultDate?: string
  account?: LedgerAccount
  accounts: LedgerAccount[]
  incomeOnly?: boolean
}>()
const emit = defineEmits<{ saved: [account: LedgerAccount]; cancel: []; busy: [value: boolean] }>()
const api = useLedger()
const name = ref(props.account?.name ?? '')
const institution = ref(props.account?.institution ?? '')
const preset = ref<LedgerPreset>(props.account?.preset ?? 'cash')
const currency = ref<LedgerCurrency>(props.account?.currency ?? 'CNY')
const accountCurrency = computed(() => preset.value === 'credit_card' ? currency.value : 'CNY')
const openingDate = ref(props.account?.openingDate ?? props.defaultDate ?? props.today)
const amount = ref(props.account ? ledgerMinorInput(props.account.openingAmountMinor, accountCurrency.value) : '0')
const debtSource = ref<'opening' | 'funded'>('opening')
const toAccountId = ref('')
const isCredit = computed(() => ledgerPresets[preset.value].kind === 'credit')
const isNewPersonalDebt = computed(() => !props.account && preset.value === 'personal_debt')
const isFunded = computed(() => isNewPersonalDebt.value && debtSource.value === 'funded')
const receivingAccounts = computed(() => props.accounts.filter(item => !item.archived && item.kind !== 'credit'))
const receivingAccount = computed(() => receivingAccounts.value.find(item => item.id === toAccountId.value))
const minorAmount = computed(() => parseLedgerMinor(amount.value, accountCurrency.value))
const fundedBalance = computed(() => {
  const target = receivingAccount.value
  const minor = minorAmount.value
  if (!isFunded.value || !target || minor === null || minor <= 0
    || openingDate.value < target.openingDate || openingDate.value > props.today) return null
  const after = target.balanceMinor + minor
  return Number.isSafeInteger(after) ? { before: target.balanceMinor, after, debt: minor } : null
})
const busy = ref(false)
const errorMessage = ref('')
let lastAttempt: { payload: string; id: string } | undefined

async function save(): Promise<void> {
  if (busy.value) return
  const minor = minorAmount.value
  if (isFunded.value && (minor === null || minor <= 0)) {
    errorMessage.value = '请输入大于零的借款金额，最多两位小数。'
    return
  }
  if (minor === null || (isCredit.value && minor < 0)) {
    errorMessage.value = accountCurrency.value === 'JPY' ? '请输入零或正整数的日元期初欠款。'
      : isCredit.value ? '请输入零或正数的期初欠款，最多两位小数。' : '请输入期初余额，最多两位小数。'
    return
  }
  if (isFunded.value && !receivingAccount.value) {
    errorMessage.value = '请选择借款转入账户。'
    return
  }
  const input: Omit<LedgerAccountInput, 'preset'> = {
    name: name.value.trim() || ledgerPresets[preset.value].label,
    institution: institution.value.trim(),
    openingDate: openingDate.value,
    openingAmountMinor: isFunded.value ? 0 : minor,
  }
  busy.value = true
  errorMessage.value = ''
  emit('busy', true)
  try {
    if (isFunded.value) {
      const borrowing = { toAccountId: toAccountId.value, amountMinor: minor }
      const createInput = { ...input, preset: preset.value }
      const payload = JSON.stringify({ ...createInput, borrowing })
      if (lastAttempt?.payload !== payload) lastAttempt = { payload, id: crypto.randomUUID() }
      const result = await api.createAccount({ ...createInput, borrowing: { ...borrowing, operationId: lastAttempt.id } })
      emit('saved', result.account)
      return
    }
    const result = props.account
      ? await api.updateAccount(props.account.id, input)
      : await api.createAccount({ ...input, preset: preset.value, currency: accountCurrency.value })
    emit('saved', result.account)
  } catch (error: unknown) {
    errorMessage.value = ledgerError(error, '账户保存失败，请稍后重试。')
  } finally {
    busy.value = false
    emit('busy', false)
  }
}
</script>

<template>
  <form class="ledger-form-grid" @submit.prevent="save">
    <label v-if="!account" class="ledger-field">
      账户类型
      <select v-model="preset" :disabled="busy">
        <template v-for="(item, key) in ledgerPresets" :key="key">
          <option v-if="!incomeOnly || item.kind !== 'credit'" :value="key">{{ item.label }}</option>
        </template>
      </select>
    </label>
    <label class="ledger-field" :class="{ 'ledger-span': account }">
      账户名称
      <input v-model="name" type="text" :placeholder="ledgerPresets[preset].label" :disabled="busy">
    </label>
    <label class="ledger-field ledger-span">
      所属机构（可选，留空归入「未指定」）
      <input v-model="institution" type="text" placeholder="例如：招商银行、支付宝" :disabled="busy">
    </label>
    <fieldset v-if="!account && preset === 'credit_card'" class="funding-mode ledger-span" :disabled="busy">
      <legend>账户币种</legend>
      <div class="ledger-controls funding-options currency-options">
        <label v-for="(label, code) in ledgerCurrencies" :key="code">
          <input v-model="currency" type="radio" name="account-currency" :value="code">
          <span>{{ label }} <small>{{ code }}</small></span>
        </label>
      </div>
      <p class="ledger-muted funding-hint currency-hint">创建后按所选币种记录消费和欠款。</p>
    </fieldset>
    <fieldset v-if="isNewPersonalDebt" class="funding-mode ledger-span" :disabled="busy">
      <legend>欠款来源</legend>
      <div class="ledger-controls funding-options">
        <label><input v-model="debtSource" type="radio" value="opening">补录已有欠款</label>
        <label><input v-model="debtSource" type="radio" value="funded">本次借款到账</label>
      </div>
    </fieldset>
    <label class="ledger-field">
      {{ isFunded ? '到账日期' : '期初日期' }}
      <input v-model="openingDate" type="date" :min="isFunded ? receivingAccount?.openingDate : undefined" :max="today" required :disabled="busy">
    </label>
    <label class="ledger-field">
      {{ isFunded ? '借款金额（元）' : isCredit ? `期初欠款（${accountCurrency === 'CNY' ? '元' : accountCurrency}）` : '期初余额（元）' }}
      <input v-model="amount" type="text" :inputmode="accountCurrency === 'JPY' ? 'numeric' : 'decimal'" required :disabled="busy">
    </label>
    <template v-if="isFunded">
      <label class="ledger-field ledger-span">
        借款转入账户
        <select v-model="toAccountId" required :disabled="busy || !receivingAccounts.length">
          <option value="" disabled>请选择收款账户</option>
          <option v-for="item in receivingAccounts" :key="item.id" :value="item.id">{{ item.name }}</option>
        </select>
      </label>
      <p v-if="!receivingAccounts.length" class="ledger-muted ledger-span funding-hint">
        请先创建一个银行卡、支付余额或现金账户来收款。
      </p>
      <dl v-if="fundedBalance" class="ledger-span funding-summary" role="status">
        <div>
          <dt>{{ receivingAccount?.name }}余额</dt>
          <dd>{{ ledgerMoney(fundedBalance.before) }} → {{ ledgerMoney(fundedBalance.after) }}</dd>
        </div>
        <div>
          <dt>个人待还</dt>
          <dd class="ledger-expense">{{ ledgerMoney(fundedBalance.debt) }}</dd>
        </div>
      </dl>
    </template>
    <p v-else-if="isNewPersonalDebt" class="ledger-muted ledger-span funding-hint">只登记当日已有的欠款，收款账户余额不变。</p>
    <p v-if="errorMessage" class="ledger-error ledger-span" role="alert">{{ errorMessage }}</p>
    <div class="ledger-actions ledger-span">
      <button class="ledger-button" type="button" :disabled="busy" @click="emit('cancel')">取消</button>
      <button class="ledger-button ledger-button-primary" type="submit" :disabled="busy || (isFunded && !receivingAccounts.length)">
        {{ busy ? '保存中…' : account ? '保存账户' : isFunded ? '创建并记入借款' : '创建账户' }}
      </button>
    </div>
  </form>
</template>

<style scoped>
.funding-mode {
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
  color: var(--ink-soft);
  font-size: 0.87rem;
}

.funding-mode legend {
  padding: 0;
  margin-bottom: 0.22rem;
}

.funding-options label {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  min-height: var(--ledger-control);
  padding: 0.4rem 0.6rem;
  border: 1px solid var(--line-strong);
  border-radius: 8px;
  color: var(--ink);
  cursor: pointer;
}

.funding-options label:has(:checked) {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.funding-options input {
  flex: none;
  margin: 0;
  accent-color: var(--accent-deep);
}

.funding-hint {
  margin: 0;
  font-size: 0.87rem;
}

.currency-options {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}

.currency-options small {
  display: block;
}

.currency-hint {
  margin-top: 0.35rem;
}

@media (max-width: 540px) {
  .currency-options {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.funding-summary {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0.75rem;
  margin: 0;
  padding: 0.55rem 0.75rem;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
}

.funding-summary dt {
  color: var(--ink-soft);
  font-size: 0.82rem;
}

.funding-summary dd {
  margin: 0;
  overflow-wrap: anywhere;
  font-weight: 650;
}
</style>
