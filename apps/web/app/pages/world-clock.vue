<script setup lang="ts">
import {
  COMMON_TIMEZONES,
  supportedTimezones,
  timeZoneCity,
  timeZoneOptionLabel,
  useWorldClock,
  worldClockErrorMessage,
} from '~/composables/useWorldClock'

definePageMeta({ middleware: 'auth' })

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
  <div class="page">
    <div class="mars-shell">
      <header class="topbar">
        <div class="identity">
          <span class="brand">MARS</span>
          <span class="topbar-rule" aria-hidden="true"></span>
          <span class="mars-kicker">World clocks</span>
        </div>
        <nav class="actions" aria-label="页面导航">
          <NuxtLink class="btn" to="/">主页 ↗</NuxtLink>
          <NuxtLink class="btn" to="/rss">订阅</NuxtLink>
        </nav>
      </header>

      <section class="page-head">
        <div class="page-title">
          <p class="mars-kicker">03 / Time</p>
          <h1>世界时钟</h1>
          <p class="lede">把不同城市的此刻并排放好。<br>每一只表盘，都按当地时区与夏令时走动。</p>
        </div>
      </section>

      <section class="workspace">
        <header class="add-bar">
          <div class="add-copy">
            <p class="mars-kicker">{{ zones.length }} / 12 clocks</p>
            <p class="add-title">添加一个时区</p>
          </div>

          <form class="add-form" @submit.prevent="submit">
            <label class="field">
              <span class="field-label">IANA 时区</span>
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
        </header>

        <p v-if="loadError" class="error" role="alert">{{ loadError }}</p>
        <p v-if="actionError" class="error" role="alert">{{ actionError }}</p>

        <p v-if="loading && zones.length === 0 && !loadError" class="state">正在校准时钟…</p>

        <section v-else-if="zones.length === 0 && !loadError" class="empty">
          <p class="empty-mark" aria-hidden="true">◷</p>
          <div>
            <h2>还没有时钟</h2>
            <p>从上方选择一个时区。习惯看哪里，就把那里的此刻放在这里。</p>
          </div>
        </section>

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

      <footer class="footer">
        <span>MARS / WORLD CLOCKS</span>
        <span>Every second, somewhere.</span>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.page {
  --paper: #f3f6f8;
  --paper-raised: #ffffff;
  --paper-deep: #e8eef1;
  --ink: #1d2a30;
  --ink-soft: #52636b;
  --muted: #81919a;
  --line: #dfe6ea;
  --line-strong: #c2cfd6;
  --accent: #2f7f96;
  --accent-deep: #1f6075;
  --accent-soft: #dceef3;
  --radius-md: 16px;
  --radius-sm: 9px;
  --shadow-soft: none;
  --clock-display: var(--font-sans);
  --clock-face: #fbfdfe;
  min-height: 100dvh;
  padding: clamp(20px, 3.8vw, 52px) clamp(16px, 4vw, 56px) 56px;
  background: var(--paper);
}

.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  padding-bottom: 1.1rem;
  border-bottom: 1px solid var(--line);
  flex-wrap: wrap;
}

.identity,
.actions {
  display: flex;
  align-items: center;
  gap: 0.9rem;
}

.brand {
  font-family: var(--font-display);
  font-size: 1.52rem;
  letter-spacing: 0.2em;
  line-height: 1;
}

.topbar-rule {
  width: 3.5rem;
  height: 1px;
  background: var(--line-strong);
}

.actions {
  gap: 0.55rem;
  flex-wrap: wrap;
}

.btn {
  padding: 0.42rem 0;
  border-bottom: 1px solid transparent;
  color: var(--ink-soft);
  font-size: 0.7rem;
  font-weight: 600;
  text-decoration: none;
  transition:
    color 160ms ease,
    border-color 160ms ease;
}

.btn:hover {
  border-bottom-color: var(--accent);
  color: var(--accent);
}

.page-head {
  padding: clamp(2.4rem, 6vw, 4.5rem) 0 clamp(1.8rem, 3.6vw, 2.8rem);
}

.page-title {
  min-width: 0;
}

.page-head h1 {
  margin: 0.7rem 0 0.85rem;
  font-family: var(--clock-display);
  font-size: clamp(3rem, 5.4vw, 5.2rem);
  font-weight: 400;
  letter-spacing: -0.055em;
  line-height: 0.94;
}

.lede {
  max-width: 32rem;
  margin: 0;
  color: var(--ink-soft);
  font-size: 0.9rem;
  line-height: 1.8;
}

.workspace {
  padding-top: 0.2rem;
}

.add-bar {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 1.5rem;
  padding: 1rem 1.1rem 1.08rem;
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--paper-raised);
  flex-wrap: wrap;
}

.add-copy {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
}

.add-title {
  margin: 0;
  font-family: var(--font-display);
  font-size: 1.35rem;
  letter-spacing: -0.025em;
}

.add-form {
  display: flex;
  align-items: flex-end;
  gap: 0.7rem;
  flex-wrap: wrap;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 0.18rem;
}

.field-label {
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.52rem;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}

select {
  width: min(68vw, 20rem);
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
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 268px), 1fr));
  gap: clamp(14px, 1.6vw, 22px);
  padding-top: clamp(1rem, 2vw, 1.6rem);
}

.empty {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 1.4rem;
  align-items: center;
  max-width: 42rem;
  padding: clamp(2.4rem, 6vw, 4.5rem) 0;
}

.empty-mark {
  margin: 0;
  color: var(--accent);
  font-family: var(--font-display);
  font-size: clamp(3.2rem, 7vw, 5.2rem);
  line-height: 1;
}

.empty h2 {
  margin: 0 0 0.35rem;
  font-family: var(--font-display);
  font-size: 1.6rem;
  font-weight: 400;
  letter-spacing: -0.03em;
}

.empty p:last-child {
  margin: 0;
  color: var(--muted);
  font-size: 0.76rem;
  line-height: 1.7;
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

.footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  margin-top: clamp(4rem, 8vw, 7rem);
  padding-top: 1rem;
  border-top: 1px solid var(--line);
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.58rem;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}

@media (max-width: 760px) {
  .add-bar {
    align-items: flex-start;
  }

  .add-form {
    width: 100%;
  }

  .field {
    flex: 1;
    min-width: 0;
  }

  select {
    width: 100%;
  }
}

@media (max-width: 560px) {
  .page {
    padding-inline: 14px;
  }

  .topbar-rule {
    display: none;
  }

  .page-head h1 {
    font-size: clamp(2.8rem, 14vw, 4.2rem);
  }

  .add-form {
    align-items: stretch;
    flex-direction: column;
  }

  .add-button {
    width: 100%;
  }

  .clock-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .footer {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
