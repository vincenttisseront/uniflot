<template>
  <div class="flotte-page">
    <UfBreadcrumb :crumbs="[{ label: 'Flotte' }]" />
    <header class="page-head">
      <h1 class="display">Flotte</h1>
      <p class="meta">Dernière actualisation : {{ formatTime(data?.refreshed_at) }} · Europe/Paris</p>
    </header>

    <div class="filters">
      <label>
        Recherche
        <input v-model="q" placeholder="ubuntu" />
      </label>
      <label>
        État nœud
        <select v-model="stateFilter">
          <option value="">Tous</option>
          <option value="healthy">Sain</option>
          <option value="drain">Drain</option>
          <option value="down">Down</option>
          <option value="canary">Canary</option>
        </select>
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
      <label class="checkbox-inline">
        <input v-model="quarantineOnly" type="checkbox" />
        Quarantaine
      </label>
      <button class="btn" type="button" @click="resetFilters">Réinitialiser filtres</button>
      <details class="cols-menu">
        <summary class="btn">Colonnes</summary>
        <div class="cols-list">
          <label v-for="c in allColumns" :key="c.id"><input v-model="visibleCols" type="checkbox" :value="c.id" /> {{ c.label }}</label>
        </div>
      </details>
      <NuxtLink class="btn" to="/flotte/discover">Discover réseau</NuxtLink>
      <NuxtLink class="btn btn-primary" to="/flotte/onboarding">Onboarder un hôte</NuxtLink>
    </div>

    <div v-if="selectedHosts.length" class="bulk-bar">
      <span class="tabular">{{ selectedHosts.length }} sélectionné(s)</span>
      <button class="btn" type="button" :disabled="busyBulk || !!stale" @click="bulkAction('quarantine')">Quarantaine</button>
      <button class="btn" type="button" :disabled="busyBulk || !!stale" @click="bulkAction('unquarantine')">Lever</button>
      <button class="btn" type="button" :disabled="busyBulk || !!stale" @click="bulkAction('drain')">Drain</button>
      <button class="btn btn-ghost" type="button" @click="selectedHosts = []">Annuler</button>
    </div>

    <!-- #6–9 / #28 Carte topologie live (mobile : topologie → liste) -->
    <section class="topo fleet-stack-topo" aria-labelledby="topo-title">
      <div class="topo-head">
        <h2 id="topo-title">Topologie live</h2>
        <ul class="legend" aria-label="Légende des états nœud">
          <li v-for="item in legend" :key="item.state">
            <button
              type="button"
              class="legend-btn"
              :aria-pressed="stateFilter === item.state ? 'true' : 'false'"
              @click="toggleLegend(item.state)"
            >
              <span
                class="badge"
                :class="[
                  `badge-node-${item.state}`,
                  item.state === 'healthy' ? 'node-pulse' : '',
                ]"
              >
                {{ item.label }}
              </span>
            </button>
          </li>
        </ul>
      </div>

      <div v-if="topoNodes.length" class="topo-stage">
        <svg class="topo-svg" viewBox="0 0 640 280" role="img" :aria-label="topoAria">
          <defs>
            <linearGradient id="linkGrad" x1="0%" y1="0%" x2="100%" y2="0%">
              <stop offset="0%" stop-color="#0891b2" stop-opacity="0.35" />
              <stop offset="100%" stop-color="#d97706" stop-opacity="0.45" />
            </linearGradient>
          </defs>
          <g class="links">
            <line
              v-for="(link, i) in positionedLinks"
              :key="`l-${i}`"
              :x1="link.x1"
              :y1="link.y1"
              :x2="link.x2"
              :y2="link.y2"
              class="load-link"
              :stroke-width="link.width"
              :opacity="0.35 + link.load * 0.55"
            />
          </g>
          <g
            v-for="n in positionedNodes"
            :key="n.service_id"
            class="topo-node"
            :class="[`node-state-${n.state}`, { pulse: n.state === 'healthy' }]"
            :transform="`translate(${n.x}, ${n.y})`"
            style="cursor:pointer"
            @click="openHost(n.host_name || n.label)"
            @mouseenter="topoTip = n"
            @mouseleave="topoTip = null"
          >
            <circle class="node-ring" r="42" />
            <circle class="node-core" r="34" />
            <text class="node-label" y="-6" text-anchor="middle">{{ shortHost(n.label) }}</text>
            <text class="node-sub" y="12" text-anchor="middle">{{ n.active }}/{{ n.capacity }}</text>
            <!-- #8 VRAM gauge -->
            <g class="vram-gauge" transform="translate(-28, 22)">
              <rect class="vram-track" width="56" height="5" rx="1" />
              <rect class="vram-fill" :width="Math.max(2, 56 * (n.vram_used_ratio || 0))" height="5" rx="1" />
            </g>
            <!-- #9 Sticky badge -->
            <g v-if="n.sticky_sessions > 0" class="sticky-badge" transform="translate(28, -28)">
              <circle r="12" />
              <text text-anchor="middle" dy="4">{{ n.sticky_sessions }}</text>
            </g>
          </g>
        </svg>

        <ul class="topo-mobile" aria-label="Nœuds flotte">
          <li
            v-for="n in filteredTopo"
            :key="`m-${n.service_id}`"
            class="topo-mobile-node"
            :class="`node-state-${n.state}`"
          >
            <div class="tm-top">
              <span class="badge" :class="[`badge-node-${n.state}`, n.state === 'healthy' ? 'node-pulse' : '']">{{ n.state_label }}</span>
              <strong>{{ n.label }}</strong>
              <span v-if="n.sticky_sessions > 0" class="sticky-pill" title="Sessions sticky">Sticky {{ n.sticky_sessions }}</span>
            </div>
            <div class="tm-meta">{{ n.service_name }} · {{ n.active }}/{{ n.capacity }} places</div>
            <div class="vram-inline" :title="vramTitle(n)">
              <span class="vram-label">VRAM</span>
              <span class="vram-bar"><span :style="{ width: `${Math.round((n.vram_used_ratio || 0) * 100)}%` }" /></span>
              <span class="tabular">{{ vramText(n) }}</span>
            </div>
          </li>
        </ul>
      </div>
      <p v-if="topoTip" class="topo-tip" role="status">
        {{ topoTip.label }} · {{ topoTip.state_label }} · {{ topoTip.active }}/{{ topoTip.capacity }} · VRAM {{ Math.round((topoTip.vram_used_ratio || 0) * 100) }}%
      </p>
      <p v-else-if="!topoNodes.length" class="note">Aucun nœud LLM dans la topologie pour l’instant.</p>
    </section>

    <!-- #10 Heatmap 24h -->
    <section class="heatmap" aria-labelledby="heat-title">
      <h2 id="heat-title">Charge 24 h</h2>
      <p class="heat-note">{{ data?.load_heatmap?.note || 'Modèles × nœuds' }}</p>
      <div v-if="heatRows.length" class="heat-wrap">
        <table class="heat-table" aria-label="Heatmap charge modèles par nœud">
          <thead>
            <tr>
              <th scope="col">Modèle / nœud</th>
              <th v-for="h in heatHours" :key="h" scope="col" class="hour">{{ hourLabel(h) }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in heatRows" :key="row.key">
              <th scope="row">
                <span class="heat-model">{{ row.model }}</span>
                <span class="heat-host">{{ row.host }}</span>
              </th>
              <td v-for="(cell, i) in row.cells" :key="i">
                <span
                  class="heat-cell"
                  :style="{ background: heatColor(cell) }"
                  :title="`${row.model} @ ${row.host} · h${i} · ${Math.round(cell * 100)}%`"
                />
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="note">Pas encore d’échantillon de charge.</p>
    </section>

    <section class="panel hosts-panel">
      <h2>Agents hôte</h2>
      <UfDataTable
        storage-key="fleet-hosts"
        aria-label="Agents hôte"
        :columns="hostCols"
        :rows="filteredHosts"
        row-key="id"
        :row-class="(h) => ({ quarantined: h.quarantined })"
      >
        <template #header-select>
          <input type="checkbox" :checked="allHostsSelected" @change="toggleAllHosts" aria-label="Tout sélectionner" />
        </template>
        <template #cell-select="{ row }">
          <input type="checkbox" :value="row.name" v-model="selectedHosts" :aria-label="`Sélectionner ${row.name}`" />
        </template>
        <template #cell-name="{ row }">
          <NuxtLink :to="`/flotte/${row.name}`">{{ row.name }}</NuxtLink>
          <button class="btn btn-ghost pin-btn" type="button" :title="isPinned(row.name) ? 'Retirer des favoris' : 'Épingler'" @click="togglePin(row.name)">
            <UfIcon name="pin" />
          </button>
          <div v-if="row.quarantined" class="svc warn">Quarantaine{{ row.quarantine_reason ? ` · ${row.quarantine_reason}` : '' }}</div>
          <div v-if="hostDrift(row)" class="svc warn">
            <button class="btn btn-ghost" type="button" @click="openDrift(row.name)">drift</button>
          </div>
        </template>
        <template #cell-health="{ row }">
          <UfHealthBadge :score="row.health_score" :quarantined="row.quarantined" />
        </template>
        <template #cell-agent="{ row }">
          <UfBadge :tone="row.agent_reachable ? 'ok' : row.agent_configured ? 'warn' : 'neutral'" :pulse="!!row.agent_reachable">
            {{ row.agent_status_label }}
          </UfBadge>
          <div class="svc" v-if="row.heartbeat_at">heartbeat {{ formatTime(row.heartbeat_at) }}</div>
          <div class="svc" v-if="row.last_error">{{ row.last_error }}</div>
        </template>
        <template #cell-version="{ row }">{{ row.agent_version || '—' }}</template>
        <template #cell-capacity="{ row }">{{ row.declared_capacity || row.suggested_capacity || '—' }}</template>
        <template #cell-cpu="{ row }">{{ row.cpu || '—' }}</template>
        <template #cell-gpu="{ row }">
          {{ row.gpu || '—' }}<span v-if="row.driver"> · {{ row.driver }}</span><span v-if="row.gpu_vendor"> · {{ row.gpu_vendor }}</span>
        </template>
        <template #cell-vram="{ row }">
          <div class="vram-inline compact">
            <span class="vram-bar"><span :style="{ width: `${hostVramPct(row)}%` }" /></span>
            <span class="tabular">{{ hostVramText(row) }}</span>
          </div>
        </template>
        <template #cell-labels="{ row }"><span class="mono">{{ formatLabels(row.labels) }}</span></template>
        <template #cell-actions="{ row }">
          <button class="btn" type="button" @click="openHostRail(row)">Rail</button>
          <NuxtLink class="btn" :to="`/flotte/${row.name}`">Ops</NuxtLink>
        </template>
        <template #empty>
          <UfEmpty title="Aucun agent hôte" hint="Ajustez les filtres ou onboarder un hôte.">
            <template #actions>
              <NuxtLink class="btn btn-primary" to="/flotte/onboarding">Onboarding</NuxtLink>
            </template>
          </UfEmpty>
        </template>
      </UfDataTable>
    </section>

    <div class="panel fleet-stack-list">
      <h2 class="list-title">Services flotte</h2>
      <UfDataTable
        storage-key="fleet-services"
        aria-label="Services flotte"
        :columns="serviceCols"
        :rows="filtered"
        row-key="service_id"
        empty-text="Aucun service ne correspond aux filtres."
      >
        <template #cell-host="{ row }">
          <div class="host">{{ row.host_name }}</div>
          <div class="svc">└ {{ row.service_name }}</div>
        </template>
        <template #cell-state="{ row }">
          <span
            class="badge"
            :class="[
              `badge-node-${row.node_state || 'down'}`,
              row.node_state === 'healthy' ? 'node-pulse' : '',
            ]"
          >{{ row.node_state_label || row.health_label }}</span>
          <div v-if="row.node_state === 'down' && row.last_probe_detail" class="svc warn" :title="row.last_probe_detail">
            {{ shortProbe(row.last_probe_detail) }}
          </div>
        </template>
        <template #cell-admission="{ row }">
          <span class="badge" :class="admClass(row.admission)">{{ row.admission_label }}</span>
        </template>
        <template #cell-seats="{ row }">{{ row.active }}/{{ row.capacity }}</template>
        <template #cell-vram="{ row }">
          <div class="vram-inline compact">
            <span class="vram-bar"><span :style="{ width: `${Math.round((row.vram_used_ratio || 0) * 100)}%` }" /></span>
            <span class="tabular">{{ vramText(row) }}</span>
          </div>
        </template>
        <template #cell-sticky="{ row }">
          <span v-if="row.sticky_sessions > 0" class="sticky-pill">{{ row.sticky_sessions }}</span>
          <span v-else class="svc">—</span>
        </template>
        <template #cell-models="{ row }">{{ (row.models || []).join(', ') || '—' }}</template>
        <template #cell-actions="{ row }">
          <div class="actions">
            <button
              class="btn"
              type="button"
              :disabled="row.admission !== 'admitting' || draining === row.service_id"
              @click="drain(row)"
            >
              Retirer du trafic
            </button>
            <NuxtLink class="btn" :to="`/flotte/${row.host_name}/services/${row.service_name}`">Ouvrir</NuxtLink>
          </div>
        </template>
      </UfDataTable>
    </div>

    <p class="note">Colonne « Places » = actives vues passerelle / capacité service. Topologie + heatmap = innovations #6–10.</p>
    <div v-if="actionError" class="error-box" role="alert">{{ actionError }}</div>
  </div>
