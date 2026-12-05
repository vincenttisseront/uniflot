<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Modèles' }]" />
    <h1>Modèles et routage</h1>
    <p class="meta">Dernière actualisation : {{ formatTime(data?.refreshed_at) }}</p>

    <section class="panel policy" v-if="data">
      <h2>Politique globale de la flotte</h2>
      <p>
        Politique active :
        <strong class="mono">{{ policyLabel(data.global_policy) }}</strong>
      </p>
      <p class="note">
        TTL inventaire (échec partiel) : <span class="tabular">{{ data.inventory_ttl_seconds }}</span> s —
        {{ data.inventory_ttl_note }}
      </p>
      <div class="policy-form">
        <label>
          Nouvelle politique
          <select v-model="draftPolicy">
            <option value="min_load">Charge minimale (défaut)</option>
            <option value="vram_load">Charge + VRAM libre</option>
            <option value="priority">Priorité avec secours</option>
            <option value="weighted">Rotation pondérée</option>
          </select>
        </label>
        <button
          class="btn btn-primary"
          type="button"
          :disabled="busy || draftPolicy === data.global_policy"
          @click="applyGlobal"
        >
          Appliquer
        </button>
      </div>
      <div class="policy-form">
        <label class="check">
          <input v-model="draftStickyEnabled" type="checkbox" />
          Sticky KV-cache (affinité session → nœud)
        </label>
        <label>
          TTL sticky (s)
          <input v-model.number="draftStickyTTL" type="number" min="60" max="86400" />
        </label>
        <button
          class="btn"
          type="button"
          :disabled="busy || !stickyDirty"
          @click="applySticky"
        >
          Enregistrer sticky
        </button>
      </div>
      <p class="note">
        Clients : renvoyer <span class="mono">X-Uniflot-Session</span> pour coller au même nœud sain (KV-cache / TTFT).
      </p>
      <div class="policy-form">
        <label class="check">
          <input v-model="draftWarmEnabled" type="checkbox" />
          Warm pool (garder N modèles chauds / nœud)
        </label>
        <label>
          N modèles
          <input v-model.number="draftWarmSize" type="number" min="1" max="16" />
        </label>
        <label>
          keep_alive
          <input v-model="draftWarmKeepAlive" placeholder="30m" class="mono" />
        </label>
        <button class="btn" type="button" :disabled="busy || !warmDirty" @click="applyWarm">
          Enregistrer warm pool
        </button>
        <button class="btn" type="button" :disabled="busy" @click="reconcileWarm">
          Réconcilier
        </button>
      </div>
      <div class="policy-form">
        <label>
          Truncation contexte
          <select v-model="draftContextMode">
            <option value="off">off</option>
            <option value="sliding">sliding window</option>
            <option value="summary">summary</option>
          </select>
        </label>
        <label>
          Max tokens amont
          <input v-model.number="draftContextMax" type="number" min="256" max="128000" />
        </label>
        <button class="btn" type="button" :disabled="busy || !contextDirty" @click="applyContext">
          Enregistrer contexte
        </button>
      </div>
      <div class="policy-form">
        <label>
          Stream coalesce (ms)
          <input v-model.number="draftStreamCoalesceMs" type="number" min="0" max="2000" />
        </label>
        <label>
          Write timeout (ms)
          <input v-model.number="draftStreamWriteTimeout" type="number" min="0" max="60000" />
        </label>
        <label>
          Embed batch max
          <input v-model.number="draftEmbedBatchMax" type="number" min="1" max="512" />
        </label>
        <label>
          Embed concurrency
          <input v-model.number="draftEmbedConcurrency" type="number" min="1" max="32" />
        </label>
        <button class="btn" type="button" :disabled="busy || !streamEmbedDirty" @click="applyStreamEmbed">
          Enregistrer stream / embeddings
        </button>
      </div>
      <div class="policy-form">
        <label class="check">
          <input v-model="draftCacheEnabled" type="checkbox" />
          Cache sémantique (TTL, hash prompt + modèle)
        </label>
        <label>
          TTL cache (s)
          <input v-model.number="draftCacheTTL" type="number" min="30" max="86400" />
        </label>
        <label>
          Max entrées
          <input v-model.number="draftCacheMax" type="number" min="16" max="100000" />
        </label>
        <label class="check">
          <input v-model="draftSoftLimits" type="checkbox" />
          Limites soft RPM (attente au lieu de 429 sec)
        </label>
        <label>
          Soft RPM wait (ms)
          <input v-model.number="draftSoftRPMWait" type="number" min="0" max="600000" />
        </label>
        <label class="check">
          <input v-model="draftPriorityQueue" type="checkbox" />
          File VIP / batch
        </label>
        <button class="btn" type="button" :disabled="busy || !cacheVIPDirty" @click="applyCacheVIP">
          Enregistrer cache / VIP
        </button>
      </div>
      <p class="note">
        Headers <span class="mono">X-Uniflot-Context</span>, <span class="mono">X-Uniflot-Stream</span>,
        <span class="mono">X-Uniflot-Embed-Batch</span>, <span class="mono">X-Uniflot-Cache</span>,
        <span class="mono">X-Uniflot-Priority</span> ;
        pins warm via API <span class="mono">/api/admin/warm-pool/pin</span>.
      </p>
      <ul class="reps" v-if="warm?.pins?.length">
        <li v-for="p in warm.pins" :key="p.id">
          Pin <span class="mono">{{ p.upstream_name }}</span>
          · service <span class="mono">{{ shortID(p.service_id) }}</span>
          <button class="btn tiny-btn" type="button" :disabled="busy" @click="unpinWarm(p)">Unpin</button>
        </li>
      </ul>
      <div class="policy-form" v-if="serviceOptions.length">
        <label>
          Pin modèle
          <input v-model="pinDraft.upstream_name" placeholder="code:latest" class="mono" />
        </label>
        <label>
          Service
          <select v-model="pinDraft.service_id">
            <option value="">— choisir —</option>
            <option v-for="s in serviceOptions" :key="'w-' + s.id" :value="s.id">{{ s.label }}</option>
          </select>
        </label>
        <button class="btn btn-primary" type="button" :disabled="busy" @click="pinWarm">Pin</button>
      </div>
      <p v-if="pendingChange" class="pending">
        Avant application : <span class="mono">{{ policyLabel(data.global_policy) }}</span>
        → <span class="mono">{{ policyLabel(draftPolicy) }}</span>
      </p>
    </section>

    <section class="panel traffic" aria-labelledby="shadow-title">
      <h2 id="shadow-title">Shadow traffic</h2>
      <p class="note">Duplique un % de requêtes vers un nœud candidat ; le client ne voit que la réponse primaire.</p>
      <div class="policy-form">
        <label>
          Modèle public
          <input v-model="shadowDraft.public_model" placeholder="code" />
        </label>
        <label>
          % shadow
          <input v-model.number="shadowDraft.percent" type="number" min="0" max="100" />
        </label>
        <label>
          Service candidat
          <select v-model="shadowDraft.candidate_service_id">
            <option value="">— choisir —</option>
            <option v-for="s in serviceOptions" :key="s.id" :value="s.id">{{ s.label }}</option>
          </select>
        </label>
        <label class="check">
          <input v-model="shadowDraft.enabled" type="checkbox" />
          Activé
        </label>
        <button class="btn btn-primary" type="button" :disabled="busy" @click="saveShadow">Enregistrer</button>
      </div>
      <p class="note" v-if="shadow?.metrics">
        Outcomes : <span class="tabular">{{ shadow.metrics.total ?? 0 }}</span>
        · divergences <span class="tabular">{{ shadow.metrics.divergent ?? 0 }}</span>
        · erreurs <span class="tabular">{{ shadow.metrics.errors ?? 0 }}</span>
        · lat. shadow moy. <span class="tabular">{{ Math.round(shadow.metrics.avg_shadow_ms || 0) }}</span> ms
      </p>
      <ul class="reps" v-if="shadow?.routes?.length">
        <li v-for="r in shadow.routes" :key="r.id">
          <span class="mono">{{ r.public_model }}</span>
          · {{ r.percent }} %
          · candidat <span class="mono">{{ shortID(r.candidate_service_id) }}</span>
          · {{ r.enabled ? 'actif' : 'off' }}
          <button class="btn tiny-btn" type="button" :disabled="busy" @click="deleteShadow(r.public_model)">Supprimer</button>
        </li>
      </ul>
    </section>

    <section class="panel traffic" aria-labelledby="canary-title">
      <h2 id="canary-title">Canary de modèle</h2>
      <p class="note">Route 5–10 % (configurable) vers une nouvelle révision amont avant promotion.</p>
      <div class="policy-form">
        <label>
          Modèle public
          <input v-model="canaryDraft.public_model" placeholder="code" />
        </label>
        <label>
          % canary
          <input v-model.number="canaryDraft.percent" type="number" min="0" max="100" />
        </label>
        <label>
          Service canary
          <select v-model="canaryDraft.canary_service_id">
            <option value="">— choisir —</option>
            <option v-for="s in serviceOptions" :key="'c-' + s.id" :value="s.id">{{ s.label }}</option>
          </select>
        </label>
        <label>
          Upstream canary
          <input v-model="canaryDraft.canary_upstream_name" placeholder="code:canary" class="mono" />
        </label>
        <label class="check">
          <input v-model="canaryDraft.enabled" type="checkbox" />
          Activé (trafic live)
        </label>
        <label class="check">
          <input v-model="canaryDraft.dual_path_enabled" type="checkbox" />
          Dual-path (mesure A/B avant bascule)
        </label>
        <label>
          % dual-path
          <input v-model.number="canaryDraft.dual_path_percent" type="number" min="0" max="100" />
        </label>
        <button class="btn btn-primary" type="button" :disabled="busy" @click="saveCanary">Enregistrer</button>
      </div>
      <!-- #23 — diff canary A/B latence / qualité côte-à-côte -->
      <div class="ab-diff" v-if="canary?.metrics || canary?.perf" aria-label="Comparaison A/B baseline vs canary">
        <div class="ab-pane baseline">
          <h3 class="ab-title">Baseline (A)</h3>
          <div class="ab-metric">
            <span class="k">Requêtes</span>
            <span class="v">{{ canary?.metrics?.baseline ?? 0 }}</span>
          </div>
          <div class="ab-metric">
            <span class="k">Latence moy.</span>
            <span class="v">{{ Math.round(canary?.metrics?.avg_baseline_ms || canary?.perf?.baseline_ms_p50 || 0) }} ms</span>
          </div>
          <div class="ab-metric">
            <span class="k">Latence p50</span>
            <span class="v">{{ Math.round(canary?.perf?.baseline_ms_p50 || 0) }} ms</span>
          </div>
          <div class="ab-metric">
            <span class="k">Latence p95</span>
            <span class="v">{{ Math.round(canary?.perf?.baseline_ms_p95 || 0) }} ms</span>
          </div>
          <div class="ab-metric">
            <span class="k">Erreurs</span>
            <span class="v">{{ canary?.metrics?.baseline_errors ?? 0 }}</span>
          </div>
          <div class="ab-metric">
            <span class="k">Taux d’erreur</span>
            <span class="v">{{ formatRate(canary?.metrics?.baseline_error_rate) }}</span>
          </div>
        </div>
        <div class="ab-vs" aria-hidden="true">A/B</div>
        <div class="ab-pane canary">
          <h3 class="ab-title">Canary (B)</h3>
          <div class="ab-metric">
            <span class="k">Requêtes</span>
            <span class="v">{{ canary?.metrics?.canary ?? 0 }}</span>
          </div>
          <div class="ab-metric">
            <span class="k">Latence moy.</span>
            <span class="v">{{ Math.round(canary?.metrics?.avg_canary_ms || canary?.perf?.canary_ms_p50 || 0) }} ms</span>
          </div>
          <div class="ab-metric">
            <span class="k">Latence p50</span>
            <span class="v">{{ Math.round(canary?.perf?.canary_ms_p50 || 0) }} ms</span>
          </div>
          <div class="ab-metric">
            <span class="k">Latence p95</span>
            <span class="v">{{ Math.round(canary?.perf?.canary_ms_p95 || 0) }} ms</span>
          </div>
          <div class="ab-metric">
            <span class="k">Erreurs</span>
            <span class="v">{{ canary?.metrics?.canary_errors ?? 0 }}</span>
          </div>
          <div class="ab-metric">
            <span class="k">Taux d’erreur</span>
            <span class="v">{{ formatRate(canary?.metrics?.canary_error_rate) }}</span>
          </div>
        </div>
      </div>
      <p class="note gap-line" v-if="canary?.perf">
        Écart dual-path p50 <span class="tabular">{{ Math.round(canary.perf.gap_ms_p50 || 0) }}</span> ms
        · p95 <span class="tabular">{{ Math.round(canary.perf.gap_ms_p95 || 0) }}</span> ms
        · reco <span class="mono">{{ canary.perf.recommendation || '—' }}</span>
        · n=<span class="tabular">{{ canary.perf.total ?? 0 }}</span>
      </p>
      <div class="ab-samples" v-if="canaryPerfOutcomes.length">
        <h3 class="ab-samples-title">Échantillons dual-path récents</h3>
        <div class="ab-sample" v-for="o in canaryPerfOutcomes" :key="o.id">
          <span class="mono">{{ o.public_model }}</span>
          <span class="ab-side a">A {{ o.baseline_latency_ms }} ms · {{ o.baseline_status }}</span>
          <span class="ab-side b">B {{ o.canary_latency_ms }} ms · {{ o.canary_status }}</span>
          <span class="gap mono" :class="o.gap_ms > 0 ? 'slower' : 'faster'">
            Δ {{ o.gap_ms > 0 ? '+' : '' }}{{ o.gap_ms }} ms
          </span>
        </div>
      </div>
      <ul class="reps" v-if="canary?.routes?.length">
        <li v-for="r in canary.routes" :key="r.id">
          <span class="mono">{{ r.public_model }}</span>
          → <span class="mono">{{ r.canary_upstream_name }}</span>
          · {{ r.percent }} %
          · {{ r.enabled ? 'actif' : 'off' }}
          <span v-if="r.dual_path_enabled"> · dual {{ r.dual_path_percent ?? 100 }} %</span>
          <button class="btn tiny-btn" type="button" :disabled="busy" @click="deleteCanary(r.public_model)">Supprimer</button>
        </li>
      </ul>
    </section>

    <section class="panel traffic" aria-labelledby="perf-metrics-title">
      <h2 id="perf-metrics-title">Métriques TTFT / tokens/s</h2>
      <p class="note">
        Export Prometheus <span class="mono">/metrics</span> · OTel JSON <span class="mono">/v1/metrics</span>
        · admin <span class="mono">/api/admin/perf-metrics</span>.
      </p>
      <div class="policy-form">
        <label class="check">
          <input v-model="draftMetricsEnabled" type="checkbox" />
          Collecte p50/p95 par clé
        </label>
        <label>
          Taille réservoir
          <input v-model.number="draftMetricsSampleSize" type="number" min="32" max="10000" />
        </label>
        <button class="btn" type="button" :disabled="busy || !metricsDirty" @click="applyMetrics">
          Enregistrer métriques
        </button>
      </div>
      <ul class="reps" v-if="perfMetrics?.keys?.length">
        <li v-for="k in perfMetrics.keys" :key="k.key_id">
          <span class="mono">{{ k.key_label || k.key_id }}</span>
          · TTFT p50 <span class="tabular">{{ Math.round(k.ttft_ms_p50 || 0) }}</span> ms
          · p95 <span class="tabular">{{ Math.round(k.ttft_ms_p95 || 0) }}</span> ms
          · tok/s p50 <span class="tabular">{{ Math.round(k.tokens_per_sec_p50 || 0) }}</span>
          · p95 <span class="tabular">{{ Math.round(k.tokens_per_sec_p95 || 0) }}</span>
          · n=<span class="tabular">{{ k.samples ?? 0 }}</span>
        </li>
      </ul>
      <p class="note" v-else>Aucune observation encore (envoyer des complétions avec une clé cliente).</p>
    </section>

    <div class="filters">
      <label>
        Recherche modèle
        <input v-model="q" placeholder="code" />
      </label>
      <button class="btn" type="button" @click="q = ''">Réinitialiser</button>
      <button
        class="btn"
        type="button"
        :aria-pressed="ws.modelsView === 'grid' ? 'true' : 'false'"
        @click="setModelsView(ws.modelsView === 'list' ? 'grid' : 'list')"
      >
        Vue {{ ws.modelsView === 'list' ? 'grille' : 'liste' }}
      </button>
      <button class="btn" type="button" :disabled="busy" @click="syncNow">Synchroniser maintenant</button>
    </div>

    <div v-if="ws.modelsView === 'grid'" class="model-grid" role="list">
      <article v-for="m in filtered" :key="m.public_name" class="model-card" role="listitem">
        <h3 class="mono">{{ m.public_name }}</h3>
        <p class="note">{{ m.engine }} · {{ shortDigest(m.digest) }}</p>
        <p>
          {{ policyLabel(m.policy) }}
          <span v-if="m.policy_override" class="badge badge-warn">dérogation</span>
        </p>
        <ul class="reps">
          <li v-for="r in m.replicas" :key="r.service_id + r.upstream_name">
            <NuxtLink :to="`/flotte/${r.host_name}/services/${r.service_name}`">
              {{ r.host_name }}/{{ r.service_name }}
            </NuxtLink>
            · <span class="tabular">{{ r.active }}/{{ r.capacity }}</span>
          </li>
        </ul>
        <label class="tiny">
          Dérogation
          <select
            :value="m.policy_override ? m.policy : ''"
            :disabled="busy"
            @change="onOverrideChange(m, $event)"
          >
            <option value="">Hériter (globale)</option>
            <option value="min_load">Charge minimale</option>
            <option value="vram_load">Charge + VRAM</option>
            <option value="priority">Priorité + secours</option>
            <option value="weighted">Pondérée</option>
          </select>
        </label>
      </article>
      <p v-if="!filtered.length" class="muted">Aucun modèle dans le catalogue fédéré.</p>
    </div>

    <UfDataTable
      v-else
      panel
      storage-key="models-list"
      aria-label="Catalogue modèles"
      :columns="modelCols"
      :rows="filtered"
      row-key="public_name"
      empty-text="Aucun modèle dans le catalogue fédéré."
    >
      <template #cell-public_name="{ row }"><span class="mono">{{ row.public_name }}</span></template>
      <template #cell-digest="{ row }"><span class="mono digest">{{ shortDigest(row.digest) }}</span></template>
      <template #cell-policy="{ row }">
        {{ policyLabel(row.policy) }}
        <span v-if="row.policy_override" class="badge badge-warn">dérogation</span>
      </template>
      <template #cell-replicas="{ row }">
        <ul class="reps">
          <li v-for="r in row.replicas" :key="r.service_id + r.upstream_name">
            <NuxtLink :to="`/flotte/${r.host_name}/services/${r.service_name}`">
              {{ r.host_name }}/{{ r.service_name }}
            </NuxtLink>
            · places <span class="tabular">{{ r.active }}/{{ r.capacity }}</span>
            · ratio <span class="tabular">{{ (r.load_ratio * 100).toFixed(0) }} %</span>
            <span v-if="r.exclusion" class="excl"> · exclus : {{ r.exclusion }}</span>
          </li>
        </ul>
      </template>
      <template #cell-actions="{ row }">
        <label class="tiny">
          Dérogation
          <select
            :value="row.policy_override ? row.policy : ''"
            :disabled="busy"
            @change="onOverrideChange(row, $event)"
          >
            <option value="">Hériter (globale)</option>
            <option value="min_load">Charge minimale</option>
            <option value="vram_load">Charge + VRAM</option>
            <option value="priority">Priorité + secours</option>
            <option value="weighted">Pondérée</option>
          </select>
        </label>
      </template>
    </UfDataTable>

    <div v-if="actionError" class="error-box" role="alert">{{ actionError }}</div>
  </div>
