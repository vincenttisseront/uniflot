<template>
  <div>
    <h1>Flotte</h1>
    <p class="meta">Dernière actualisation : {{ formatTime(data?.refreshed_at) }}</p>

    <div class="filters">
      <label>
        Recherche
        <input v-model="q" placeholder="ubuntu" />
      </label>
      <label>
        Santé
        <select v-model="healthFilter">
          <option value="">Tous</option>
          <option value="healthy">Sain</option>
          <option value="unhealthy">Inaccessible</option>
          <option value="auth_refused">Jeton refusé</option>
        </select>
      </label>
      <button class="btn" type="button" @click="resetFilters">Réinitialiser filtres</button>
      <NuxtLink class="btn btn-primary" to="/flotte/onboarding">Onboarder un hôte</NuxtLink>
    </div>

    <section class="panel">
      <h2>Agents hôte</h2>
      <div class="table-wrap">
        <table class="table" v-if="data?.hosts?.length">
          <thead>
            <tr>
              <th>Hôte</th>
              <th>Agent</th>
              <th>Version</th>
              <th>Capacité déclarée</th>
              <th>CPU</th>
              <th>GPU / driver</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="h in data.hosts" :key="h.id">
              <td>{{ h.name }}</td>
              <td>
                <span class="badge" :class="h.agent_reachable ? 'badge-ok' : h.agent_configured ? 'badge-warn' : ''">
                  {{ h.agent_status_label }}
                </span>
                <div class="svc" v-if="h.heartbeat_at">heartbeat {{ formatTime(h.heartbeat_at) }}</div>
                <div class="svc" v-if="h.last_error">{{ h.last_error }}</div>
              </td>
              <td>{{ h.agent_version || '—' }}</td>
              <td class="num">{{ h.declared_capacity || '—' }}</td>
              <td>{{ h.cpu || '—' }}</td>
              <td>{{ h.gpu || '—' }}<span v-if="h.driver"> · {{ h.driver }}</span></td>
            </tr>
          </tbody>
        </table>
        <p v-else class="note">Aucun agent hôte inventorié.</p>
      </div>
    </section>

    <div class="panel table-wrap">
      <table class="table">
        <thead>
          <tr>
            <th>Hôte / service</th>
            <th>Santé</th>
            <th>Admission</th>
            <th class="num">Places</th>
            <th>Modèles</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="s in filtered" :key="s.service_id">
            <td>
              <div class="host">{{ s.host_name }}</div>
              <div class="svc">└ {{ s.service_name }}</div>
            </td>
            <td>
              <span class="badge" :class="[healthClass(s.health), s.health === 'healthy' ? 'node-pulse' : '']">{{ s.health_label }}</span>
            </td>
            <td>
              <span class="badge" :class="admClass(s.admission)">{{ s.admission_label }}</span>
            </td>
            <td class="num">{{ s.active }}/{{ s.capacity }}</td>
            <td>{{ (s.models || []).join(', ') || '—' }}</td>
            <td class="actions">
              <button
                class="btn"
                type="button"
                :disabled="s.admission !== 'admitting' || draining === s.service_id"
                @click="drain(s)"
              >
                Retirer du trafic
              </button>
              <NuxtLink class="btn" :to="`/flotte/${s.host_name}/services/${s.service_name}`">Ouvrir</NuxtLink>
            </td>
          </tr>
          <tr v-if="!filtered.length">
            <td colspan="6">Aucun service ne correspond aux filtres.</td>
          </tr>
        </tbody>
      </table>
    </div>

    <p class="note">Colonne « Places » = actives vues passerelle / capacité service. L’agent remonte CPU, GPU, VRAM et version séparément.</p>
    <div v-if="actionError" class="error-box" role="alert">{{ actionError }}</div>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const env = useState<string | null>('env', () => null)
const data = ref<any>(null)
const q = ref('')
const healthFilter = ref('')
const draining = ref('')
const actionError = ref('')

const filtered = computed(() => {
  const list = data.value?.services || []
  return list.filter((s: any) => {
    if (healthFilter.value && s.health !== healthFilter.value) return false
    if (!q.value) return true
    const hay = `${s.host_name} ${s.service_name}`.toLowerCase()
    return hay.includes(q.value.toLowerCase())
  })
})

function resetFilters() {
  q.value = ''
  healthFilter.value = ''
}

function healthClass(h: string) {
  if (h === 'healthy') return 'badge-ok'
  if (h === 'auth_refused') return 'badge-err'
  if (h === 'unhealthy') return 'badge-err'
  return ''
}

function admClass(a: string) {
  if (a === 'admitting') return 'badge-ok'
  if (a === 'draining') return 'badge-warn'
  return 'badge-warn'
}

function formatTime(v?: string) {
  if (!v) return '—'
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(new Date(v)) + ' Europe/Paris'
}

async function refresh() {
  data.value = await api('/api/admin/fleet')
  env.value = data.value.environment
}

async function drain(s: any) {
  const ok = window.confirm(
    `Retirer du trafic ${s.service_name} sur ${s.host_name} ?\nLes requêtes en cours se termineront ; les nouvelles seront refusées.`,
  )
  if (!ok) return
  draining.value = s.service_id
  actionError.value = ''
  try {
    await api(`/api/admin/hosts/${s.host_name}/services/${s.service_name}/drain`, { method: 'POST' })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    draining.value = ''
  }
}

onMounted(() => {
  refresh().catch((e) => (actionError.value = e.message))
  const id = setInterval(() => refresh().catch(() => {}), 4000)
  onBeforeUnmount(() => clearInterval(id))
})
</script>

<style scoped>
h1 { margin: 0 0 4px; font-size: 1.4rem; }
h2 { margin: 0 0 12px; font-size: 1.05rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.filters {
  display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-bottom: var(--space-4);
}
.filters label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted); }
.filters input, .filters select {
  padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius); background: var(--surface-raised); color: var(--text);
}
.table-wrap { overflow-x: auto; padding: 0; }
.table { margin: 0; }
.table th, .table td { padding-left: 12px; padding-right: 12px; }
.host { font-weight: 600; }
.svc { color: var(--muted); font-size: 0.92rem; }
.actions { display: flex; flex-wrap: wrap; gap: 8px; }
.note { color: var(--muted); font-size: 0.9rem; margin-top: 12px; }
</style>
