<template>
  <div class="gauge" :title="label">
    <div class="track" aria-hidden="true">
      <div class="fill" :style="{ width: `${pct}%`, background: tone }" />
    </div>
    <div class="meta">
      <span>{{ label }}</span>
      <span class="tabular">{{ display }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
const props = withDefaults(defineProps<{
  label: string
  value: number
  max?: number
  unit?: string
  warnAt?: number
}>(), { max: 100, unit: '', warnAt: 80 })

const pct = computed(() => Math.max(0, Math.min(100, (props.value / (props.max || 1)) * 100)))
const display = computed(() => `${Math.round(props.value)}${props.unit}`)
const tone = computed(() => pct.value >= props.warnAt ? 'var(--warn)' : 'var(--accent)')
</script>

<style scoped>
.gauge { display: flex; flex-direction: column; gap: 4px; min-width: 120px; }
.track { height: 6px; background: var(--surface-sunken); border-radius: 2px; overflow: hidden; }
.fill { height: 100%; border-radius: 2px; transition: width var(--duration-med) ease; }
.meta { display: flex; justify-content: space-between; font-size: 0.8rem; color: var(--muted); }
@media (prefers-reduced-motion: reduce) {
  .fill { transition: none; }
}
</style>