</template>

<script setup lang="ts">
import type { UfColumn } from '~/types/table'

const { api } = useApi()
const { ws, setModelsView } = useWorkspace()
const env = useState<string | null>('env', () => null)

const modelCols: UfColumn[] = [
  { key: 'public_name', label: 'Modèle public', width: 180 },
  { key: 'engine', label: 'Moteur', width: 100 },
  { key: 'digest', label: 'Empreinte', width: 140, getValue: (r) => shortDigest(r.digest) },
  { key: 'policy', label: 'Politique', width: 160, getValue: (r) => policyLabel(r.policy) },
  { key: 'replicas', label: 'Répliques', width: 280, getValue: (r) => (r.replicas || []).map((x: any) => `${x.host_name}/${x.service_name}`).join(' ') },
  { key: 'actions', label: 'Actions', filterable: false, width: 180 },
]
const data = ref<any>(null)
const shadow = ref<any>(null)
const canary = ref<any>(null)
const canaryPerfOutcomes = ref<any[]>([])
const fleet = ref<any>(null)
const q = ref('')
const draftPolicy = ref('min_load')
const draftStickyEnabled = ref(true)
const draftStickyTTL = ref(1800)
const draftWarmEnabled = ref(false)
const draftWarmSize = ref(2)
const draftWarmKeepAlive = ref('30m')
const draftContextMode = ref('off')
const draftContextMax = ref(8192)
const draftStreamCoalesceMs = ref(25)
const draftStreamWriteTimeout = ref(5000)
const draftEmbedBatchMax = ref(32)
const draftEmbedConcurrency = ref(4)
const draftCacheEnabled = ref(false)
const draftCacheTTL = ref(300)
const draftCacheMax = ref(1024)
const draftSoftLimits = ref(false)
const draftSoftRPMWait = ref(60000)
const draftPriorityQueue = ref(true)
const draftMetricsEnabled = ref(true)
const draftMetricsSampleSize = ref(512)
const warm = ref<any>(null)
const perfMetrics = ref<any>(null)
const pinDraft = ref({ service_id: '', upstream_name: 'code:latest' })
const busy = ref(false)
const actionError = ref('')
const shadowDraft = ref({
  public_model: 'code',
  percent: 10,
  candidate_service_id: '',
  enabled: true,
})
const canaryDraft = ref({
  public_model: 'code',
  percent: 10,
  canary_service_id: '',
  canary_upstream_name: 'code:canary',
  enabled: true,
  dual_path_enabled: false,
  dual_path_percent: 100,
})

