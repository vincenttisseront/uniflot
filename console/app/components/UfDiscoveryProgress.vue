<template>
  <section
    v-if="visible"
    class="disc-progress"
    :class="{ done: !running && !failed, failed }"
    aria-live="polite"
  >
    <header class="disc-head">
      <div class="disc-title-row">
        <span class="disc-title">{{ title }}</span>
        <span class="disc-pct tabular">{{ percent }}%</span>
      </div>
      <div class="disc-bar" role="progressbar" :aria-valuenow="percent" aria-valuemin="0" aria-valuemax="100">
        <div class="disc-bar-fill" :style="{ width: percent + '%' }" />
      </div>
      <p v-if="running && currentLabel" class="disc-current">
        <span class="disc-pulse" aria-hidden="true" />
        {{ currentLabel }}…
      </p>
      <p v-else-if="failed" class="disc-current error">Découverte interrompue</p>
      <p v-else class="disc-current ok">Découverte terminée</p>
    </header>

    <ol class="disc-steps">
      <li
        v-for="(s, i) in steps"
        :key="s.id"
        class="disc-step"
        :class="s.status"
      >
        <span class="disc-marker" aria-hidden="true">
          <span v-if="s.status === 'done'" class="mark done">✓</span>
          <span v-else-if="s.status === 'error'" class="mark err">!</span>
          <span v-else-if="s.status === 'skipped'" class="mark skip">–</span>
          <span v-else-if="s.status === 'active'" class="mark active" />
          <span v-else class="mark pending">{{ i + 1 }}</span>
        </span>
        <div class="disc-step-body">
          <span class="disc-step-label">{{ s.label }}</span>
          <span v-if="s.detail" class="disc-step-detail">{{ s.detail }}</span>
        </div>
      </li>
    </ol>
  </section>
</template>

<script setup lang="ts">
import type { DiscoveryStep } from '~/composables/useDiscoveryProgress'

const props = withDefaults(defineProps<{
  steps: DiscoveryStep[]
  percent: number
  running: boolean
  currentLabel?: string
  title?: string
  failed?: boolean
  showWhenIdle?: boolean
}>(), {
  title: 'Progression de la découverte',
  currentLabel: '',
  failed: false,
  showWhenIdle: false,
})

const visible = computed(() => props.running || props.showWhenIdle || props.steps.some((s) => s.status !== 'pending'))
</script>

<style scoped>
.disc-progress {
  margin: var(--space-3) 0 var(--space-4);
  padding: var(--space-4);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background:
    linear-gradient(180deg, color-mix(in srgb, var(--accent, #0d9488) 6%, transparent), transparent 48%),
    var(--surface, #fff);
}
.disc-progress.failed {
  border-color: color-mix(in srgb, var(--danger, #b91c1c) 35%, var(--border));
}
.disc-head { margin-bottom: var(--space-3); }
.disc-title-row {
  display: flex; justify-content: space-between; align-items: baseline; gap: 12px;
  margin-bottom: 8px;
}
.disc-title { font-weight: 600; }
.disc-pct { font-family: var(--mono); color: var(--muted); font-size: 0.9rem; }
.disc-bar {
  height: 6px;
  border-radius: 999px;
  background: var(--surface-sunken, #e8eef2);
  overflow: hidden;
}
.disc-bar-fill {
  height: 100%;
  border-radius: inherit;
  background: linear-gradient(90deg, color-mix(in srgb, var(--accent, #0d9488) 70%, #0f766e), var(--accent, #0d9488));
  transition: width 0.35s ease;
}
.disc-current {
  margin: 10px 0 0;
  color: var(--muted);
  font-size: 0.92rem;
  display: flex; align-items: center; gap: 8px;
}
.disc-current.ok { color: var(--ok); }
.disc-current.error { color: var(--danger, #b91c1c); }
.disc-pulse {
  width: 8px; height: 8px; border-radius: 50%;
  background: var(--accent, #0d9488);
  box-shadow: 0 0 0 0 color-mix(in srgb, var(--accent, #0d9488) 55%, transparent);
  animation: disc-pulse 1.2s ease-out infinite;
}
.disc-steps {
  list-style: none; margin: 0; padding: 0;
  display: grid; gap: 8px;
}
.disc-step {
  display: grid;
  grid-template-columns: 28px 1fr;
  gap: 10px;
  align-items: start;
  padding: 8px 10px;
  border-radius: var(--radius);
  border: 1px solid transparent;
  transition: background 0.2s ease, border-color 0.2s ease;
}
.disc-step.active {
  background: color-mix(in srgb, var(--accent, #0d9488) 8%, transparent);
  border-color: color-mix(in srgb, var(--accent, #0d9488) 22%, transparent);
}
.disc-step.done .disc-step-label { color: var(--text); }
.disc-step.error {
  background: color-mix(in srgb, var(--danger, #b91c1c) 6%, transparent);
}
.disc-marker { display: flex; justify-content: center; padding-top: 2px; }
.mark {
  width: 22px; height: 22px; border-radius: 50%;
  display: inline-flex; align-items: center; justify-content: center;
  font-size: 0.75rem; font-family: var(--mono);
  border: 1px solid var(--border);
  color: var(--muted);
}
.mark.done {
  background: color-mix(in srgb, var(--ok) 18%, transparent);
  border-color: color-mix(in srgb, var(--ok) 45%, transparent);
  color: var(--ok);
}
.mark.err {
  background: color-mix(in srgb, var(--danger, #b91c1c) 15%, transparent);
  border-color: color-mix(in srgb, var(--danger, #b91c1c) 40%, transparent);
  color: var(--danger, #b91c1c);
}
.mark.skip { opacity: 0.55; }
.mark.active {
  border-color: var(--accent, #0d9488);
  background: var(--accent, #0d9488);
  animation: disc-spin 0.9s linear infinite;
  mask: radial-gradient(farthest-side, transparent calc(100% - 3px), #000 calc(100% - 2px));
  -webkit-mask: radial-gradient(farthest-side, transparent calc(100% - 3px), #000 calc(100% - 2px));
}
.disc-step-body { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.disc-step-label { font-weight: 550; }
.disc-step-detail {
  font-size: 0.85rem; color: var(--muted);
  font-family: var(--mono); overflow-wrap: anywhere;
}
@keyframes disc-pulse {
  0% { box-shadow: 0 0 0 0 color-mix(in srgb, var(--accent, #0d9488) 45%, transparent); }
  70% { box-shadow: 0 0 0 8px transparent; }
  100% { box-shadow: 0 0 0 0 transparent; }
}
@keyframes disc-spin {
  to { transform: rotate(360deg); }
}
@media (prefers-reduced-motion: reduce) {
  .disc-bar-fill, .disc-step { transition: none; }
  .disc-pulse, .mark.active { animation: none; }
}
</style>
