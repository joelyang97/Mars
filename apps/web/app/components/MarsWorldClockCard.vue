<script setup lang="ts">
import type { ClockReading, WorldClockZone } from '~/composables/useWorldClock'
import { readClock, timeZoneCity, timeZoneOffsetLabel } from '~/composables/useWorldClock'

const props = defineProps<{
  zone: WorldClockZone
  now: Date | null
  removing: boolean
}>()

const emit = defineEmits<{
  remove: [id: string]
}>()

const reading = computed<ClockReading | null>(
  () => (props.now ? readClock(props.now, props.zone.timezone) : null),
)
const city = computed<string>(() => timeZoneCity(props.zone.timezone))
const offset = computed<string>(() => (props.now ? timeZoneOffsetLabel(props.zone.timezone, props.now) : ''))

const hourAngle = computed<number>(() => {
  const value = reading.value
  if (!value) return 0
  return ((value.hour % 12) + value.minute / 60) * 30
})
const minuteAngle = computed<number>(() => {
  const value = reading.value
  if (!value) return 0
  return (value.minute + value.second / 60) * 6
})
const secondAngle = computed<number>(() => (reading.value ? reading.value.second * 6 : 0))

const ariaLabel = computed<string>(() => {
  const value = reading.value
  return value ? city.value + ' ' + value.display : city.value + ' 时间加载中'
})
</script>

<template>
  <article class="clock-card">
    <header class="card-head">
      <div class="identity">
        <h2>{{ city }}</h2>
        <p class="timezone">{{ zone.timezone }}</p>
      </div>
      <button
        type="button"
        class="remove"
        :disabled="removing"
        :aria-label="'移除 ' + city + ' 时区'"
        @click="emit('remove', zone.id)"
      >
        {{ removing ? '移除中…' : '移除' }}
      </button>
    </header>

    <div class="face-wrap">
      <svg class="face" viewBox="0 0 200 200" role="img" :aria-label="ariaLabel">
        <circle class="bezel" cx="100" cy="100" r="97" />
        <circle class="dial" cx="100" cy="100" r="88" />
        <line
          v-for="tick in 60"
          :key="tick"
          class="tick"
          :class="{ major: tick % 5 === 1 }"
          x1="100"
          y1="9"
          x2="100"
          :y2="tick % 5 === 1 ? 16 : 14"
          :transform="'rotate(' + (tick - 1) * 6 + ' 100 100)'"
        />
        <text class="numeral" x="100" y="35">12</text>
        <text class="numeral" x="168" y="105">3</text>
        <text class="numeral" x="100" y="176">6</text>
        <text class="numeral" x="32" y="105">9</text>
        <line class="hand hour" x1="100" y1="108" x2="100" y2="53" :transform="'rotate(' + hourAngle + ' 100 100)'" />
        <line class="hand minute" x1="100" y1="112" x2="100" y2="32" :transform="'rotate(' + minuteAngle + ' 100 100)'" />
        <line class="hand second" x1="100" y1="120" x2="100" y2="24" :transform="'rotate(' + secondAngle + ' 100 100)'" />
        <circle class="pin-ring" cx="100" cy="100" r="4.8" />
        <circle class="pin" cx="100" cy="100" r="2.3" />
      </svg>
      <p v-if="offset" class="offset">{{ offset }}</p>
    </div>

    <div class="readout">
      <p v-if="reading" class="stamp">
        <time :datetime="reading.timestamp">{{ reading.display }}</time>
      </p>
      <p v-else class="stamp pending">---- -- -- -- -- --</p>
    </div>
  </article>
</template>

<style scoped>
.clock-card {
  display: flex;
  flex-direction: column;
  gap: 1rem;
  min-width: 0;
  padding: clamp(16px, 1.8vw, 24px);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--paper-raised);
  box-shadow: var(--shadow-soft);
  transition:
    border-color 160ms ease,
    box-shadow 160ms ease;
}

.card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 1rem;
  padding-bottom: 0.75rem;
  border-bottom: 1px solid var(--line);
}

.identity {
  min-width: 0;
}

h2 {
  margin: 0;
  overflow: hidden;
  font-family: var(--clock-display, var(--font-display));
  font-size: clamp(1.55rem, 2.2vw, 2rem);
  font-weight: 400;
  letter-spacing: -0.035em;
  line-height: 1.1;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.timezone {
  margin: 0.22rem 0 0;
  overflow: hidden;
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.56rem;
  letter-spacing: 0.06em;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.remove {
  flex: none;
  padding: 0.18rem 0;
  font: inherit;
  font-size: 0.62rem;
  border: 0;
  border-bottom: 1px solid transparent;
  border-radius: 0;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
  transition:
    border-color 160ms ease,
    color 160ms ease;
}

.remove:hover:not(:disabled) {
  border-bottom-color: var(--danger);
  color: var(--danger);
}

.remove:disabled {
  opacity: 0.5;
  cursor: default;
}

.face-wrap {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.45rem;
  padding: 0.35rem 0 0.15rem;
}

.face {
  display: block;
  width: min(72%, 188px);
  height: auto;
  filter: drop-shadow(0 12px 20px rgba(58, 45, 30, 0.07));
}

.bezel {
  fill: var(--paper);
  stroke: var(--line-strong);
  stroke-width: 1.2;
}

.dial {
  fill: var(--clock-face, #fcf9f2);
  stroke: var(--line);
  stroke-width: 1;
}

.tick {
  stroke: var(--line);
  stroke-linecap: round;
  stroke-width: 0.8;
}

.tick.major {
  stroke: var(--ink-soft);
  stroke-width: 1.8;
}

.numeral {
  fill: var(--ink-soft);
  font-family: var(--font-display);
  font-size: 11px;
  text-anchor: middle;
}

.hand {
  stroke-linecap: round;
}

.hand.hour {
  stroke: var(--ink);
  stroke-width: 5;
}

.hand.minute {
  stroke: var(--ink-soft);
  stroke-width: 2.6;
}

.hand.second {
  stroke: var(--accent);
  stroke-width: 1.15;
}

.pin-ring {
  fill: var(--paper-raised);
  stroke: var(--accent);
  stroke-width: 1.2;
}

.pin {
  fill: var(--accent);
}

.offset {
  margin: 0;
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.55rem;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

.readout {
  padding-top: 0.8rem;
  border-top: 1px solid var(--line);
  text-align: center;
}

.stamp {
  margin: 0;
  color: var(--ink);
  font-family: var(--font-mono);
  font-size: clamp(0.94rem, 1.5vw, 1.12rem);
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  letter-spacing: 0.015em;
  line-height: 1.3;
  white-space: nowrap;
}

.stamp.pending {
  color: var(--muted);
  font-weight: 400;
}

@media (max-width: 420px) {
  .stamp {
    font-size: 0.88rem;
  }
}
</style>
