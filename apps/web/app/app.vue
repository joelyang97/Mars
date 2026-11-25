<script setup lang="ts">
onMounted(() => {
  const raw = window.location.hash.slice(1)
  if (!raw) return
  try {
    const target = document.getElementById(decodeURIComponent(raw))
    if (target) requestAnimationFrame(() => target.scrollIntoView({ block: 'start' }))
  } catch {}
})
</script>

<template>
  <NuxtPage />
</template>
