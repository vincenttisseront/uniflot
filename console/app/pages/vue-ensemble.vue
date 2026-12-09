<template>
  <div class="dash">
    <header class="dash-head">
      <div>
        <h1>Tableau de bord</h1>
        <p class="sub">
          Une API OpenAI pour les moteurs de la flotte.
          <template v-if="env"> Projet {{ env }}.</template>
          Dernière lecture {{ formatTime(data?.refreshed_at) }}.
        </p>
      </div>
      <div class="actions">
        <NuxtLink class="btn" to="/applications">Créer une clé</NuxtLink>
        <NuxtLink class="btn btn-primary" to="/assistant">Ajouter une machine</NuxtLink>
      </div>
    </header>

    <p v-if="error" class="error-box" role="alert">{{ error }}</p>

    <section class="cards" aria-label="Indicateurs">
      <article class="card">
        <span>Requêtes en cours</span>
        <strong class="tabular">{{ data?.active_requests ?? '—' }}</strong>
        <em>File {{ data?.queue_depth ?? 0 }}</em>
      </article>
      <article class="card">
        <span>Places</span>
        <strong class="tabular">{{ data?.capacity_used ?? '—' }}<small>/{{ data?.capacity_total ?? '—' }}</small></strong>
        <em>{{ seatPct }} occupées</em>
      </article>
      <article class="card">
        <span>Services LLM</span>
        <strong class="tabular">{{ healthy }}/{{ llm.length }}</strong>
        <em>{{ kindsLabel }}</em>
      </article>
      <article class="card">
        <span>Hôtes</span>
        <strong class="tabular">{{ hosts.length }}</strong>
        <em>{{ quarantined ? quarantined + ' en quarantaine' : 'aucun en quarantaine' }}</em>
      </article>
    </section>

    <div class="split">
      <section class="panel usage" aria-labelledby="usage-title">
        <div class="panel-head">
          <h2 id="usage-title">Charge par service</h2>
          <NuxtLink to="/activite">Ouvrir l’activité</NuxtLink>
        </div>
        <p v-if="!llm.length" class="empty">Aucun moteur enrôlé. Ajoutez une machine pour voir la charge.</p>
        <ul v-else>
          <li v-for="svc in ranked" :key="svc.service_id">
            <div class="row">
              <div>
                <strong>{{ svc.service_name }}</strong>
                <span class="mono">{{ svc.kind }} · {{ svc.host_name }}</span>
              </div>
              <span class="tabular">{{ svc.active }}/{{ svc.capacity || '—' }}</span>
            </div>
            <div class="bar" aria-hidden="true">
              <span :style="{ width: barWidth(svc) }" :class="svc.node_state" />
            </div>
            <p class="hint">{{ svc.node_state_label || svc.health_label || '—' }}<template v-if="svc.models?.length"> · {{ svc.models.slice(0, 2).join(', ') }}</template></p>
          </li>
        </ul>
      </section>

      <aside class="stack">
        <section class="panel" aria-labelledby="inc-title">
          <div class="panel-head">
            <h2 id="inc-title">Incidents</h2>
            <NuxtLink to="/dependances">Carte</NuxtLink>
          </div>
          <p v-if="!data?.incidents?.length" class="empty">Aucun incident nécessitant une action.</p>
          <ul v-else class="incidents">
            <li v-for="(inc, i) in data.incidents" :key="i">
              <strong>{{ inc.title }}</strong>
              <span>{{ inc.service }}</span>
              <NuxtLink v-if="hostName(inc)" :to="ficheLink(inc)">Ouvrir</NuxtLink>
            </li>
          </ul>
        </section>
        <section class="panel" aria-labelledby="go-title">
          <h2 id="go-title">Raccourcis</h2>
          <div class="links">
            <NuxtLink to="/applications">Clés API</NuxtLink>
            <NuxtLink to="/integration">Intégration</NuxtLink>
            <NuxtLink to="/profils">Profils</NuxtLink>
            <NuxtLink to="/flotte">Hôtes</NuxtLink>
            <NuxtLink to="/modeles">Modèles</NuxtLink>
            <NuxtLink to="/audit">Journal d’audit</NuxtLink>
          </div>
        </section>
      </aside>
    </div>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const env = useState<string | null>('env', () => null)
const fleet = ref<any>(null)
const data = ref<any>(null)
const error = ref('')

