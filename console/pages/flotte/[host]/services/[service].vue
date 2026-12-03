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
      <div><span class="k">GPU</span> {{ detail.gpu }}</div>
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
    </section>

    <section class="panel" v-if="detail">
      <h2>Requêtes actives (passerelle)</h2>
      <table class="table" v-if="detail.active_requests?.length">
        <thead>
          <tr>
            <th>Id corr.</th>
            <th>Modèle public</th>
            <th>Démarrée (local)</th>
            <th>Phase</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in detail.active_requests" :key="r.id">
            <td class="mono">{{ r.id }}</td>
            <td>{{ r.public_model }}</td>
            <td>{{ formatTime(r.started_at) }}</td>
            <td>{{ r.phase }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">Aucune requête active.</p>
    </section>

    <section class="panel" v-if="detail">
      <h2>Modèles présents</h2>
      <table class="table" v-if="detail.model_details?.length">
        <thead>
          <tr>
            <th>Public</th>
            <th>Amont</th>
            <th>Empreinte</th>
            <th>État</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="m in detail.model_details" :key="m.public_name + m.digest">
            <td class="mono">{{ m.public_name }}</td>
            <td class="mono">{{ m.upstream_name }}</td>
            <td class="mono">{{ shortDigest(m.digest) }}</td>
            <td>{{ m.stale ? 'inventaire périmé (TTL)' : 'connu' }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else><strong>Modèles présents :</strong> {{ (detail.models || []).join(' · ') || '—' }}</p>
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
          <button class="btn" type="button" :disabled="busy" @click="remote('stop')">Arrêter le service</button>
          <span class="hint"> · {{ detail.remote_control_msg }} · contrôle serveur selon le rôle</span>
        </li>
        <li>
          <button class="btn" type="button" :disabled="busy" @click="remote('restart')">Redémarrer</button>
          <span class="hint"> · {{ detail.remote_control_msg }}</span>
        </li>
        <li>
          <button class="btn" type="button" disabled>Retirer de l’inventaire</button>
          <span class="hint"> · (n’arrête pas le processus)</span>
        </li>
      </ul>
      <div v-if="actionError" class="error-box" role="alert">{{ actionError }}</div>
      <div v-if="lastSteps?.length" class="steps">
        <h3>Étapes confirmées par le serveur</h3>
        <ol>
          <li v-for="(s, i) in lastSteps" :key="i">{{ s }}</li>
        </ol>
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
const route = useRoute()
const { api } = useApi()
const host = computed(() => String(route.params.host))
const service = computed(() => String(route.params.service))
const detail = ref<any>(null)
const busy = ref(false)
const actionError = ref('')
const lastSteps = ref<string[] | null>(null)
const newToken = ref('')
const env = useState<string | null>('env', () => null)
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
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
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
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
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

async function remote(action: 'stop' | 'restart' | 'start') {
  const label = action === 'stop' ? 'Arrêter' : action === 'restart' ? 'Redémarrer' : 'Démarrer'
  const n = detail.value?.active ?? 0
  const ok = window.confirm(
    `${label} ${service.value} sur ${host.value} ?\n${n} requête(s) en cours. Le pilotage attendra le drainage si le connecteur est configuré.\nAnnuler / confirmer.`,
  )
  if (!ok) return
  busy.value = true
  actionError.value = ''
  try {
    await api(`/api/admin/hosts/${host.value}/services/${service.value}/${action}`, { method: 'POST' })
    lastSteps.value = ['Commande acceptée']
    await refresh()
  } catch (e: any) {
    actionError.value = e.message
  } finally {
    busy.value = false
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
.status { display: grid; gap: 10px; }
.k { display: inline-block; min-width: 160px; color: var(--muted); }
h2 { margin: 0 0 12px; font-size: 1.05rem; }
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
</style>
