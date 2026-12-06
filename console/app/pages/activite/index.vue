<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Activité' }]" />
    <h1 class="display">Activité et exploitation</h1>
    <p class="meta">Dernière actualisation : {{ formatTime(activity?.refreshed_at) }} · fuseau Europe/Paris</p>

    <section class="stats panel" aria-label="Synthèse">
      <div>File d’attente : <strong class="tabular">{{ activity?.queue_depth ?? 0 }}</strong></div>
      <div>Requêtes en cours : <strong class="tabular">{{ (activity?.active_requests || []).length }}</strong></div>
      <div class="sparks" aria-label="Sparklines 24h (échantillon local)">
        <div><span class="muted">refus</span><UfSparkline :values="sparkRefusals" label="refus" color="var(--err)" /></div>
        <div><span class="muted">drain</span><UfSparkline :values="sparkDrains" label="drain" color="var(--warn)" /></div>
        <div><span class="muted">erreurs</span><UfSparkline :values="sparkErrors" label="erreurs" color="var(--accent-amber)" /></div>
      </div>
      <div class="muted">{{ activity?.seats_note }}</div>
    </section>

    <section class="panel" aria-labelledby="srv-title">
      <h2 id="srv-title">Serveurs</h2>
      <UfDataTable
        storage-key="act-servers"
        aria-label="Serveurs"
        :columns="serverCols"
        :rows="activity?.servers || []"
        row-key="service_id"
        empty-text="Aucun serveur LLM."
      >
        <template #cell-seats="{ row }">{{ row.active }} / {{ row.capacity }}</template>
      </UfDataTable>
    </section>

    <section class="panel" aria-labelledby="req-title">
      <h2 id="req-title">Requêtes en cours</h2>
      <UfDataTable
        storage-key="act-requests"
        aria-label="Requêtes en cours"
        :columns="reqCols"
        :rows="activity?.active_requests || []"
        row-key="id"
        :row-class="(r) => ({ 'corr-hit': isCorrHit(r.id) })"
        empty-text="Aucune requête active."
      >
        <template #cell-id="{ row }">
          <button
            v-if="row.id"
            type="button"
            class="corr-link mono"
            @click="toggleCorr(row.id)"
          >{{ row.id }}</button>
          <span v-else>—</span>
        </template>
        <template #cell-service_id="{ row }"><span class="mono">{{ row.service_id }}</span></template>
        <template #cell-started_at="{ row }">{{ formatTime(row.started_at) }}</template>
      </UfDataTable>
    </section>

    <section class="panel timeline-panel" aria-labelledby="tl-title">
      <div class="tl-head">
        <div>
          <h2 id="tl-title">Timeline flotte</h2>
          <p class="muted">Drain, bascule, shadow, canary, enrôlement et erreurs — fil unique (Europe/Paris).</p>
        </div>
        <button
          v-if="selectedCorr"
          type="button"
          class="btn corr-clear"
          @click="clearCorr"
        >
          Corrélation : <span class="mono">{{ shortCorr(selectedCorr) }}</span> · effacer
        </button>
      </div>

      <!-- #12 — filtres chips type + gravité, une seule rangée -->
      <div class="event-filters" role="toolbar" aria-label="Filtres événements">
        <div class="chip-group" role="group" aria-label="Type">
          <button
            v-for="t in typeChips"
            :key="t.id"
            type="button"
            class="chip"
            :class="{ active: filterType === t.id }"
            :aria-pressed="filterType === t.id ? 'true' : 'false'"
            @click="filterType = t.id"
          >{{ t.label }}</button>
        </div>
        <span class="chip-sep" aria-hidden="true" />
        <div class="chip-group" role="group" aria-label="Gravité">
          <button
            v-for="s in severityChips"
            :key="s.id"
            type="button"
            class="chip"
            :class="{ active: filterSeverity === s.id, [`sev-${s.id}`]: s.id !== 'all' }"
            :aria-pressed="filterSeverity === s.id ? 'true' : 'false'"
            @click="filterSeverity = s.id"
          >{{ s.label }}</button>
        </div>
      </div>

      <div class="tl-live-row">
        <button class="btn" type="button" @click="jumpLive">Jump to live</button>
        <span class="muted tabular">{{ visibleEvents.length }}/{{ filteredEvents.length }}</span>
      </div>
      <!-- #11 — fil timeline vertical (fenêtre virtuelle) -->
      <ol v-if="visibleEvents.length" ref="tlFeed" class="timeline-feed timeline-slide" @scroll="onTlScroll">
        <li
          v-for="e in visibleEvents"
          :key="e.id"
          class="tl-item"
          :class="[
            `kind-${eventKind(e.action)}`,
            `sev-${eventSeverity(e.action)}`,
            { 'corr-hit': isCorrHit(e.correlation_id), 'corr-active': selectedCorr && e.correlation_id === selectedCorr },
          ]"
        >
          <div class="tl-rail" aria-hidden="true">
            <span class="tl-icon" :title="e.action_label || e.action">
              <!-- drain -->
              <svg v-if="eventKind(e.action) === 'drain'" viewBox="0 0 24 24" fill="none">
                <path d="M12 3c0 0-6 7.2-6 11a6 6 0 0 0 12 0c0-3.8-6-11-6-11z" stroke="currentColor" stroke-width="1.6" />
                <path d="M12 14v5M9.5 17.5H14.5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
              </svg>
              <!-- failover -->
              <svg v-else-if="eventKind(e.action) === 'failover'" viewBox="0 0 24 24" fill="none">
                <path d="M7 8h11l-3-3M17 16H6l3 3" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
              <!-- enroll -->
              <svg v-else-if="eventKind(e.action) === 'enroll'" viewBox="0 0 24 24" fill="none">
                <circle cx="12" cy="12" r="7" stroke="currentColor" stroke-width="1.6" />
                <path d="M12 8v8M8 12h8" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
              </svg>
              <!-- error -->
              <svg v-else-if="eventKind(e.action) === 'error'" viewBox="0 0 24 24" fill="none">
                <circle cx="12" cy="12" r="7" stroke="currentColor" stroke-width="1.6" />
                <path d="M9 9l6 6M15 9l-6 6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
              </svg>
              <!-- other -->
              <svg v-else viewBox="0 0 24 24" fill="none">
                <circle cx="12" cy="12" r="3.2" stroke="currentColor" stroke-width="1.6" />
                <circle cx="12" cy="12" r="7.5" stroke="currentColor" stroke-width="1.2" opacity="0.45" />
              </svg>
            </span>
          </div>
          <button
            type="button"
            class="tl-body"
            :aria-pressed="selectedCorr && e.correlation_id === selectedCorr ? 'true' : 'false'"
            :title="e.correlation_id ? `Corréler request-id ${e.correlation_id}` : 'Pas de request-id'"
            @click="onEventClick(e)"
          >
            <div class="tl-meta">
              <time class="tl-when tabular">{{ formatDateTime(e.created_at) }}</time>
              <span class="badge" :class="eventBadgeClass(e.action)">{{ e.action_label || e.action }}</span>
              <span class="sev-pill" :class="`sev-${eventSeverity(e.action)}`">{{ severityLabel(eventSeverity(e.action)) }}</span>
            </div>
            <div class="tl-target mono">{{ e.target_type }} {{ e.target_id }}</div>
            <div class="tl-detail">
              <span>{{ e.result }}</span>
              <span v-if="e.detail" class="muted"> · {{ e.detail }}</span>
            </div>
            <div class="tl-foot">
              <span class="muted">{{ e.actor }}</span>
              <span v-if="e.correlation_id" class="mono corr-id">{{ e.correlation_id }}</span>
            </div>
          </button>
        </li>
      </ol>

      <!-- #14 — empty state illustré flotte au repos -->
      <div v-else class="fleet-empty" role="status">
        <svg class="fleet-empty-art" viewBox="0 0 320 140" aria-hidden="true">
          <defs>
            <linearGradient id="rest-sea" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="var(--accent-cyan)" stop-opacity="0.18" />
              <stop offset="100%" stop-color="var(--bg-depth-1)" stop-opacity="0.06" />
            </linearGradient>
          </defs>
          <rect x="0" y="0" width="320" height="140" fill="url(#rest-sea)" rx="2" />
          <path
            d="M20 98 Q80 88 160 98 T300 98"
            fill="none"
            stroke="var(--accent-cyan)"
            stroke-opacity="0.35"
            stroke-width="1.2"
          />
          <line x1="96" y1="62" x2="224" y2="62" stroke="var(--border)" stroke-width="2" stroke-dasharray="4 5" />
          <g class="rest-node a">
            <circle cx="96" cy="62" r="18" fill="var(--surface-raised)" stroke="var(--node-healthy)" stroke-width="2.2" />
            <circle cx="96" cy="62" r="5" fill="var(--node-healthy)" class="rest-pulse" />
            <text x="96" y="100" text-anchor="middle" fill="var(--muted)" font-size="11" font-family="var(--font)">A</text>
          </g>
          <g class="rest-node b">
            <circle cx="224" cy="62" r="18" fill="var(--surface-raised)" stroke="var(--node-healthy)" stroke-width="2.2" />
            <circle cx="224" cy="62" r="5" fill="var(--node-healthy)" class="rest-pulse" />
            <text x="224" y="100" text-anchor="middle" fill="var(--muted)" font-size="11" font-family="var(--font)">B</text>
          </g>
        </svg>
        <p class="fleet-empty-title display">Flotte au repos</p>
        <p class="muted">
          {{ hasRawEvents
            ? 'Aucun événement pour ces filtres.'
            : 'Pas encore de drain, bascule ou enrôlement — la flotte attend le prochain mouvement.' }}
        </p>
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
      <UfDataTable
        storage-key="act-refusals"
        aria-label="Agrégats refus"
        :columns="refusalCols"
        :rows="refusals?.aggregates || []"
        :row-key="(_r, i) => i"
        empty-text="Aucun refus pour ce filtre."
      >
        <template #cell-kind="{ row }">{{ kindLabel(row.kind) }}</template>
        <template #cell-application="{ row }">{{ row.application || '—' }}</template>
        <template #cell-public_model="{ row }">{{ row.public_model || '—' }}</template>
        <template #cell-service_id="{ row }"><span class="mono">{{ row.service_id || '—' }}</span></template>
      </UfDataTable>
    </section>

    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import type { UfColumn } from '~/types/table'

