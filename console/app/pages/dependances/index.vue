<template>
  <div class="dep-page" :aria-busy="loading ? 'true' : 'false'">
    <UfBreadcrumb :crumbs="[{ label: 'Dépendances' }]" />
    <header class="head">
      <div>
        <h1 class="display">Dépendances</h1>
        <p class="meta">
          Hôtes à gauche, services à droite. Les traits suivent le rattachement ;
          les courbes sont les flux entre services qui partagent un modèle.
          <template v-if="refreshed"> Dernière actualisation : {{ refreshed }}.</template>
        </p>
      </div>
      <button class="btn" type="button" :disabled="loading" @click="load">
        {{ loading ? 'Actualisation…' : 'Actualiser' }}
      </button>
    </header>

    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
    <UfSkeleton v-if="loading && !data" variant="block" height="280px" />
    <UfEmpty
      v-else-if="showEmpty"
      title="Aucun hôte"
      hint="Passez par l’assistant pour enrôler une machine. Le graphe suit ensuite la flotte."
    >
      <template #actions>
        <NuxtLink class="btn btn-primary" to="/assistant">Ouvrir l’assistant</NuxtLink>
      </template>
    </UfEmpty>

    <template v-else-if="data">
      <div class="toolbar">
        <label>
          Recherche
          <input
            v-model="q"
            type="search"
            placeholder="hôte ou service"
            autocomplete="off"
            spellcheck="false"
          />
        </label>
        <ul class="legend" aria-label="Légende des états">
          <li title="Service admis et joignable"><span class="swatch healthy" /> Sain</li>
          <li title="Retrait du trafic"><span class="swatch drain" /> Drain</li>
          <li title="Indisponible"><span class="swatch down" /> Down</li>
          <li title="Trafic canary"><span class="swatch canary" /> Canary</li>
          <li title="Services qui partagent un modèle"><span class="swatch flow" /> Flux</li>
        </ul>
      </div>

      <p v-if="graph.empty" class="note">Aucun résultat pour « {{ q.trim() }} ».</p>
      <section v-else class="stage-wrap" :aria-label="summary">
        <p class="counts">{{ summary }}</p>
        <div class="stage">
          <svg
            class="map"
            :viewBox="`0 0 ${graph.width} ${graph.height}`"
            role="group"
            :aria-label="summary"
          >
            <text class="col-label" :x="graph.hostX" y="22">Hôtes</text>
            <text class="col-label" :x="graph.svcX" y="22">Services</text>
            <line
              class="sep"
              :x1="graph.sepX"
              y1="32"
              :x2="graph.sepX"
              :y2="graph.height - 16"
            />

            <path
              v-for="link in graph.links"
              :key="link.key"
              class="host-link"
              :class="[link.state ? `node-state-${link.state}` : '', { dim: dimmed(link.key) }]"
              :d="link.d"
            >
              <title>{{ link.hint }}</title>
            </path>

            <g
              v-for="flow in graph.flows"
              :key="flow.key"
              class="flow-group"
              :class="{ dim: dimmed(flow.key), hot: raised(flow.key) }"
              @mouseenter="enter(flow.key)"
              @mouseleave="leave(flow.key)"
            >
              <title>{{ flow.hint }}</title>
              <path class="flow-hit" :d="flow.d" />
              <path class="flow" :d="flow.d" :stroke-width="flow.width" />
            </g>

            <g
              v-for="host in graph.hostBoxes"
              :key="host.key"
              class="node host"
              :class="{ dim: dimmed(host.key), hot: raised(host.key), link: host.navigable, missing: host.missing }"
              :transform="`translate(${host.x},${host.y})`"
              :role="host.navigable ? 'link' : 'group'"
              tabindex="0"
              :aria-label="host.hint"
              @mouseenter="enter(host.key)"
              @mouseleave="leave(host.key)"
              @focus="enter(host.key)"
              @blur="leave(host.key)"
              @click="host.navigable && openHost(host.name)"
              @keydown="onHostKey($event, host)"
            >
              <title>{{ host.hint }}</title>
              <rect class="box" :width="host.w" :height="host.h" rx="8" />
              <rect class="stripe" x="7" y="14" width="4" :height="host.h - 28" rx="2" />
              <text class="title" x="20" y="26">{{ host.title }}</text>
              <text class="sub" x="20" y="46">{{ host.sub }}</text>
              <text class="sub" x="20" y="64">{{ host.foot }}</text>
              <text class="metric" :x="host.w - 12" y="64" text-anchor="end">{{ host.score }}</text>
            </g>

            <g
              v-for="svc in graph.serviceBoxes"
              :key="svc.key"
              class="node svc"
              :class="[
                svc.state ? `node-state-${svc.state}` : '',
                { dim: dimmed(svc.key), hot: raised(svc.key), link: svc.navigable },
              ]"
              :transform="`translate(${svc.x},${svc.y})`"
              :role="svc.navigable ? 'link' : 'group'"
              tabindex="0"
              :aria-label="svc.hint"
              @mouseenter="enter(svc.key)"
              @mouseleave="leave(svc.key)"
              @focus="enter(svc.key)"
              @blur="leave(svc.key)"
              @click="svc.navigable && openService(svc.hostName, svc.serviceName)"
              @keydown="onServiceKey($event, svc)"
            >
              <title>{{ svc.hint }}</title>
              <rect class="box" :width="svc.w" :height="svc.h" rx="8" />
              <rect class="stripe" x="7" y="14" width="4" :height="svc.h - 28" rx="2" />
              <text class="title" x="20" y="26">{{ svc.title }}</text>
              <text class="sub" x="20" y="46">{{ svc.label }}</text>
              <rect class="track" x="20" y="56" :width="svc.barMax" height="6" rx="2" />
              <rect
                v-if="svc.bar > 0"
                class="fill"
                x="20"
                y="56"
                :width="svc.bar"
                height="6"
                rx="2"
              />
              <text class="metric" :x="svc.w - 12" y="64" text-anchor="end">{{ svc.places }}</text>
            </g>
          </svg>
        </div>
        <p v-if="hoverHint" class="tip" role="status">{{ hoverHint }}</p>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
