<template>
  <div>
    <h1>Audit</h1>
    <p class="meta">
      Qui · quand · cible · résultat · identifiant de corrélation.
      {{ data?.privacy }}
    </p>
    <div class="table-wrap panel">
      <table class="table" v-if="data?.events?.length">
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
            <td>{{ formatTime(e.created_at) }}</td>
            <td>{{ e.actor }}</td>
            <td>{{ e.role }}</td>
            <td class="mono">{{ e.action }}</td>
            <td>
              <span v-if="e.target_type">{{ e.target_type }}</span>
              <span v-if="e.target_id" class="mono"> {{ e.target_id }}</span>
            </td>
            <td>{{ e.result }}</td>
            <td>{{ e.detail || '—' }}</td>
            <td class="mono">{{ e.correlation_id || '—' }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">Aucun événement d’audit.</p>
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

onMounted(async () => {
  try {
    data.value = await api('/api/admin/audit?limit=200')
  } catch (e: any) {
    error.value = e.message
  }
})
</script>

<style scoped>
h1 { margin: 0 0 4px; font-size: 1.4rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.table-wrap { overflow-x: auto; }
.muted { color: var(--muted); }
</style>
