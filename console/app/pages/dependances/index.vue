<template>
  <div class="dep-page" :aria-busy="loading ? 'true' : 'false'">
    <header class="head">
      <div>
        <h1 class="display">Qui parle à quoi</h1>
        <p class="meta">
          Cliquez sur une application pour isoler son chemin. L’épaisseur suit le trafic récent.
          <template v-if="refreshed"> Dernière actualisation : {{ refreshed }}.</template>
        </p>
      </div>
      <button class="btn" type="button" :disabled="loading" @click="load">
        {{ loading ? 'Actualisation…' : 'Actualiser' }}
      </button>
    </header>

    <UfLinkPath v-if="pathSegments.length" :segments="pathSegments" />

    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
    <UfSkeleton v-if="loading && !fleet" variant="block" height="280px" />

    <template v-else>
      <div class="toolbar">
        <label>
          Recherche
          <input v-model="q" type="search" placeholder="application, profil, hôte" autocomplete="off" spellcheck="false" />
        </label>
        <form class="trial" @submit.prevent>
          <label>Contexte <input v-model.number="trialContext" type="number" min="0" step="1024" /></label>
          <label class="check"><input v-model="trialJson" type="checkbox" /> JSON</label>
          <label class="check"><input v-model="trialLocal" type="checkbox" /> local uniquement</label>
          <button v-if="trialActive" class="btn" type="button" @click="clearTrial">Effacer l’essai</button>
        </form>
        <ul class="legend" aria-label="Légende">
          <li><span class="swatch healthy" /> Sain</li>
          <li><span class="swatch drain" /> Drain</li>
          <li><span class="swatch down" /> Down</li>
          <li><span class="swatch bad" /> Lien coupé</li>
          <li><span class="swatch flow" /> Bascule avant token</li>
        </ul>
      </div>
      <p v-if="trialActive" class="note">Essai sans trafic. Les cases barrées ne tiennent pas la promesse.</p>
      <p v-if="ws.incidentMode" class="note">Mode incident : seulement Down, drain, refus IP et quota, avec le chemin jusqu’à la clé.</p>

      <form class="trace" @submit.prevent="lookup">
        <label>
          request_id
          <input v-model="requestId" type="text" placeholder="coller un identifiant" autocomplete="off" spellcheck="false" />
        </label>
        <button class="btn" type="submit" :disabled="!requestId.trim()">Ouvrir le chemin</button>
      </form>
      <p v-if="trace" class="tip">
        {{ trace.logical_model || 'nom logique inconnu' }}
        <template v-if="trace.host"> → {{ trace.host }}</template>
        <template v-if="trace.service_id"> · service {{ trace.service_id }}</template>
        <template v-if="trace.failover"> · bascule avant le premier token</template>
        <template v-if="trace.refusal_kind"> · {{ trace.refusal_kind }}</template>
        . {{ trace.note }}
      </p>

      <p v-if="graph.incidentClear" class="note">Aucun lien coupé.</p>
      <p v-else-if="graph.emptyShape" class="note">
        Le chemin est vide.
        <NuxtLink to="/assistant">Ouvrir l’assistant</NuxtLink>
        pour remplir une case.
      </p>
      <p v-else-if="!graph.nodes.length" class="note">Aucun résultat pour « {{ q.trim() }} ».</p>

      <section v-else class="stage-wrap" :aria-label="graph.summary">
        <p class="counts">{{ graph.summary }}</p>
        <div class="stage">
          <svg class="map" :viewBox="`0 0 ${graph.width} ${graph.height}`" role="group" :aria-label="graph.summary">
            <text v-for="label in graph.labels" :key="label.text" class="col-label" :x="label.x" y="22">{{ label.text }}</text>
            <g v-if="graph.frame">
              <rect class="local-frame" :x="graph.frame.x" :y="graph.frame.y" :width="graph.frame.w" :height="graph.frame.h" rx="20" />
              <text class="frame-label" :x="graph.frame.x + 8" :y="graph.frame.y + 12">{{ graph.frame.label }}</text>
            </g>
            <path
              v-for="edge in graph.edges"
              :key="edge.key"
              :class="['link', { bad: edge.bad, warn: edge.warn && !edge.bad, failover: edge.failover, ghost: edge.ghost, barred: edge.barred, dim: dimmed(edge.key) }]"
              :d="edge.d"
              :stroke-width="edge.width"
            >
              <title>{{ edge.hint }}</title>
            </path>
            <g
              v-for="node in graph.nodes"
              :key="node.key"
              :class="['node', node.kind, node.state ? `node-state-${node.state}` : '', { dim: dimmed(node.key), hot: raised(node.key), barred: node.barred, outside: node.outside, ghost: node.ghost }]"
              :transform="`translate(${node.x},${node.y})`"
              tabindex="0"
              role="link"
              :aria-label="node.hint"
              @mouseenter="hover = node.key"
              @mouseleave="hover = hover === node.key ? '' : hover"
              @focus="hover = node.key"
              @blur="hover = hover === node.key ? '' : hover"
              @click="onNode(node)"
              @keydown.enter.prevent="onNode(node)"
              @keydown.space.prevent="onNode(node)"
            >
              <title>{{ node.hint }}</title>
              <rect class="box" :width="node.w" :height="node.h" rx="14" />
              <text class="title" x="14" y="24">{{ node.title }}</text>
              <text class="sub" x="14" y="42">{{ node.sub }}</text>
              <text class="sub" x="14" y="60">{{ node.foot }}</text>
              <rect v-if="node.kind === 'service'" class="track" x="14" y="66" :width="node.barMax" height="5" rx="2" />
              <rect v-if="node.kind === 'service' && node.bar > 0" class="fill" x="14" y="66" :width="node.bar" height="5" rx="2" />
            </g>
          </svg>
        </div>
        <p v-if="hoverHint" class="tip" role="status">{{ hoverHint }}</p>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { buildLinkGraph, connectedKeys, type LinkFailover, type LinkHost, type LinkKey, type LinkProfile, type LinkRefusal, type LinkService } from '~/utils/linkGraph'

