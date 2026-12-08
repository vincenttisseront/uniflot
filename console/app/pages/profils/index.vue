<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Profils' }]" />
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
        <span class="mono">{{ row.name }}</span>
        <span v-if="!row.enabled" class="badge badge-warn">désactivé</span>
      </template>
      <template #cell-guarantees="{ row }">{{ formatGuarantees(row) }}</template>
      <template #cell-members="{ row }">
        <span class="mono">{{ formatMembers(row) }}</span>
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
const busy = ref(false)
const error = ref('')

const rows = computed(() => data.value?.profiles || [])
const hasAuto = computed(() => rows.value.some((p: any) => String(p.name || '').toLowerCase() === 'auto'))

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
    data.value = await api('/api/admin/profiles')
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
</style>
