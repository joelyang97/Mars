<script setup lang="ts">
import type { ImportSource } from '~/utils/ledger-statement'
import { importSources } from '~/utils/ledger-statement'

const props = withDefaults(defineProps<{
  source?: ImportSource | 'auto'
  password?: string
  multiple?: boolean
  disabled?: boolean
  heading?: string
}>(), {
  source: 'wechat',
  password: '',
  multiple: false,
  disabled: false,
  heading: '选择账单来源',
})

const emit = defineEmits<{
  'update:source': [value: ImportSource | 'auto']
  'update:password': [value: string]
  'sourceChange': []
  'selectFiles': [files: File[]]
}>()

const inputKey = ref(0)

const activeSourceInfo = computed(() => (props.source !== 'auto' ? importSources[props.source] : undefined))
const acceptValue = computed(() => activeSourceInfo.value?.accept ?? '.csv,.xlsx,.pdf')

function onSourceChange(event: Event): void {
  if (!(event.target instanceof HTMLSelectElement)) return
  emit('update:source', event.target.value as ImportSource | 'auto')
  emit('sourceChange')
  inputKey.value++
}

function onFileChange(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  const list = event.target.files ? Array.from(event.target.files) : []
  emit('selectFiles', list)
  if (props.multiple) {
    event.target.value = ''
  }
}

function onPasswordInput(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  emit('update:password', event.target.value)
}
</script>

<template>
  <div class="picker-card ledger-stack">
    <h2>{{ heading }}</h2>
    <label class="ledger-field picker-field">
      {{ multiple ? '账单渠道（默认按文件自动识别）' : '渠道' }}
      <select :value="source" :disabled="disabled" @change="onSourceChange">
        <option v-if="multiple" value="auto">自动识别渠道（支持混选多个文件）</option>
        <option v-for="(item, key) in importSources" :key="key" :value="key">{{ item.label }}</option>
      </select>
    </label>
    <p v-if="activeSourceInfo" class="ledger-muted">{{ activeSourceInfo.guide }}</p>
    <p v-else class="ledger-muted">支持一次选择或连续追加多份账单：支付宝 CSV、微信 XLSX/CSV、京东金融 CSV、工商银行 CSV、交通银行 PDF。</p>
    <label class="ledger-field picker-field">
      {{ multiple ? '选择或追加账单文件（可多选）' : '选择账单文件' }}
      <input
        :key="`${source}-${inputKey}`"
        type="file"
        :accept="acceptValue"
        :multiple="multiple"
        :disabled="disabled"
        @change="onFileChange"
      >
    </label>
    <label v-if="!multiple && source === 'bocom'" class="ledger-field picker-field">
      PDF 打开密码（如有）
      <input :value="password" type="password" autocomplete="off" :disabled="disabled" @input="onPasswordInput">
    </label>
  </div>
</template>

<style scoped>
.picker-card {
  min-width: 0;
  padding: clamp(0.8rem, 2.6vw, 1.1rem);
  border: 1px solid var(--line);
  border-radius: var(--ledger-radius);
  background: var(--paper-raised);
}
.picker-card :is(h2, p) {
  margin: 0;
  overflow-wrap: anywhere;
}
.picker-card h2 {
  font-family: var(--font-display);
  font-size: 1.18rem;
}
.picker-field {
  max-width: 30rem;
}
</style>
