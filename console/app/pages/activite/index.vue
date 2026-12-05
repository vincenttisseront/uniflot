<template>
  <div>
    <h1>Activité et exploitation</h1>
    <p class="meta">Dernière actualisation : {{ formatTime(activity?.refreshed_at) }} · fuseau Europe/Paris</p>

    <section class="stats panel" aria-label="Synthèse">
      <div>File d’attente : <strong class="tabular">{{ activity?.queue_depth ?? 0 }}</strong></div>
      <div>Requêtes en cours : <strong class="tabular">{{ (activity?.active_requests || []).length }}</strong></div>
      <div class="muted">{{ activity?.seats_note }}</div>
    </section>

    <section class="panel" aria-labelledby="srv-title">
      <h2 id="srv-title">Serveurs</h2>
      <div class="table-wrap">
        <table class="table" v-if="activity?.servers?.length">
          <thead>
            <tr>
              <th>Hôte</th>
              <th>Service</th>
              <th>Santé</th>
              <th>Admission</th>
              <th class="num">Places</th>
              <th>GPU</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in activity.servers" :key="s.service_id">
              <td>{{ s.host_name }}</td>
              <td>{{ s.name }}</td>
              <td>{{ s.health_label }}</td>
              <td>{{ s.admission_label }}</td>
              <td class="num">{{ s.active }} / {{ s.capacity }}</td>
              <td>{{ s.gpu }}</td>
            </tr>
          </tbody>
        </table>
        <p v-else class="muted">Aucun serveur LLM.</p>
      </div>
    </section>

    <section class="panel" aria-labelledby="req-title">
      <h2 id="req-title">Requêtes en cours</h2>
      <div class="table-wrap">
        <table class="table" v-if="activity?.active_requests?.length">
          <thead>
            <tr>
              <th>Id corr.</th>
              <th>Service</th>
              <th>Modèle</th>
              <th>Phase</th>
              <th>Début</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in activity.active_requests" :key="r.id">
              <td class="mono">{{ r.id }}</td>
              <td class="mono">{{ r.service_id }}</td>
              <td>{{ r.public_model }}</td>
              <td>{{ r.phase }}</td>
              <td>{{ formatTime(r.started_at) }}</td>
            </tr>
          </tbody>
        </table>
        <p v-else class="muted">Aucune requête active.</p>
      </div>
    </section>

    <section class="panel" aria-labelledby="tl-title">
      <h2 id="tl-title">Timeline flotte</h2>
      <p class="muted">Drain, bascule, shadow, canary, enrôlement et erreurs — fil unique (Europe/Paris).</p>
      <div class="table-wrap">
        <table class="table" v-if="timeline?.events?.length">
          <thead>
            <tr>
              <th>Quand</th>
              <th>Événement</th>
              <th>Cible</th>
              <th>Résultat</th>
              <th>Détail</th>
              <th>Acteur</th>
            </tr>
          </thead>
          <tbody class="timeline-slide">
            <tr v-for="e in timeline.events" :key="e.id" :class="eventRowClass(e.action)">
              <td>{{ formatDateTime(e.created_at) }}</td>
              <td>
                <span class="badge" :class="eventBadgeClass(e.action)">{{ e.action_label || e.action }}</span>
              </td>
              <td class="mono">{{ e.target_type }} {{ e.target_id }}</td>
              <td>{{ e.result }}</td>
              <td>{{ e.detail || '—' }}</td>
              <td>{{ e.actor }}</td>
            </tr>
          </tbody>
        </table>
        <p v-else class="muted">Aucun événement flotte pour l’instant (drain / bascule / enroll / erreur).</p>
      </div>
    </section>

    <section class="panel" aria-labelledby="ref-title">
      <h2 id="ref-title">Diagnostic des refus</h2>
      <p class="muted">Distinguez « quota client » et « flotte saturée ». Aucun contenu de conversation.</p>
      <div class="filters">
        <label class="field inline">
          <span>Type</span>
          <select v-model="kind">
            <option value="">Tous</option>
            <option value="client_quota">Quota application</option>
            <option value="fleet_saturated">Flotte saturée</option>
            <option value="queue_full">File pleine</option>
            <option value="suspended_key">Clé suspendue</option>
            <option value="revoked_key">Clé révoquée</option>
          </select>
        </label>
        <label class="field inline">
          <span>Modèle</span>
          <input v-model="model" />
        </label>
        <button class="btn" type="button" @click="loadRefusals">Filtrer</button>
        <button class="btn btn-primary" type="button" @click="exportAgg">Exporter les agrégats</button>
      </div>
      <h3>Agrégats</h3>
      <div class="table-wrap">
        <table class="table" v-if="refusals?.aggregates?.length">
          <thead>
            <tr>
              <th>Type</th>
              <th>Application</th>
              <th>Modèle</th>
              <th>Service</th>
              <th class="num">Nombre</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(a, i) in refusals.aggregates" :key="i">
              <td>{{ kindLabel(a.kind) }}</td>
              <td>{{ a.application || '—' }}</td>
              <td>{{ a.public_model || '—' }}</td>
              <td class="mono">{{ a.service_id || '—' }}</td>
              <td class="num">{{ a.count }}</td>
            </tr>
          </tbody>
        </table>
        <p v-else class="muted">Aucun refus pour ce filtre.</p>
      </div>
    </section>

    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
