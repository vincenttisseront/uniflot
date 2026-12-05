<template>
  <NuxtLink
    v-if="linkTo"
    :to="linkTo"
    class="brand-logo"
    :class="[`size-${size}`, { stacked, light }]"
    :aria-label="ariaLabel"
  >
    <img class="mark" :src="markSrc" alt="" width="64" height="64" decoding="async" />
    <span v-if="showWordmark" class="wordmark display">Uniflot</span>
  </NuxtLink>
  <div
    v-else
    class="brand-logo"
    :class="[`size-${size}`, { stacked, light }]"
    :aria-label="ariaLabel"
    role="img"
  >
    <img class="mark" :src="markSrc" alt="" width="64" height="64" decoding="async" />
    <span v-if="showWordmark" class="wordmark display">Uniflot</span>
  </div>
</template>

<script setup lang="ts">
withDefaults(defineProps<{
  size?: 'sm' | 'md' | 'lg' | 'hero'
  showWordmark?: boolean
  stacked?: boolean
  light?: boolean
  linkTo?: string | null
  markSrc?: string
  ariaLabel?: string
}>(), {
  size: 'md',
  showWordmark: true,
  stacked: false,
  light: false,
  linkTo: null,
  markSrc: '/logo.svg',
  ariaLabel: 'Uniflot',
})
</script>

<style scoped>
.brand-logo {
  display: inline-flex;
  align-items: center;
  gap: var(--space-3);
  color: inherit;
  text-decoration: none;
}
.brand-logo:hover { text-decoration: none; }
.brand-logo.stacked {
  flex-direction: column;
  align-items: flex-start;
  gap: var(--space-4);
}
.mark {
  display: block;
  flex-shrink: 0;
  width: 32px;
  height: 32px;
}
.wordmark {
  font-size: 1.35rem;
  color: var(--bg-depth-1);
  letter-spacing: -0.02em;
}
.light .wordmark { color: var(--hero-fg); }

.size-sm .mark { width: 24px; height: 24px; }
.size-sm .wordmark { font-size: 1.05rem; }
.size-md .mark { width: 32px; height: 32px; }
.size-md .wordmark { font-size: 1.35rem; }
.size-lg .mark { width: 48px; height: 48px; }
.size-lg .wordmark { font-size: 1.75rem; }
.size-hero .mark { width: clamp(56px, 12vw, 88px); height: clamp(56px, 12vw, 88px); }
.size-hero .wordmark { font-size: clamp(2.75rem, 9vw, 5rem); }
</style>
