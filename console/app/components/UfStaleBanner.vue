<template>
  <div v-if="stale" class="stale-banner" role="status">
    <UfIcon name="alert" />
    <span>{{ message }}</span>
    <button v-if="onRetry" class="btn" type="button" @click="onRetry">{{ t('stale.retry') }}</button>
  </div>
</template>

<script setup lang="ts">
const { stale, message } = useStale()
const { t } = useI18n()
defineProps<{ onRetry?: () => void }>()
</script>

<style scoped>
.stale-banner {
  display: flex; flex-wrap: wrap; align-items: center; gap: 10px;
  padding: var(--space-2) var(--space-4);
  background: color-mix(in srgb, var(--warn) 16%, var(--surface-raised));
  border-bottom: 1px solid color-mix(in srgb, var(--warn) 40%, var(--border));
  color: var(--text); font-size: 0.9rem;
}
</style>