</template>

<script setup lang="ts">
import type { UfColumn } from '~/types/table'

const route = useRoute()
const router = useRouter()
const { api } = useApi()
const toast = useToast()
const { stale } = useStale()
const { ws, togglePin, setFleetColumns } = useWorkspace()
const env = useState<string | null>('env', () => null)
const railHost = useState<any>('rail-host', () => null)
const data = ref<any>(null)
const q = ref(typeof route.query.q === 'string' ? route.query.q : '')
const healthFilter = ref(typeof route.query.health === 'string' ? route.query.health : '')
const stateFilter = ref(typeof route.query.state === 'string' ? route.query.state : '')
const quarantineOnly = ref(route.query.quarantine === '1')
const draining = ref('')
const actionError = ref('')
const selectedHosts = ref<string[]>([])
const busyBulk = ref(false)
const topoTip = ref<any>(null)
const allColumns = [
  { id: 'health', label: 'Santé' },
  { id: 'agent', label: 'Agent' },
  { id: 'version', label: 'Version' },
  { id: 'capacity', label: 'Capacité' },
  { id: 'cpu', label: 'CPU' },
  { id: 'gpu', label: 'GPU' },
  { id: 'vram', label: 'VRAM' },
  { id: 'labels', label: 'Labels' },
]
const visibleCols = ref<string[]>(ws.value.fleetColumns?.length ? [...ws.value.fleetColumns] : allColumns.map((c) => c.id))

