<template>
  <div>
    <h1>Vue d’ensemble</h1>
    <p class="meta">Dernière actualisation : {{ formatTime(data?.refreshed_at) }}</p>

    <section v-if="data?.incidents?.length" class="panel incidents" aria-label="Incidents">
      <h2>Incidents nécessitant une action</h2>
      <div v-for="(inc, i) in data.incidents" :key="i" class="incident">
        <strong>{{ inc.title }}</strong>
        <span> · {{ inc.service }}</span>
        <NuxtLink v-if="hostName(inc)" class="open" :to="ficheLink(inc)">Ouvrir la fiche</NuxtLink>
      </div>
    </section>
    <p v-else class="ok-line">Aucun incident nécessitant une action.</p>

    <section class="stats panel">
      <div>Capacité flotte : <strong class="tabular">{{ data?.capacity_used ?? '—' }} / {{ data?.capacity_total ?? '—' }}</strong> places occupées</div>
      <div>Requêtes en cours : <strong class="tabular">{{ data?.active_requests ?? '—' }}</strong></div>
      <div>File d’attente : <strong class="tabular">{{ data?.queue_depth ?? 0 }}</strong></div>
      <div>Politique de routage : <strong class="mono">{{ data?.routing_policy || '—' }}</strong></div>
      <div>Sticky KV-cache : <strong>{{ data?.sticky_enabled ? 'oui' : 'non' }}</strong>
        <span v-if="data?.sticky_ttl_seconds"> · TTL <span class="tabular">{{ data.sticky_ttl_seconds }}</span> s</span>
      </div>
      <div>Warm pool : <strong>{{ data?.warm_pool_enabled ? 'oui' : 'non' }}</strong>
        <span v-if="data?.warm_pool_size"> · N=<span class="tabular">{{ data.warm_pool_size }}</span></span>
      </div>
      <div>Contexte : <strong class="mono">{{ data?.context_mode || 'off' }}</strong>
        <span v-if="data?.context_max_tokens"> · max <span class="tabular">{{ data.context_max_tokens }}</span> tok</span>
      </div>
      <div>Stream coalesce : <strong class="tabular">{{ data?.stream_coalesce_ms ?? '—' }}</strong> ms
        <span v-if="data?.stream_write_timeout_ms != null"> · write timeout <span class="tabular">{{ data.stream_write_timeout_ms }}</span> ms</span>
      </div>
      <div>Embeddings batch : max <strong class="tabular">{{ data?.embed_batch_max ?? '—' }}</strong>
        <span v-if="data?.embed_batch_concurrency"> · concurrency <span class="tabular">{{ data.embed_batch_concurrency }}</span></span>
      </div>
      <div>Cache sémantique : <strong>{{ data?.response_cache_enabled ? 'oui' : 'non' }}</strong>
        <span v-if="data?.response_cache_ttl_seconds"> · TTL <span class="tabular">{{ data.response_cache_ttl_seconds }}</span> s</span>
      </div>
      <div>Limites soft / VIP : <strong>{{ data?.soft_limits_enabled ? 'soft RPM' : 'RPM dur' }}</strong>
        <span> · file <strong>{{ data?.priority_queue_enabled === false ? 'FIFO' : 'VIP/batch' }}</strong></span>
      </div>
      <div>Métriques TTFT : <strong>{{ data?.metrics_enabled === false ? 'off' : 'on' }}</strong>
        <span v-if="data?.metrics_sample_size"> · réservoir <span class="tabular">{{ data.metrics_sample_size }}</span></span>
      </div>
      <div>TTL inventaire : <strong class="tabular">{{ data?.inventory_ttl_seconds ?? '—' }}</strong> s</div>
      <div>GPU : {{ data?.gpu || 'non disponible' }}</div>
    </section>

    <p v-if="error" class="error-box">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const env = useState<string | null>('env', () => null)
const fleet = ref<any>(null)
const data = ref<any>(null)
const error = ref('')

const hostByService = computed(() => {
  const map: Record<string, string> = {}
  for (const s of fleet.value?.services || []) {
    map[s.service_id] = s.host_name
  }
  return map
})

function hostName(inc: any) {
  return hostByService.value[inc.service_id]
}

function ficheLink(inc: any) {
  const host = hostName(inc)
  return `/flotte/${host}/services/${inc.service}`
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
h1 { margin: 0 0 4px; font-size: 1.4rem; }
.meta { color: var(--muted); margin-bottom: var(--space-5); }
.incidents { margin-bottom: var(--space-4); border-color: #f0c36d; }
.incidents h2 { margin: 0 0 12px; font-size: 1rem; }
.incident { margin-bottom: 8px; }
.open { margin-left: 12px; }
.ok-line { color: var(--ok); }
.stats { display: grid; gap: 8px; }
</style>