const { api } = useApi()
const route = useRoute()
const ws = useWorkspace().ws

const loading = ref(true)
const error = ref('')
const fleet = ref<any>(null)
const keys = ref<LinkKey[]>([])
const profiles = ref<LinkProfile[]>([])
const refusals = ref<LinkRefusal[]>([])
const failovers = ref<LinkFailover[]>([])
const q = ref(String(route.query.q || ''))
const requestId = ref(String(route.query.request || ''))
const trace = ref<any>(null)
const hover = ref('')
const pin = ref('')
const trialContext = ref(0)
const trialJson = ref(false)
const trialLocal = ref(false)

const trialActive = computed(() => trialContext.value > 0 || trialJson.value || trialLocal.value)

const refreshed = computed(() => {
  const value = fleet.value?.refreshed_at
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return `${new Intl.DateTimeFormat('fr-FR', { timeZone: 'Europe/Paris', hour: '2-digit', minute: '2-digit', second: '2-digit' }).format(date)} Europe/Paris`
})

const graph = computed(() => buildLinkGraph({
  keys: keys.value,
  profiles: profiles.value,
  services: servicesOf(fleet.value),
  hosts: hostsOf(fleet.value),
  refusals: refusals.value,
  failovers: failovers.value,
  query: q.value,
  incident: !!ws.value.incidentMode,
  trial: trialActive.value ? { context: Number(trialContext.value) || 0, json: trialJson.value, localOnly: trialLocal.value } : null,
  now: Date.now(),
}))

const focus = computed(() => pin.value || hover.value)
const hot = computed(() => connectedKeys(focus.value, graph.value.edges))

const hoverHint = computed(() => {
  const id = hover.value
  if (!id) return ''
  return graph.value.nodes.find((node) => node.key === id)?.hint
    || graph.value.edges.find((edge) => edge.key === id)?.hint
    || ''
})

const pathSegments = computed(() => {
  const id = pin.value
  if (!id) return []
  const node = graph.value.nodes.find((item) => item.key === id)
  if (!node || node.ghost) return []
  const set = hot.value
  const picked = graph.value.nodes.filter((item) => set.has(item.key) && !item.ghost)
  const order = ['app', 'profile', 'service', 'host', 'mcp']
  return order.flatMap((kind) => picked.filter((item) => item.kind === kind).slice(0, 1).map((item) => ({
    label: item.name || item.title,
    to: hrefOf(item),
  })))
})

function dimmed(key: string) {
  return !!focus.value && !hot.value.has(key)
}
function raised(key: string) {
  return !!focus.value && hot.value.has(key)
}
function clearTrial() {
  trialContext.value = 0
  trialJson.value = false
  trialLocal.value = false
}

