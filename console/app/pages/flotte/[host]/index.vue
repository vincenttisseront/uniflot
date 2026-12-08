<template>
  <div class="host-page">
    <UfBreadcrumb :crumbs="[{ label: 'Flotte', to: '/flotte' }, { label: hostName }]" />
    <UfLinkPath :segments="[{ label: 'Carte', to: `/dependances?q=${encodeURIComponent(hostName)}` }, { label: hostName }]" />
    <header class="page-head">
      <h1 class="display">{{ hostName }}</h1>
      <p class="meta">
        <UfHealthBadge :score="detail?.health_score" :quarantined="detail?.quarantined" />
        <span v-if="detail?.quarantined" class="q-badge">Quarantaine</span>
        <span v-if="detail?.gpu_vendor"> · {{ detail.gpu_vendor }}</span>
        <span v-if="detail?.management_mode || detail?.ssh?.configured"> · {{ (detail?.management_mode || 'ssh') }}</span>
        <button class="btn btn-ghost" type="button" @click="togglePin(hostName)"><UfIcon name="pin" /> Favori</button>
      </p>
    </header>

    <nav class="host-tabs" aria-label="Sections hôte">
      <button
        v-for="t in tabs"
        :key="t.id"
        type="button"
        class="host-tab"
        :class="{ active: tab === t.id }"
        @click="tab = t.id"
      >
        {{ t.label }}
      </button>
    </nav>

    <p v-if="error" class="error-box">{{ error }}</p>
    <p v-if="okMsg" class="ok">{{ okMsg }}</p>

    <!-- Vue d'ensemble -->
    <template v-if="tab === 'overview'">
      <section class="panel" aria-label="Inventaire">
        <h2>Inventaire</h2>
        <div class="inv-grid">
          <div class="inv-cell">
            <span class="inv-label">Fingerprint</span>
            <span class="mono inv-value">{{ detail?.fingerprint || '—' }}</span>
          </div>
          <div class="inv-cell">
            <span class="inv-label">CPU</span>
            <span class="inv-value">{{ detail?.hardware?.cpu_model || '—' }}
              <span v-if="detail?.hardware?.cpu_cores" class="muted">({{ detail.hardware.cpu_cores }} cœurs)</span>
            </span>
          </div>
          <div class="inv-cell">
            <span class="inv-label">GPU</span>
            <span class="inv-value">{{ detail?.hardware?.gpu_summary || '—' }}</span>
          </div>
          <div class="inv-cell">
            <span class="inv-label">Driver GPU</span>
            <span class="inv-value mono">{{ detail?.hardware?.gpu_driver || '—' }}</span>
          </div>
          <div class="inv-cell">
            <span class="inv-label">VRAM</span>
            <span class="inv-value tabular">{{ detail?.hardware?.gpu_vram_mb || 0 }} Mo
              <span class="muted">· suggéré {{ detail?.suggested_capacity ?? '—' }} places</span>
            </span>
          </div>
          <div class="inv-cell">
            <span class="inv-label">TLS</span>
            <span class="mono inv-value">{{ detail?.tls_fingerprint || '—' }}</span>
          </div>
        </div>
      </section>

      <section class="panel" aria-label="Actions">
        <h2>Pilotage</h2>
        <div class="actions">
          <button class="btn btn-primary" type="button" :disabled="busy" @click="discoverServices">Relancer découverte</button>
          <button class="btn" type="button" :disabled="busy" @click="loadModels">Catalogue modèles</button>
          <button class="btn" type="button" :disabled="busy" @click="loadTelemetry">Télémétrie GPU</button>
          <button class="btn" type="button" :disabled="busy" @click="refreshHealth">Rafraîchir santé</button>
          <button class="btn" type="button" :disabled="busy" @click="execSSH('ollama-status')">Ollama status</button>
          <button class="btn" type="button" :disabled="busy" @click="execSSH('ollama-restart')">Restart Ollama</button>
          <button class="btn" type="button" :disabled="busy" @click="toggleQuarantine">
            {{ detail?.quarantined ? 'Lever quarantaine' : 'Mettre en quarantaine' }}
          </button>
        </div>
        <UfDiscoveryProgress
          :steps="discProgress.steps"
          :percent="discProgress.percent"
          :running="discProgress.running"
          :current-label="discProgress.currentLabel"
          :failed="discFailed"
          :show-when-idle="discProgress.steps.some((s) => s.status !== 'pending')"
          title="Progression de la découverte"
        />
        <pre v-if="sshOut" class="code mono ops-out">{{ sshOut }}</pre>
      </section>

      <section v-if="discovered?.length" class="panel">
        <h2>Services détectés</h2>
        <ul class="list">
          <li v-for="s in discovered" :key="s.name + s.port">{{ s.name }} · {{ s.kind }} · {{ s.state }} · {{ s.base_url || (':' + s.port) }}</li>
        </ul>
      </section>

      <section v-if="models" class="panel">
        <h2>Modèles locaux</h2>
        <ul class="list">
          <li v-for="m in models.models || []" :key="m.name">
            {{ m.name }}
            <button class="btn" type="button" @click="pullModel(m.name)">Pull / refresh</button>
            <button class="btn" type="button" @click="deleteModel(m.name)">Delete</button>
          </li>
        </ul>
        <div class="pull-row">
          <input v-model="pullName" placeholder="llama3.2:latest" />
          <button class="btn btn-primary" type="button" :disabled="busy || !pullName" @click="pullModel(pullName)">Pull</button>
        </div>
      </section>

      <section v-if="telemetry" class="panel">
        <h2>Télémétrie GPU</h2>
        <div class="gauge-row">
          <template v-for="(g, i) in (telemetry.gpus || [])" :key="i">
            <UfGauge :label="`${g.name || 'GPU'} util`" :value="g.util_percent || 0" unit="%" />
            <UfGauge :label="`Temp`" :value="g.temp_c || 0" :max="100" unit="°C" :warn-at="75" />
            <UfGauge :label="`Power`" :value="g.power_w || 0" :max="Math.max(g.power_w || 1, 400)" unit="W" />
            <UfGauge
              :label="`VRAM`"
              :value="g.mem_used_mb || 0"
              :max="g.mem_total_mb || 1"
              unit=" Mo"
              :warn-at="85"
            />
          </template>
        </div>
        <details>
          <summary>JSON brut</summary>
          <pre class="code mono">{{ JSON.stringify(telemetry, null, 2) }}</pre>
        </details>
      </section>
    </template>

    <!-- Configuration -->
    <template v-else-if="tab === 'config'">
      <section class="panel" aria-label="Labels">
        <h2>Labels</h2>
        <textarea v-model="labelsEdit" class="code" rows="4" placeholder='{"dc":"paris"}' />
        <div class="actions">
          <button class="btn btn-primary" type="button" :disabled="busy" @click="saveLabels">Enregistrer labels</button>
        </div>
      </section>

      <section class="panel" aria-label="SSH">
        <h2>Paramètres SSH</h2>
        <p class="meta">Identifiants utilisés par la passerelle pour inventaire, ops et terminal.</p>
        <div class="detect-primary">
          <label class="grow">
            Hôte SSH
            <input v-model="sshForm.ssh_host" placeholder="192.168.1.241" />
          </label>
          <label>
            Port
            <input v-model.number="sshForm.ssh_port" type="number" />
          </label>
          <label>
            User
            <input v-model="sshForm.ssh_user" />
          </label>
          <label>
            Auth
            <select v-model="sshForm.ssh_auth_mode">
              <option value="password">Mot de passe</option>
              <option value="key">Clé</option>
            </select>
          </label>
        </div>
        <label v-if="sshForm.ssh_auth_mode === 'password'" class="field">
          <span>Mot de passe (laisser vide pour conserver)</span>
          <input v-model="sshForm.ssh_password" type="password" autocomplete="new-password" />
        </label>
        <label v-else class="field">
          <span>Clé privée PEM (laisser vide pour conserver)</span>
          <textarea v-model="sshForm.ssh_private_key" rows="3" class="code" />
        </label>
        <div class="actions">
          <button class="btn btn-primary" type="button" :disabled="busy" @click="saveSSH">Enregistrer SSH</button>
          <button class="btn" type="button" :disabled="busy" @click="testSSH">Tester</button>
          <button class="btn" type="button" :disabled="busy" @click="execSSH('inventory')">Inventaire SSH</button>
        </div>
        <pre v-if="sshOut" class="code mono ops-out">{{ sshOut }}</pre>
      </section>

      <section class="panel" aria-label="Avancé">
        <h2>Avancé (agent legacy)</h2>
        <div class="actions">
          <button class="btn" type="button" :disabled="busy" @click="loadUpdate">Update status</button>
          <button class="btn" type="button" :disabled="busy" @click="refreshDrift">Drift</button>
          <button class="btn" type="button" :disabled="busy" @click="remediateDrift">Accepter observed (drift)</button>
          <button class="btn" type="button" :disabled="busy" @click="loadWarmPins">Warm/pin suggestions</button>
          <button class="btn" type="button" :disabled="busy" @click="tlsEnroll">TLS enroll</button>
          <button class="btn" type="button" :disabled="busy" @click="sshBootstrap">SSH bootstrap agent</button>
        </div>
        <section v-if="updateStatus" class="subpanel">
          <h3>Update</h3>
          <pre class="code mono">{{ JSON.stringify(updateStatus, null, 2) }}</pre>
        </section>
        <section v-if="drift" class="subpanel">
          <h3>Drift</h3>
          <pre class="code mono">{{ JSON.stringify(drift, null, 2) }}</pre>
        </section>
        <section v-if="warmPins" class="subpanel">
          <h3>Warm / pin</h3>
          <pre class="code mono">{{ JSON.stringify(warmPins, null, 2) }}</pre>
        </section>
        <section v-if="sshCmd" class="subpanel">
          <h3>SSH bootstrap</h3>
          <textarea class="code" readonly :value="sshCmd" rows="8" />
        </section>
      </section>
    </template>

    <!-- Terminal -->
    <template v-else-if="tab === 'terminal'">
      <section class="panel terminal-panel" aria-label="Terminal SSH">
        <h2>Terminal SSH</h2>
        <p class="meta">Session interactive persistante tant que l’onglet reste connecté.</p>
        <ClientOnly>
          <UfSSHTerminal :host="hostName" />
        </ClientOnly>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
