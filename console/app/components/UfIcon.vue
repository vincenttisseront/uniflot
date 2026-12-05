<template>
  <span class="uf-icon" :class="{ disabled }" :aria-hidden="title ? undefined : 'true'" :title="title" role="img">
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">
      <template v-if="name === 'overview'">
        <circle cx="12" cy="12" r="3" /><path d="M12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6l1.4 1.4M17 17l1.4 1.4M5.6 18.4l1.4-1.4M17 7l1.4-1.4" />
      </template>
      <template v-else-if="name === 'activity'">
        <path d="M4 14l4-4 4 5 4-7 4 6" /><path d="M4 19h16" />
      </template>
      <template v-else-if="name === 'fleet'">
        <circle cx="7" cy="12" r="3" /><circle cx="17" cy="8" r="3" /><circle cx="17" cy="16" r="3" /><path d="M10 12h4M14.5 9.5l-1 3" />
      </template>
      <template v-else-if="name === 'models'">
        <rect x="4" y="5" width="16" height="5" rx="1" /><rect x="4" y="14" width="16" height="5" rx="1" /><path d="M8 7.5h.01M8 16.5h.01" />
      </template>
      <template v-else-if="name === 'mcp'">
        <path d="M8 7h8v3H8zM8 14h8v3H8z" /><path d="M12 10v4M6 8.5H4M6 15.5H4M20 8.5h-2M20 15.5h-2" />
      </template>
      <template v-else-if="name === 'apps'">
        <path d="M7 7h4v4H7zM13 7h4v4h-4zM7 13h4v4H7zM13 13h4v4h-4z" />
      </template>
      <template v-else-if="name === 'audit'">
        <path d="M8 4h8l2 3v13H6V7l2-3z" /><path d="M9 11h6M9 15h4" />
      </template>
      <template v-else-if="name === 'chat'">
        <path d="M5 6h14v9H9l-4 3V6z" />
      </template>
      <template v-else-if="name === 'presets'">
        <path d="M5 7h9M5 12h14M5 17h11" /><circle cx="17" cy="7" r="2" /><circle cx="8" cy="12" r="2" /><circle cx="14" cy="17" r="2" />
      </template>
      <template v-else-if="name === 'logout'">
        <path d="M10 7V5h9v14h-9v-2" /><path d="M13 12H4m0 0l3-3m-3 3l3 3" />
      </template>
      <template v-else-if="name === 'search'">
        <circle cx="11" cy="11" r="6" /><path d="M16 16l4 4" />
      </template>
      <template v-else-if="name === 'command'">
        <path d="M8 8h8v8H8z" /><path d="M4 10h4M16 10h4M4 14h4M16 14h4M10 4v4M14 4v4M10 16v4M14 16v4" />
      </template>
      <template v-else-if="name === 'pin'">
        <path d="M12 3l2 6h5l-4 3 2 7-5-4-5 4 2-7-4-3h5z" />
      </template>
      <template v-else-if="name === 'alert'">
        <path d="M12 4l9 16H3L12 4z" /><path d="M12 10v4M12 16h.01" />
      </template>
      <template v-else-if="name === 'sun'">
        <circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5L19 19M5 19l1.5-1.5M17.5 6.5L19 5" />
      </template>
      <template v-else-if="name === 'moon'">
        <path d="M20 14.5A7.5 7.5 0 019.5 4 7.5 7.5 0 1019.5 16c.2-.5.3-1 .5-1.5z" />
      </template>
      <template v-else-if="name === 'copy'">
        <rect x="8" y="8" width="11" height="11" rx="1" /><path d="M5 15V5h10" />
      </template>
      <template v-else-if="name === 'settings'">
        <circle cx="12" cy="12" r="3" /><path d="M12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6l1.4 1.4M17 17l1.4 1.4M5.6 18.4l1.4-1.4M17 7l1.4-1.4" />
      </template>
      <template v-else-if="name === 'panel-collapse'">
        <rect x="4" y="5" width="16" height="14" rx="1" /><path d="M10 5v14M14 9l-2 3 2 3" />
      </template>
      <template v-else-if="name === 'panel-expand'">
        <rect x="4" y="5" width="16" height="14" rx="1" /><path d="M10 5v14M12 9l2 3-2 3" />
      </template>
      <template v-else>
        <circle cx="12" cy="12" r="8" />
      </template>
    </svg>
  </span>
</template>

<script setup lang="ts">
defineProps<{
  name: string
  title?: string
  disabled?: boolean
}>()
</script>

<style scoped>
.uf-icon {
  display: inline-flex;
  width: 1.25em;
  height: 1.25em;
  color: inherit;
  flex-shrink: 0;
}
.uf-icon svg { width: 100%; height: 100%; display: block; }
.uf-icon.disabled { opacity: 0.45; }
</style>