interface FleetHost {
  name: string
  health_score?: number
  agent_status_label?: string
  gpu?: string
}

interface FleetService {
  host_name?: string
  service_name?: string
  service_id?: string
  node_state?: string
  node_state_label?: string
  active?: number
  capacity?: number
  models?: string[]
  kind?: string
}

interface FleetLink {
  from?: string
  to?: string
  load?: number
  models?: string[]
  shared_models?: number
}

interface FleetPayload {
  refreshed_at?: string
  hosts?: FleetHost[]
  services?: FleetService[]
  topology?: {
    nodes?: unknown[]
    links?: FleetLink[]
  }
}

interface HostBox {
  key: string
  name: string
  missing: boolean
  navigable: boolean
  x: number
  y: number
  w: number
  h: number
  title: string
  sub: string
  foot: string
  score: string
  hint: string
}

interface ServiceBox {
  key: string
  linkKey: string
  hostKey: string
  hostName: string
  serviceName: string
  navigable: boolean
  state: string
  x: number
  y: number
  w: number
  h: number
  title: string
  label: string
  places: string
  bar: number
  barMax: number
  hint: string
}

interface LinkView {
  key: string
  state: string
  d: string
  hint: string
}

interface FlowView {
  key: string
  fromKey: string
  toKey: string
  d: string
  width: number
  hint: string
}

const HOST_W = 232
const SVC_W = 240
const BOX_H = 76
const GAP = 12
const LANE_GAP = 18
const PAD_X = 20
const PAD_TOP = 42
const COL_GAP = 120
const FLOW_GUTTER = 78
const BAR_MAX = 132
const STATES = new Set(['healthy', 'drain', 'down', 'canary'])

const { api } = useApi()
const data = ref<FleetPayload | null>(null)
const error = ref('')
const loading = ref(true)
const q = ref('')
const hover = ref('')

function clip(value: string | undefined, max: number) {
  const text = (value || '').replace(/\s+/g, ' ').trim()
  if (!text) return ''
  const chars = Array.from(text)
  if (chars.length <= max) return text
  return `${chars.slice(0, Math.max(1, max - 1)).join('')}…`
}

function fold(value: string) {
  return value.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')
}