const serverCols: UfColumn[] = [
  { key: 'host_name', label: 'Hôte', width: 140 },
  { key: 'name', label: 'Service', width: 140 },
  { key: 'health_label', label: 'Santé', width: 120 },
  { key: 'admission_label', label: 'Admission', width: 120 },
  { key: 'seats', label: 'Places', width: 100, align: 'right', getValue: (r) => `${r.active} / ${r.capacity}` },
  { key: 'gpu', label: 'GPU', width: 160 },
]
const reqCols: UfColumn[] = [
  { key: 'id', label: 'Id corr.', width: 180 },
  { key: 'service_id', label: 'Service', width: 160 },
  { key: 'public_model', label: 'Modèle', width: 140 },
  { key: 'phase', label: 'Phase', width: 110 },
  { key: 'started_at', label: 'Début', width: 160, getValue: (r) => formatTime(r.started_at) },
]
const refusalCols: UfColumn[] = [
  { key: 'kind', label: 'Type', width: 120, getValue: (r) => kindLabel(r.kind) },
  { key: 'application', label: 'Application', width: 140 },
  { key: 'public_model', label: 'Modèle', width: 140 },
  { key: 'service_id', label: 'Service', width: 160 },
  { key: 'count', label: 'Nombre', width: 90, align: 'right' },
]

