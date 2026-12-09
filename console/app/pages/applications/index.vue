<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Applications' }]" />
    <UfLinkPath :segments="pathSegments" />
    <h1>Clé d’application</h1>
    <p class="meta">
      Deux champs suffisent : le nom et les IP autorisées. Le secret n’est affiché qu’une fois.
      Suspendre est réversible ; révoquer est définitif.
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
      <KeyFields v-model="form" :catalog="scopeCatalog" />
      <button class="btn btn-primary" type="submit" :disabled="busy">Créer</button>
      <p v-if="createdOnce" class="warn">
        Valeur secrète (affichée une seule fois) :
        <code class="mono">{{ createdOnce }}</code>
        <UfCopyButton :text="createdOnce" label="Copier la clé" />
      </p>
    </form>

    <UfDataTable
      panel
      storage-key="apps-keys"
      aria-label="Clés d’application"
      :columns="keyCols"
      :rows="filtered"
      row-key="id"
      :empty-text="`Aucune clé${q ? ' pour cette recherche' : ''}.`"
    >
      <template #cell-label="{ row }">
        <button class="linkish" type="button" @click="selectedId = row.id">{{ row.label }}</button>
      </template>
      <template #cell-links="{ row }">
        <ul class="compact-list">
          <li>{{ cidrText(row) }}</li>
          <li>profil {{ profileFor(row) }}</li>
          <li>dernier hôte {{ lastHost(row) }}</li>
          <li v-if="lastIp(row)">refus IP {{ lastIp(row) }}</li>
          <li>plafond {{ row.rpm_limit ? `${row.rpm_limit}/min` : 'illimité' }}</li>
        </ul>
      </template>
      <template #cell-fingerprint="{ row }"><span class="mono">{{ row.fingerprint }}</span></template>
      <template #cell-scope="{ row }">{{ scopeLabel(row.scope) }}</template>
      <template #cell-restrictions="{ row }">
        <ul class="compact-list">
          <li v-for="line in restrictionLines(row)" :key="line">{{ line }}</li>
        </ul>
      </template>
      <template #cell-rpm_limit="{ row }">{{ row.rpm_limit || '—' }}</template>
      <template #cell-status="{ row }">
        <span class="badge" :class="statusClass(row.status)">{{ row.status_label }}</span>
      </template>
      <template #cell-actions="{ row }">
        <div class="actions">
          <button class="btn" type="button" :disabled="busy || row.status === 'revoked'" @click="startEdit(row)">Modifier</button>
          <button class="btn" type="button" :disabled="!row.actions?.suspend || busy" @click="act(row.id, 'suspend')">Suspendre</button>
          <button class="btn" type="button" :disabled="!row.actions?.resume || busy" @click="act(row.id, 'resume')">Réactiver</button>
          <button class="btn" type="button" :disabled="!row.actions?.revoke || busy" @click="confirmRevoke(row)">Révoquer</button>
        </div>
      </template>
    </UfDataTable>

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
        <KeyFields v-model="editForm" :catalog="scopeCatalog" />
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
      <UfDataTable
        storage-key="apps-oidc-map"
        aria-label="Mappings OIDC"
        :columns="mappingCols"
        :rows="mappings"
        row-key="id"
        empty-text="Aucun mapping explicite : la gateway garde le rôle réclamé par l’IdP."
      >
        <template #cell-group_name="{ row }"><span class="mono">{{ row.group_name }}</span></template>
        <template #cell-role="{ row }">{{ roleLabel(row.role) }}</template>
        <template #cell-updated_at="{ row }">{{ shortDate(row.updated_at) }}</template>
        <template #cell-actions="{ row }">
          <button class="btn" type="button" :disabled="busy" @click="removeMapping(row.id)">Supprimer</button>
        </template>
      </UfDataTable>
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
import type { UfColumn } from '~/types/table'

