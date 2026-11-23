<script setup lang="ts">
import {
  COMMON_TIMEZONES,
  supportedTimezones,
  timeZoneOptionLabel,
  useWorldClock,
  worldClockErrorMessage,
} from '~/composables/useWorldClock'

const { zones, loading, loadError, addZone, deleteZone } = await useWorldClock()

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
  } catch (error: unknown) {
    actionError.value = worldClockErrorMessage(error, '移除时区失败，请稍后重试')
  } finally {
    deletingId.value = ''
  }
}
</script>

<template>
  <section id="world-clock" class="world-clock">
    <header class="head">
      <h2>世界时钟</h2>
      <span class="count">{{ zones.length }} / 12</span>
    </header>

    <form class="toolbar" @submit.prevent="submit">
      <label class="field">
        <span class="field-label">添加时区</span>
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
      </label>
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
        <p>选择一个时区添加到主页。</p>
      </div>
    </div>

    <div v-else class="clock-grid">
      <MarsWorldClockCard
        v-for="zone in zones"
        :key="zone.id"
        :zone="zone"
        :now="now"
        :removing="deletingId === zone.id"
        @remove="remove"
      />
    </div>
  </section>
</template>

<style scoped>
.world-clock {
  --clock-face: #fbfdfe;
  grid-column: 1 / -1;
  padding-top: clamp(1.8rem, 3.5vw, 3rem);
  scroll-margin-top: 1.5rem;
}

.head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 1rem;
  padding-bottom: 0.85rem;
  border-bottom: 1px solid var(--line-strong);
}

.head h2 {
  margin: 0;
  font-family: var(--font-display);
  font-size: clamp(1.7rem, 2.4vw, 2.2rem);
  font-weight: 400;
  letter-spacing: -0.04em;
  line-height: 1;
}

.count {
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.62rem;
  letter-spacing: 0.08em;
}

.toolbar {
  display: flex;
  align-items: flex-end;
  gap: 0.7rem;
  margin-top: 1rem;
  padding: 0.85rem 1rem;
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--paper-raised);
  flex-wrap: wrap;
}

.field {
  display: flex;
  flex: 1 1 18rem;
  flex-direction: column;
  gap: 0.18rem;
  min-width: 0;
}

.field-label {
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.52rem;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}

select {
  width: 100%;
  min-height: 36px;
  padding: 0.3rem 1.8rem 0.32rem 0.55rem;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
  background-color: var(--paper-raised);
  color: var(--ink);
  font: inherit;
  font-size: 0.72rem;
  cursor: pointer;
}

select:focus {
  border-color: var(--accent);
  outline: 0;
}

select:disabled {
  opacity: 0.55;
  cursor: default;
}

.add-button {
  min-height: 36px;
  padding: 0.42rem 0.82rem;
  font: inherit;
  font-size: 0.68rem;
  font-weight: 600;
  border: 1px solid var(--ink);
  border-radius: var(--radius-sm);
  background: var(--ink);
  color: var(--paper-raised);
  cursor: pointer;
  transition:
    border-color 160ms ease,
    background-color 160ms ease;
}

.add-button:hover:not(:disabled) {
  border-color: var(--accent);
  background: var(--accent);
}

.add-button:disabled {
  opacity: 0.45;
  cursor: default;
}

.clock-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: clamp(14px, 1.6vw, 22px);
  padding-top: clamp(1rem, 2vw, 1.6rem);
}

.empty {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 1.1rem;
  align-items: center;
  max-width: 42rem;
  padding: clamp(1.8rem, 4vw, 3rem) 0;
}

.empty-mark {
  margin: 0;
  color: var(--accent);
  font-family: var(--font-display);
  font-size: clamp(2.5rem, 5vw, 4rem);
  line-height: 1;
}

.empty h3 {
  margin: 0 0 0.25rem;
  font-family: var(--font-display);
  font-size: 1.35rem;
  font-weight: 400;
  letter-spacing: -0.025em;
}

.empty p:last-child {
  margin: 0;
  color: var(--muted);
  font-size: 0.72rem;
}

.state,
.error {
  margin: 0;
  padding: 0.9rem 0;
  font-size: 0.72rem;
}

.state {
  color: var(--muted);
}

.error {
  color: var(--danger);
  line-height: 1.55;
}

@media (max-width: 900px) {
  .clock-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 620px) {
  .toolbar {
    align-items: stretch;
    flex-direction: column;
  }

  .field {
    flex: 0 0 auto;
  }

  .add-button {
    width: 100%;
  }

  .clock-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