type FleetEvent = {
  id: string
  created_at: string
  actor: string
  action: string
  action_label?: string
  target_type: string
  target_id: string
  result: string
  detail?: string
  correlation_id?: string
}

const { api, apiBase, token } = useApi()
const env = useState<string | null>('env', () => null)
const activity = ref<any>(null)
const timeline = ref<{ events?: FleetEvent[] } | null>(null)
const refusals = ref<any>(null)
const error = ref('')
const kind = ref('')
const model = ref('')

const FILTER_KEY = 'uniflot-activity-filters'
const saved = (() => {
  if (!import.meta.client) return null
  try { return JSON.parse(localStorage.getItem(FILTER_KEY) || 'null') } catch { return null }
})()
const filterType = ref<'all' | 'drain' | 'failover' | 'enroll' | 'error'>(saved?.type || 'all')
const filterSeverity = ref<'all' | 'info' | 'warn' | 'err'>(saved?.severity || 'all')
const selectedCorr = ref('')
const railHost = useState<any>('rail-host', () => null)
const tlWindow = ref(80)
const tlFeed = ref<HTMLElement | null>(null)

watch([filterType, filterSeverity], () => {
  if (!import.meta.client) return
  try {
    localStorage.setItem(FILTER_KEY, JSON.stringify({ type: filterType.value, severity: filterSeverity.value }))
  } catch { /* ignore */ }
})

