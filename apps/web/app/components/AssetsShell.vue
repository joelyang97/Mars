<script setup lang="ts">
const props = defineProps<{ title: string }>()
const route = useRoute()
const router = useRouter()
const { hidden, toggle } = useAssetPrivacy()

const tabs = [
  { label: '概览', path: '/ledger/assets' },
  { label: '应收与负债', path: '/ledger/assets/debts' },
  { label: '投资', path: '/ledger/assets/investments' },
  { label: '实物资产', path: '/ledger/assets/physical' },
  { label: '财务健康', path: '/ledger/assets/health' },
  { label: '汇率管理', path: '/ledger/assets/fx' },
]

function onSelectTab(event: Event): void {
  const target = event.target as HTMLSelectElement
  if (target.value && target.value !== route.path) {
    void router.push(target.value)
  }
}
</script>

<template>
  <LedgerShell :title="props.title">
    <template #action>
      <div class="ledger-actions assets-header-actions">
        <select
          class="assets-mobile-nav"
          aria-label="切换资产子页"
          :value="route.path"
          @change="onSelectTab"
        >
          <option v-for="tab in tabs" :key="tab.path" :value="tab.path">{{ tab.label }}</option>
        </select>
        <button
          class="ledger-button"
          type="button"
          :aria-pressed="hidden"
          :aria-label="hidden ? '显示金额' : '隐藏金额'"
          @click="toggle"
        >
          {{ hidden ? '👁 显示金额' : '🙈 隐藏金额' }}
        </button>
        <slot name="action" />
      </div>
    </template>

    <nav aria-label="资产子导航" class="assets-subnav">
      <NuxtLink
        v-for="tab in tabs"
        :key="tab.path"
        :to="tab.path"
        exact-active-class="assets-subnav-current"
      >
        {{ tab.label }}
      </NuxtLink>
    </nav>

    <slot />
  </LedgerShell>
</template>

<style scoped>
.assets-subnav {
  display: flex;
  flex-wrap: wrap;
  gap: 0.45rem;
  margin-bottom: 1.25rem;
  padding-bottom: 0.65rem;
  border-bottom: 1px solid var(--line);
}

.assets-subnav a {
  padding: 0.35rem 0.75rem;
  border: 1px solid transparent;
  border-radius: 999px;
  color: var(--ink-soft);
  font-size: 0.9rem;
  font-weight: 600;
  text-decoration: none;
}

.assets-subnav a:hover {
  color: var(--accent-deep);
  background: var(--paper-deep);
}

.assets-subnav .assets-subnav-current {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent-deep);
}

.assets-mobile-nav {
  display: none;
  min-height: var(--ledger-control);
  padding: 0.35rem 0.6rem;
  border: 1px solid var(--line-strong);
  border-radius: 8px;
  background: var(--paper-raised);
  color: var(--ink);
  font-weight: 600;
}

@media (max-width: 640px) {
  .assets-subnav {
    display: none;
  }

  .assets-mobile-nav {
    display: inline-block;
  }
}
</style>
