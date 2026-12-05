<template>
  <div>
    <p class="back"><NuxtLink to="/flotte">← Flotte</NuxtLink></p>
    <h1>{{ host }} / {{ service }}</h1>
    <p class="target">Cible visible pendant toute action</p>

    <section class="panel status" v-if="detail">
      <div><span class="k">Santé observée</span> <span class="badge" :class="healthClass(detail.service.health)">{{ detail.health_label }}</span></div>
      <div><span class="k">État désiré</span> {{ detail.desired_label }}</div>
      <div><span class="k">Admission</span> <span class="badge" :class="admClass(detail.admission)">{{ detail.admission_label }}</span></div>
      <div><span class="k">Places</span> <span class="tabular">{{ detail.active }} / {{ detail.capacity }}</span></div>
      <div><span class="k">Dernière sonde</span> {{ formatTime(detail.service.last_probe_at) }}</div>
    </section>

    <!-- #26 — inventaire matériel « fiche machine » -->
    <section class="panel fiche-wrap" v-if="detail" aria-labelledby="fiche-title">
      <h2 id="fiche-title">Fiche machine</h2>
      <div class="fiche-machine">
        <div class="fiche-cell">
          <span class="fiche-label">CPU</span>
          <div class="fiche-value">{{ detail.cpu || '—' }}</div>
          <div class="fiche-sub" v-if="detail.host_agent?.declared_capacity">
            capacité déclarée {{ detail.host_agent.declared_capacity }}
          </div>
        </div>
        <div class="fiche-cell">
          <span class="fiche-label">GPU</span>
          <div class="fiche-value">{{ detail.gpu || '—' }}</div>
          <div class="fiche-vram" v-if="detail.host_agent?.gpu_vram_mb">
            <span class="vram-bar" aria-hidden="true"><span :style="{ width: '100%' }" /></span>
            <span class="tabular mono">{{ Math.round(detail.host_agent.gpu_vram_mb / 1024) }} Go</span>
          </div>
        </div>
        <div class="fiche-cell">
          <span class="fiche-label">Driver</span>
          <div class="fiche-value">{{ detail.host_agent?.gpu_driver || '—' }}</div>
          <div class="fiche-sub" v-if="detail.host_agent?.version">
            agent {{ detail.host_agent.version }}
          </div>
        </div>
      </div>
    </section>

    <section class="panel" v-if="detail?.host_agent">
      <h2>Agent hôte</h2>
      <p>
        <span class="badge" :class="detail.host_agent.reachable ? 'badge-ok' : detail.host_agent.configured ? 'badge-warn' : ''">
          {{ detail.host_agent.status_label }}
        </span>
        <span class="hint"> · version {{ detail.host_agent.version || '—' }}</span>
      </p>
      <p class="muted">URL agent : {{ detail.host_agent.base_url || 'non configurée' }}</p>
      <p class="muted">Heartbeat : {{ formatTime(detail.host_agent.heartbeat_at) }} · capacité déclarée {{ detail.host_agent.declared_capacity || '—' }}</p>
      <p class="muted" v-if="detail.host_agent.last_error">Dernière erreur : {{ detail.host_agent.last_error }}</p>
    </section>

    <section class="panel" v-if="detail?.diagnostic">
      <h2>Diagnostic amont</h2>
      <p>
        <span class="badge" :class="healthClass(detail.service.health)">{{ detail.diagnostic.label }}</span>
        <span class="hint"> · type {{ detail.diagnostic.kind }}</span>
      </p>
      <p class="muted" v-if="detail.diagnostic.detail">Détail sonde : {{ detail.diagnostic.detail }}</p>
      <p class="muted" v-if="detail.diagnostic.suspended_until">
        Suspension temporaire jusqu’à {{ formatTime(detail.diagnostic.suspended_until) }}
      </p>
      <p class="note">
        « Authentification amont refusée » (jeton) est distinct de « Hôte ou service injoignable ».
        Corriger le jeton ne redémarre pas le service et ne lève pas une maintenance manuelle.
      </p>
      <div class="token-form">
        <label>
          Renouveler le jeton amont
          <input v-model="newToken" type="password" autocomplete="off" placeholder="nouveau jeton" />
        </label>
        <button class="btn" type="button" :disabled="busy || !newToken" @click="renewToken">Enregistrer le jeton</button>
      </div>
      <label class="tls-skip">
        <input
          type="checkbox"
          :checked="!!detail.service.tls_skip_verify"
          :disabled="busy"
          @change="onTLSSkipChange"
        />
        <span>
          Ignorer la vérification TLS amont
          <span class="mono">(curl -k)</span>
          — certificats auto-signés (lab)
        </span>
      </label>
      <p class="note">
        Requis pour OllamaBuntu HTTPS self-signed. Côté gateway : <span class="mono">DEMO_MODE</span>
        ou <span class="mono">ALLOW_INSECURE_UPSTREAM_TLS=true</span>.
      </p>
    </section>

    <section class="panel" v-if="detail">
      <h2>Requêtes actives (passerelle)</h2>
      <UfDataTable
        storage-key="svc-active-req"
        aria-label="Requêtes actives"
        :columns="reqCols"
        :rows="detail.active_requests || []"
        row-key="id"
        empty-text="Aucune requête active."
      >
        <template #cell-id="{ row }"><span class="mono">{{ row.id }}</span></template>
        <template #cell-started_at="{ row }">{{ formatTime(row.started_at) }}</template>
      </UfDataTable>
    </section>

    <section class="panel" v-if="detail">
      <h2>Modèles présents</h2>
      <UfDataTable
        storage-key="svc-models"
        aria-label="Modèles présents"
        :columns="modelCols"
        :rows="detail.model_details || []"
        :row-key="(m) => m.public_name + m.digest"
        empty-text="Aucun modèle."
      >
        <template #cell-public_name="{ row }"><span class="mono">{{ row.public_name }}</span></template>
        <template #cell-upstream_name="{ row }"><span class="mono">{{ row.upstream_name }}</span></template>
        <template #cell-digest="{ row }"><span class="mono">{{ shortDigest(row.digest) }}</span></template>
        <template #cell-stale="{ row }">{{ row.stale ? 'inventaire périmé (TTL)' : 'connu' }}</template>
      </UfDataTable>
      <p v-if="!(detail.model_details?.length)">
        <strong>Modèles présents :</strong> {{ (detail.models || []).join(' · ') || '—' }}
      </p>
      <p><strong>Routable maintenant :</strong> {{ detail.routable_now ? 'oui' : 'non' }}</p>
    </section>

    <section class="panel" v-if="detail">
      <h2>Actions</h2>
      <ul class="actions-list">
        <li>
          <button
            class="btn"
            type="button"
            :disabled="detail.admission !== 'admitting' || busy"
            @click="drain"
          >
            Retirer du trafic
          </button>
          <span class="hint" v-if="detail.admission === 'draining'"> · actif (drainage)</span>
          <span class="hint" v-else-if="detail.admission === 'closed'"> · déjà hors trafic</span>
        </li>
        <li>
          <button
            class="btn"
            type="button"
            :disabled="!canAdmit || busy"
            @click="admit"
          >
            Remettre en rotation
          </button>
          <span class="hint" v-if="!canAdmit"> · indisponible tant que drain/santé</span>
        </li>
        <li>
          <button
            class="btn"
            type="button"
            :disabled="busy || !detail.remote_configured"
            @click="remote('stop')"
          >
            Arrêter le service
          </button>
          <span class="hint"> · {{ detail.remote_control_msg }}</span>
        </li>
        <li>
          <button
            class="btn"
            type="button"
            :disabled="busy || !detail.remote_configured"
            @click="remote('restart')"
          >
            Drainer puis redémarrer
          </button>
          <span class="hint"> · {{ detail.remote_control_msg }}</span>
        </li>
        <li>
          <button
            class="btn"
            type="button"
            :disabled="busy || !detail.remote_configured"
            @click="remote('start')"
          >
            Démarrer le service
          </button>
          <span class="hint"> · canal agent (indépendant d’Ollama)</span>
        </li>
        <li>
          <button class="btn" type="button" disabled>Retirer de l’inventaire</button>
          <span class="hint"> · (n’arrête pas le processus)</span>
        </li>
      </ul>
      <p class="note" v-if="remotePhase">
        Phase opération : <span class="mono">{{ remotePhase }}</span>
        <span v-if="remoteOpId"> · id {{ remoteOpId }}</span>
      </p>
      <div v-if="actionError" class="error-box" role="alert">{{ actionError }}</div>
      <div v-if="lastSteps?.length" class="steps">
        <h3>Étapes confirmées par le serveur</h3>
        <ol>
          <li v-for="(s, i) in lastSteps" :key="i">{{ s }}</li>
        </ol>
        <p class="note">Commande acceptée ≠ service redémarré ≠ prêt au trafic. Remettre en rotation seulement après santé OK.</p>
      </div>
    </section>

    <section class="panel" v-if="detail">
      <h2>Opérations récentes</h2>
      <ul class="ops" v-if="detail.operations?.length">
        <li v-for="op in detail.operations" :key="op.id">
          <span class="tabular">{{ formatTime(op.created_at) }}</span>
          · {{ op.action }} · {{ op.operator }} · {{ op.result }}
        </li>
      </ul>
      <p v-else class="muted">Aucune opération récente.</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import type { UfColumn } from '~/types/table'