const route = useRoute()
const { api } = useApi()
const toast = useToast()
const { togglePin } = useWorkspace()

type HostTab = 'overview' | 'config' | 'terminal'
const tabs = [
  { id: 'overview' as const, label: 'Vue d’ensemble' },
  { id: 'config' as const, label: 'Configuration' },
  { id: 'terminal' as const, label: 'Terminal' },
]
const tab = ref<HostTab>('overview')

const hostName = computed(() => String(route.params.host || ''))
const detail = ref<any>(null)
const labelsEdit = ref('{}')
const discovered = ref<any[] | null>(null)
const models = ref<any>(null)
const telemetry = ref<any>(null)
const updateStatus = ref<any>(null)
const drift = ref<any>(null)
const warmPins = ref<any>(null)
const sshCmd = ref('')
const sshOut = ref('')
const pullName = ref('')
const busy = ref(false)
const error = ref('')
const okMsg = ref('')
const discProgress = reactive(useDiscoveryProgress())
const discFailed = ref(false)
const sshForm = reactive({
  ssh_host: '',
  ssh_port: 22,
  ssh_user: 'admin',
  ssh_auth_mode: 'password',
  ssh_password: '',
  ssh_private_key: '',
})

async function load() {
  error.value = ''
  try {
    detail.value = await api(`/api/admin/hosts/${hostName.value}`)
    labelsEdit.value = JSON.stringify(detail.value?.labels || {}, null, 2)
    try {
      const ssh = await api<any>(`/api/admin/hosts/${hostName.value}/ssh`)
      sshForm.ssh_host = ssh.ssh_host || ''
      sshForm.ssh_port = ssh.ssh_port || 22
      sshForm.ssh_user = ssh.ssh_user || 'admin'
      sshForm.ssh_auth_mode = ssh.ssh_auth_mode || 'password'
    } catch { /* ignore if migration pending */ }
  } catch (e: any) {
    error.value = e.message
  }
}