function servicesOf(data: any): LinkService[] {
  return (data?.services || []).map((s: any) => ({
    id: String(s.service_id || `${s.host_name}/${s.service_name}`),
    name: s.service_name || '',
    host: s.host_name || '',
    kind: s.kind || '',
    state: s.node_state || '',
    stateLabel: s.node_state_label || '',
    active: Number(s.active || 0),
    capacity: Number(s.capacity || 0),
    models: s.models || [],
    probe: s.last_probe_detail || '',
    admission: s.admission || '',
  }))
}

function hostsOf(data: any): LinkHost[] {
  return (data?.hosts || []).map((h: any) => ({
    name: h.name,
    score: h.health_score == null ? '—' : String(h.health_score),
    gpu: h.gpu || '',
    agent: h.agent_status_label || '',
  }))
}

function hrefOf(node: { kind: string; name: string; hostName: string; serviceName: string }) {
  if (node.kind === 'app') return `/applications?q=${encodeURIComponent(node.name)}`
  if (node.kind === 'profile') return '/profils'
  if (node.kind === 'host') return `/flotte/${encodeURIComponent(node.hostName || node.name)}`
  if (node.kind === 'service' && node.hostName && node.serviceName) {
    return `/flotte/${encodeURIComponent(node.hostName)}/services/${encodeURIComponent(node.serviceName)}`
  }
  if (node.kind === 'mcp') return `/mcp/${encodeURIComponent(node.serviceName || node.name)}`
  if (node.kind === 'ghost') return '/assistant'
  return '/dependances'
}

function onNode(node: { key: string; kind: string; name: string; hostName: string; serviceName: string; ghost: boolean }) {
  if (node.ghost) {
    navigateTo('/assistant')
    return
  }
  if (pin.value === node.key) {
    navigateTo(hrefOf(node))
    return
  }
  pin.value = node.key
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [fleetRes, keyRes, profileRes, refusalRes, auditRes] = await Promise.all([
      api<any>('/api/admin/fleet'),
      api<any>('/api/admin/keys').catch(() => api<any>('/api/admin/keys-readonly')),
      api<any>('/api/admin/profiles').catch(() => ({ profiles: [] })),
      api<any>('/api/admin/refusals?limit=200').catch(() => ({ events: [] })),
      api<any>('/api/admin/audit?limit=80').catch(() => ({ events: [] })),
    ])
    fleet.value = fleetRes
    keys.value = (keyRes.keys || []).map((k: any) => ({
      id: k.id,
      label: k.label || k.id,
      status: k.status || '',
      scope: k.scope || 'fleet',
      rpm: Number(k.rpm_limit || 0),
      cidrs: k.allowed_cidrs || [],
      models: k.allowed_models || [],
      tools: k.allowed_tools || [],
    }))
    profiles.value = (profileRes.profiles || []).map((p: any) => ({
      name: p.name,
      enabled: p.enabled !== false,
      json: !!p.require_json_schema,
      localOnly: !!p.local_only,
      maxContext: Number(p.max_context_tokens || 0),
      members: p.members || [],
      allModels: !!p.all_models || (String(p.name).toLowerCase() === 'auto' && !(p.members || []).length),
    }))
    refusals.value = (refusalRes.events || []).map((r: any) => ({
      kind: r.kind || '',
      keyId: r.key_id || '',
      keyLabel: r.key_label || '',
      host: r.host_name || '',
      serviceId: r.service_id || '',
      model: r.public_model || '',
      at: r.created_at ? new Date(r.created_at).getTime() : 0,
      reason: r.reason || '',
    }))
    failovers.value = (auditRes.events || []).filter((ev: any) => ev.action === 'fleet_failover').map(parseFailover)
  } catch (e: unknown) {
    error.value = e instanceof Error && e.message ? e.message : 'Flotte indisponible'
  } finally {
    loading.value = false
  }
}