const KeyFields = defineComponent({
  name: 'KeyFields',
  props: {
    modelValue: { type: Object, required: true },
    catalog: { type: Object, required: true },
  },
  emits: ['update:modelValue'],
  setup(props, { emit }) {
    const model = computed({
      get: () => props.modelValue as any,
      set: (value) => emit('update:modelValue', value),
    })
    const customIp = ref('')
    const customModel = ref('')
    const customTool = ref('')

    function selectedSet(csv: string) {
      return new Set(String(csv || '').split(',').map((x) => x.trim()).filter(Boolean))
    }
    function toggleCsv(field: string, value: string) {
      const set = selectedSet(model.value[field])
      if (set.has(value)) set.delete(value)
      else set.add(value)
      model.value[field] = [...set].join(', ')
    }
    function isOn(field: string, value: string) {
      return selectedSet(model.value[field]).has(value)
    }
    function addCustom(field: 'models' | 'tools' | 'cidrs', raw: string, clear: () => void) {
      const v = raw.trim()
      if (!v) return
      const set = selectedSet(model.value[field])
      set.add(v)
      model.value[field] = [...set].join(', ')
      clear()
    }
    return { model, customIp, customModel, customTool, toggleCsv, isOn, addCustom }
  },
  template: `
    <div class="form-grid">
      <label class="field"><span>Application</span><input v-model="model.label" required placeholder="mon-app" /></label>
      <label class="field"><span>Filtrage IP / CIDR</span><input v-model="model.cidrs" placeholder="192.168.1.0/24, 10.0.0.8" /></label>
    </div>
    <p class="muted tiny">Vide = toutes les IP. Plusieurs valeurs séparées par des virgules.</p>
    <details>
      <summary>Options avancées</summary>
    <div class="form-grid">
      <label class="field">
        <span>Portée</span>
        <select v-model="model.scope">
          <option value="fleet">Flotte</option>
          <option value="group">Groupe de capacité</option>
          <option value="models">Liste de modèles</option>
        </select>
      </label>
      <label class="field"><span>Quota RPM (0 = illimité)</span><input v-model.number="model.rpm_limit" type="number" min="0" /></label>
      <label class="field"><span>Groupes capacité (virgules)</span><input v-model="model.groups" placeholder="ex: gpu-a, gpu-b" /></label>
      <label class="field"><span>Services MCP (virgules)</span><input v-model="model.services" placeholder="ex: demo-readonly, alpha" /></label>
      <label class="field"><span>Fenêtres UTC</span><input v-model="model.windows" placeholder="ex: mon-fri@08:00-18:00" /></label>
    </div>

    <!-- #19 — matrice scopes visuelle (modèles / tools / IP) -->
    <div class="scopes-matrix" role="group" aria-label="Matrice des scopes">
      <div class="scope-col">
        <h3>Modèles</h3>
        <div class="scope-grid">
          <label v-for="m in catalog.models" :key="'m-' + m" class="scope-cell">
            <input type="checkbox" :checked="isOn('models', m)" @change="toggleCsv('models', m)" />
            <span class="mono">{{ m }}</span>
          </label>
          <p v-if="!catalog.models.length" class="muted tiny">Catalogue vide — saisie libre ci-dessous.</p>
        </div>
        <div class="scope-add">
          <input v-model="customModel" type="text" placeholder="modèle…" @keydown.enter.prevent="addCustom('models', customModel, () => customModel = '')" />
          <button class="btn" type="button" @click="addCustom('models', customModel, () => customModel = '')">Ajouter</button>
        </div>
      </div>
      <div class="scope-col">
        <h3>Tools MCP</h3>
        <div class="scope-grid">
          <label v-for="t in catalog.tools" :key="'t-' + t" class="scope-cell">
            <input type="checkbox" :checked="isOn('tools', t)" @change="toggleCsv('tools', t)" />
            <span class="mono">{{ t }}</span>
          </label>
          <p v-if="!catalog.tools.length" class="muted tiny">Aucun outil listé — saisie libre.</p>
        </div>
        <div class="scope-add">
          <input v-model="customTool" type="text" placeholder="tool…" @keydown.enter.prevent="addCustom('tools', customTool, () => customTool = '')" />
          <button class="btn" type="button" @click="addCustom('tools', customTool, () => customTool = '')">Ajouter</button>
        </div>
      </div>
      <div class="scope-col">
        <h3>IP / CIDR</h3>
        <div class="scope-grid">
          <label v-for="ip in catalog.ips" :key="'ip-' + ip" class="scope-cell">
            <input type="checkbox" :checked="isOn('cidrs', ip)" @change="toggleCsv('cidrs', ip)" />
            <span class="mono">{{ ip }}</span>
          </label>
        </div>
        <div class="scope-add">
          <input v-model="customIp" type="text" placeholder="10.0.0.0/24" @keydown.enter.prevent="addCustom('cidrs', customIp, () => customIp = '')" />
          <button class="btn" type="button" @click="addCustom('cidrs', customIp, () => customIp = '')">Ajouter</button>
        </div>
      </div>
    </div>
    </details>
  `,
})

