<template>
  <div>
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
      <p v-if="pendingChange" class="pending">
        Avant application : <span class="mono">{{ policyLabel(data.global_policy) }}</span>
        → <span class="mono">{{ policyLabel(draftPolicy) }}</span>
      </p>
    </section>

    <div class="filters">
      <label>
        Recherche modèle
        <input v-model="q" placeholder="code" />
      </label>
      <button class="btn" type="button" @click="q = ''">Réinitialiser</button>
      <button class="btn" type="button" :disabled="busy" @click="syncNow">Synchroniser maintenant</button>
    </div>

    <div class="panel table-wrap">
      <table class="table">
        <thead>
          <tr>
            <th>Modèle public</th>
            <th>Moteur</th>
            <th>Empreinte</th>
            <th>Politique</th>
            <th>Répliques</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="m in filtered" :key="m.public_name">
            <td class="mono">{{ m.public_name }}</td>
            <td>{{ m.engine }}</td>
            <td class="mono digest">{{ shortDigest(m.digest) }}</td>
            <td>
              {{ policyLabel(m.policy) }}
              <span v-if="m.policy_override" class="badge badge-warn">dérogation</span>
            </td>
            <td>
              <ul class="reps">
                <li v-for="r in m.replicas" :key="r.service_id + r.upstream_name">
                  <NuxtLink :to="`/flotte/${r.host_name}/services/${r.service_name}`">
                    {{ r.host_name }}/{{ r.service_name }}
                  </NuxtLink>
                  · places <span class="tabular">{{ r.active }}/{{ r.capacity }}</span>
                  · ratio <span class="tabular">{{ (r.load_ratio * 100).toFixed(0) }} %</span>
                  <span v-if="r.exclusion" class="excl"> · exclus : {{ r.exclusion }}</span>
                </li>
              </ul>
            </td>
            <td>
              <label class="tiny">
                Dérogation
                <select
                  :value="m.policy_override ? m.policy : ''"
                  :disabled="busy"
                  @change="onOverrideChange(m, $event)"
                >
                  <option value="">Hériter (globale)</option>
                  <option value="min_load">Charge minimale</option>
                  <option value="priority">Priorité + secours</option>
                  <option value="weighted">Pondérée</option>
                </select>
              </label>
            </td>
          </tr>
          <tr v-if="!filtered.length">
            <td colspan="6">Aucun modèle dans le catalogue fédéré.</td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-if="actionError" class="error-box" role="alert">{{ actionError }}</div>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const env = useState<string | null>('env', () => null)
const data = ref<any>(null)
const q = ref('')
const draftPolicy = ref('min_load')
const busy = ref(false)
const actionError = ref('')

const filtered = computed(() => {
  const list = data.value?.models || []
  if (!q.value) return list
  const needle = q.value.toLowerCase()
  return list.filter((m: any) => m.public_name.toLowerCase().includes(needle))
})

const pendingChange = computed(() => data.value && draftPolicy.value !== data.value.global_policy)

function policyLabel(p: string) {
  switch (p) {
    case 'min_load': return 'Charge minimale'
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
  data.value = await api('/api/admin/models')
  env.value = data.value.environment
  draftPolicy.value = data.value.global_policy || 'min_load'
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
.policy { margin-bottom: var(--space-4); }
.policy-form {
  display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-top: 12px;
}
.policy-form label, .filters label, .tiny {
  display: flex; flex-direction: column; gap: 4px; font-size: 0.85rem; color: var(--muted);
}
select, input {
  padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius); background: #fff; color: var(--text);
}
.pending { margin-top: 8px; color: var(--warn); }
.filters {
  display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-bottom: var(--space-4);
}
.table-wrap { overflow-x: auto; padding: 0; }
.table { margin: 0; }
.table th, .table td { padding-left: 12px; padding-right: 12px; }
.digest { max-width: 140px; overflow: hidden; text-overflow: ellipsis; }
.reps { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
.excl { color: var(--warn); }
</style>
