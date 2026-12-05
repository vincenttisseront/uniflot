<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Audit' }]" />
    <h1 class="display">Audit</h1>
    <p class="meta">
      Qui · quand · cible · résultat · identifiant de corrélation.
      {{ data?.privacy }}
    </p>
    <UfDataTable
      panel
      storage-key="audit-events"
      aria-label="Événements d’audit"
      :columns="eventCols"
      :rows="data?.events || []"
      row-key="id"
      empty-text="Aucun événement d’audit."
      class="audit-table"
    >
      <template #cell-created_at="{ row }">
        <span class="mono-col">{{ formatTime(row.created_at) }}</span>
      </template>
      <template #cell-role="{ row }">
        <span class="mono-col">{{ row.role }}</span>
      </template>
      <template #cell-action="{ row }">
        <span class="mono-col">{{ row.action }}</span>
      </template>
      <template #cell-target="{ row }">
        <span v-if="row.target_type">{{ row.target_type }}</span>
        <span v-if="row.target_id" class="mono-col"> {{ row.target_id }}</span>
      </template>
      <template #cell-result="{ row }">
        <span class="mono-col">{{ row.result }}</span>
      </template>
      <template #cell-detail="{ row }">
        <span :class="isRedacted(row.detail) ? 'audit-redacted' : ''">{{ row.detail || '—' }}</span>
      </template>
      <template #cell-correlation_id="{ row }">
        <span class="mono-col">{{ row.correlation_id || '—' }}</span>
      </template>
    </UfDataTable>

    <h2>Tool calls MCP</h2>
    <UfDataTable
      panel
      storage-key="audit-mcp"
      aria-label="Tool calls MCP"
      :columns="mcpCols"
      :rows="data?.mcp_tool_calls || []"
      row-key="id"
      empty-text="Aucun tool call MCP audité."
      class="audit-table"
    >
      <template #cell-created_at="{ row }">
        <span class="mono-col">{{ formatTime(row.created_at) }}</span>
      </template>
      <template #cell-tool_name="{ row }">
        <span class="mono-col">{{ row.tool_name }}</span>
      </template>
      <template #cell-backend="{ row }">
        <span class="mono-col">{{ row.backend_service }}<span v-if="row.backend_tool"> · {{ row.backend_tool }}</span></span>
      </template>
      <template #cell-result="{ row }">
        <span class="mono-col">{{ row.result }}</span>
      </template>
      <template #cell-duration_ms="{ row }">
        <span class="mono-col tabular">{{ row.duration_ms }} ms</span>
      </template>
      <template #cell-args_redacted="{ row }">
        <code class="audit-redacted args">{{ row.args_redacted || '—' }}</code>
      </template>
      <template #cell-correlation_id="{ row }">
        <span class="mono-col">{{ row.correlation_id || '—' }}</span>
      </template>
    </UfDataTable>
    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import type { UfColumn } from '~/types/table'

const { api } = useApi()
const data = ref<any>(null)
const error = ref('')

const eventCols: UfColumn[] = [
  { key: 'created_at', label: 'Quand (Europe/Paris)', width: 170, getValue: (r) => formatTime(r.created_at) },
  { key: 'actor', label: 'Acteur', width: 120 },
  { key: 'role', label: 'Rôle', width: 110 },
  { key: 'action', label: 'Action', width: 140 },
  { key: 'target', label: 'Cible', width: 160, getValue: (r) => `${r.target_type || ''} ${r.target_id || ''}`.trim() },
  { key: 'result', label: 'Résultat', width: 100 },
  { key: 'detail', label: 'Détail', width: 220 },
  { key: 'correlation_id', label: 'Corr.', width: 120 },
]

const mcpCols: UfColumn[] = [
  { key: 'created_at', label: 'Quand (Europe/Paris)', width: 170, getValue: (r) => formatTime(r.created_at) },
  { key: 'who', label: 'Qui', width: 120, getValue: (r) => r.key_label || r.key_id },
  { key: 'tool_name', label: 'Tool exposé', width: 140 },
  { key: 'backend', label: 'Backend', width: 160, getValue: (r) => `${r.backend_service || ''}${r.backend_tool ? ` · ${r.backend_tool}` : ''}` },
  { key: 'result', label: 'Résultat', width: 100 },
  { key: 'duration_ms', label: 'Durée', width: 90, align: 'right' },
  { key: 'args_redacted', label: 'Args redactés', width: 200 },
  { key: 'correlation_id', label: 'Corr.', width: 120 },
]

function formatTime(v?: string) {
  if (!v) return '—'
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    dateStyle: 'short',
    timeStyle: 'medium',
  }).format(new Date(v))
}

function isRedacted(detail?: string) {
  if (!detail) return false
  return /redact|\[\*\*\*\]|\*{3}|omitted|masqué/i.test(detail)
}

onMounted(async () => {
  try {
    data.value = await api('/api/admin/audit?limit=200')
  } catch (e: any) {
    error.value = e.message
  }
})
</script>

<style scoped>
.display { font-family: var(--font-display); font-size: 1.6rem; margin: 0 0 4px; }
h2 { margin: var(--space-5) 0 var(--space-3); font-size: 1.1rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.args { white-space: pre-wrap; word-break: break-word; display: inline; }
:deep(.audit-table th) {
  font-family: var(--mono);
  font-size: 0.78rem;
  letter-spacing: 0.02em;
  text-transform: uppercase;
}
:deep(.audit-table tbody tr:hover td) {
  background: color-mix(in srgb, var(--accent-cyan) 6%, transparent);
}
</style>