const { api, apiBase, token } = useApi()
const role = useState<string | null>('role', () => null)
const isAdmin = computed(() => role.value === 'administrateur')
const readOnly = computed(() => role.value === 'operateur')
const keys = ref<any[]>([])
const mappings = ref<any[]>([])
const route = useRoute()
const q = ref(typeof route.query.q === 'string' ? route.query.q : '')
const selectedId = ref('')
const profiles = ref<any[]>([])
const refusals = ref<any[]>([])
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
const scopeCatalog = reactive<{ models: string[]; tools: string[]; ips: string[] }>({
  models: [],
  tools: [],
  ips: ['127.0.0.1', '::1', '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16'],
})

const filtered = computed(() => {
  const s = q.value.trim().toLowerCase()
  if (!s) return keys.value
  return keys.value.filter((k) =>
    String(k.label).toLowerCase().includes(s) || String(k.fingerprint).toLowerCase().includes(s),
  )
})

const keyCols = computed<UfColumn[]>(() => {
  const cols: UfColumn[] = [
    { key: 'label', label: 'Libellé', width: 140 },
    { key: 'links', label: 'Liaisons', width: 240, getValue: (r) => [cidrText(r), profileFor(r), lastHost(r)].join(' · ') },
    { key: 'fingerprint', label: 'Empreinte', width: 160 },
    { key: 'scope', label: 'Portée', width: 110, getValue: (r) => scopeLabel(r.scope) },
    { key: 'restrictions', label: 'Restrictions', width: 220, getValue: (r) => restrictionLines(r).join(' · ') },
    { key: 'rpm_limit', label: 'RPM', width: 80, align: 'right' },
    { key: 'status', label: 'Statut', width: 110, getValue: (r) => r.status_label || r.status },
  ]
  if (!readOnly.value) cols.push({ key: 'actions', label: 'Actions', filterable: false, width: 280 })
  return cols
})

const mappingCols: UfColumn[] = [
  { key: 'group_name', label: 'Groupe', width: 180 },
  { key: 'role', label: 'Rôle', width: 140, getValue: (r) => roleLabel(r.role) },
  { key: 'updated_at', label: 'Mise à jour', width: 140, getValue: (r) => shortDate(r.updated_at) },
  { key: 'actions', label: '', filterable: false, width: 110 },
]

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
const pathSegments = computed(() => {
  const row = keys.value.find((k) => k.id === selectedId.value) || filtered.value[0]
  if (!row) return []
  const host = lastHost(row)
  return [
    { label: row.label, to: `/dependances?q=${encodeURIComponent(row.label)}` },
    { label: cidrText(row) },
    { label: profileFor(row), to: '/profils' },
    { label: host === '—' ? 'hôte' : host, to: host === '—' ? '/dependances' : `/dependances?q=${encodeURIComponent(host)}` },
  ]
})

