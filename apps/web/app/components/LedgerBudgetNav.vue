<template>
  <nav class="budget-subnav" aria-label="预算子视图">
    <NuxtLink to="/ledger/budget" exact-active-class="active">预算执行</NuxtLink>
    <NuxtLink to="/ledger/budget/plan" exact-active-class="active">预算计划</NuxtLink>
    <NuxtLink to="/ledger/budget/review" exact-active-class="active">预算复盘</NuxtLink>
  </nav>
</template>

<style scoped>
.budget-subnav {
  display: inline-flex;
  padding: 4px;
  border-radius: 10px;
  background: var(--paper-deep, #e8eef1);
  border: 1px solid var(--line);
  margin-bottom: 1.25rem;
}
.budget-subnav a {
  padding: 0.42rem 1rem;
  border-radius: 7px;
  color: var(--ink-soft);
  font-weight: 600;
  text-decoration: none;
  font-size: 0.9rem;
}
.budget-subnav a.active {
  background: var(--paper-raised);
  color: var(--accent-deep);
  box-shadow: 0 1px 2px rgba(29, 42, 48, 0.08);
}
</style>