const route = useRoute()
const { api } = useApi()
const toast = useToast()
const host = computed(() => String(route.params.host))
const service = computed(() => String(route.params.service))
const detail = ref<any>(null)
const busy = ref(false)
const actionError = ref('')
const lastSteps = ref<string[] | null>(null)
const newToken = ref('')
const remotePhase = ref('')
const remoteOpId = ref('')
const env = useState<string | null>('env', () => null)

const reqCols: UfColumn[] = [
  { key: 'id', label: 'Id corr.', width: 180 },
  { key: 'public_model', label: 'Modèle public', width: 160 },
  { key: 'started_at', label: 'Démarrée (local)', width: 170, getValue: (r) => formatTime(r.started_at) },
  { key: 'phase', label: 'Phase', width: 120 },
]
const modelCols: UfColumn[] = [
  { key: 'public_name', label: 'Public', width: 160 },
  { key: 'upstream_name', label: 'Amont', width: 160 },
  { key: 'digest', label: 'Empreinte', width: 140, getValue: (r) => shortDigest(r.digest) },
  { key: 'stale', label: 'État', width: 160, getValue: (r) => (r.stale ? 'inventaire périmé (TTL)' : 'connu') },
]
const canAdmit = computed(() => {
  if (!detail.value) return false
  return detail.value.admission === 'closed' && detail.value.service?.health === 'healthy'
})