function cidrText(k: any) {
  const cidrs = k.allowed_cidrs || []
  return cidrs.length ? cidrs.join(', ') : 'toutes les IP'
}
function profileFor(k: any) {
  const enabled = profiles.value.filter((p) => p.enabled !== false)
  const names = enabled.map((p) => p.name)
  if (k.scope === 'models' && (k.allowed_models || []).length) {
    const wanted = new Set((k.allowed_models as string[]).map((m) => m.toLowerCase()))
    const hit = enabled.find((p) => (p.members || []).some((m: string) => wanted.has(String(m).toLowerCase())))
    return hit?.name || (names.includes('auto') ? 'auto' : names[0] || 'auto')
  }
  return names.includes('auto') ? 'auto' : (names[0] || 'auto')
}
function refusalsFor(k: any) {
  return refusals.value.filter((r) => r.key_id === k.id || r.key_label === k.label)
}
function lastHost(k: any) {
  const row = refusalsFor(k).find((r) => r.host_name)
  return row?.host_name || '—'
}
function lastIp(k: any) {
  const row = refusalsFor(k).find((r) => r.kind === 'ip_forbidden')
  return row ? (row.reason || row.host_name || 'hors CIDR') : ''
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

async function loadScopeCatalog() {
  try {
    const modelsRes = await api<{ models?: Array<{ public_name?: string; id?: string; name?: string }> }>('/api/admin/models')
    const names = (modelsRes.models || [])
      .map((m) => m.public_name || m.id || m.name || '')
      .filter(Boolean)
    scopeCatalog.models = [...new Set(names)].sort()
  } catch {
    try {
      const chat = await api<{ models?: Array<{ id: string }> }>('/api/admin/chat/models')
      scopeCatalog.models = [...new Set((chat.models || []).map((m) => m.id).filter(Boolean))].sort()
    } catch {
      /* optional */
    }
  }
  try {
    const mcp = await api<{ services?: Array<{ name: string; tools?: Array<{ name: string }> }> }>('/api/admin/mcp?refresh=1')
    const tools: string[] = []
    for (const s of mcp.services || []) {
      for (const t of s.tools || []) {
        if (t.name) tools.push(t.name.includes('.') ? t.name : `${s.name}.${t.name}`)
      }
    }
    scopeCatalog.tools = [...new Set(tools)].sort()
  } catch {
    /* optional */
  }
  // Merge values already on keys so existing scopes remain checkable.
  for (const k of keys.value) {
    for (const m of k.allowed_models || []) {
      if (m && !scopeCatalog.models.includes(m)) scopeCatalog.models.push(m)
    }
    for (const t of k.allowed_tools || []) {
      if (t && !scopeCatalog.tools.includes(t)) scopeCatalog.tools.push(t)
    }
    for (const ip of k.allowed_cidrs || []) {
      if (ip && !scopeCatalog.ips.includes(ip)) scopeCatalog.ips.push(ip)
    }
  }
  scopeCatalog.models.sort()
  scopeCatalog.tools.sort()
}

async function refresh() {
  try {
    const path = role.value === 'administrateur' ? '/api/admin/keys' : '/api/admin/keys-readonly'
    const res = await api<{ keys: any[] }>(path)
    keys.value = res.keys || []
    const [profileRes, refusalRes] = await Promise.all([
      api<any>('/api/admin/profiles').catch(() => ({ profiles: [] })),
      api<any>('/api/admin/refusals?limit=100').catch(() => ({ events: [] })),
    ])
    profiles.value = profileRes.profiles || []
    refusals.value = refusalRes.events || []
    if (isAdmin.value) {
      const mappingRes = await api<{ mappings: any[] }>('/api/admin/oidc/mappings')
      mappings.value = mappingRes.mappings || []
    }
    error.value = ''
    await loadScopeCatalog()
  } catch (e: any) {
    // Fallback if role not yet hydrated as admin.
    try {
      const res = await api<{ keys: any[] }>('/api/admin/keys-readonly')
      keys.value = res.keys || []
      const [profileRes, refusalRes] = await Promise.all([
        api<any>('/api/admin/profiles').catch(() => ({ profiles: [] })),
        api<any>('/api/admin/refusals?limit=100').catch(() => ({ events: [] })),
      ])
      profiles.value = profileRes.profiles || []
      refusals.value = refusalRes.events || []
      error.value = ''
      await loadScopeCatalog()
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

/* #19 scopes matrix */
.scopes-matrix {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--space-3);
  margin: 0 0 var(--space-4);
  padding: var(--space-3);
  border: 1px solid var(--border);
  background:
    repeating-linear-gradient(
      0deg,
      transparent,
      transparent 23px,
      color-mix(in srgb, var(--accent-cyan) 10%, transparent) 23px,
      color-mix(in srgb, var(--accent-cyan) 10%, transparent) 24px
    ),
    color-mix(in srgb, var(--accent-cyan) 4%, var(--surface));
}
.scope-col h3 {
  margin: 0 0 8px;
  font-size: 0.85rem;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--muted);
}
.scope-grid {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 220px;
  overflow: auto;
  margin-bottom: 8px;
  padding: 4px;
  background: var(--surface-raised);
  border: 1px solid var(--border);
}
.scope-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 8px;
  margin: 0;
  cursor: pointer;
  border-left: 2px solid transparent;
}
.scope-cell:hover {
  background: color-mix(in srgb, var(--accent-cyan) 8%, var(--surface-raised));
}
.scope-cell:has(input:checked) {
  border-left-color: var(--accent);
  background: color-mix(in srgb, var(--accent) 8%, var(--surface-raised));
}
.scope-add {
  display: flex;
  gap: 6px;
}
.scope-add input {
  flex: 1;
  min-width: 0;
  padding: 8px 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface-raised);
  font-family: var(--mono);
  font-size: 0.9em;
}
.tiny { font-size: 0.82rem; margin: 6px; }
.linkish { background: none; border: 0; padding: 0; color: var(--accent-cyan); cursor: pointer; font: inherit; }
@media (max-width: 900px) {
  .scopes-matrix { grid-template-columns: 1fr; }
}
</style>