const { api, apiBase, token } = useApi()
const env = useState<string | null>('env', () => null)
const activity = ref<any>(null)
const timeline = ref<any>(null)
const refusals = ref<any>(null)
const error = ref('')
const kind = ref('')
const model = ref('')

function formatTime(v?: string) {
  if (!v) return '—'
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(new Date(v)) + ' Europe/Paris'
}

function formatDateTime(v?: string) {
  if (!v) return '—'
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    dateStyle: 'short',
    timeStyle: 'medium',
  }).format(new Date(v))
}

function eventBadgeClass(action: string) {
  if (action === 'fleet_drain' || action === 'fleet_error') return 'badge-warn'
  if (action === 'fleet_failover' || action === 'fleet_shadow' || action === 'fleet_canary' || action === 'fleet_canary_perf' || action === 'fleet_sticky_failover' || action === 'fleet_metrics') return 'badge-warn'
  if (action === 'fleet_admit' || action === 'fleet_enroll') return 'badge-ok'
  return ''
}

function eventRowClass(action: string) {
  if (action === 'fleet_drain' || action === 'fleet_error') return 'row-warn'
  return ''
}

function kindLabel(k: string) {
  const map: Record<string, string> = {
    client_quota: 'Quota application',
    fleet_saturated: 'Flotte saturée',
    queue_full: 'File pleine',
    suspended_key: 'Clé suspendue',
    revoked_key: 'Clé révoquée',
  }
  return map[k] || k
}

async function refreshActivity() {
  activity.value = await api('/api/admin/activity')
  env.value = activity.value.environment
}

async function refreshTimeline() {
  timeline.value = await api('/api/admin/fleet/events?limit=80')
}

async function loadRefusals() {
  const qs = new URLSearchParams()
  if (kind.value) qs.set('kind', kind.value)
  if (model.value) qs.set('model', model.value)
  refusals.value = await api('/api/admin/refusals?' + qs.toString())
}

async function exportAgg() {
  const qs = new URLSearchParams()
  if (kind.value) qs.set('kind', kind.value)
  if (model.value) qs.set('model', model.value)
  const res = await fetch(`${apiBase}/api/admin/refusals/export?` + qs.toString(), {
    headers: { Authorization: `Bearer ${token.value}` },
    credentials: 'include',
  })
  if (!res.ok) throw new Error('Export impossible')
  const blob = await res.blob()
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
    a.href = url
    a.download = 'uniflot-refusals.json'
    a.click()
  URL.revokeObjectURL(url)
}

async function refresh() {
  try {
    await refreshActivity()
    await refreshTimeline()
    await loadRefusals()
    error.value = ''
  } catch (e: any) {
    error.value = e.message
  }
}

onMounted(() => {
  refresh()
  const id = setInterval(() => {
    refreshActivity().catch(() => {})
    refreshTimeline().catch(() => {})
  }, 5000)
  onBeforeUnmount(() => clearInterval(id))
})
</script>

<style scoped>
h1 { margin: 0 0 4px; font-size: 1.4rem; }
h2 { margin: 0 0 12px; font-size: 1.05rem; }
h3 { margin: 16px 0 8px; font-size: 0.95rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.stats { display: grid; gap: 8px; margin-bottom: var(--space-4); }
.panel { margin-bottom: var(--space-4); }
.table-wrap { overflow-x: auto; }
.filters { display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-bottom: 12px; }
.field.inline { margin: 0; min-width: 160px; }
.muted { color: var(--muted); }
select { padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius); }
.row-warn td { background: color-mix(in srgb, var(--accent-amber) 12%, var(--surface-raised)); }
</style>