const filtered = computed(() => {
  const list = data.value?.models || []
  if (!q.value) return list
  const needle = q.value.toLowerCase()
  return list.filter((m: any) => m.public_name.toLowerCase().includes(needle))
})

const pendingChange = computed(() => data.value && draftPolicy.value !== data.value.global_policy)
const stickyDirty = computed(() => {
  if (!data.value) return false
  return draftStickyEnabled.value !== !!data.value.sticky_enabled
    || Number(draftStickyTTL.value) !== Number(data.value.sticky_ttl_seconds || 1800)
})
const warmDirty = computed(() => {
  if (!data.value) return false
  return draftWarmEnabled.value !== !!data.value.warm_pool_enabled
    || Number(draftWarmSize.value) !== Number(data.value.warm_pool_size || 2)
    || String(draftWarmKeepAlive.value || '30m') !== String(data.value.warm_keep_alive || '30m')
})
const contextDirty = computed(() => {
  if (!data.value) return false
  return String(draftContextMode.value || 'off') !== String(data.value.context_mode || 'off')
    || Number(draftContextMax.value) !== Number(data.value.context_max_tokens || 8192)
})
const streamEmbedDirty = computed(() => {
  if (!data.value) return false
  return Number(draftStreamCoalesceMs.value) !== Number(data.value.stream_coalesce_ms ?? 25)
    || Number(draftStreamWriteTimeout.value) !== Number(data.value.stream_write_timeout_ms ?? 5000)
    || Number(draftEmbedBatchMax.value) !== Number(data.value.embed_batch_max || 32)
    || Number(draftEmbedConcurrency.value) !== Number(data.value.embed_batch_concurrency || 4)
})
const cacheVIPDirty = computed(() => {
  if (!data.value) return false
  return draftCacheEnabled.value !== !!data.value.response_cache_enabled
    || Number(draftCacheTTL.value) !== Number(data.value.response_cache_ttl_seconds || 300)
    || Number(draftCacheMax.value) !== Number(data.value.response_cache_max_entries || 1024)
    || draftSoftLimits.value !== !!data.value.soft_limits_enabled
    || Number(draftSoftRPMWait.value) !== Number(data.value.soft_rpm_wait_ms ?? 60000)
    || draftPriorityQueue.value !== (data.value.priority_queue_enabled !== false)
})
const metricsDirty = computed(() => {
  if (!data.value && !perfMetrics.value) return false
  const enabled = perfMetrics.value?.metrics_enabled ?? data.value?.metrics_enabled
  const size = perfMetrics.value?.metrics_sample_size ?? data.value?.metrics_sample_size ?? 512
  return draftMetricsEnabled.value !== (enabled !== false)
    || Number(draftMetricsSampleSize.value) !== Number(size || 512)
})

