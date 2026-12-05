<template>
  <span class="env-chip" :class="tone" :title="`Environnement : ${label}`">
    <span class="dot" aria-hidden="true" />
    {{ label }}
  </span>
</template>

<script setup lang="ts">
const props = defineProps<{ env?: string | null }>()
const label = computed(() => props.env || '—')
const tone = computed(() => {
  const e = (props.env || '').toLowerCase()
  if (e.includes('prod')) return 'prod'
  if (e.includes('lab') || e.includes('demo') || e.includes('démo')) return 'lab'
  return 'neutral'
})
</script>

<style scoped>
.env-chip {
  display: inline-flex; align-items: center; gap: 6px;
  padding: 4px 10px; border-radius: var(--radius);
  border: 1px solid var(--border); font-size: 0.82rem; font-weight: 600;
  background: var(--surface);
}
.dot { width: 8px; height: 8px; border-radius: 50%; background: var(--muted); }
.env-chip.prod { border-color: color-mix(in srgb, var(--err) 40%, var(--border)); color: var(--err); }
.env-chip.prod .dot { background: var(--err); }
.env-chip.lab { border-color: color-mix(in srgb, var(--accent-amber) 45%, var(--border)); color: var(--warn); }
.env-chip.lab .dot { background: var(--warn); }
</style>
