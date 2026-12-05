<template>
  <aside v-if="open" class="rail page-enter" :aria-label="title || 'Contexte'">
    <header class="rail-head">
      <h2>{{ title || 'Contexte' }}</h2>
      <button class="btn btn-ghost" type="button" aria-label="Fermer" @click="$emit('close')">✕</button>
    </header>
    <div class="rail-body">
      <slot />
    </div>
  </aside>
</template>

<script setup lang="ts">
defineProps<{ open?: boolean; title?: string }>()
defineEmits<{ close: [] }>()
</script>

<style scoped>
.rail {
  width: min(360px, 92vw);
  flex-shrink: 0;
  border-left: 1px solid var(--border);
  background: var(--surface-raised);
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.rail-head {
  display: flex; align-items: center; justify-content: space-between;
  padding: var(--space-3) var(--space-4);
  border-bottom: 1px solid var(--border);
}
.rail-head h2 { margin: 0; font-size: 1rem; font-family: var(--font-display); }
.rail-body { padding: var(--space-4); overflow: auto; flex: 1; }
@media (max-width: 960px) {
  .rail {
    position: fixed; right: 0; top: 0; bottom: 0; z-index: var(--z-modal);
    box-shadow: var(--elevation-2);
  }
}
</style>
