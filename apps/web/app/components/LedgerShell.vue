<script setup lang="ts">
defineProps<{ title: string }>()
</script>

<template>
  <div class="ledger-page">
    <div class="ledger-shell">
      <header class="ledger-top">
        <NuxtLink to="/" class="ledger-brand" aria-label="MARS 主页">MARS</NuxtLink>
        <nav aria-label="记账导航" class="ledger-nav">
          <NuxtLink to="/ledger" exact-active-class="ledger-current">流水</NuxtLink>
          <NuxtLink to="/ledger/budget" exact-active-class="ledger-current">预算</NuxtLink>
          <NuxtLink to="/ledger/reports" exact-active-class="ledger-current">统计</NuxtLink>
          <NuxtLink to="/ledger/assets" active-class="ledger-current">资产</NuxtLink>
          <NuxtLink to="/ledger/accounts" exact-active-class="ledger-current">账户与分类</NuxtLink>
        </nav>
      </header>
      <main>
        <div class="ledger-heading">
          <h1>{{ title }}</h1>
          <slot name="action" />
        </div>
        <slot />
      </main>
    </div>
  </div>
</template>
