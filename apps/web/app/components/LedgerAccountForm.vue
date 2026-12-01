<script setup lang="ts">
import type { LedgerAccount, LedgerAccountInput, LedgerPreset } from '~/utils/ledger'
import { ledgerError, ledgerMinorInput, ledgerPresets, parseLedgerMinor } from '~/utils/ledger'

const props = defineProps<{ today: string; defaultDate?: string; account?: LedgerAccount; incomeOnly?: boolean }>()
const emit = defineEmits<{ saved: [account: LedgerAccount]; cancel: []; busy: [value: boolean] }>()
const api = useLedger()
const name = ref(props.account?.name ?? '')
const preset = ref<LedgerPreset>(props.account?.preset ?? 'cash')
const openingDate = ref(props.account?.openingDate ?? props.defaultDate ?? props.today)
const amount = ref(props.account ? ledgerMinorInput(props.account.openingAmountMinor) : '0')
const isCredit = computed(() => ledgerPresets[preset.value].kind === 'credit')
const busy = ref(false)
const errorMessage = ref('')

async function save(): Promise<void> {
  if (busy.value) return
  const minor = parseLedgerMinor(amount.value)
  if (minor === null || (isCredit.value && minor < 0)) {
    errorMessage.value = isCredit.value ? '请输入零或正数的期初欠款，最多两位小数。' : '请输入期初余额，最多两位小数。'
    return
  }
  const input: Omit<LedgerAccountInput, 'preset'> = {
    name: name.value.trim() || ledgerPresets[preset.value].label,
    openingDate: openingDate.value,
    openingAmountMinor: minor,
  }
  busy.value = true
  errorMessage.value = ''
  emit('busy', true)
  try {
    const result = props.account
      ? await api.updateAccount(props.account.id, input)
      : await api.createAccount({ ...input, preset: preset.value })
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
    <label class="ledger-field">
      期初日期
      <input v-model="openingDate" type="date" :max="today" required :disabled="busy">
    </label>
    <label class="ledger-field">
      {{ isCredit ? '期初欠款（元）' : '期初余额（元）' }}
      <input v-model="amount" type="text" inputmode="decimal" required :disabled="busy">
    </label>
    <p v-if="errorMessage" class="ledger-error ledger-span" role="alert">{{ errorMessage }}</p>
    <div class="ledger-actions ledger-span">
      <button class="ledger-button" type="button" :disabled="busy" @click="emit('cancel')">取消</button>
      <button class="ledger-button ledger-button-primary" type="submit" :disabled="busy">
        {{ busy ? '保存中…' : account ? '保存账户' : '创建账户' }}
      </button>
    </div>
  </form>
</template>
