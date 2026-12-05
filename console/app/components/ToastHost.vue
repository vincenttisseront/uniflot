<template>
  <div class="toast-host" aria-live="polite" aria-relevant="additions">
    <div
      v-for="t in toasts"
      :key="t.id"
      class="toast"
      :class="`toast-${t.kind}`"
      role="status"
    >
      <span class="toast-dot" aria-hidden="true" />
      <div class="toast-body">
        <div class="toast-title">{{ t.title }}</div>
        <div v-if="t.detail" class="toast-detail">{{ t.detail }}</div>
      </div>
      <button class="toast-close" type="button" :aria-label="`Fermer : ${t.title}`" @click="dismiss(t.id)">×</button>
    </div>
  </div>
</template>

<script setup lang="ts">
const { toasts, dismiss } = useToast()
</script>