watch(visibleCols, (cols) => setFleetColumns(cols), { deep: true })

function colOn(id: string) {
  return visibleCols.value.includes(id)
}

const hostCols = computed<UfColumn[]>(() => {
  const cols: UfColumn[] = [
    { key: 'select', label: '', filterable: false, width: 44 },
    { key: 'name', label: 'Hôte', width: 180 },
  ]
  if (colOn('health')) cols.push({ key: 'health', label: 'Santé', width: 100, getValue: (r) => r.health_score })
  if (colOn('agent')) cols.push({ key: 'agent', label: 'Agent', width: 150, getValue: (r) => r.agent_status_label })
  if (colOn('version')) cols.push({ key: 'version', label: 'Version', width: 100, getValue: (r) => r.agent_version })
  if (colOn('capacity')) cols.push({ key: 'capacity', label: 'Capacité', width: 90, align: 'right', getValue: (r) => r.declared_capacity || r.suggested_capacity })
  if (colOn('cpu')) cols.push({ key: 'cpu', label: 'CPU', width: 120 })
  if (colOn('gpu')) cols.push({ key: 'gpu', label: 'GPU / driver', width: 160, getValue: (r) => [r.gpu, r.driver, r.gpu_vendor].filter(Boolean).join(' ') })
  if (colOn('vram')) cols.push({ key: 'vram', label: 'VRAM', width: 140, getValue: (r) => hostVramText(r) })
  if (colOn('labels')) cols.push({ key: 'labels', label: 'Labels', width: 160, getValue: (r) => formatLabels(r.labels) })
  cols.push({ key: 'actions', label: '', filterable: false, width: 140 })
  return cols
})

