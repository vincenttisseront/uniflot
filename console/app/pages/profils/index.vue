<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Profils' }]" />
    <UfLinkPath :segments="pathSegments" />
    <h1>Profils de capacité</h1>
    <p class="meta">
      Noms logiques exposés aux clients (<span class="mono">auto</span>, <span class="mono">rapide</span>…)
      avec garanties et membres catalogue.
      <span v-if="data?.refreshed_at"> · {{ formatTime(data.refreshed_at) }}</span>
    </p>

    <div class="toolbar">
      <button class="btn" type="button" :disabled="busy" @click="refresh">Actualiser</button>
      <button
        v-if="!hasAuto"
        class="btn btn-primary"
        type="button"
        :disabled="busy"
        @click="createAuto"
      >
        Créer le profil auto
      </button>
    </div>

    <UfDataTable
      panel
      storage-key="profils-list"
      aria-label="Profils de capacité"
      :columns="cols"
      :rows="rows"
      row-key="name"
      empty-text="Aucun profil de capacité."
    >
      <template #cell-name="{ row }">
        <button class="linkish" type="button" @click="selected = row.name"><span class="mono">{{ row.name }}</span></button>
        <span v-if="!row.enabled" class="badge badge-warn">désactivé</span>
      </template>
      <template #cell-guarantees="{ row }">{{ formatGuarantees(row) }}</template>
      <template #cell-members="{ row }">
        <span class="chips">
          <template v-if="coversAll(row)">
            <NuxtLink
              v-for="svc in servicesFor(row)"
              :key="svc.id"
              class="chip"
              :class="{ grey: svc.down }"
              :to="`/dependances?q=${encodeURIComponent(svc.name)}`"
            >{{ svc.name }}</NuxtLink>
            <span v-if="!servicesFor(row).length" class="muted">tous (catalogue)</span>
          </template>
          <template v-else>
            <span
              v-for="member in row.members || []"
              :key="member"
              class="chip"
              :class="{ grey: !memberLive(member) }"
            >{{ member }}</span>
            <span v-if="!(row.members || []).length" class="muted">—</span>
          </template>
        </span>
      </template>
    </UfDataTable>

    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import type { UfColumn } from '~/types/table'

const { api } = useApi()
const env = useState<string | null>('env', () => null)

const cols: UfColumn[] = [
  { key: 'name', label: 'Nom', width: 140 },
  { key: 'description', label: 'Description', width: 260 },
  { key: 'guarantees', label: 'Garanties', width: 220, getValue: (r) => formatGuarantees(r) },
  { key: 'members', label: 'Membres', width: 240, getValue: (r) => formatMembers(r) },
]

const data = ref<any>(null)
const fleet = ref<any>(null)
const busy = ref(false)
const error = ref('')
const selected = ref('')

const rows = computed(() => data.value?.profiles || [])
const hasAuto = computed(() => rows.value.some((p: any) => String(p.name || '').toLowerCase() === 'auto'))

const pathSegments = computed(() => {
  const row = rows.value.find((p: any) => p.name === selected.value) || rows.value[0]
  if (!row) return []
  const svc = servicesFor(row).find((s) => !s.down) || servicesFor(row)[0]
  return [
    { label: row.name, to: `/dependances?q=${encodeURIComponent(row.name)}` },
    { label: svc ? svc.name : 'service', to: svc ? `/dependances?q=${encodeURIComponent(svc.name)}` : '/dependances' },
    { label: svc?.host || 'hôte', to: svc?.host ? `/flotte/${encodeURIComponent(svc.host)}` : '/dependances' },
  ]
})

function coversAll(row: any) {
  return !!row?.all_models || (!((row?.members || []).length) && String(row?.name || '').toLowerCase() === 'auto')
}
function llmServices() {
  return (fleet.value?.services || []).filter((s: any) => s.kind !== 'mcp')
}
function servicesFor(row: any) {
  const all = llmServices()
  if (coversAll(row)) {
    return all.map((s: any) => ({ id: s.service_id, name: s.service_name, host: s.host_name, down: s.node_state === 'down' }))
  }
  return all
    .filter((s: any) => (row.members || []).some((m: string) => (s.models || []).includes(m) || s.service_name === m))
    .map((s: any) => ({ id: s.service_id, name: s.service_name, host: s.host_name, down: s.node_state === 'down' }))
}
function memberLive(member: string) {
  return llmServices().some((s: any) => s.node_state !== 'down' && ((s.models || []).includes(member) || s.service_name === member))
}
function formatMembers(row: any) {
  const members = row?.members || []
  if (row?.all_models || (!members.length && String(row?.name || '').toLowerCase() === 'auto')) {
    return 'tous (catalogue)'
  }
  if (!members.length) return '—'
  return members.join(', ')
}

function formatGuarantees(row: any) {
  const g = row?.guarantees || row || {}
  const parts: string[] = []
  if (g.require_json_schema || row.require_json_schema) parts.push('JSON schema')
  if (g.local_only || row.local_only) parts.push('local uniquement')
  const max = Number(g.max_context_tokens ?? row.max_context_tokens ?? 0)
  if (max > 0) parts.push(`contexte ≤ ${max}`)
  return parts.length ? parts.join(' · ') : 'aucune'
}

function formatTime(v?: string) {
  if (!v) return ''
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(new Date(v)) + ' Europe/Paris'
}

async function refresh() {
  busy.value = true
  error.value = ''
  try {
    const [profileRes, fleetRes] = await Promise.all([
      api('/api/admin/profiles'),
      api('/api/admin/fleet').catch(() => null),
    ])
    data.value = profileRes
    fleet.value = fleetRes
    if (!selected.value && data.value?.profiles?.[0]) selected.value = data.value.profiles[0].name
    env.value = data.value?.environment ?? env.value
  } catch (e: any) {
    error.value = e.message || 'profils indisponibles'
  } finally {
    busy.value = false
  }
}

async function createAuto() {
  busy.value = true
  error.value = ''
  try {
    await api('/api/admin/profiles/auto', {
      method: 'PUT',
      body: JSON.stringify({
        description: 'Routage automatique sur toute la flotte',
        enabled: true,
        require_json_schema: false,
        local_only: false,
        max_context_tokens: 0,
        members: [],
      }),
    })
    await refresh()
  } catch (e: any) {
    error.value = e.message || 'création auto impossible'
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  refresh()
})
</script>

<style scoped>
h1 { margin: 0 0 4px; font-size: 1.4rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  margin-bottom: var(--space-4);
}
.badge { margin-left: 8px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { padding: 2px 6px; border: 1px solid var(--border); border-radius: 999px; font-size: 0.82rem; }
.chip.grey { opacity: 0.45; text-decoration: line-through; }
.linkish { background: none; border: 0; padding: 0; color: inherit; cursor: pointer; }
</style>
