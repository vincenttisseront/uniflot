<template>
  <div>
    <h1>Applications, accès et clés</h1>
    <p class="meta">
      Empreinte uniquement — jamais la valeur secrète. Distinguez <strong>Suspendre</strong> (réversible) et
      <strong>Révoquer</strong> (définitif).
    </p>
    <p v-if="readOnly" class="note panel">Lecture seule pour le rôle opérateur — suspension / révocation réservées à l’administrateur.</p>

    <div class="toolbar topbar">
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
      <KeyFields v-model="form" />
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
            <th>Restrictions</th>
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
            <td>
              <ul class="compact-list">
                <li v-for="line in restrictionLines(k)" :key="line">{{ line }}</li>
              </ul>
            </td>
            <td class="num">{{ k.rpm_limit || '—' }}</td>
            <td><span class="badge" :class="statusClass(k.status)">{{ k.status_label }}</span></td>
            <td v-if="!readOnly" class="actions">
              <button class="btn" type="button" :disabled="busy || k.status === 'revoked'" @click="startEdit(k)">Modifier</button>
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

    <dialog ref="editDlg" aria-labelledby="edit-title">
      <form method="dialog" class="dlg" @submit.prevent="saveEdit">
        <h2 id="edit-title">Modifier la clé</h2>
        <p v-if="editing" class="muted">{{ editing.label }} · empreinte <code class="mono">{{ editing.fingerprint }}</code></p>
        <KeyFields v-model="editForm" />
        <div class="dlg-actions">
          <button class="btn" type="button" @click="closeEdit">Annuler</button>
          <button class="btn btn-primary" type="submit" :disabled="busy">Enregistrer</button>
        </div>
      </form>
    </dialog>

    <section v-if="isAdmin" class="panel">
      <h2>Mapping groupes SSO → rôles console</h2>
      <p class="muted">Les groupes OIDC sont comparés côté gateway et la règle la plus privilégiée gagne (administrateur &gt; opérateur &gt; chat).</p>
      <form class="mapping-grid" @submit.prevent="saveMapping">
        <label class="field">
          <span>Groupe OIDC</span>
          <input v-model="mappingForm.group_name" placeholder="ex: uniflot:admins" required />
        </label>
        <label class="field">
          <span>Rôle console</span>
          <select v-model="mappingForm.role">
            <option value="administrateur">Administrateur</option>
            <option value="operateur">Opérateur</option>
            <option value="utilisateur_chat">Utilisateur chat</option>
          </select>
        </label>
        <button class="btn btn-primary" type="submit" :disabled="busy">Ajouter / mettre à jour</button>
      </form>
      <table class="table" v-if="mappings.length">
        <thead><tr><th>Groupe</th><th>Rôle</th><th>Mise à jour</th><th></th></tr></thead>
        <tbody>
          <tr v-for="m in mappings" :key="m.id">
            <td class="mono">{{ m.group_name }}</td>
            <td>{{ roleLabel(m.role) }}</td>
            <td>{{ shortDate(m.updated_at) }}</td>
            <td class="actions"><button class="btn" type="button" :disabled="busy" @click="removeMapping(m.id)">Supprimer</button></td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted">Aucun mapping explicite : la gateway garde le rôle réclamé par l’IdP.</p>
    </section>

    <section class="panel backup" v-if="isAdmin">
      <h2>Sauvegarde / restauration de configuration</h2>
      <p class="muted">Export sans jetons amont ni valeurs de clés. Restauration des réglages / hôtes / dérogations / mappings OIDC.</p>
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
const KeyFields = defineComponent({
  name: 'KeyFields',
  props: { modelValue: { type: Object, required: true } },
  emits: ['update:modelValue'],
  setup(props, { emit }) {
    const model = computed({
      get: () => props.modelValue as any,
      set: (value) => emit('update:modelValue', value),
    })
    return { model }
  },
  template: `
    <div class="form-grid">
      <label class="field"><span>Libellé</span><input v-model="model.label" required /></label>
      <label class="field">
        <span>Portée</span>
        <select v-model="model.scope">
          <option value="fleet">Flotte</option>
          <option value="group">Groupe de capacité</option>
          <option value="models">Liste de modèles</option>
        </select>
      </label>
      <label class="field"><span>Quota RPM (0 = illimité)</span><input v-model.number="model.rpm_limit" type="number" min="0" /></label>
      <label class="field"><span>Modèles autorisés (virgules)</span><input v-model="model.models" placeholder="ex: code, redaction:latest" /></label>
      <label class="field"><span>Groupes capacité (virgules)</span><input v-model="model.groups" placeholder="ex: gpu-a, gpu-b" /></label>
      <label class="field"><span>Services MCP (virgules)</span><input v-model="model.services" placeholder="ex: demo-readonly, alpha" /></label>
      <label class="field"><span>Tools MCP (virgules)</span><input v-model="model.tools" placeholder="ex: demo_info, alpha.demo_info" /></label>
      <label class="field"><span>IPs / CIDR autorisés</span><input v-model="model.cidrs" placeholder="ex: 127.0.0.1, 10.0.0.0/24" /></label>
      <label class="field"><span>Fenêtres UTC</span><input v-model="model.windows" placeholder="ex: mon-fri@08:00-18:00, sat@09:00-12:00" /></label>
    </div>
  `,
})