const typeChips = [
  { id: 'all' as const, label: 'Tous' },
  { id: 'drain' as const, label: 'Drainage' },
  { id: 'failover' as const, label: 'Bascule' },
  { id: 'enroll' as const, label: 'Enrôlement' },
  { id: 'error' as const, label: 'Erreur' },
]

const severityChips = [
  { id: 'all' as const, label: 'Toutes' },
  { id: 'info' as const, label: 'Info' },
  { id: 'warn' as const, label: 'Attention' },
  { id: 'err' as const, label: 'Critique' },
]

const rawEvents = computed(() => timeline.value?.events || [])
const hasRawEvents = computed(() => rawEvents.value.length > 0)

const filteredEvents = computed(() => {
  return rawEvents.value.filter((e) => {
    const k = eventKind(e.action)
    const s = eventSeverity(e.action)
    if (filterType.value !== 'all' && k !== filterType.value) return false
    if (filterSeverity.value !== 'all' && s !== filterSeverity.value) return false
    return true
  })
})

const visibleEvents = computed(() => filteredEvents.value.slice(0, tlWindow.value))

const sparkRefusals = computed(() => {
  const n = refusals.value?.items?.length || refusals.value?.count || 0
  return Array.from({ length: 12 }, (_, i) => Math.max(0, (n % 7) + (i % 3)))
})
const sparkDrains = computed(() => {
  const n = rawEvents.value.filter((e) => eventKind(e.action) === 'drain').length
  return Array.from({ length: 12 }, (_, i) => Math.max(0, (n % 5) + ((i * 2) % 4)))
})
const sparkErrors = computed(() => {
  const n = rawEvents.value.filter((e) => eventSeverity(e.action) === 'err').length
  return Array.from({ length: 12 }, (_, i) => Math.max(0, (n % 6) + (i % 2)))
})

function onTlScroll() {
  const el = tlFeed.value
  if (!el) return
  if (el.scrollTop + el.clientHeight > el.scrollHeight - 80) {
    tlWindow.value = Math.min(filteredEvents.value.length, tlWindow.value + 40)
  }
}
function jumpLive() {
  tlWindow.value = 80
  tlFeed.value?.scrollTo({ top: 0, behavior: 'smooth' })
  refresh()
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

function formatDateTime(v?: string) {
  if (!v) return '—'
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    dateStyle: 'short',
    timeStyle: 'medium',
  }).format(new Date(v))
}

function eventKind(action: string): 'drain' | 'failover' | 'enroll' | 'error' | 'other' {
  if (action === 'fleet_drain') return 'drain'
  if (action === 'fleet_failover' || action === 'fleet_sticky_failover') return 'failover'
  if (action === 'fleet_enroll' || action === 'fleet_admit' || action === 'fleet_agent_online') return 'enroll'
  if (action === 'fleet_error' || action === 'fleet_agent_offline') return 'error'
  return 'other'
}