const serviceCols: UfColumn[] = [
  { key: 'host', label: 'Hôte / service', width: 180, getValue: (r) => `${r.host_name} ${r.service_name}` },
  { key: 'state', label: 'État', width: 120, getValue: (r) => r.node_state_label || r.health_label },
  { key: 'admission', label: 'Admission', width: 120, getValue: (r) => r.admission_label },
  { key: 'seats', label: 'Places', width: 90, align: 'right', getValue: (r) => `${r.active}/${r.capacity}` },
  { key: 'vram', label: 'VRAM', width: 140, getValue: (r) => vramText(r) },
  { key: 'sticky', label: 'Sticky', width: 80, getValue: (r) => r.sticky_sessions || 0 },
  { key: 'models', label: 'Modèles', width: 200, getValue: (r) => (r.models || []).join(', ') },
  { key: 'actions', label: 'Actions', filterable: false, width: 200 },
]
function isPinned(name: string) {
  return ws.value.pins.includes(name)
}
function formatLabels(labels: Record<string, string> | undefined) {
  if (!labels || !Object.keys(labels).length) return '—'
  return Object.entries(labels).map(([k, v]) => `${k}=${v}`).join(', ')
}
function hostDrift(h: any) {
  return !!(h.drift_json && h.drift_json !== '[]')
}
function toggleLegend(state: string) {
  stateFilter.value = stateFilter.value === state ? '' : state
}
function openHost(name?: string) {
  if (!name) return
  navigateTo(`/flotte/${name}`)
}
function openHostRail(h: any) {
  railHost.value = h
}
function openDrift(name: string) {
  navigateTo(`/flotte/${name}`)
}
const allHostsSelected = computed(() =>
  filteredHosts.value.length > 0 && filteredHosts.value.every((h: any) => selectedHosts.value.includes(h.name)),
)
function toggleAllHosts(e: Event) {
  const on = (e.target as HTMLInputElement).checked
  selectedHosts.value = on ? filteredHosts.value.map((h: any) => h.name) : []
}
async function bulkAction(action: string) {
  if (!selectedHosts.value.length) return
  busyBulk.value = true
  try {
    // Apply per selected host labels match via hosts-bulk needs shared labels;
    // fallback: call quarantine endpoint per host when no common labels.
    for (const name of selectedHosts.value) {
      if (action === 'drain') {
        const svcs = (data.value?.services || []).filter((s: any) => s.host_name === name)
        for (const s of svcs) {
          await api(`/api/admin/hosts/${name}/services/${s.service_name}/drain`, { method: 'POST' }).catch(() =>
            api(`/api/admin/services/${s.service_id}/drain`, { method: 'POST' }).catch(() => null),
          )
        }
      } else {
        await api(`/api/admin/hosts/${name}/quarantine`, {
          method: 'POST',
          body: JSON.stringify({
            quarantined: action === 'quarantine',
            reason: action === 'quarantine' ? 'bulk ops' : '',
          }),
        })
      }
    }
    toast.success('Bulk', `${action} · ${selectedHosts.value.length} hôte(s)`)
    selectedHosts.value = []
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
    toast.error('Bulk', e.message)
  } finally {
    busyBulk.value = false
  }
}

