<template>
  <nav v-if="segments.length" class="link-path" aria-label="Chemin de liaison">
    <ol>
      <li v-for="(segment, i) in segments" :key="`${segment.label}-${i}`">
        <NuxtLink v-if="segment.to" :to="segment.to">{{ segment.label }}</NuxtLink>
        <span v-else>{{ segment.label }}</span>
        <span v-if="i < segments.length - 1" class="sep" aria-hidden="true">→</span>
      </li>
    </ol>
  </nav>
</template>

<script setup lang="ts">
defineProps<{ segments: { label: string; to?: string }[] }>()
</script>

<style scoped>
.link-path { margin: 0 0 12px; }
.link-path ol { list-style: none; display: flex; flex-wrap: wrap; gap: 6px; margin: 0; padding: 0; }
.link-path li { display: inline-flex; align-items: center; gap: 6px; color: var(--text); }
.link-path a { color: var(--accent-cyan); }
.sep { color: var(--muted); }
</style>
