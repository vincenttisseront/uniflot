<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Audit' }]" />
    <h1 class="display">Audit</h1>
    <p class="meta">
      Qui · quand · cible · résultat · identifiant de corrélation.
      {{ data?.privacy }}
    </p>
    <div class="table-wrap panel">
      <table class="table audit-table" v-if="data?.events?.length">
        <thead>
          <tr>
            <th>Quand (Europe/Paris)</th>
            <th>Acteur</th>
            <th>Rôle</th>
            <th>Action</th>
            <th>Cible</th>
            <th>Résultat</th>
            <th>Détail</th>
            <th>Corr.</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="e in data.events" :key="e.id">
            <td class="mono-col">{{ formatTime(e.created_at) }}</td>
            <td>{{ e.actor }}</td>
            <td class="mono-col">{{ e.role }}</td>
            <td class="mono-col">{{ e.action }}</td>
            <td>
              <span v-if="e.target_type">{{ e.target_type }}</span>
              <span v-if="e.target_id" class="mono-col"> {{ e.target_id }}</span>
            </td>
            <td class="mono-col">{{ e.result }}</td>
            <td :class="isRedacted(e.detail) ? 'audit-redacted' : ''">{{ e.detail || '—' }}</td>
            <td class="mono-col">{{ e.correlation_id || '—' }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">Aucun événement d’audit.</p>
    </div>
    <h2>Tool calls MCP</h2>
    <div class="table-wrap panel">
      <table class="table audit-table" v-if="data?.mcp_tool_calls?.length">
        <thead>
          <tr>
            <th>Quand (Europe/Paris)</th>
            <th>Qui</th>
            <th>Tool exposé</th>
            <th>Backend</th>
            <th>Résultat</th>
            <th>Durée</th>
            <th>Args redactés</th>
            <th>Corr.</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="c in data.mcp_tool_calls" :key="c.id">
            <td class="mono-col">{{ formatTime(c.created_at) }}</td>
            <td>{{ c.key_label || c.key_id }}</td>
            <td class="mono-col">{{ c.tool_name }}</td>
            <td class="mono-col">{{ c.backend_service }}<span v-if="c.backend_tool"> · {{ c.backend_tool }}</span></td>
            <td class="mono-col">{{ c.result }}</td>
            <td class="mono-col tabular">{{ c.duration_ms }} ms</td>
            <td><code class="audit-redacted args">{{ c.args_redacted || '—' }}</code></td>
            <td class="mono-col">{{ c.correlation_id || '—' }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">Aucun tool call MCP audité.</p>
    </div>
    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const data = ref<any>(null)
const error = ref('')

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
.table-wrap { overflow-x: auto; }
.muted { color: var(--muted); }
.args { white-space: pre-wrap; word-break: break-word; display: inline; }
.audit-table th {
  font-family: var(--mono);
  font-size: 0.78rem;
  letter-spacing: 0.02em;
  text-transform: uppercase;
}
.audit-table tbody tr:hover td {
  background: color-mix(in srgb, var(--accent-cyan) 6%, transparent);
}
</style>
