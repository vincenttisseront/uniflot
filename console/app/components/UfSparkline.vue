<template>
  <svg class="spark" :viewBox="`0 0 ${w} ${h}`" role="img" :aria-label="label">
    <polyline
      fill="none"
      :stroke="color"
      stroke-width="1.5"
      stroke-linejoin="round"
      stroke-linecap="round"
      :points="points"
    />
  </svg>
</template>

<script setup lang="ts">
const props = withDefaults(defineProps<{
  values?: number[]
  label?: string
  color?: string
  w?: number
  h?: number
}>(), {
  values: () => [],
  label: 'sparkline',
  color: 'var(--accent-cyan)',
  w: 120,
  h: 28,
})

const points = computed(() => {
  const vals = props.values.length ? props.values : [0, 0]
  const max = Math.max(...vals, 1)
  const min = Math.min(...vals, 0)
  const span = max - min || 1
  return vals.map((v, i) => {
    const x = (i / Math.max(vals.length - 1, 1)) * props.w
    const y = props.h - ((v - min) / span) * (props.h - 4) - 2
    return `${x},${y}`
  }).join(' ')
})
</script>

<style scoped>
.spark { width: 120px; height: 28px; display: block; }
@media (prefers-reduced-motion: reduce) {
  .spark { opacity: 0.9; }
}
</style>