watch([q, stateFilter, healthFilter, quarantineOnly], () => {
  const query: Record<string, string> = {}
  if (q.value) query.q = q.value
  if (stateFilter.value) query.state = stateFilter.value
  if (healthFilter.value) query.health = healthFilter.value
  if (quarantineOnly.value) query.quarantine = '1'
  router.replace({ query })
})

const legend = computed(() => data.value?.topology?.legend || [
  { state: 'healthy', label: 'Sain' },
  { state: 'drain', label: 'Drain' },
  { state: 'down', label: 'Down' },
  { state: 'canary', label: 'Canary' },
])

const topoNodes = computed(() => data.value?.topology?.nodes || [])
const topoLinks = computed(() => data.value?.topology?.links || [])

const filteredTopo = computed(() => {
  return topoNodes.value.filter((n: any) => {
    if (stateFilter.value && n.state !== stateFilter.value) return false
    if (!q.value) return true
    const hay = `${n.host_name} ${n.service_name} ${n.label}`.toLowerCase()
    return hay.includes(q.value.toLowerCase())
  })
})

const filtered = computed(() => {
  const list = data.value?.services || []
  return list.filter((s: any) => {
    if (healthFilter.value && s.health !== healthFilter.value) return false
    if (stateFilter.value && s.node_state !== stateFilter.value) return false
    if (!q.value) return true
    const hay = `${s.host_name} ${s.service_name}`.toLowerCase()
    return hay.includes(q.value.toLowerCase())
  })
})

