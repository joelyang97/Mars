<script setup lang="ts">
import {
  COMMON_TIMEZONES,
  supportedTimezones,
  timeZoneOptionLabel,
  useWorldClock,
  worldClockErrorMessage,
} from '~/composables/useWorldClock'

const { zones, loading, loadError, addZone, deleteZone } = await useWorldClock()

const previewLimit = 4
const expanded = ref(false)
const adding = ref(false)
const visibleZones = computed(() => expanded.value ? zones.value : zones.value.slice(0, previewLimit))

const selectedTimezone = ref<string>('Asia/Shanghai')
const allTimezones = ref<string[]>([...COMMON_TIMEZONES])
const submitting = ref(false)
const deletingId = ref('')
const actionError = ref('')
const now = ref<Date | null>(null)
let timer: ReturnType<typeof setInterval> | undefined

onMounted(() => {
  now.value = new Date()
  timer = setInterval(() => {
    now.value = new Date()
  }, 1000)

  const supported = supportedTimezones()
  if (supported.length) {
    allTimezones.value = Array.from(new Set<string>([...COMMON_TIMEZONES, ...supported]))
  }
})

onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
})

const existing = computed<Set<string>>(() => new Set(zones.value.map(zone => zone.timezone)))
const available = computed<string[]>(() =>
  allTimezones.value.filter(timezone => !existing.value.has(timezone)),
)
const commonChoices = computed<string[]>(() =>
  COMMON_TIMEZONES.filter(timezone => !existing.value.has(timezone)),
)
const moreChoices = computed<string[]>(() =>
  available.value
    .filter(timezone => !(COMMON_TIMEZONES as readonly string[]).includes(timezone))
    .sort((a, b) => a.localeCompare(b, 'en')),
)
const atLimit = computed<boolean>(() => zones.value.length >= 12)

watch(
  available,
  (list) => {
    if (!list.includes(selectedTimezone.value)) {
      selectedTimezone.value = list[0] ?? ''
    }
  },
  { immediate: true },
)

async function submit(): Promise<void> {
  if (!selectedTimezone.value || submitting.value || atLimit.value) return
  actionError.value = ''
  submitting.value = true
  try {
    await addZone(selectedTimezone.value)
    adding.value = false
    expanded.value = zones.value.length > previewLimit
  } catch (error: unknown) {
    actionError.value = worldClockErrorMessage(error, '添加时区失败，请稍后重试')
  } finally {
    submitting.value = false
  }
}

async function remove(id: string): Promise<void> {
  if (deletingId.value) return
  actionError.value = ''
  deletingId.value = id
  try {
    await deleteZone(id)
    if (zones.value.length <= previewLimit) expanded.value = false
  } catch (error: unknown) {
    actionError.value = worldClockErrorMessage(error, '移除时区失败，请稍后重试')
  } finally {
    deletingId.value = ''
  }
}
</script>

<template>
  <section id="world-clock" class="dashboard-panel world-clock">
    <header class="dashboard-heading">
      <h2>世界时钟</h2>
      <span class="count">
        <template v-if="visibleZones.length < zones.length">{{ visibleZones.length }} / </template>
        {{ zones.length }} 个
      </span>
      <button
        class="toggle"
        type="button"
        :disabled="atLimit || submitting"
        :aria-expanded="adding"
        @click="adding = !adding"
      >
        {{ atLimit ? '已达 12 个上限' : adding ? '取消' : '＋ 添加时区' }}
      </button>
    </header>

    <form v-if="adding" class="toolbar" @submit.prevent="submit">
      <select
        v-model="selectedTimezone"
        :disabled="submitting || atLimit || available.length === 0"
        aria-label="选择要添加的时区"
      >
        <option value="" disabled>{{ atLimit ? '已达到 12 个时区上限' : '选择时区' }}</option>
        <optgroup label="常用时区">
          <option v-for="timezone in commonChoices" :key="timezone" :value="timezone">
            {{ timeZoneOptionLabel(timezone) }}
          </option>
        </optgroup>
        <optgroup label="全部时区">
          <option v-for="timezone in moreChoices" :key="timezone" :value="timezone">
            {{ timeZoneOptionLabel(timezone) }}
          </option>
        </optgroup>
      </select>
      <button type="submit" class="add-button" :disabled="submitting || atLimit || !selectedTimezone">
        {{ submitting ? '添加中…' : '添加 ↗' }}
      </button>
    </form>

    <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>
    <p v-if="actionError" class="error" role="alert">{{ actionError }}</p>

    <p v-if="loading && zones.length === 0 && !loadError" class="state">正在校准时钟…</p>

    <div v-else-if="zones.length === 0 && !loadError" class="empty">
      <p class="empty-mark" aria-hidden="true">◷</p>
      <div>
        <h3>还没有时钟</h3>
        <p>点击「添加时区」选择城市。</p>
      </div>
    </div>

    <div v-else class="clock-grid">
      <MarsWorldClockCard
        v-for="zone in visibleZones"
        :key="zone.id"
        :zone="zone"
        :now="now"
        :removing="deletingId === zone.id"
        @remove="remove"
      />
    </div>
    <button
      v-if="zones.length > previewLimit"
      type="button"
      class="expand"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
    >
      {{ expanded ? '收起' : `展开全部（${zones.length}）` }}
    </button>
  </section>
</template>

<style scoped>
.world-clock {
  display: flex;
  flex-direction: column;
  scroll-margin-top: 1rem;
}

.count {
  margin-right: auto;
  color: var(--ink-soft);
  font-size: 0.875rem;
  font-variant-numeric: tabular-nums;
}

button,
select {
  min-height: 34px;
  padding: 4px 12px;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
  background: var(--paper-raised);
  font-size: 0.875rem;
  color: var(--ink);
  cursor: pointer;
}

button:hover:not(:disabled) {
  background: var(--accent-soft);
  color: var(--accent-deep);
}

button:disabled {
  opacity: 0.6;
  cursor: default;
}

.toolbar {
  display: flex;
  gap: 8px;
  margin-bottom: 8px;
}

select {
  flex: 1;
  min-width: 0;
}

.add-button {
  border-color: var(--accent);
  background: var(--accent);
  color: white;
}

.clock-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
}

.expand {
  align-self: center;
  margin-top: auto;
  border: none;
  color: var(--accent-deep);
  font-weight: 600;
}

.expand::after {
  content: '';
  display: inline-block;
  width: 8px;
  height: 8px;
  margin: 0 4px 3px 8px;
  border-right: 1.5px solid;
  border-bottom: 1.5px solid;
  transform: rotate(45deg);
}

.expand[aria-expanded="true"]::after {
  transform: translateY(4px) rotate(225deg);
}

.empty,
.state {
  margin: auto;
  padding: 24px 0;
  text-align: center;
  color: var(--ink-soft);
  font-size: 0.875rem;
}

.empty p,
.empty h3 {
  margin: 0;
}

.empty-mark {
  font-size: 2.5rem;
  color: var(--accent);
}

.error {
  margin: 0 0 8px;
  color: var(--danger);
  font-size: 0.875rem;
}

@media (min-width: 768px) and (max-width: 1099px) {
  .clock-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 24px;
  }
}
</style>