const serviceOptions = computed(() => {
  const services = fleet.value?.services || []
  const out: { id: string; label: string }[] = []
  for (const s of services) {
    if (s.kind === 'mcp') continue
    out.push({
      id: s.service_id,
      label: `${s.host_name || '?'}/${s.service_name || s.name || s.service_id}`,
    })
  }
  return out
})

function shortID(id?: string) {
  if (!id) return '—'
  return id.length > 10 ? id.slice(0, 8) + '…' : id
}

function formatRate(v?: number) {
  if (v == null || Number.isNaN(Number(v))) return '—'
  return `${(Number(v) * 100).toFixed(1)} %`
}

function policyLabel(p: string) {
  switch (p) {
    case 'min_load': return 'Charge minimale'
    case 'vram_load': return 'Charge + VRAM libre'
    case 'priority': return 'Priorité avec secours'
    case 'weighted': return 'Rotation pondérée'
    default: return p || '—'
  }
}

function shortDigest(d?: string) {
  if (!d) return '—'
  const s = d.replace(/^sha256:/, '')
  return s.length > 12 ? s.slice(0, 12) + '…' : s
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
  const [models, sh, cy, fl, wp, pm, cperf] = await Promise.all([
    api('/api/admin/models'),
    api('/api/admin/shadow'),
    api('/api/admin/canary'),
    api('/api/admin/fleet'),
    api('/api/admin/warm-pool'),
    api('/api/admin/perf-metrics'),
    api('/api/admin/canary/perf').catch(() => ({ outcomes: [] })),
  ])
  data.value = models
  shadow.value = sh
  canary.value = cy
  canaryPerfOutcomes.value = Array.isArray(cperf?.outcomes) ? cperf.outcomes.slice(0, 12) : []
  fleet.value = fl
  warm.value = wp
  perfMetrics.value = pm
  env.value = data.value.environment
  draftPolicy.value = data.value.global_policy || 'min_load'
  draftStickyEnabled.value = data.value.sticky_enabled !== false
  draftStickyTTL.value = data.value.sticky_ttl_seconds || 1800
  draftWarmEnabled.value = !!data.value.warm_pool_enabled
  draftWarmSize.value = data.value.warm_pool_size || 2
  draftWarmKeepAlive.value = data.value.warm_keep_alive || '30m'
  draftContextMode.value = data.value.context_mode || 'off'
  draftContextMax.value = data.value.context_max_tokens || 8192
  draftStreamCoalesceMs.value = data.value.stream_coalesce_ms ?? 25
  draftStreamWriteTimeout.value = data.value.stream_write_timeout_ms ?? 5000
  draftEmbedBatchMax.value = data.value.embed_batch_max || 32
  draftEmbedConcurrency.value = data.value.embed_batch_concurrency || 4
  draftCacheEnabled.value = !!data.value.response_cache_enabled
  draftCacheTTL.value = data.value.response_cache_ttl_seconds || 300
  draftCacheMax.value = data.value.response_cache_max_entries || 1024
  draftSoftLimits.value = !!data.value.soft_limits_enabled
  draftSoftRPMWait.value = data.value.soft_rpm_wait_ms ?? 60000
  draftPriorityQueue.value = data.value.priority_queue_enabled !== false
  draftMetricsEnabled.value = pm?.metrics_enabled !== false
  draftMetricsSampleSize.value = pm?.metrics_sample_size || 512
  if (!shadowDraft.value.candidate_service_id && serviceOptions.value.length) {
    shadowDraft.value.candidate_service_id = serviceOptions.value[serviceOptions.value.length - 1]?.id || ''
  }
  if (!canaryDraft.value.canary_service_id && serviceOptions.value.length) {
    canaryDraft.value.canary_service_id = serviceOptions.value[serviceOptions.value.length - 1]?.id || ''
  }
  if (!pinDraft.value.service_id && serviceOptions.value.length) {
    pinDraft.value.service_id = serviceOptions.value[0]?.id || ''
  }
}