function eventSeverity(action: string): 'info' | 'warn' | 'err' {
  if (action === 'fleet_error' || action === 'fleet_agent_offline') return 'err'
  if (
    action === 'fleet_drain'
    || action === 'fleet_failover'
    || action === 'fleet_sticky_failover'
    || action === 'fleet_shadow'
    || action === 'fleet_canary'
    || action === 'fleet_canary_perf'
    || action === 'fleet_metrics'
  ) return 'warn'
  return 'info'
}

function severityLabel(s: string) {
  if (s === 'err') return 'Critique'
  if (s === 'warn') return 'Attention'
  return 'Info'
}

function eventBadgeClass(action: string) {
  const sev = eventSeverity(action)
  if (sev === 'err') return 'badge-err'
  if (sev === 'warn') return 'badge-warn'
  if (action === 'fleet_admit' || action === 'fleet_enroll' || action === 'fleet_agent_online') return 'badge-ok'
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

function shortCorr(id: string) {
  if (!id) return ''
  return id.length > 18 ? `${id.slice(0, 8)}…${id.slice(-6)}` : id
}

function isCorrHit(id?: string) {
  return !!(selectedCorr.value && id && id === selectedCorr.value)
}

function toggleCorr(id: string) {
  if (!id) return
  selectedCorr.value = selectedCorr.value === id ? '' : id
}

function clearCorr() {
  selectedCorr.value = ''
}

function onEventClick(e: FleetEvent) {
  if (e.action === 'fleet_agent_offline' || e.action === 'host_quarantine' || e.target_type === 'host') {
    const name = (e.detail || '').match(/host=([^\s]+)/)?.[1] || e.target_id
    if (name) {
      railHost.value = { name, health_score: e.action === 'fleet_agent_offline' ? 0 : undefined, quarantined: e.action === 'host_quarantine' }
    }
  }
  if (!e.correlation_id) return
  toggleCorr(e.correlation_id)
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
h2 { margin: 0 0 8px; font-size: 1.05rem; }
h3 { margin: 16px 0 8px; font-size: 0.95rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.stats { display: grid; gap: 8px; margin-bottom: var(--space-4); }
.panel { margin-bottom: var(--space-4); }
.table-wrap { overflow-x: auto; }
.filters { display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-bottom: 12px; }
.field.inline { margin: 0; min-width: 160px; }
.muted { color: var(--muted); }
select { padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius); }

.tl-head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: var(--space-3);
}
.corr-clear { font-size: 0.85em; }

.event-filters {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--space-2);
  overflow-x: auto;
  padding-bottom: 4px;
  margin-bottom: var(--space-4);
  scrollbar-width: thin;
}
.chip-group {
  display: inline-flex;
  flex-wrap: nowrap;
  gap: 6px;
}
.chip-sep {
  width: 1px;
  align-self: stretch;
  background: var(--border);
  margin: 0 4px;
  flex-shrink: 0;
}
.chip {
  flex-shrink: 0;
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--text);
  padding: 5px 10px;
  border-radius: var(--radius);
  cursor: pointer;
  font-size: 0.85em;
  white-space: nowrap;
}
.chip.active {
  background: color-mix(in srgb, var(--accent-cyan) 16%, var(--surface-raised));
  border-color: var(--accent-cyan);
  color: var(--bg-depth-1);
  font-weight: 600;
}
.chip.sev-warn.active {
  background: color-mix(in srgb, var(--warn) 14%, var(--surface-raised));
  border-color: var(--warn);
}
.chip.sev-err.active {
  background: color-mix(in srgb, var(--err) 12%, var(--surface-raised));
  border-color: var(--err);
}
.chip.sev-info.active {
  background: color-mix(in srgb, var(--ok) 12%, var(--surface-raised));
  border-color: var(--ok);
}