const filteredHosts = computed(() => {
  const list = data.value?.hosts || []
  return list.filter((h: any) => {
    if (quarantineOnly.value && !h.quarantined) return false
    if (!q.value) return true
    const labels = h.labels ? Object.entries(h.labels).map(([k, v]) => `${k}=${v}`).join(' ') : ''
    const hay = `${h.name} ${h.gpu_vendor || ''} ${labels}`.toLowerCase()
    return hay.includes(q.value.toLowerCase())
  })
})

const positionedNodes = computed(() => {
  const nodes = filteredTopo.value
  const n = nodes.length
  if (!n) return []
  const cx = 320
  const cy = 140
  if (n === 2) {
    return [
      { ...nodes[0], x: 160, y: cy },
      { ...nodes[1], x: 480, y: cy },
    ]
  }
  if (n === 1) {
    return [{ ...nodes[0], x: cx, y: cy }]
  }
  const radius = 110
  return nodes.map((node: any, i: number) => {
    const angle = -Math.PI / 2 + (i / n) * Math.PI * 2
    return {
      ...node,
      x: cx + Math.cos(angle) * radius,
      y: cy + Math.sin(angle) * radius * 0.85,
    }
  })
})

const positionedLinks = computed(() => {
  const byId: Record<string, any> = {}
  for (const n of positionedNodes.value) byId[n.service_id] = n
  return topoLinks.value
    .map((l: any) => {
      const a = byId[l.from]
      const b = byId[l.to]
      if (!a || !b) return null
      return {
        x1: a.x,
        y1: a.y,
        x2: b.x,
        y2: b.y,
        load: l.load || 0,
        width: 2 + (l.load || 0) * 10,
      }
    })
    .filter(Boolean)
})

const topoAria = computed(() => {
  const names = filteredTopo.value.map((n: any) => n.label).join(', ')
  return `Graphe des nœuds ${names || 'vide'}`
})

const heatHours = computed(() => Array.from({ length: 24 }, (_, i) => i))

const heatRows = computed(() => {
  const heat = data.value?.load_heatmap
  if (!heat?.cells?.length) return []
  const map = new Map<string, { key: string, model: string, host: string, cells: number[] }>()
  for (const c of heat.cells) {
    const key = `${c.model}@@${c.host_name || c.service_id}`
    if (!map.has(key)) {
      map.set(key, {
        key,
        model: c.model,
        host: c.host_name || c.service_id,
        cells: Array(24).fill(0),
      })
    }
    const row = map.get(key)!
    if (c.hour >= 0 && c.hour < 24) row.cells[c.hour] = c.load || 0
  }
  return Array.from(map.values()).sort((a, b) => a.key.localeCompare(b.key))
})

function hourLabel(h: number) {
  if (h % 4 !== 0) return ''
  return String(h)
}

function heatColor(load: number) {
  const t = Math.max(0, Math.min(1, load || 0))
  if (t < 0.33) {
    return `color-mix(in srgb, var(--heat-mid) ${Math.round(t * 90)}%, var(--heat-low))`
  }
  if (t < 0.66) {
    return `color-mix(in srgb, var(--heat-high) ${Math.round((t - 0.33) * 120)}%, var(--heat-mid))`
  }
  return `color-mix(in srgb, var(--heat-high) ${Math.round(70 + t * 30)}%, var(--node-down))`
}

function shortHost(label: string) {
  if (!label) return '—'
  return label.replace(/^ubuntu-/, '').toUpperCase()
}

function shortProbe(detail: string) {
  const t = (detail || '').trim()
  if (!t) return ''
  if (t.length <= 110) return t
  return `${t.slice(0, 107)}…`
}

