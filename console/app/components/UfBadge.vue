<template>
  <span class="badge" :class="klass" :title="title">
    <slot />
  </span>
</template>

<script setup lang="ts">
const props = withDefaults(defineProps<{
  tone?: 'ok' | 'warn' | 'err' | 'neutral' | 'healthy' | 'drain' | 'down' | 'canary'
  pulse?: boolean
  title?: string
}>(), { tone: 'neutral', pulse: false })

const klass = computed(() => {
  const map: Record<string, string> = {
    ok: 'badge-ok',
    warn: 'badge-warn',
    err: 'badge-err',
    healthy: 'badge-node-healthy',
    drain: 'badge-node-drain',
    down: 'badge-node-down',
    canary: 'badge-node-canary',
    neutral: '',
  }
  return [map[props.tone] || '', props.pulse && (props.tone === 'ok' || props.tone === 'healthy') ? 'node-pulse' : '']
})
</script>