async function saveShadow() {
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/shadow', {
      method: 'PUT',
      body: JSON.stringify(shadowDraft.value),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function deleteShadow(model: string) {
  busy.value = true
  actionError.value = ''
  try {
    await api(`/api/admin/shadow/${encodeURIComponent(model)}`, { method: 'DELETE' })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function saveCanary() {
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/canary', {
      method: 'PUT',
      body: JSON.stringify(canaryDraft.value),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function applyMetrics() {
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/perf-metrics', {
      method: 'PUT',
      body: JSON.stringify({
        metrics_enabled: draftMetricsEnabled.value,
        metrics_sample_size: Number(draftMetricsSampleSize.value) || 512,
      }),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function deleteCanary(model: string) {
  busy.value = true
  actionError.value = ''
  try {
    await api(`/api/admin/canary/${encodeURIComponent(model)}`, { method: 'DELETE' })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function applyGlobal() {
  if (!data.value) return
  const ok = window.confirm(
    `Modifier la politique globale ?\nAncienne : ${policyLabel(data.value.global_policy)}\nNouvelle : ${policyLabel(draftPolicy.value)}`,
  )
  if (!ok) return
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/routing', {
      method: 'PUT',
      body: JSON.stringify({ routing_policy: draftPolicy.value }),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function applySticky() {
  if (!data.value) return
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/routing', {
      method: 'PUT',
      body: JSON.stringify({
        sticky_enabled: draftStickyEnabled.value,
        sticky_ttl_seconds: Number(draftStickyTTL.value) || 1800,
      }),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function applyWarm() {
  if (!data.value) return
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/warm-pool', {
      method: 'PUT',
      body: JSON.stringify({
        warm_pool_enabled: draftWarmEnabled.value,
        warm_pool_size: Number(draftWarmSize.value) || 2,
        warm_keep_alive: draftWarmKeepAlive.value || '30m',
        reconcile: true,
      }),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function applyContext() {
  if (!data.value) return
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/warm-pool', {
      method: 'PUT',
      body: JSON.stringify({
        context_mode: draftContextMode.value || 'off',
        context_max_tokens: Number(draftContextMax.value) || 8192,
      }),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function applyStreamEmbed() {
  if (!data.value) return
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/stream-embed', {
      method: 'PUT',
      body: JSON.stringify({
        stream_coalesce_ms: Number(draftStreamCoalesceMs.value) || 0,
        stream_write_timeout_ms: Number(draftStreamWriteTimeout.value) || 0,
        embed_batch_max: Number(draftEmbedBatchMax.value) || 32,
        embed_batch_concurrency: Number(draftEmbedConcurrency.value) || 4,
      }),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function applyCacheVIP() {
  if (!data.value) return
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/cache-vip', {
      method: 'PUT',
      body: JSON.stringify({
        response_cache_enabled: !!draftCacheEnabled.value,
        response_cache_ttl_seconds: Number(draftCacheTTL.value) || 300,
        response_cache_max_entries: Number(draftCacheMax.value) || 1024,
        soft_limits_enabled: !!draftSoftLimits.value,
        soft_rpm_wait_ms: Number(draftSoftRPMWait.value) || 0,
        priority_queue_enabled: !!draftPriorityQueue.value,
      }),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function reconcileWarm() {
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/warm-pool/reconcile', { method: 'POST' })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function pinWarm() {
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/warm-pool/pin', {
      method: 'POST',
      body: JSON.stringify(pinDraft.value),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function unpinWarm(p: any) {
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/warm-pool/unpin', {
      method: 'POST',
      body: JSON.stringify({ id: p.id, service_id: p.service_id, upstream_name: p.upstream_name }),
    })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

function onOverrideChange(m: any, event: Event) {
  const value = (event.target as HTMLSelectElement).value
  return onOverride(m, value)
}

async function onOverride(m: any, value: string) {
  busy.value = true
  actionError.value = ''
  try {
    if (!value) {
      await api(`/api/admin/models/${encodeURIComponent(m.public_name)}/override`, { method: 'DELETE' })
    } else {
      const ok = window.confirm(
        `Dérogation pour ${m.public_name} ?\nActuel : ${policyLabel(m.policy)}\nNouveau : ${policyLabel(value)}`,
      )
      if (!ok) {
        await refresh()
        return
      }
      await api(`/api/admin/models/${encodeURIComponent(m.public_name)}/override`, {
        method: 'PUT',
        body: JSON.stringify({ policy: value }),
      })
    }
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function syncNow() {
  busy.value = true
  actionError.value = ''
  try {
    await api('/api/admin/sync', { method: 'POST' })
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  refresh().catch((e) => (actionError.value = e.message))
  const id = setInterval(() => refresh().catch(() => {}), 5000)
  onBeforeUnmount(() => clearInterval(id))
})
</script>

<style scoped>
h1 { margin: 0 0 4px; font-size: 1.4rem; }
h2 { margin: 0 0 8px; font-size: 1.05rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.note { color: var(--muted); font-size: 0.9rem; }
.policy, .traffic { margin-bottom: var(--space-4); }
.policy-form {
  display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-top: 12px;
}
.policy-form label, .filters label, .tiny {
  display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted);
}
.check { flex-direction: row !important; align-items: center; gap: 8px !important; }
.tiny-btn { margin-left: 8px; padding: 4px 8px; font-size: 0.8rem; }
select, input {
  padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius); background: #fff; color: var(--text);
}
.pending { margin-top: 8px; color: var(--warn); }
.filters {
  display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-bottom: var(--space-4);
}
.model-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: var(--space-3);
  margin-bottom: var(--space-4);
}
.model-card {
  padding: var(--space-3);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface);
}
.model-card h3 { margin: 0 0 6px; font-size: 1rem; }
.table-wrap { overflow-x: auto; padding: 0; }
.table { margin: 0; }
.table th, .table td { padding-left: 12px; padding-right: 12px; }
.digest { max-width: 140px; overflow: hidden; text-overflow: ellipsis; }
.reps { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
.excl { color: var(--warn); }
.ab-title { margin: 0 0 8px; font-size: 0.95rem; font-family: var(--font-display); }
.gap-line { margin-top: var(--space-3); }
.ab-samples { margin-top: var(--space-3); display: grid; gap: 6px; }
.ab-samples-title { margin: 0 0 4px; font-size: 0.9rem; color: var(--muted); font-weight: 600; }
.ab-sample {
  display: grid;
  grid-template-columns: minmax(80px, 1fr) 1.2fr 1.2fr auto;
  gap: 8px;
  align-items: center;
  padding: 6px 0;
  border-bottom: 1px dashed color-mix(in srgb, var(--border) 70%, transparent);
  font-size: 0.85rem;
}
.ab-side.a { color: var(--accent); }
.ab-side.b { color: var(--node-canary); }
.gap.slower { color: var(--warn); }
.gap.faster { color: var(--ok); }
@media (max-width: 720px) {
  .ab-sample { grid-template-columns: 1fr; }
}
</style>