function vramText(n: any) {
  const total = n.vram_mb || 0
  const free = n.vram_free_mb || 0
  if (!total) return '—'
  const used = Math.max(0, total - free)
  return `${Math.round(used / 1024)}/${Math.round(total / 1024)} Go`
}

function vramTitle(n: any) {
  return `VRAM utilisée ${vramText(n)}`
}

function hostVramPct(h: any) {
  const total = h.vram_mb || 0
  const free = h.vram_free_mb || 0
  if (!total) return 0
  return Math.round(((total - free) / total) * 100)
}

function hostVramText(h: any) {
  return vramText({ vram_mb: h.vram_mb, vram_free_mb: h.vram_free_mb })
}

function resetFilters() {
  q.value = ''
  healthFilter.value = ''
  stateFilter.value = ''
  quarantineOnly.value = false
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
    toast.warn('Retiré du trafic', `${s.host_name} / ${s.service_name}`)
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
    toast.error('Drain impossible', e.message)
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
.flotte-page { animation: topo-fade-in 0.45s ease-out both; }
.legend-btn { border: 0; background: transparent; padding: 0; cursor: pointer; }
.legend-btn[aria-pressed="true"] .badge { outline: 2px solid var(--focus); }
.topo-tip { margin: 8px 0 0; color: var(--muted); font-size: 0.9rem; }
.bulk-bar {
  display: flex; flex-wrap: wrap; gap: 8px; align-items: center;
  margin-bottom: var(--space-3); padding: var(--space-3);
  border: 1px solid var(--border); border-radius: var(--radius);
  background: var(--surface-raised);
}
.cols-menu { position: relative; }
.cols-menu summary { list-style: none; }
.cols-list {
  position: absolute; z-index: 20; margin-top: 4px; padding: 8px;
  background: var(--surface-raised); border: 1px solid var(--border);
  border-radius: var(--radius); display: grid; gap: 4px; min-width: 140px;
}
.checkbox-inline { display: flex; align-items: center; gap: 6px; color: var(--muted); font-size: 0.9rem; }
.pin-btn { padding: 2px 4px; min-height: 0; }
.page-head { margin-bottom: var(--space-4); }
h1 { margin: 0 0 4px; font-size: clamp(1.6rem, 2.4vw, 2rem); }
h2 { margin: 0 0 12px; font-size: 1.05rem; font-family: var(--font-display); }
.meta { color: var(--muted); margin: 0; }
.filters {
  display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-bottom: var(--space-5);
}
.filters label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted); }
.filters input, .filters select {
  padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius); background: #fff; color: var(--text);
}

