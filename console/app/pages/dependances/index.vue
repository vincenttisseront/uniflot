<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Dépendances' }]" />
    <h1>Dépendances</h1>
    <p class="meta">Hôtes, services et flux. Pas de réglage : la carte suit la flotte.</p>
    <button class="btn" type="button" :disabled="busy" @click="load">Actualiser</button>
    <p v-if="error" class="error-box">{{ error }}</p>
    <p v-else-if="!hosts.length" class="muted">Aucun hôte. Passez par l’assistant.</p>

    <svg v-else class="map" :viewBox="`0 0 ${width} ${height}`" role="img" aria-label="Graphe hôtes et services">
      <line
        v-for="e in edges"
        :key="e.key"
        :x1="e.x1" :y1="e.y1" :x2="e.x2" :y2="e.y2"
        stroke="currentColor" stroke-opacity="0.35"
      />
      <g v-for="n in nodes" :key="n.key" :transform="`translate(${n.x},${n.y})`">
        <rect :width="n.w" :height="n.h" rx="8" :class="n.kind === 'host' ? 'host' : `svc ${n.state}`" />
        <text x="12" y="22">{{ n.title }}</text>
        <text x="12" y="40" class="sub">{{ n.sub }}</text>
      </g>
    </svg>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const busy = ref(false)
const error = ref('')
const data = ref<any>(null)

const hosts = computed(() => data.value?.hosts || [])
const services = computed(() => (data.value?.services || []).filter((s: any) => s.kind !== 'mcp'))

const width = 920
const rowH = 78

const nodes = computed(() => {
  const out: any[] = []
  hosts.value.forEach((h: any, i: number) => {
    out.push({
      key: `h-${h.name}`,
      kind: 'host',
      title: h.name,
      sub: h.agent_status_label || `santé ${h.health_score ?? '—'}`,
      x: 24,
      y: 24 + i * rowH,
      w: 280,
      h: 58,
    })
  })
  services.value.forEach((s: any, i: number) => {
    out.push({
      key: `s-${s.service_id || s.host_name + s.service_name}`,
      kind: 'svc',
      state: s.node_state || 'down',
      title: `${s.host_name} / ${s.service_name}`,
      sub: `${s.node_state_label || s.node_state || ''} · ${s.active ?? 0}/${s.capacity ?? 0}`,
      x: 520,
      y: 24 + i * rowH,
      w: 360,
      h: 58,
    })
  })
  return out
})

const height = computed(() => Math.max(220, 48 + Math.max(hosts.value.length, services.value.length, 1) * rowH))

const edges = computed(() => {
  const hostPos: Record<string, any> = {}
  for (const n of nodes.value) {
    if (n.kind === 'host') hostPos[n.title] = n
  }
  return services.value.map((s: any, i: number) => {
    const h = hostPos[s.host_name]
    const svc = nodes.value.find((n) => n.kind === 'svc' && n.title.startsWith(`${s.host_name} /`))
    if (!h || !svc) return null
    return { key: `e-${i}`, x1: h.x + h.w, y1: h.y + h.h / 2, x2: svc.x, y2: svc.y + svc.h / 2 }
  }).filter(Boolean)
})

async function load() {
  busy.value = true
  error.value = ''
  try {
    data.value = await api('/api/admin/fleet')
  } catch (e: any) {
    error.value = e.message || 'flotte indisponible'
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.map { width: 100%; height: auto; margin-top: 16px; color: var(--text, #222); }
rect.host { fill: #e8f1f8; stroke: #3b6d8c; }
rect.svc { fill: #f6f6f6; stroke: #888; }
rect.svc.healthy { fill: #e7f6ec; stroke: #1d7a3a; }
rect.svc.down { fill: #fdecec; stroke: #a32020; }
rect.svc.drain { fill: #fff6e5; stroke: #a86b00; }
text { font-size: 14px; fill: currentColor; }
text.sub { font-size: 12px; opacity: 0.75; }
</style>