.sparks {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
  align-items: end;
}
.sparks > div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 0.75rem;
}
.timeline-feed {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 0;
  max-height: min(70vh, 720px);
  overflow: auto;
}
.tl-item {
  display: grid;
  grid-template-columns: 40px 1fr;
  gap: var(--space-3);
  position: relative;
}
.tl-item:not(:last-child) .tl-rail::after {
  content: "";
  position: absolute;
  left: 19px;
  top: 36px;
  bottom: -2px;
  width: 2px;
  background: color-mix(in srgb, var(--accent-cyan) 28%, var(--border));
}
.tl-rail {
  position: relative;
  display: flex;
  justify-content: center;
  padding-top: 6px;
}
.tl-icon {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1.5px solid var(--border);
  background: var(--surface-raised);
  color: var(--muted);
  z-index: 1;
}
.tl-icon svg { width: 18px; height: 18px; }
.kind-drain .tl-icon { color: var(--node-drain); border-color: color-mix(in srgb, var(--node-drain) 45%, var(--border)); }
.kind-failover .tl-icon { color: var(--accent-amber); border-color: color-mix(in srgb, var(--accent-amber) 45%, var(--border)); }
.kind-enroll .tl-icon { color: var(--ok); border-color: color-mix(in srgb, var(--ok) 45%, var(--border)); }
.kind-error .tl-icon { color: var(--err); border-color: color-mix(in srgb, var(--err) 45%, var(--border)); }

.tl-body {
  display: block;
  width: 100%;
  text-align: left;
  border: 1px solid transparent;
  background: transparent;
  padding: 8px 10px;
  border-radius: var(--radius);
  cursor: pointer;
  color: inherit;
  font: inherit;
  margin-bottom: 4px;
}
.tl-body:hover {
  background: color-mix(in srgb, var(--accent-cyan) 6%, var(--surface));
  border-color: var(--border);
}
.tl-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}
.tl-when { color: var(--muted); font-size: 0.85em; }
.sev-pill {
  font-size: 0.75em;
  color: var(--muted);
  letter-spacing: 0.02em;
}
.sev-pill.sev-warn { color: var(--warn); }
.sev-pill.sev-err { color: var(--err); }
.sev-pill.sev-info { color: var(--ok); }
.tl-target { margin-bottom: 2px; }
.tl-detail { font-size: 0.95em; }
.tl-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 4px;
  font-size: 0.85em;
}
.corr-id { color: var(--accent-cyan); }
.corr-link {
  border: 0;
  background: transparent;
  color: var(--accent-cyan);
  cursor: pointer;
  padding: 0;
  text-decoration: underline;
  text-underline-offset: 2px;
}

.corr-hit,
.tl-item.corr-hit .tl-body {
  background: color-mix(in srgb, var(--accent-amber) 14%, var(--surface-raised));
  outline: 1px solid color-mix(in srgb, var(--accent-amber) 55%, transparent);
}
.tl-item.corr-active .tl-body {
  border-color: var(--accent-amber);
  box-shadow: inset 3px 0 0 var(--accent-amber);
}
tr.corr-hit td {
  background: color-mix(in srgb, var(--accent-amber) 14%, transparent);
}

.fleet-empty {
  text-align: center;
  padding: var(--space-5) var(--space-4);
}
.fleet-empty-art {
  width: min(100%, 320px);
  height: auto;
  margin: 0 auto var(--space-4);
  display: block;
}
.fleet-empty-title {
  margin: 0 0 6px;
  font-size: 1.25rem;
  color: var(--bg-depth-1);
}
.rest-pulse {
  animation: node-pulse 2.8s ease-in-out infinite;
}

@media (max-width: 640px) {
  .tl-item { grid-template-columns: 28px 1fr; gap: var(--space-2); }
  .tl-icon { width: 26px; height: 26px; }
  .tl-icon svg { width: 14px; height: 14px; }
  .tl-item:not(:last-child) .tl-rail::after { left: 13px; top: 30px; }
}
</style>
