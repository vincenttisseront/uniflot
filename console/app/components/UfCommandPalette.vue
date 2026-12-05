<template>
  <dialog ref="dlg" class="cmd-dlg" @close="open = false" @keydown.esc="close">
    <form method="dialog" class="cmd-form" @submit.prevent>
      <label class="sr-only" for="cmd-q">{{ t('top.command') }}</label>
      <input
        id="cmd-q"
        ref="input"
        v-model="q"
        class="cmd-input"
        :placeholder="t('top.search')"
        autocomplete="off"
        @keydown.down.prevent="move(1)"
        @keydown.up.prevent="move(-1)"
        @keydown.enter.prevent="runSelected"
      />
      <ul class="cmd-list" role="listbox">
        <li
          v-for="(item, i) in filtered"
          :key="item.id"
          role="option"
          :aria-selected="i === idx"
          :class="{ active: i === idx }"
          @click="run(item)"
          @mouseenter="idx = i"
        >
          <span class="kind">{{ item.kind }}</span>
          <span>{{ item.label }}</span>
        </li>
        <li v-if="!filtered.length" class="empty">Aucun résultat</li>
      </ul>
      <p class="hint">↵ ouvrir · esc fermer · ↑↓ naviguer</p>
    </form>
  </dialog>
</template>

<script setup lang="ts">
const open = defineModel<boolean>('open', { default: false })
const { t } = useI18n()
const { api } = useApi()
const dlg = ref<HTMLDialogElement | null>(null)
const input = ref<HTMLInputElement | null>(null)
const q = ref('')
const idx = ref(0)
const hosts = ref<any[]>([])
const models = ref<any[]>([])

type Item = { id: string; kind: string; label: string; run: () => void }

const pages: Item[] = [
  { id: 'p-overview', kind: 'page', label: 'Vue d’ensemble', run: () => navigateTo('/vue-ensemble') },
  { id: 'p-activity', kind: 'page', label: 'Activité', run: () => navigateTo('/activite') },
  { id: 'p-fleet', kind: 'page', label: 'Flotte', run: () => navigateTo('/flotte') },
  { id: 'p-discover', kind: 'page', label: 'Discover réseau', run: () => navigateTo('/flotte/discover') },
  { id: 'p-onboard', kind: 'page', label: 'Onboarding hôte', run: () => navigateTo('/flotte/onboarding') },
  { id: 'p-models', kind: 'page', label: 'Modèles', run: () => navigateTo('/modeles') },
  { id: 'p-mcp', kind: 'page', label: 'MCP', run: () => navigateTo('/mcp') },
  { id: 'p-apps', kind: 'page', label: 'Applications', run: () => navigateTo('/applications') },
  { id: 'p-audit', kind: 'page', label: 'Audit', run: () => navigateTo('/audit') },
  { id: 'p-presets', kind: 'page', label: 'Presets IDE', run: () => navigateTo('/presets') },
  { id: 'p-chat', kind: 'page', label: 'Chat', run: () => navigateTo('/chat') },
  { id: 'p-workspace', kind: 'page', label: 'Workspace', run: () => navigateTo('/workspace') },
  { id: 'a-sync', kind: 'action', label: 'Sync inventaire maintenant', run: () => api('/api/admin/sync', { method: 'POST' }).catch(() => {}) },
]

const filtered = computed(() => {
  const needle = q.value.trim().toLowerCase()
  const hostItems: Item[] = hosts.value.map((h) => ({
    id: `h-${h.name}`,
    kind: 'hôte',
    label: h.name + (h.quarantined ? ' (quarantaine)' : ''),
    run: () => navigateTo(`/flotte/${h.name}`),
  }))
  const modelItems: Item[] = (models.value || []).slice(0, 40).map((m: any) => ({
    id: `m-${m.public_name || m.name}`,
    kind: 'modèle',
    label: m.public_name || m.name || String(m),
    run: () => navigateTo(`/modeles?q=${encodeURIComponent(m.public_name || m.name || '')}`),
  }))
  const all = [...pages, ...hostItems, ...modelItems]
  if (!needle) return all.slice(0, 12)
  return all.filter((i) => i.label.toLowerCase().includes(needle) || i.kind.includes(needle)).slice(0, 20)
})

watch(open, async (v) => {
  if (v) {
    q.value = ''
    idx.value = 0
    dlg.value?.showModal()
    await nextTick()
    input.value?.focus()
    try {
      const fleet = await api('/api/admin/fleet')
      hosts.value = fleet.hosts || []
    } catch { /* ignore */ }
    try {
      const m = await api('/api/admin/models')
      models.value = Array.isArray(m) ? m : (m.models || m.replicas || [])
    } catch { /* ignore */ }
  } else {
    dlg.value?.close()
  }
})

watch(filtered, () => { idx.value = 0 })

function move(d: number) {
  const n = filtered.value.length
  if (!n) return
  idx.value = (idx.value + d + n) % n
}

function run(item: Item) {
  close()
  item.run()
}

function runSelected() {
  const item = filtered.value[idx.value]
  if (item) run(item)
}

function close() {
  open.value = false
}
</script>

<style scoped>
.cmd-dlg {
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 0;
  width: min(520px, 92vw);
  background: var(--surface-raised);
  color: var(--text);
  box-shadow: var(--elevation-2);
}
.cmd-dlg::backdrop { background: color-mix(in srgb, var(--bg-depth-0) 55%, transparent); }
.cmd-form { display: flex; flex-direction: column; }
.cmd-input {
  padding: 14px 16px;
  border: 0;
  border-bottom: 1px solid var(--border);
  background: transparent;
  color: var(--text);
  font: inherit;
  font-size: 1.05rem;
}
.cmd-list { list-style: none; margin: 0; padding: 6px; max-height: 320px; overflow: auto; }
.cmd-list li {
  display: flex; gap: 10px; align-items: center;
  padding: 8px 10px; border-radius: var(--radius); cursor: pointer;
}
.cmd-list li.active, .cmd-list li:hover { background: var(--nav-active-bg); }
.kind {
  font-size: 0.72rem; text-transform: uppercase; letter-spacing: 0.04em;
  color: var(--muted); min-width: 52px;
}
.empty { color: var(--muted); cursor: default; }
.hint { margin: 0; padding: 8px 12px; font-size: 0.78rem; color: var(--muted); border-top: 1px solid var(--border); }
.sr-only {
  position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px;
  overflow: hidden; clip: rect(0,0,0,0); border: 0;
}
</style>