async function saveSSH() {
  busy.value = true
  error.value = ''
  try {
    await api(`/api/admin/hosts/${hostName.value}/ssh`, {
      method: 'PUT',
      body: JSON.stringify({ management_mode: 'ssh', ...sshForm }),
    })
    toast.success('SSH enregistré')
    await load()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function testSSH() {
  busy.value = true
  try {
    const res = await api<any>(`/api/admin/hosts/${hostName.value}/ssh/test`, { method: 'POST', body: '{}' })
    sshOut.value = res.output || JSON.stringify(res, null, 2)
    if (!res.ok) error.value = res.error || 'SSH KO'
    else toast.success('SSH OK')
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function execSSH(command: string) {
  busy.value = true
  try {
    const res = await api<any>(`/api/admin/hosts/${hostName.value}/ssh/exec`, {
      method: 'POST',
      body: JSON.stringify({ command }),
    })
    sshOut.value = res.output || JSON.stringify(res, null, 2)
    if (!res.ok) error.value = res.error || 'exec KO'
    else toast.success(command)
    if (command === 'inventory' || command === 'discover') await load()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function saveLabels() {
  busy.value = true
  try {
    const labels = JSON.parse(labelsEdit.value || '{}')
    detail.value = await api(`/api/admin/hosts/${hostName.value}`, {
      method: 'PATCH',
      body: JSON.stringify({ labels }),
    })
    toast.success('Labels enregistrés')
  } catch (e: any) {
    error.value = e.message
    toast.error('Labels', e.message)
  } finally {
    busy.value = false
  }
}

async function refreshHealth() {
  busy.value = true
  try {
    const h = await api(`/api/admin/hosts/${hostName.value}/health`)
    okMsg.value = `Score santé ${h.health_score}`
    await load()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function discoverServices() {
  busy.value = true
  error.value = ''
  discFailed.value = false
  discProgress.start()
  try {
    const res = await api(`/api/admin/hosts/${hostName.value}/discover-services`, { method: 'POST' })
    discovered.value = res.services || []
    if (res.models?.length) {
      models.value = { models: res.models, engine: 'ollama', mode: res.mode }
    }
    const nOk = (res.enrolled_services || []).filter((x: any) => x.ok).length
    okMsg.value = res.mode === 'ssh'
      ? `Découverte SSH : ${(res.services || []).length} service(s), ${nOk} enrollé(s)`
      : `Découverte agent : ${(res.services || []).length} service(s)`
    discProgress.finishFromResult({
      ...res,
      discovered_services: res.services || res.discovered_services,
      hardware: res.hardware || detail.value?.hardware,
      hardware_profile: res.hardware_profile,
      test: { ok: true },
    }, false)
    await load()
  } catch (e: any) {
    error.value = e.message
    discFailed.value = true
    discProgress.fail(e.message)
  } finally {
    busy.value = false
  }
}

async function loadModels() {
  busy.value = true
  try {
    models.value = await api(`/api/admin/hosts/${hostName.value}/models`)
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function pullModel(name: string) {
  busy.value = true
  try {
    await api(`/api/admin/hosts/${hostName.value}/models/pull`, {
      method: 'POST',
      body: JSON.stringify({ name }),
    })
    toast.success('Pull accepté', name)
    await loadModels()
  } catch (e: any) {
    toast.error('Pull', e.message)
  } finally {
    busy.value = false
  }
}

async function deleteModel(name: string) {
  busy.value = true
  try {
    await api(`/api/admin/hosts/${hostName.value}/models/delete`, {
      method: 'POST',
      body: JSON.stringify({ name }),
    })
    toast.success('Delete accepté', name)
    await loadModels()
  } catch (e: any) {
    toast.error('Delete', e.message)
  } finally {
    busy.value = false
  }
}

async function remediateDrift() {
  busy.value = true
  try {
    drift.value = await api(`/api/admin/hosts/${hostName.value}/drift-remediate`, {
      method: 'POST',
      body: JSON.stringify({ mode: 'accept_observed' }),
    })
    toast.success('Drift accepté')
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function loadTelemetry() {
  busy.value = true
  try {
    telemetry.value = await api(`/api/admin/hosts/${hostName.value}/gpu-telemetry`)
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function loadUpdate() {
  busy.value = true
  try {
    updateStatus.value = await api(`/api/admin/hosts/${hostName.value}/update-status`)
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function refreshDrift() {
  busy.value = true
  try {
    drift.value = await api(`/api/admin/hosts/${hostName.value}/drift`, { method: 'POST' })
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function loadWarmPins() {
  busy.value = true
  try {
    warmPins.value = await api(`/api/admin/hosts/${hostName.value}/warm-pins`)
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function tlsEnroll() {
  busy.value = true
  try {
    const res = await api(`/api/admin/hosts/${hostName.value}/tls-enroll`, { method: 'POST' })
    okMsg.value = `TLS fingerprint ${res.tls_fingerprint}`
    await load()
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function sshBootstrap() {
  busy.value = true
  try {
    const res = await api(`/api/admin/hosts/${hostName.value}/ssh-bootstrap`, { method: 'POST', body: '{}' })
    sshCmd.value = res.ssh_command || ''
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function toggleQuarantine() {
  busy.value = true
  try {
    detail.value = await api(`/api/admin/hosts/${hostName.value}/quarantine`, {
      method: 'POST',
      body: JSON.stringify({
        quarantined: !detail.value?.quarantined,
        reason: detail.value?.quarantined ? '' : 'cordon opérateur',
      }),
    })
    toast.success(detail.value.quarantined ? 'Quarantaine active' : 'Quarantaine levée')
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.display { font-family: var(--font-display); font-size: 1.6rem; margin: 0; }
.meta { color: var(--muted); }
.muted { color: var(--muted); font-weight: 400; }
.panel { margin-bottom: var(--space-4); }
.actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
.code { width: 100%; font-family: var(--mono); box-sizing: border-box; }
.list { padding-left: 1.1rem; }
.q-badge { margin-left: 8px; color: var(--warn); font-weight: 600; }
.ok { color: var(--ok); }
.pull-row { display: flex; gap: 8px; margin-top: 8px; }
.pull-row input { flex: 1; padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius); }
.gauge-row { display: grid; gap: 12px; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); margin-bottom: 12px; }
.detect-primary { display: grid; gap: 12px; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); margin-bottom: 12px; }
.field { display: flex; flex-direction: column; gap: 4px; margin-bottom: 10px; }
.field input, .field textarea, .detect-primary input, .detect-primary select {
  padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius);
  font: inherit; background: var(--surface); color: var(--text);
}
.host-tabs {
  display: flex; gap: 4px; margin: 0 0 var(--space-4);
  border-bottom: 1px solid var(--border);
}
.host-tab {
  appearance: none; background: transparent; border: 0;
  padding: 10px 14px; cursor: pointer; color: var(--muted);
  font: inherit; border-bottom: 2px solid transparent; margin-bottom: -1px;
}
.host-tab.active {
  color: var(--text); font-weight: 600;
  border-bottom-color: var(--accent, #0d9488);
}
.inv-grid {
  display: grid; gap: 12px;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
}
.inv-cell {
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  display: flex; flex-direction: column; gap: 4px;
}
.inv-label {
  font-size: 0.75rem; color: var(--muted);
  text-transform: uppercase; letter-spacing: 0.04em;
}
.inv-value { word-break: break-word; }
.ops-out { margin-top: 12px; max-height: 240px; overflow: auto; }
.subpanel { margin-top: var(--space-3); }
.terminal-panel :deep(.uf-ssh-term),
.terminal-panel :deep(.xterm) {
  min-height: 320px;
}
</style>
