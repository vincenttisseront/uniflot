<template>
  <div class="uf-skel" :class="`uf-skel-${variant}`" :style="{ height }" aria-hidden="true" />
</template>

<script setup lang="ts">
withDefaults(defineProps<{
  variant?: 'line' | 'block' | 'table'
  height?: string
}>(), { variant: 'line', height: undefined })
</script>

<style scoped>
.uf-skel {
  border-radius: var(--radius);
  background: linear-gradient(90deg, var(--surface-sunken), var(--surface), var(--surface-sunken));
  background-size: 200% 100%;
  animation: uf-skel 1.2s ease-in-out infinite;
}
.uf-skel-line { height: 12px; margin: 8px 0; }
.uf-skel-block { height: 80px; }
.uf-skel-table { height: 160px; }
@keyframes uf-skel {
  0% { background-position: 100% 0; }
  100% { background-position: -100% 0; }
}
@media (prefers-reduced-motion: reduce) {
  .uf-skel { animation: none; }
}
</style>