function healthClass(h: string) {
  if (h === 'healthy') return 'badge-ok'
  if (h === 'auth_refused' || h === 'unhealthy') return 'badge-err'
  return ''
}
function admClass(a: string) {
  if (a === 'admitting') return 'badge-ok'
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
function shortDigest(d?: string) {
  if (!d) return '—'
  const s = String(d).replace(/^sha256:/, '')
  return s.length > 12 ? s.slice(0, 12) + '…' : s
}

async function refresh() {
  detail.value = await api(`/api/admin/hosts/${host.value}/services/${service.value}`)
  env.value = detail.value.environment
}

async function drain() {
  const ok = window.confirm(
    `Retirer du trafic ${service.value} sur ${host.value} ?\nLes requêtes en cours se termineront ; les nouvelles seront refusées.`,
  )
  if (!ok) return
  busy.value = true
  actionError.value = ''
  try {
    const res = await api<any>(`/api/admin/hosts/${host.value}/services/${service.value}/drain`, { method: 'POST' })
    lastSteps.value = res.steps || null
    toast.warn('Drain demandé', `${host.value} / ${service.value}`)
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
    toast.error('Drain impossible', e.message)
  } finally {
    busy.value = false
  }
}

async function admit() {
  busy.value = true
  actionError.value = ''
  try {
    await api(`/api/admin/hosts/${host.value}/services/${service.value}/admit`, { method: 'POST' })
    lastSteps.value = ['Commande acceptée', 'Admission rouverte']
    toast.success('Remis en rotation', `${host.value} / ${service.value}`)
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
    toast.error('Admission impossible', e.message)
  } finally {
    busy.value = false
  }
}

async function renewToken() {
  const ok = window.confirm(
    `Enregistrer un nouveau jeton amont pour ${service.value} sur ${host.value} ?\nLe service ne sera pas redémarré ; une maintenance manuelle reste prioritaire.`,
  )
  if (!ok) return
  busy.value = true
  actionError.value = ''
  try {
    const res = await api<any>(`/api/admin/hosts/${host.value}/services/${service.value}/token`, {
      method: 'POST',
      body: JSON.stringify({ token: newToken.value }),
    })
    newToken.value = ''
    lastSteps.value = ['Jeton mis à jour', res.note || 'Pas de redémarrage automatique']
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

function onTLSSkipChange(ev: Event) {
  const on = !!(ev.target as HTMLInputElement).checked
  toggleTLSSkip(on)
}

async function toggleTLSSkip(on: boolean) {
  const label = on ? 'activer curl -k (TLS skip)' : 'désactiver curl -k'
  const ok = window.confirm(
    `${label} pour ${service.value} sur ${host.value} ?\nLab uniquement — ne pas utiliser en production sans CA de confiance.`,
  )
  if (!ok) {
    await refresh()
    return
  }
  busy.value = true
  actionError.value = ''
  try {
    const res = await api<any>(`/api/admin/hosts/${host.value}/services/${service.value}/tls`, {
      method: 'POST',
      body: JSON.stringify({ tls_skip_verify: on }),
    })
    lastSteps.value = ['TLS amont', res.note || (on ? 'skip activé' : 'skip désactivé')]
    toast.success(on ? 'TLS skip activé' : 'TLS skip désactivé', `${host.value} / ${service.value}`)
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
    toast.error('TLS skip', e.message)
    await refresh()
  } finally {
    busy.value = false
  }
}

async function remote(action: 'stop' | 'restart' | 'start') {
  if (!detail.value?.remote_configured) {
    actionError.value = 'Pilotage distant non configuré'
    return
  }
  const label = action === 'stop' ? 'Arrêter' : action === 'restart' ? 'Drainer puis redémarrer' : 'Démarrer'
  const n = detail.value?.active ?? 0
  const ok = window.confirm(
    `${label} ${service.value} sur ${host.value} ?\n${n} requête(s) en cours. Le redémarrage attendra leur fin ; un timeout n’arrête pas de force.\nBoutons : Annuler / confirmer.`,
  )
  if (!ok) return
  busy.value = true
  actionError.value = ''
  remotePhase.value = ''
  remoteOpId.value = ''
  try {
    const res = await api<any>(`/api/admin/hosts/${host.value}/services/${service.value}/${action}`, {
      method: 'POST',
      body: JSON.stringify({ confirm: true }),
    })
    lastSteps.value = res.steps || ['Commande acceptée']
    remotePhase.value = res.phase || ''
    remoteOpId.value = res.operation_id || ''
    if (res.error) {
      actionError.value = res.error
    }
    if (res.operation_id) {
      await pollOperation(res.operation_id)
    }
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
  }
}

async function pollOperation(opId: string) {
  for (let i = 0; i < 30; i++) {
    try {
      const op = await api<any>(`/api/admin/hosts/${host.value}/services/${service.value}/operations/${opId}`)
      remotePhase.value = op.phase || remotePhase.value
      if (op.phase === 'completed' || op.phase === 'failed' || op.phase === 'timed_out') {
        return
      }
    } catch {
      return
    }
    await new Promise((r) => setTimeout(r, 500))
  }
}

onMounted(() => {
  refresh().catch((e) => (actionError.value = e.message))
  const id = setInterval(() => refresh().catch(() => {}), 3000)
  onBeforeUnmount(() => clearInterval(id))
})
</script>

<style scoped>
.back { margin: 0 0 8px; }
h1 { margin: 0; font-size: 1.45rem; }
.target { color: var(--muted); margin-bottom: var(--space-4); }
.panel { margin-bottom: var(--space-4); }
.fiche-wrap { padding-bottom: var(--space-3); }
.status { display: grid; gap: 10px; }
.k { display: inline-block; min-width: 160px; color: var(--muted); }
h2 { margin: 0 0 12px; font-size: 1.05rem; font-family: var(--font-display); }
h3 { margin: 16px 0 8px; font-size: 0.95rem; }
.actions-list { list-style: none; padding: 0; margin: 0; display: grid; gap: 12px; }
.hint { color: var(--muted); }
.muted { color: var(--muted); }
.ops { list-style: none; padding: 0; margin: 0; display: grid; gap: 6px; }
.steps ol { margin: 0; padding-left: 20px; }
.note { color: var(--muted); font-size: 0.9rem; }
.token-form {
  display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-top: 12px;
}
.token-form label {
  display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted);
}
.token-form input {
  padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius); background: #fff; color: var(--text); min-width: 220px;
}
.tls-skip {
  display: flex; gap: 10px; align-items: flex-start; margin-top: var(--space-3);
  font-size: 0.92rem; cursor: pointer;
}
.tls-skip input { margin-top: 3px; }
</style>
