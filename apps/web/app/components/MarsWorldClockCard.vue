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
</script>

<template>
  <article class="clock-card">
    <svg class="face" viewBox="0 0 200 200" aria-hidden="true">
      <circle class="bezel" cx="100" cy="100" r="97" />
      <line
        v-for="tick in 12"
        :key="tick"
        class="tick"
        x1="100"
        y1="9"
        x2="100"
        y2="18"
        :transform="'rotate(' + (tick - 1) * 30 + ' 100 100)'"
      />
      <line class="hand hour" x1="100" y1="108" x2="100" y2="53" :transform="'rotate(' + hourAngle + ' 100 100)'" />
      <line class="hand minute" x1="100" y1="112" x2="100" y2="32" :transform="'rotate(' + minuteAngle + ' 100 100)'" />
      <line class="hand second" x1="100" y1="120" x2="100" y2="24" :transform="'rotate(' + secondAngle + ' 100 100)'" />
      <circle class="pin-ring" cx="100" cy="100" r="4.8" />
      <circle class="pin" cx="100" cy="100" r="2.3" />
    </svg>
    <div class="identity">
      <h3 :title="zone.timezone">{{ city }}</h3>
      <p>{{ offset || '—' }}</p>
    </div>
    <time v-if="reading" :datetime="reading.timestamp">
      {{ reading.time }}
      <span>{{ reading.date }}</span>
    </time>
    <span v-else class="pending">--:--:--</span>
    <button
      type="button"
      class="remove"
      :disabled="removing"
      :aria-label="'移除 ' + city + ' 时区'"
      @click="emit('remove', zone.id)"
    >{{ removing ? '…' : '×' }}</button>
  </article>
</template>

<style scoped>
.clock-card {
  display: grid;
  grid-template-columns: 56px minmax(0, 1fr) auto 32px;
  align-items: center;
  gap: 14px;
  padding: 12px 0 12px 6px;
}

.clock-card:not(:last-child) {
  border-bottom: 1px solid var(--line);
}

.face {
  display: block;
  width: 100%;
}

.bezel {
  fill: var(--paper-raised);
  stroke: var(--muted);
  stroke-width: 2.5;
}

.tick {
  stroke-linecap: round;
  stroke: var(--ink-soft);
  stroke-width: 3;
}

.hand {
  stroke-linecap: round;
}

.hand.hour {
  stroke: var(--ink);
  stroke-width: 8;
}

.hand.minute {
  stroke: var(--ink-soft);
  stroke-width: 5;
}

.hand.second {
  stroke: var(--accent);
  stroke-width: 2.8;
}

.pin-ring {
  fill: var(--paper-raised);
  stroke: var(--accent);
  stroke-width: 1.2;
}

.pin {
  fill: var(--accent);
}

h3 {
  overflow: hidden;
  margin: 0;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 1.0625rem;
  font-weight: 600;
}

time,
.pending {
  font-family: var(--font-display);
  font-size: 1.375rem;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  line-height: 1.25;
  text-align: right;
}

.identity p,
time span {
  display: block;
  margin: 0;
  color: var(--ink-soft);
  font-family: var(--font-sans);
  font-size: 0.875rem;
  font-weight: 400;
  line-height: 1.5;
}

.remove {
  width: 32px;
  height: 36px;
  border: none;
  background: transparent;
  color: var(--ink-soft);
  font-size: 1.25rem;
  cursor: pointer;
}

.remove:hover {
  color: var(--danger);
}

@media (max-width: 420px) {
  .clock-card {
    grid-template-columns: 44px minmax(0, 1fr) auto 32px;
    gap: 6px;
    padding-left: 0;
  }

  time,
  .pending {
    font-size: 1.125rem;
  }

  .identity p,
  time span {
    font-size: 0.75rem;
  }
}
</style>
