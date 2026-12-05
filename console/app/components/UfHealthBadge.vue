<template>
  <span
    class="health-badge"
    :class="band"
    :title="tooltip"
  >
    <span class="dot" aria-hidden="true" />
    <span class="tabular">{{ score ?? '—' }}</span>
  </span>
</template>

<script setup lang="ts">
const props = defineProps<{
  score?: number | null
  quarantined?: boolean
  components?: Record<string, any>
}>()

const band = computed(() => {
  if (props.quarantined) return 'q'
  const s = props.score ?? 0
  if (s >= 80) return 'hi'
  if (s >= 50) return 'mid'
  return 'lo'
})

const tooltip = computed(() => {
  const parts = [`Score santé ${props.score ?? '—'}`]
  if (props.quarantined) parts.push('quarantaine')
  if (props.components) {
    for (const [k, v] of Object.entries(props.components)) parts.push(`${k}: ${v}`)
  }
  return parts.join(' · ')
})
</script>

<style scoped>
.health-badge {
  display: inline-flex; align-items: center; gap: 6px;
  padding: 2px 8px; border-radius: var(--radius);
  border: 1px solid var(--border); font-weight: 600; font-size: 0.85rem;
}
.dot { width: 8px; height: 8px; border-radius: 50%; background: var(--muted); }
.hi .dot { background: var(--ok); }
.mid .dot { background: var(--warn); }
.lo .dot, .q .dot { background: var(--err); }
.q { border-color: color-mix(in srgb, var(--err) 40%, var(--border)); }
</style>
