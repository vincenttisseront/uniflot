<template>
  <div>
    <h1>Applications, accès et clés</h1>
    <p class="meta">
      Empreinte uniquement — jamais la valeur secrète. Distinguez <strong>Suspendre</strong> (réversible) et
      <strong>Révoquer</strong> (définitif).
    </p>
    <p v-if="readOnly" class="note panel">Lecture seule pour le rôle opérateur — suspension / révocation réservées à l’administrateur.</p>

    <div class="toolbar">
      <label class="field inline">
        <span>Recherche (libellé ou empreinte)</span>
        <input v-model="q" type="search" />
      </label>
      <button v-if="!readOnly" class="btn btn-primary" type="button" @click="showCreate = !showCreate">
        {{ showCreate ? 'Fermer' : 'Nouvelle clé' }}
      </button>
    </div>

    <form v-if="showCreate && !readOnly" class="panel" @submit.prevent="createKey">
      <h2>Créer une clé</h2>
      <label class="field"><span>Libellé</span><input v-model="form.label" required /></label>
      <label class="field">
        <span>Portée</span>
        <select v-model="form.scope">
          <option value="fleet">Flotte</option>
          <option value="group">Groupe de capacité</option>
          <option value="models">Liste de modèles</option>
        </select>
      </label>
      <label class="field"><span>Quota RPM (0 = illimité)</span><input v-model.number="form.rpm_limit" type="number" min="0" /></label>
      <label class="field" v-if="form.scope === 'models'"><span>Modèles (virgules)</span><input v-model="form.models" /></label>
      <label class="field" v-if="form.scope === 'group'"><span>Groupes (noms, virgules)</span><input v-model="form.groups" /></label>
      <button class="btn btn-primary" type="submit" :disabled="busy">Créer</button>
      <p v-if="createdOnce" class="warn">Valeur secrète (affichée une seule fois) : <code class="mono">{{ createdOnce }}</code></p>
    </form>

    <div class="table-wrap panel">
      <table class="table" v-if="filtered.length">
        <thead>
          <tr>
            <th>Libellé</th>
            <th>Empreinte</th>
            <th>Portée</th>
            <th class="num">RPM</th>
            <th>Statut</th>
            <th v-if="!readOnly">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="k in filtered" :key="k.id">
            <td>{{ k.label }}</td>
            <td class="mono">{{ k.fingerprint }}</td>
            <td>{{ scopeLabel(k.scope) }}</td>
            <td class="num">{{ k.rpm_limit || '—' }}</td>
            <td><span class="badge" :class="statusClass(k.status)">{{ k.status_label }}</span></td>
            <td v-if="!readOnly" class="actions">
              <button class="btn" type="button" :disabled="!k.actions?.suspend || busy" @click="act(k.id, 'suspend')">Suspendre</button>
              <button class="btn" type="button" :disabled="!k.actions?.resume || busy" @click="act(k.id, 'resume')">Réactiver</button>
              <button class="btn" type="button" :disabled="!k.actions?.revoke || busy" @click="confirmRevoke(k)">Révoquer</button>
            </td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">Aucune clé{{ q ? ' pour cette recherche' : '' }}.</p>
    </div>

    <dialog ref="dlg" aria-labelledby="revoke-title">
      <form method="dialog" class="dlg">
        <h2 id="revoke-title">Révoquer la clé ?</h2>
        <p v-if="pending">{{ pending.label }} · empreinte <code class="mono">{{ pending.fingerprint }}</code></p>
        <p class="muted">Irréversible. Distinguez de « Suspendre ».</p>
        <div class="dlg-actions">
          <button class="btn" type="button" value="cancel" @click="pending = null">Annuler</button>
          <button class="btn btn-primary" type="button" value="ok" @click="doRevoke">Révoquer</button>
        </div>
      </form>
    </dialog>

    <section class="panel backup" v-if="isAdmin">
      <h2>Sauvegarde / restauration de configuration</h2>
      <p class="muted">Export sans jetons amont ni valeurs de clés. Restauration des réglages / hôtes / dérogations.</p>
      <div class="toolbar">
        <button class="btn" type="button" @click="downloadBackup">Télécharger la sauvegarde</button>
        <label class="btn">
          Restaurer un fichier
          <input type="file" accept="application/json" hidden @change="onRestore" />
        </label>
      </div>
      <p v-if="backupMsg" class="ok">{{ backupMsg }}</p>
    </section>

    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