function tone(state?: string) {
  return state && STATES.has(state) ? state : ''
}

function curve(x1: number, y1: number, x2: number, y2: number) {
  const mid = Math.round((x1 + x2) / 2)
  return `M ${x1} ${y1} C ${mid} ${y1}, ${mid} ${y2}, ${x2} ${y2}`
}

function flowCurve(x: number, y1: number, y2: number) {
  const bulge = x + 52
  return `M ${x} ${y1} C ${bulge} ${y1}, ${bulge} ${y2}, ${x} ${y2}`
}

function fr(n: number, one: string, many: string) {
  return `${n} ${n === 1 ? one : many}`
}

function formatTime(value?: string) {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const clock = new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(date)
  return `${clock} Europe/Paris`
}

const refreshed = computed(() => formatTime(data.value?.refreshed_at))

const showEmpty = computed(() => {
  if (!data.value) return false
  return (data.value.hosts?.length ?? 0) === 0
})

const qNorm = computed(() => fold(q.value.trim()))

const visible = computed(() => {
  const hosts = data.value?.hosts ?? []
  const services = (data.value?.services ?? []).filter((service) => service.kind !== 'mcp')
  const query = qNorm.value
  if (!query) return { hosts, services }
  const hostHit = new Set(
    hosts
      .filter((host) => fold([host.name, host.gpu, host.agent_status_label].filter(Boolean).join(' ')).includes(query))
      .map((host) => host.name),
  )
  const matched = services.filter((service) => {
    if (service.host_name && hostHit.has(service.host_name)) return true
    const hay = [
      service.host_name,
      service.service_name,
      service.node_state,
      service.node_state_label,
      ...(service.models || []),
    ].filter(Boolean).join(' ')
    return fold(hay).includes(query)
  })
  const hostsOut = hosts.filter((host) => hostHit.has(host.name) || matched.some((service) => service.host_name === host.name))
  return { hosts: hostsOut, services: matched }
})