.topo {
  margin-bottom: var(--space-5);
  padding: var(--space-4) 0;
}
.topo-head {
  display: flex; flex-wrap: wrap; gap: var(--space-3); align-items: center; justify-content: space-between;
  margin-bottom: var(--space-3);
}
.legend {
  list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 8px;
}
.topo-stage {
  position: relative;
  min-height: 220px;
}
.topo-svg {
  width: 100%;
  max-width: 720px;
  height: auto;
  display: block;
  margin: 0 auto;
}
.load-link {
  stroke: url(#linkGrad);
  stroke-linecap: round;
  fill: none;
}
.node-ring {
  fill: color-mix(in srgb, var(--node-color, var(--accent-cyan)) 18%, transparent);
  stroke: var(--node-color, var(--accent-cyan));
  stroke-width: 2.5;
}
.node-core {
  fill: color-mix(in srgb, var(--surface-raised) 88%, var(--node-color, var(--accent-cyan)));
  stroke: color-mix(in srgb, var(--node-color, var(--accent-cyan)) 35%, var(--border));
  stroke-width: 1;
}
.topo-node.pulse .node-ring {
  animation: node-pulse 2.4s ease-in-out infinite;
  transform-box: fill-box;
  transform-origin: center;
}
.node-label {
  font-family: var(--font-display);
  font-size: 13px;
  font-weight: 700;
  fill: var(--text);
}
.node-sub {
  font-family: var(--mono);
  font-size: 10px;
  fill: var(--muted);
}
.vram-track { fill: color-mix(in srgb, var(--border) 70%, transparent); }
.vram-fill { fill: var(--accent-cyan); }
.sticky-badge circle {
  fill: var(--accent-amber);
  stroke: var(--surface-raised);
  stroke-width: 2;
}
.sticky-badge text {
  font-family: var(--mono);
  font-size: 10px;
  font-weight: 700;
  fill: #fff;
}
.sticky-badge { animation: sticky-pop 0.35s ease-out both; }

.topo-mobile { display: none; list-style: none; margin: 0; padding: 0; }
.topo-mobile-node {
  padding: var(--space-3) 0;
  border-bottom: 1px solid var(--border);
}
.tm-top { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.tm-meta { color: var(--muted); font-size: 0.9rem; margin: 4px 0 8px; }

.sticky-pill {
  display: inline-flex;
  align-items: center;
  padding: 1px 8px;
  border-radius: var(--radius);
  background: color-mix(in srgb, var(--accent-amber) 18%, var(--surface));
  border: 1px solid color-mix(in srgb, var(--accent-amber) 45%, var(--border));
  color: var(--accent-amber);
  font-family: var(--mono);
  font-size: 0.85em;
  animation: sticky-pop 0.35s ease-out both;
}

.vram-inline {
  display: flex; align-items: center; gap: 8px; min-width: 120px;
}
.vram-inline.compact { min-width: 90px; }
.vram-label { color: var(--muted); font-size: 0.8rem; }
.vram-bar {
  flex: 1;
  height: 5px;
  background: color-mix(in srgb, var(--border) 80%, transparent);
  border-radius: 1px;
  overflow: hidden;
  min-width: 48px;
}
.vram-bar > span {
  display: block;
  height: 100%;
  background: var(--accent-cyan);
}

.heatmap { margin-bottom: var(--space-5); }
.heat-note { color: var(--muted); margin: -4px 0 12px; font-size: 0.9rem; }
.heat-wrap { overflow-x: auto; }
.heat-table {
  border-collapse: separate;
  border-spacing: 2px;
  width: max-content;
  min-width: 100%;
  font-size: 0.78rem;
}
.heat-table th, .heat-table td { padding: 0; border: 0; vertical-align: middle; }
.heat-table thead th.hour {
  color: var(--muted);
  font-weight: 500;
  text-align: center;
  width: 14px;
  font-family: var(--mono);
}
.heat-table tbody th {
  text-align: left;
  padding-right: 10px;
  white-space: nowrap;
  font-weight: 500;
}
.heat-model { display: block; font-family: var(--mono); }
.heat-host { display: block; color: var(--muted); font-size: 0.85em; }
.heat-cell {
  display: block;
  width: 14px;
  height: 18px;
  border-radius: 1px;
}

.hosts-panel { margin-bottom: var(--space-4); }
.table-wrap { overflow-x: auto; padding: 0; }
.list-title {
  margin: 0;
  padding: var(--space-3) 12px 0;
  font-size: 1.05rem;
  font-family: var(--font-display);
}
.table { margin: 0; }
.table th, .table td { padding-left: 12px; padding-right: 12px; }
.host { font-weight: 600; }
.svc { color: var(--muted); font-size: 0.92rem; }
.svc.warn { color: var(--warn); }
tr.quarantined td { background: color-mix(in srgb, var(--warn) 8%, transparent); }
.actions { display: flex; flex-wrap: wrap; gap: 8px; }
.note { color: var(--muted); font-size: 0.9rem; margin-top: 12px; }

@media (max-width: 720px) {
  /* #28 — mobile flotte stack : topologie → liste */
  .flotte-page {
    display: flex;
    flex-direction: column;
  }
  .fleet-stack-topo { order: 1; }
  .heatmap { order: 2; }
  .hosts-panel { order: 3; }
  .fleet-stack-list { order: 4; }
  .note, .error-box { order: 5; }
  .topo-svg { display: none; }
  .topo-mobile { display: block; }
  .topo-mobile-node {
    padding: var(--space-4) var(--space-2);
    border-bottom: 1px solid var(--border);
    background: color-mix(in srgb, var(--surface-raised) 70%, transparent);
  }
  .heat-table thead th.hour { font-size: 0.65rem; }
  .heat-cell { width: 10px; height: 16px; }
  .filters { margin-bottom: var(--space-3); }
}
</style>
