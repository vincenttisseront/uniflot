<template>
  <div class="overview">
    <!-- #2 Hero flotte plein cadre : marque + un CTA, sans strip de stats -->
    <section class="hero" aria-label="Uniflot">
      <BrandLogo size="hero" light stacked />
      <p class="tagline">{{ fleetStatusLine }}</p>
      <div class="hero-actions">
        <NuxtLink class="btn btn-primary hero-cta" to="/flotte">Ouvrir la flotte</NuxtLink>
        <button class="btn" type="button" :disabled="syncing" @click="syncNow">{{ syncing ? 'Sync…' : 'Sync inventaire' }}</button>
      </div>
      <p class="meta hero-meta">Dernière actualisation : {{ formatTime(data?.refreshed_at) }} · Europe/Paris</p>
    </section>

    <section v-if="data?.incidents?.length" class="panel incidents" aria-label="Incidents">
      <h2>Incidents nécessitant une action</h2>
      <div v-for="(inc, i) in data.incidents" :key="i" class="incident">
        <strong>{{ inc.title }}</strong>
        <span> · {{ inc.service }}</span>
        <NuxtLink v-if="hostName(inc)" class="open" :to="ficheLink(inc)">Ouvrir la fiche</NuxtLink>
      </div>
    </section>
    <p v-else class="ok-line">Aucun incident nécessitant une action.</p>

    <section class="stats panel" aria-label="Capacité et politiques">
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
const toast = useToast()
const env = useState<string | null>('env', () => null)
const fleet = ref<any>(null)
const data = ref<any>(null)
const error = ref('')
const syncing = ref(false)

const fleetStatusLine = computed(() => {
  const svcs = fleet.value?.services || []
  if (!svcs.length) return 'Passerelle Uniflot — flotte en attente de nœuds.'
  const admitting = svcs.filter((s: any) => s.admission === 'admitting').length
  const drain = svcs.filter((s: any) => s.node_state === 'drain' || s.admission === 'draining').length
  const q = (fleet.value?.hosts || []).filter((h: any) => h.quarantined).length
  let line = `${admitting}/${svcs.length} nœuds admitting`
  if (drain) line += ` · ${drain} en drain`
  if (q) line += ` · ${q} en quarantaine`
  return line
})

async function syncNow() {
  syncing.value = true
  try {
    await api('/api/admin/sync', { method: 'POST' })
    await refresh()
    toast.success('Inventaire synchronisé')
  } catch (e: any) {
    toast.error('Sync', e.message)
  } finally {
    syncing.value = false
  }
}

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
.overview {
  margin: calc(var(--space-5) * -1);
  min-height: calc(100vh - 56px);
}

.hero {
  min-height: min(100vh - 56px, 720px);
  display: flex;
  flex-direction: column;
  justify-content: center;
  padding: clamp(32px, 8vw, 72px) clamp(20px, 6vw, 64px);
  background:
    radial-gradient(ellipse 80% 55% at 70% 20%, color-mix(in srgb, var(--accent-cyan) 28%, transparent), transparent 60%),
    radial-gradient(ellipse 50% 40% at 15% 80%, color-mix(in srgb, var(--accent-amber) 18%, transparent), transparent 55%),
    linear-gradient(160deg, var(--bg-depth-0), var(--bg-depth-1) 45%, var(--bg-depth-2));
  color: var(--hero-fg);
}

.tagline {
  margin: var(--space-4) 0 var(--space-5);
  max-width: 28rem;
  font-size: 1.05rem;
  color: var(--hero-muted);
}

.hero-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
.hero-cta {
  align-self: flex-start;
  text-decoration: none;
  padding: 12px 18px;
  font-weight: 600;
}

.hero-cta:hover {
  text-decoration: none;
}

.hero-meta {
  margin-top: var(--space-5);
  color: var(--hero-muted);
  font-size: 0.9em;
}

.incidents,
.ok-line,
.stats,
.error-box {
  margin-left: var(--space-5);
  margin-right: var(--space-5);
}

.incidents {
  margin-top: var(--space-5);
  margin-bottom: var(--space-4);
  border-color: color-mix(in srgb, var(--accent-amber) 55%, var(--border));
}

.incidents h2 { margin: 0 0 12px; font-size: 1rem; }
.incident { margin-bottom: 8px; }
.open { margin-left: 12px; }
.ok-line {
  margin-top: var(--space-5);
  margin-bottom: var(--space-4);
  color: var(--ok);
}
.stats {
  display: grid;
  gap: var(--space-2);
  margin-bottom: var(--space-5);
}

@media (max-width: 768px) {
  .hero {
    min-height: min(100vh - 56px, 560px);
    padding: 40px 20px;
  }
}
</style>