const graph = computed(() => {
  const hosts = [...visible.value.hosts].sort((a, b) => (a.name || '').localeCompare(b.name || '', 'fr'))
  const services = visible.value.services
  const known = new Set(hosts.map((host) => host.name))
  const byHost = new Map<string, FleetService[]>()
  const orphans = new Map<string, FleetService[]>()
  for (const service of services) {
    const hostName = service.host_name || ''
    const bucket = hostName && known.has(hostName) ? byHost : orphans
    const list = bucket.get(hostName) || []
    list.push(service)
    bucket.set(hostName, list)
  }
  for (const list of byHost.values()) {
    list.sort((a, b) => (a.service_name || '').localeCompare(b.service_name || '', 'fr'))
  }

  type Lane = { host: FleetHost | null, missing: boolean, services: FleetService[] }
  const lanes: Lane[] = hosts.map((host) => ({
    host,
    missing: false,
    services: byHost.get(host.name) || [],
  }))
  const orphanNames = [...orphans.keys()].sort((a, b) => {
    if (!a) return 1
    if (!b) return -1
    return a.localeCompare(b, 'fr')
  })
  for (const name of orphanNames) {
    const list = orphans.get(name) || []
    list.sort((a, b) => (a.service_name || '').localeCompare(b.service_name || '', 'fr'))
    lanes.push({
      host: name
        ? { name, agent_status_label: 'Absent du relevé', gpu: '', health_score: undefined }
        : null,
      missing: true,
      services: list,
    })
  }

  const hostX = PAD_X
  const svcX = PAD_X + HOST_W + COL_GAP
  const hostBoxes: HostBox[] = []
  const serviceBoxes: ServiceBox[] = []
  const links: LinkView[] = []
  const idToKey = new Map<string, string>()
  const centers = new Map<string, number>()
  const used = new Set<string>()

  function uniq(base: string) {
    let key = base
    let n = 2
    while (used.has(key)) {
      key = `${base}#${n}`
      n += 1
    }
    used.add(key)
    return key
  }

  let y = PAD_TOP
  for (const lane of lanes) {
    const count = Math.max(lane.services.length, 1)
    const band = count * BOX_H + (count - 1) * GAP
    const hostY = y + (band - BOX_H) / 2
    let laneHostKey = ''
    if (lane.host) {
      const score = typeof lane.host.health_score === 'number' ? String(lane.host.health_score) : '—'
      const agent = clip(lane.host.agent_status_label, 28) || 'Agent —'
      const key = uniq(`h:${lane.host.name}`)
      laneHostKey = key
      hostBoxes.push({
        key,
        name: lane.host.name,
        missing: lane.missing,
        navigable: !lane.missing && !!lane.host.name,
        x: hostX,
        y: hostY,
        w: HOST_W,
        h: BOX_H,
        title: clip(lane.host.name, 24) || '—',
        sub: agent,
        foot: clip(lane.host.gpu, 14) || 'GPU —',
        score: `santé ${score}`,
        hint: [
          lane.host.name,
          lane.host.agent_status_label || 'agent inconnu',
          `santé ${score}`,
          lane.host.gpu || '',
        ].filter(Boolean).join(' · '),
      })
    }
    lane.services.forEach((service, index) => {
      const sy = y + index * (BOX_H + GAP)
      const rawId = service.service_id || `${service.host_name || 'sans-hote'}/${service.service_name || index}`
      const key = uniq(`s:${rawId}`)
      if (service.service_id && !idToKey.has(service.service_id)) idToKey.set(service.service_id, key)
      const state = tone(service.node_state)
      const active = service.active ?? 0
      const capacity = service.capacity ?? 0
      const ratio = capacity > 0 ? Math.min(1, Math.max(0, active / capacity)) : 0
      const label = service.node_state_label || service.node_state || '—'
      const models = (service.models || []).filter((model) => !!model)
      const hostName = service.host_name || ''
      const serviceName = service.service_name || ''
      const cy = sy + BOX_H / 2
      centers.set(key, cy)
      serviceBoxes.push({
        key,
        linkKey: `l:${key}`,
        hostKey: laneHostKey,
        hostName,
        serviceName,
        navigable: !!hostName && known.has(hostName),
        state,
        x: svcX,
        y: sy,
        w: SVC_W,
        h: BOX_H,
        title: clip(serviceName, 26) || '—',
        label: clip(label, 22) || '—',
        places: `${active}/${capacity}`,
        bar: Math.round(BAR_MAX * ratio),
        barMax: BAR_MAX,
        hint: [
          `${hostName || 'sans hôte'} / ${serviceName || 'service'}`,
          label,
          `${active}/${capacity} places`,
          models.length ? models.slice(0, 4).join(', ') : '',
        ].filter(Boolean).join(' · '),
      })
      if (lane.host) {
        const x1 = hostX + HOST_W
        const y1 = hostY + BOX_H / 2
        links.push({
          key: `l:${key}`,
          state,
          d: curve(x1, y1, svcX, cy),
          hint: `${lane.host.name} → ${serviceName || 'service'}`,
        })
      }
    })
    y += band + LANE_GAP
  }

  const edgeX = svcX + SVC_W
  const flows: FlowView[] = []
  for (const link of data.value?.topology?.links ?? []) {
    if (!link.from || !link.to || link.from === link.to) continue
    const fromKey = idToKey.get(link.from)
    const toKey = idToKey.get(link.to)
    if (!fromKey || !toKey) continue
    const y1 = centers.get(fromKey)
    const y2 = centers.get(toKey)
    if (y1 == null || y2 == null) continue
    const models = (link.models || []).filter((model) => !!model)
    const shared = typeof link.shared_models === 'number' ? link.shared_models : models.length
    const shown = models.slice(0, 3).join(', ')
    const more = models.length > 3 ? '…' : ''
    const noun = shared > 1 ? 'modèles partagés' : 'modèle partagé'
    const load = Math.min(1, Math.max(0, link.load || 0))
    flows.push({
      key: `f:${link.from}>${link.to}`,
      fromKey,
      toKey,
      d: flowCurve(edgeX, y1, y2),
      width: Math.round((1.6 + load * 2.6) * 10) / 10,
      hint: shared || shown
        ? `Flux · ${shared} ${noun}${shown ? ` · ${shown}${more}` : ''}`
        : 'Flux partagé',
    })
  }
  flows.sort((a, b) => a.key.localeCompare(b.key))

  const height = Math.max(160, y - LANE_GAP + 20)
  const width = edgeX + (flows.length ? FLOW_GUTTER : 16) + PAD_X
  return {
    width,
    height,
    hostX,
    svcX,
    sepX: hostX + HOST_W + COL_GAP / 2,
    empty: hostBoxes.length === 0 && serviceBoxes.length === 0,
    hostBoxes,
    serviceBoxes,
    links,
    flows,
  }
})