function parseFailover(ev: any): LinkFailover {
  const detail = String(ev.detail || '')
  const model = detail.match(/model=([^\s]+)/)?.[1] || ''
  const host = detail.match(/host=([^\s]+)/)?.[1] || ''
  const raw = detail.match(/skipped=([^\s]+)/)?.[1] || ''
  const skippedIds = raw.split(',').map((item) => item.replace(/\(.*$/, '').trim()).filter(Boolean)
  return { chosenId: ev.target_id || '', skippedIds, model, host }
}

async function lookup() {
  const id = requestId.value.trim()
  if (!id) return
  try {
    trace.value = await api(`/api/admin/trace?id=${encodeURIComponent(id)}`)
    if (trace.value?.service_id) pin.value = `s:${trace.value.service_id}`
    else if (trace.value?.host) {
      q.value = trace.value.host
      pin.value = `h:${trace.value.host}`
    }
  } catch (e: unknown) {
    error.value = e instanceof Error && e.message ? e.message : 'trace indisponible'
  }
}

watch(() => route.query.q, (value) => {
  if (typeof value === 'string') q.value = value
})
watch(() => route.query.request, (value) => {
  if (typeof value === 'string' && value) {
    requestId.value = value
    lookup()
  }
})

onMounted(async () => {
  await load()
  if (requestId.value) lookup()
})
</script>

<style scoped>
.head { display: flex; flex-wrap: wrap; gap: 12px; justify-content: space-between; align-items: flex-start; }
h1 { margin: 0 0 4px; }
.meta, .note, .counts { color: var(--muted); }
.toolbar, .trial, .trace { display: flex; flex-wrap: wrap; gap: 12px 16px; align-items: flex-end; }
.toolbar { justify-content: space-between; margin: 12px 0; }
.trial, .trace { margin: 0 0 12px; }
label { display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted); }
.check { flex-direction: row; align-items: center; }
input { padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius-field); background: var(--surface-raised); color: var(--text); }
.legend { list-style: none; display: flex; flex-wrap: wrap; gap: 10px 14px; margin: 0; padding: 0; color: var(--muted); font-size: 0.85rem; }
.legend li { display: inline-flex; align-items: center; gap: 6px; }
.swatch { width: 8px; height: 8px; border-radius: 9999px; display: inline-block; }
.swatch.healthy { background: var(--node-healthy); }
.swatch.drain { background: var(--node-drain); }
.swatch.down, .swatch.bad { background: var(--node-down); }
.swatch.flow { width: 16px; height: 0; border-top: 2px dashed var(--node-drain); background: transparent; }
.stage { overflow-x: auto; border: 1px solid var(--border); border-radius: 20px; background: var(--bg-soft); padding: 8px; }
.map { width: 100%; min-width: 760px; height: auto; display: block; }
.col-label { font-family: var(--font); font-size: 16px; font-weight: 600; fill: var(--text); }
.frame-label { font-family: var(--font); font-size: 12px; font-weight: 500; fill: var(--muted); }
.local-frame { fill: none; stroke: var(--node-healthy); stroke-dasharray: 5 4; }
.node { cursor: pointer; transition: opacity 120ms ease-out; }
.node .box { fill: var(--surface-raised); stroke: var(--border); stroke-width: 1.5; filter: drop-shadow(0 2px 10px rgba(28, 28, 24, 0.05)); }
.node.app .box { stroke: var(--accent); }
.node.profile .box { stroke: var(--border); }
.node.host .box { fill: var(--surface-raised); }
.node.ghost .box { fill: transparent; stroke-dasharray: 5 4; filter: none; }
.node.barred .box { stroke-dasharray: 4 3; opacity: 0.55; }
.node.outside .box { stroke: var(--node-drain); }
.node-state-healthy .box { stroke: var(--node-healthy); }
.node-state-drain .box { stroke: var(--node-drain); }
.node-state-down .box { stroke: var(--node-down); }
.node.hot .box { stroke: var(--accent); stroke-width: 2; }
.title { font-family: var(--font); font-size: 16px; font-weight: 600; fill: var(--text); }
.sub { font-family: var(--mono); font-size: 12px; font-weight: 500; fill: var(--muted); }
.track { fill: color-mix(in srgb, var(--border) 75%, transparent); }
.fill { fill: var(--node-healthy); }
.link { fill: none; stroke: var(--node-healthy); stroke-linecap: round; transition: opacity 120ms ease-out; }
.link.bad { stroke: var(--node-down); stroke-dasharray: 6 5; }
.link.warn { stroke: var(--node-drain); }
.link.failover { stroke: var(--node-drain); stroke-dasharray: 7 5; }
.link.ghost, .link.barred { stroke: var(--border); stroke-dasharray: 4 4; }
.dim { opacity: 0.25; }
.tip { margin-top: 8px; }
@keyframes dash { to { stroke-dashoffset: -24; } }
@media (prefers-reduced-motion: reduce) {
  .link.failover { animation: none; }
}
</style>
