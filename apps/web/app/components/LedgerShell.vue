<script setup lang="ts">
defineProps<{ title: string }>()
</script>

<template>
  <div class="mars-page ledger-page">
    <div class="mars-shell">
      <MarsTopbar>
        <nav aria-label="记账导航" class="mars-topbar-nav">
          <NuxtLink class="mars-topbar-link" to="/ledger" exact-active-class="is-active">流水</NuxtLink>
          <NuxtLink class="mars-topbar-link" to="/ledger/budget" active-class="is-active">预算</NuxtLink>
          <NuxtLink class="mars-topbar-link" to="/ledger/reports" exact-active-class="is-active">统计</NuxtLink>
          <NuxtLink class="mars-topbar-link" to="/ledger/assets" active-class="is-active">资产</NuxtLink>
          <NuxtLink class="mars-topbar-link" to="/ledger/accounts" exact-active-class="is-active">账户与分类</NuxtLink>
        </nav>
      </MarsTopbar>
      <main>
        <div class="mars-hero ledger-heading">
          <h1>{{ title }}</h1>
          <slot name="action" />
        </div>
        <slot />
      </main>
    </div>
  </div>
</template>