const summary = computed(() => {
  const hosts = graph.value.hostBoxes.length
  const services = graph.value.serviceBoxes.length
  const flows = graph.value.flows.length
  return `Graphe : ${fr(hosts, 'hôte', 'hôtes')}, ${fr(services, 'service', 'services')}, ${fr(flows, 'flux', 'flux')}`
})

const hot = computed(() => {
  const id = hover.value
  if (!id) return null
  const current = graph.value
  const alive = current.hostBoxes.some((host) => host.key === id)
    || current.serviceBoxes.some((service) => service.key === id)
    || current.flows.some((flow) => flow.key === id)
  if (!alive) return null
  const set = new Set<string>()
  const byKey = new Map(current.serviceBoxes.map((service) => [service.key, service]))

  function addService(key: string) {
    const service = byKey.get(key)
    if (!service) return
    set.add(service.key)
    set.add(service.linkKey)
    if (service.hostKey) set.add(service.hostKey)
  }

  if (id.startsWith('h:')) {
    set.add(id)
    for (const service of current.serviceBoxes) {
      if (service.hostKey === id) addService(service.key)
    }
    for (const flow of current.flows) {
      if (set.has(flow.fromKey) && set.has(flow.toKey)) set.add(flow.key)
    }
  } else if (id.startsWith('s:')) {
    addService(id)
    for (const flow of current.flows) {
      if (flow.fromKey === id || flow.toKey === id) {
        set.add(flow.key)
        set.add(flow.fromKey === id ? flow.toKey : flow.fromKey)
      }
    }
  } else {
    const flow = current.flows.find((item) => item.key === id)
    if (flow) {
      set.add(flow.key)
      addService(flow.fromKey)
      addService(flow.toKey)
    }
  }
  return set
})

const hoverHint = computed(() => {
  const id = hover.value
  if (!id || !hot.value) return ''
  const current = graph.value
  return current.hostBoxes.find((host) => host.key === id)?.hint
    || current.serviceBoxes.find((service) => service.key === id)?.hint
    || current.flows.find((flow) => flow.key === id)?.hint
    || ''
})

function dimmed(key: string) {
  const set = hot.value
  return !!set && !set.has(key)
}

function raised(key: string) {
  const set = hot.value
  return !!set && set.has(key)
}

function enter(key: string) {
  hover.value = key
}

function leave(key: string) {
  if (hover.value === key) hover.value = ''
}

function openHost(name: string) {
  if (!name) return
  navigateTo(`/flotte/${encodeURIComponent(name)}`)
}

function openService(hostName: string, serviceName: string) {
  if (!hostName || !serviceName) return
  navigateTo(`/flotte/${encodeURIComponent(hostName)}/services/${encodeURIComponent(serviceName)}`)
}

function onHostKey(event: KeyboardEvent, host: HostBox) {
  if (event.key !== 'Enter' && event.key !== ' ') return
  if (!host.navigable) return
  event.preventDefault()
  openHost(host.name)
}