const { api, apiBase, token } = useApi()
const role = useState<string | null>('role', () => null)
const isAdmin = computed(() => role.value === 'administrateur')
const readOnly = computed(() => role.value === 'operateur')
const keys = ref<any[]>([])
const q = ref('')
const error = ref('')
const busy = ref(false)
const showCreate = ref(false)
const createdOnce = ref('')
const form = reactive({ label: '', scope: 'fleet', rpm_limit: 0, models: '', groups: '' })
const pending = ref<any>(null)
const dlg = ref<HTMLDialogElement | null>(null)
const backupMsg = ref('')

const filtered = computed(() => {
  const s = q.value.trim().toLowerCase()
  if (!s) return keys.value
  return keys.value.filter((k) =>
    String(k.label).toLowerCase().includes(s) || String(k.fingerprint).toLowerCase().includes(s),
  )
})

function scopeLabel(s: string) {
  if (s === 'fleet') return 'Flotte'
  if (s === 'group') return 'Groupe'
  if (s === 'models') return 'Liste modèles'
  return s
}
function statusClass(s: string) {
  if (s === 'active') return 'badge-ok'
  if (s === 'suspended') return 'badge-warn'
  return 'badge-err'
}

async function refresh() {
  try {
    const path = role.value === 'administrateur' ? '/api/admin/keys' : '/api/admin/keys-readonly'
    const res = await api<{ keys: any[] }>(path)
    keys.value = res.keys || []
    error.value = ''
  } catch (e: any) {
    // Fallback if role not yet hydrated as admin.
    try {
      const res = await api<{ keys: any[] }>('/api/admin/keys-readonly')
      keys.value = res.keys || []
      error.value = ''
    } catch (e2: any) {
      error.value = e2.message || e.message
    }
  }
}

async function createKey() {
  busy.value = true
  createdOnce.value = ''
  try {
    const body: any = {
      label: form.label,
      scope: form.scope,
      rpm_limit: form.rpm_limit,
      allowed_models: form.models ? form.models.split(',').map((x) => x.trim()).filter(Boolean) : [],
      allowed_groups: form.groups ? form.groups.split(',').map((x) => x.trim()).filter(Boolean) : [],
    }
    const res = await api<any>('/api/admin/keys', { method: 'POST', body: JSON.stringify(body) })
    createdOnce.value = res.key_value_once || ''
    form.label = ''
    await refresh()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function act(id: string, action: string) {
  busy.value = true
  try {
    await api(`/api/admin/keys/${id}/${action}`, { method: 'POST' })
    await refresh()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

function confirmRevoke(k: any) {
  pending.value = k
  dlg.value?.showModal()
  // Return focus after dialog for a11y
  nextTick(() => {
    const cancel = dlg.value?.querySelector('button') as HTMLButtonElement | null
    cancel?.focus()
  })
}

async function doRevoke() {
  if (!pending.value) return
  await act(pending.value.id, 'revoke')
  pending.value = null
}

async function downloadBackup() {
  backupMsg.value = ''
  try {
    const res = await fetch(`${apiBase}/api/admin/backup`, {
      headers: { Authorization: `Bearer ${token.value}` },
      credentials: 'include',
    })
    if (!res.ok) throw new Error('Échec sauvegarde')
    const blob = await res.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'uniflot-config-backup.json'
    a.click()
    URL.revokeObjectURL(url)
    backupMsg.value = 'Sauvegarde téléchargée (sans secrets).'
  } catch (e: any) {
    error.value = e.message
  }
}

async function onRestore(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  try {
    const text = await file.text()
    await api('/api/admin/restore', { method: 'POST', body: text })
    backupMsg.value = 'Restauration partielle appliquée (réglages / hôtes / dérogations).'
  } catch (e: any) {
    error.value = e.message
  } finally {
    input.value = ''
  }
}

onMounted(refresh)
</script>

<style scoped>
h1 { margin: 0 0 4px; font-size: 1.4rem; }
h2 { margin: 0 0 12px; font-size: 1.05rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.note { margin-bottom: var(--space-4); color: var(--muted); }
.toolbar { display: flex; flex-wrap: wrap; gap: 12px; align-items: end; margin-bottom: var(--space-4); }
.field.inline { margin: 0; min-width: 220px; flex: 1; }
.table-wrap { overflow-x: auto; }
.actions { display: flex; flex-wrap: wrap; gap: 6px; }
.warn { color: var(--warn); margin-top: 12px; }
.ok { color: var(--ok); }
.muted { color: var(--muted); }
.dlg { padding: var(--space-4); min-width: min(420px, 90vw); }
.dlg-actions { display: flex; gap: 8px; justify-content: flex-end; margin-top: 16px; }
.backup { margin-top: var(--space-5); }
select { padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius); }
</style>
