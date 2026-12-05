<template>
  <nav class="uf-bc" aria-label="Fil d’Ariane">
    <ol>
      <li v-for="(c, i) in crumbs" :key="c.to || c.label">
        <NuxtLink v-if="c.to && i < crumbs.length - 1" :to="c.to">{{ c.label }}</NuxtLink>
        <span v-else aria-current="page">{{ c.label }}</span>
        <span v-if="i < crumbs.length - 1" class="sep" aria-hidden="true">›</span>
      </li>
    </ol>
  </nav>
</template>

<script setup lang="ts">
defineProps<{ crumbs: { label: string; to?: string }[] }>()
</script>

<style scoped>
.uf-bc { margin: 0 0 var(--space-3); }
.uf-bc ol { list-style: none; padding: 0; margin: 0; display: flex; flex-wrap: wrap; gap: 4px; align-items: center; }
.uf-bc li { display: inline-flex; align-items: center; gap: 4px; color: var(--muted); font-size: 0.9rem; }
.uf-bc a { color: var(--accent-cyan); }
.sep { opacity: 0.5; }
[aria-current="page"] { color: var(--text); font-weight: 600; }
</style>