function onServiceKey(event: KeyboardEvent, service: ServiceBox) {
  if (event.key !== 'Enter' && event.key !== ' ') return
  if (!service.navigable) return
  event.preventDefault()
  openService(service.hostName, service.serviceName)
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    data.value = await api<FleetPayload>('/api/admin/fleet')
  } catch (e: unknown) {
    error.value = e instanceof Error && e.message ? e.message : 'Flotte indisponible'
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.head {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: var(--space-4);
}
h1 { margin: 0 0 4px; }
.meta { color: var(--muted); margin: 0; max-width: 46rem; }
.toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 20px;
  align-items: flex-end;
  justify-content: space-between;
  margin-bottom: var(--space-4);
}
.toolbar label {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 0.85rem;
  color: var(--muted);
}
.toolbar input {
  min-width: min(280px, 100%);
  padding: 8px 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface-raised);
  color: var(--text);
}
.legend {
  list-style: none;
  display: flex;
  flex-wrap: wrap;
  gap: 10px 14px;
  margin: 0;
  padding: 0;
  color: var(--muted);
  font-size: 0.85rem;
}
.legend li { display: inline-flex; align-items: center; gap: 6px; }
.swatch {
  width: 10px;
  height: 10px;
  border-radius: 2px;
  display: inline-block;
}
.swatch.healthy { background: var(--node-healthy); }
.swatch.drain { background: var(--node-drain); }
.swatch.down { background: var(--node-down); }
.swatch.canary { background: var(--node-canary); }
.swatch.flow {
  width: 16px;
  height: 0;
  border-radius: 0;
  border-top: 2px dashed var(--accent-cyan);
  background: transparent;
}
.note { color: var(--muted); }
.counts { margin: 0 0 var(--space-3); color: var(--muted); font-size: 0.9rem; }
.tip { margin: var(--space-3) 0 0; color: var(--text); font-size: 0.92rem; }
.stage {
  overflow-x: auto;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background:
    linear-gradient(180deg, color-mix(in srgb, var(--accent-cyan) 6%, transparent), transparent 72px),
    var(--surface);
}
.map {
  width: 100%;
  min-width: 680px;
  height: auto;
  display: block;
  user-select: none;
}
.col-label {
  font-family: var(--mono);
  font-size: 11px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  fill: var(--muted);
}
.sep {
  stroke: var(--border);
  stroke-width: 1;
  stroke-dasharray: 2 6;
}
.node-state-healthy { --node-color: var(--node-healthy); }
.node-state-drain { --node-color: var(--node-drain); }
.node-state-down { --node-color: var(--node-down); }
.node-state-canary { --node-color: var(--node-canary); }
.node.link { cursor: pointer; }
.node:focus,
.node:focus-visible { outline: none; }
.node:focus-visible .box {
  stroke: var(--focus);
  stroke-width: 2.5;
}
.host .box {
  fill: color-mix(in srgb, var(--accent-cyan) 8%, var(--surface-raised));
  stroke: color-mix(in srgb, var(--accent-cyan) 48%, var(--border));
  stroke-width: 1.5;
}
.host.missing .box {
  fill: transparent;
  stroke: var(--muted);
  stroke-dasharray: 5 4;
}
.svc .box {
  fill: color-mix(in srgb, var(--node-color, var(--border)) 16%, var(--surface-raised));
  stroke: var(--node-color, var(--border));
  stroke-width: 1.5;
}
.node.hot .box { stroke-width: 2.5; }
.stripe { fill: var(--node-color, var(--accent-cyan)); }
.host.missing .stripe { fill: var(--muted); }
.title {
  font-family: var(--font-display);
  font-size: 14px;
  font-weight: 700;
  fill: var(--text);
}
.sub {
  font-family: var(--font);
  font-size: 12px;
  fill: var(--muted);
}
.metric {
  font-family: var(--mono);
  font-size: 12px;
  font-weight: 500;
  fill: var(--text);
}
.svc .metric { fill: var(--node-color, var(--text)); }
.track { fill: color-mix(in srgb, var(--border) 75%, transparent); }
.fill { fill: var(--node-color, var(--accent-cyan)); }
.host-link {
  fill: none;
  stroke: var(--node-color, var(--muted));
  stroke-width: 1.75;
  stroke-linecap: round;
  pointer-events: none;
}
.flow-group { cursor: pointer; }
.flow-hit {
  fill: none;
  stroke: transparent;
  stroke-width: 16;
}
.flow {
  fill: none;
  stroke: var(--accent-cyan);
  stroke-linecap: round;
  stroke-dasharray: 6 5;
  pointer-events: none;
}
.node,
.host-link,
.flow-group { transition: opacity 140ms ease; }
.dim { opacity: 0.22; }
@media (prefers-reduced-motion: reduce) {
  .node,
  .host-link,
  .flow-group { transition: none; }
}
</style>