const { api, apiBase, token } = useApi()
const role = useState<string | null>('role', () => null)
const isAdmin = computed(() => role.value === 'administrateur')
const readOnly = computed(() => role.value === 'operateur')
const keys = ref<any[]>([])
const mappings = ref<any[]>([])
const q = ref('')
const error = ref('')
const busy = ref(false)
const showCreate = ref(false)
const createdOnce = ref('')
const form = reactive(emptyKeyForm())
const editForm = reactive(emptyKeyForm())
const editing = ref<any>(null)
const pending = ref<any>(null)
const dlg = ref<HTMLDialogElement | null>(null)
const editDlg = ref<HTMLDialogElement | null>(null)
const backupMsg = ref('')
const mappingForm = reactive({ group_name: '', role: 'operateur' })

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
function roleLabel(s: string) {
  if (s === 'administrateur') return 'Administrateur'
  if (s === 'operateur') return 'Opérateur'
  if (s === 'utilisateur_chat') return 'Utilisateur chat'
  return s
}
function statusClass(s: string) {
  if (s === 'active') return 'badge-ok'
  if (s === 'suspended') return 'badge-warn'
  return 'badge-err'
}
function emptyKeyForm() {
  return { label: '', scope: 'fleet', rpm_limit: 0, models: '', groups: '', services: '', tools: '', cidrs: '', windows: '' }
}
function csv(v: string) {
  return v.split(',').map((x) => x.trim()).filter(Boolean)
}
function applyForm(target: any, key: any) {
  target.label = key.label || ''
  target.scope = key.scope || 'fleet'
  target.rpm_limit = key.rpm_limit || 0
  target.models = (key.allowed_models || []).join(', ')
  target.groups = (key.allowed_groups || []).join(', ')
  target.services = (key.allowed_services || []).join(', ')
  target.tools = (key.allowed_tools || []).join(', ')
  target.cidrs = (key.allowed_cidrs || []).join(', ')
  target.windows = (key.allowed_windows || []).join(', ')
}
function bodyFromForm(src: any) {
  return {
    label: src.label,
    scope: src.scope,
    rpm_limit: src.rpm_limit,
    allowed_models: csv(src.models),
    allowed_groups: csv(src.groups),
    allowed_services: csv(src.services),
    allowed_tools: csv(src.tools),
    allowed_cidrs: csv(src.cidrs),
    allowed_windows: csv(src.windows),
  }
}
function restrictionLines(k: any) {
  const lines = []
  if ((k.allowed_models || []).length) lines.push(`Modèles: ${k.allowed_models.join(', ')}`)
  if ((k.allowed_groups || []).length) lines.push(`Groupes: ${k.allowed_groups.join(', ')}`)
  if ((k.allowed_services || []).length) lines.push(`Services MCP: ${k.allowed_services.join(', ')}`)
  if ((k.allowed_tools || []).length) lines.push(`Tools MCP: ${k.allowed_tools.join(', ')}`)
  if ((k.allowed_cidrs || []).length) lines.push(`IPs/CIDR: ${k.allowed_cidrs.join(', ')}`)
  if ((k.allowed_windows || []).length) lines.push(`Fenêtres UTC: ${k.allowed_windows.join(', ')}`)
  return lines.length ? lines : ['Aucune restriction supplémentaire']
}
function shortDate(v: string) {
  if (!v) return '—'
  return new Date(v).toLocaleString('fr-FR', { dateStyle: 'short', timeStyle: 'short' })
}

async function refresh() {
  try {
    const path = role.value === 'administrateur' ? '/api/admin/keys' : '/api/admin/keys-readonly'
    const res = await api<{ keys: any[] }>(path)
    keys.value = res.keys || []
    if (isAdmin.value) {
      const mappingRes = await api<{ mappings: any[] }>('/api/admin/oidc/mappings')
      mappings.value = mappingRes.mappings || []
    }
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
    const body: any = bodyFromForm(form)
    const res = await api<any>('/api/admin/keys', { method: 'POST', body: JSON.stringify(body) })
    createdOnce.value = res.key_value_once || ''
    Object.assign(form, emptyKeyForm())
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

function startEdit(k: any) {
  editing.value = k
  applyForm(editForm, k)
  editDlg.value?.showModal()
}
function closeEdit() {
  editing.value = null
  editDlg.value?.close()
}
async function saveEdit() {
  if (!editing.value) return
  busy.value = true
  try {
    await api(`/api/admin/keys/${editing.value.id}`, { method: 'PUT', body: JSON.stringify(bodyFromForm(editForm)) })
    closeEdit()
    await refresh()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function saveMapping() {
  busy.value = true
  try {
    await api('/api/admin/oidc/mappings', { method: 'POST', body: JSON.stringify(mappingForm) })
    mappingForm.group_name = ''
    mappingForm.role = 'operateur'
    await refresh()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function removeMapping(id: string) {
  busy.value = true
  try {
    await api(`/api/admin/oidc/mappings/${id}`, { method: 'DELETE' })
    await refresh()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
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
.topbar { margin-bottom: var(--space-4); }
.field.inline { margin: 0; min-width: 220px; flex: 1; }
.table-wrap { overflow-x: auto; }
.actions { display: flex; flex-wrap: wrap; gap: 6px; }
.warn { color: var(--warn); margin-top: 12px; }
.ok { color: var(--ok); }
.muted { color: var(--muted); }
.dlg { padding: var(--space-4); min-width: min(420px, 90vw); }
.dlg-actions { display: flex; gap: 8px; justify-content: flex-end; margin-top: 16px; }
.backup { margin-top: var(--space-5); }
.compact-list { margin: 0; padding-left: 18px; }
.compact-list li { margin: 2px 0; }
.form-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 12px; margin-bottom: 16px; }
.mapping-grid { display: grid; grid-template-columns: 2fr 1fr auto; gap: 12px; align-items: end; margin-bottom: 16px; }
select { padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius); }
</style>