const hosts = computed(() => fleet.value?.hosts || [])
const llm = computed(() => (fleet.value?.services || []).filter((s: any) => s.kind !== 'mcp'))
const healthy = computed(() => llm.value.filter((s: any) => {
  if (s.node_state) return s.node_state === 'healthy'
  return s.health === 'healthy' || s.admission === 'admitting'
}).length)
const quarantined = computed(() => hosts.value.filter((h: any) => h.quarantined).length)
const kindsLabel = computed(() => {
  const kinds = [...new Set(llm.value.map((s: any) => s.kind).filter(Boolean))]
  return kinds.length ? kinds.join(' · ') : 'aucun moteur'
})
const seatPct = computed(() => {
  const used = Number(data.value?.capacity_used || 0)
  const total = Number(data.value?.capacity_total || 0)
  if (!total) return '0 %'
  return `${Math.round((used / total) * 100)} %`
})
const ranked = computed(() => [...llm.value].sort((a: any, b: any) => Number(b.active || 0) - Number(a.active || 0)).slice(0, 6))

const hostByService = computed(() => {
  const map: Record<string, string> = {}
  for (const s of fleet.value?.services || []) map[s.service_id] = s.host_name
  return map
})

function hostName(inc: any) {
  return hostByService.value[inc.service_id]
}
function ficheLink(inc: any) {
  return `/flotte/${hostName(inc)}/services/${inc.service}`
}
function barWidth(svc: any) {
  const cap = Number(svc.capacity || 0)
  const active = Number(svc.active || 0)
  if (!cap) return active ? '8%' : '0%'
  return `${Math.max(0, Math.min(100, Math.round((active / cap) * 100)))}%`
}
function formatTime(v?: string) {
  if (!v) return '—'
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date(v)) + ' Europe/Paris'
}

async function refresh() {
  try {
    data.value = await api('/api/admin/overview')
    fleet.value = await api('/api/admin/fleet')
    env.value = data.value.environment
    error.value = ''
  } catch (e: any) {
    error.value = e.message
  }
}

onMounted(() => {
  refresh()
  const id = setInterval(refresh, 5000)
  onBeforeUnmount(() => clearInterval(id))
})
</script>

<style scoped>
.dash-head { display: flex; justify-content: space-between; gap: 16px; align-items: flex-start; flex-wrap: wrap; }
h1 { margin: 0; }
.sub { margin: 6px 0 0; color: var(--muted); max-width: 40rem; }
.actions { display: flex; gap: 8px; flex-wrap: wrap; }
.cards { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin: 22px 0; }
.card {
  background: #fff;
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  box-shadow: var(--elevation-1);
}
.card span { color: var(--muted); font-size: 12px; font-weight: 600; letter-spacing: 0.02em; text-transform: uppercase; }
.card strong { font-size: 28px; letter-spacing: -0.04em; line-height: 1; }
.card strong small { font-size: 16px; color: var(--muted); font-weight: 600; }
.card em { font-style: normal; color: var(--muted); font-size: 13px; }
.split { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(260px, 0.8fr); gap: 12px; }
.panel { background: #fff; border: 1px solid var(--border); border-radius: 14px; padding: 16px; box-shadow: var(--elevation-1); }
.panel-head { display: flex; justify-content: space-between; align-items: baseline; gap: 8px; }
h2 { margin: 0 0 12px; font-size: 16px; }
.usage ul, .incidents { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 14px; }
.row { display: flex; justify-content: space-between; gap: 12px; align-items: baseline; }
.row .mono { display: block; color: var(--muted); font-size: 12px; }
.bar { height: 8px; border-radius: 999px; background: #f3f4f6; overflow: hidden; margin-top: 6px; }
.bar span { display: block; height: 100%; background: var(--accent); border-radius: inherit; }
.bar span.drain { background: var(--warn); }
.bar span.down { background: var(--err); }
.hint, .empty { color: var(--muted); font-size: 13px; margin: 4px 0 0; }
.incidents li { display: flex; flex-direction: column; gap: 2px; font-size: 14px; }
.incidents span { color: var(--muted); }
.stack { display: flex; flex-direction: column; gap: 12px; }
.links { display: flex; flex-direction: column; gap: 8px; }
.links a { font-weight: 600; }
@media (max-width: 980px) {
  .cards, .split { grid-template-columns: 1fr; }
}
</style>
