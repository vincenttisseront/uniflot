<template>
  <div class="uf-empty" role="status">
    <div class="uf-empty-mark" aria-hidden="true" />
    <p class="uf-empty-title">{{ title || t('empty.default') }}</p>
    <p v-if="hint" class="uf-empty-hint">{{ hint }}</p>
    <div v-if="$slots.actions" class="uf-empty-actions">
      <slot name="actions" />
    </div>
  </div>
</template>

<script setup lang="ts">
const { t } = useI18n()
defineProps<{ title?: string; hint?: string }>()
</script>

<style scoped>
.uf-empty {
  text-align: center;
  padding: var(--space-6) var(--space-4);
  color: var(--muted);
  border: 1px dashed var(--border);
  border-radius: var(--radius);
  background: var(--surface-sunken);
}
.uf-empty-mark {
  width: 40px; height: 40px; margin: 0 auto var(--space-3);
  border-radius: 50%;
  border: 2px solid var(--border);
  background: radial-gradient(circle at 40% 40%, var(--accent-cyan), transparent 60%);
  opacity: 0.55;
}
.uf-empty-title { margin: 0; color: var(--text); font-weight: 600; }
.uf-empty-hint { margin: 6px 0 0; font-size: 0.9rem; }
.uf-empty-actions { margin-top: var(--space-4); display: flex; gap: 8px; justify-content: center; flex-wrap: wrap; }
</style>
