<script setup lang="ts">
defineProps<{ title: string; busy?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const element = ref<HTMLDialogElement | null>(null)
const titleId = useId()

onMounted(() => element.value?.showModal())
onBeforeUnmount(() => element.value?.close())
</script>

<template>
  <dialog
    ref="element"
    class="ledger-dialog"
    :aria-labelledby="titleId"
    @cancel.prevent="busy || emit('close')"
  >
    <header class="ledger-dialog-head">
      <h2 :id="titleId">{{ title }}</h2>
      <button class="ledger-button" type="button" :disabled="busy" @click="emit('close')">关闭</button>
    </header>
    <slot />
  </dialog>
</template>
