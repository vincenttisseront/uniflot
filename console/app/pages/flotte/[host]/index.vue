<template>
  <div class="host-page">
    <UfBreadcrumb :crumbs="[{ label: 'Flotte', to: '/flotte' }, { label: hostName }]" />
    <header class="page-head">
      <h1 class="display">{{ hostName }}</h1>
      <p class="meta">
        <UfHealthBadge :score="detail?.health_score" :quarantined="detail?.quarantined" />
        <span v-if="detail?.quarantined" class="q-badge">Quarantaine</span>
        <span v-if="detail?.gpu_vendor"> · {{ detail.gpu_vendor }}</span>
        <button class="btn btn-ghost" type="button" @click="togglePin(hostName)"><UfIcon name="pin" /> Favori</button>
      </p>
    </header>

    <p v-if="error" class="error-box">{{ error }}</p>

    <section class="panel grid-2" aria-label="Identité">
      <div>
        <h2>Inventaire</h2>
        <p>Fingerprint : <span class="mono">{{ detail?.fingerprint || '—' }}</span></p>
        <p>CPU : {{ detail?.hardware?.cpu_model || '—' }} ({{ detail?.hardware?.cpu_cores || '—' }} cœurs)</p>
        <p>GPU : {{ detail?.hardware?.gpu_summary || '—' }}</p>
        <p>VRAM : <span class="tabular">{{ detail?.hardware?.gpu_vram_mb || 0 }}</span> Mo · suggéré {{ detail?.suggested_capacity ?? '—' }} places</p>
        <p>TLS : <span class="mono">{{ detail?.tls_fingerprint || '—' }}</span></p>
      </div>
      <div>
        <h2>Labels</h2>
        <textarea v-model="labelsEdit" class="code" rows="4" placeholder='{"dc":"paris"}' />
        <div class="actions">
          <button class="btn btn-primary" type="button" :disabled="busy" @click="saveLabels">Enregistrer labels</button>
          <button class="btn" type="button" :disabled="busy" @click="refreshHealth">Rafraîchir santé</button>
        </div>
      </div>
    </section>

    <section class="panel" aria-label="Pilotage SSH">
      <h2>SSH (mode management)</h2>
      <p class="meta">Connexion directe depuis la passerelle — terminal live + commandes allow-list.</p>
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
        <button class="btn btn-primary" type="button" :disabled="busy" @click="discoverServices">Relancer découverte</button>
        <button class="btn" type="button" :disabled="busy" @click="execSSH('inventory')">Inventaire SSH</button>
        <button class="btn" type="button" :disabled="busy" @click="execSSH('ollama-status')">Ollama status</button>
        <button class="btn" type="button" :disabled="busy" @click="execSSH('ollama-restart')">Restart Ollama</button>
      </div>
      <pre v-if="sshOut" class="code mono">{{ sshOut }}</pre>
      <ClientOnly>
        <UfSSHTerminal :host="hostName" />
      </ClientOnly>
    </section>

    <section class="panel" aria-label="Actions ops">
      <h2>Pilotage (agent legacy)</h2>
      <div class="actions">
        <button class="btn" type="button" :disabled="busy" @click="discoverServices">Scanner services</button>
        <button class="btn" type="button" :disabled="busy" @click="loadModels">Catalogue modèles</button>
        <button class="btn" type="button" :disabled="busy" @click="loadTelemetry">Télémétrie GPU</button>
        <button class="btn" type="button" :disabled="busy" @click="loadUpdate">Update status</button>
        <button class="btn" type="button" :disabled="busy" @click="refreshDrift">Drift</button>
        <button class="btn" type="button" :disabled="busy" @click="remediateDrift">Accepter observed (drift)</button>
        <button class="btn" type="button" :disabled="busy" @click="loadWarmPins">Warm/pin suggestions</button>
        <button class="btn" type="button" :disabled="busy" @click="tlsEnroll">TLS enroll</button>
        <button class="btn" type="button" :disabled="busy" @click="sshBootstrap">SSH bootstrap</button>
        <button
          class="btn"
          type="button"
          :disabled="busy"
          @click="toggleQuarantine"
        >
          {{ detail?.quarantined ? 'Lever quarantaine' : 'Mettre en quarantaine' }}
        </button>
      </div>
    </section>

    <section v-if="discovered?.length" class="panel">
      <h2>Services détectés</h2>
      <ul class="list">
        <li v-for="s in discovered" :key="s.name + s.port">{{ s.name }} · {{ s.kind }} · {{ s.state }} · :{{ s.port }}</li>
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

    <section v-if="updateStatus" class="panel">
      <h2>Update</h2>
      <pre class="code mono">{{ JSON.stringify(updateStatus, null, 2) }}</pre>
    </section>

    <section v-if="drift" class="panel">
      <h2>Drift config</h2>
      <pre class="code mono">{{ JSON.stringify(drift, null, 2) }}</pre>
    </section>

    <section v-if="warmPins" class="panel">
      <h2>Warm / pin (VRAM)</h2>
      <pre class="code mono">{{ JSON.stringify(warmPins, null, 2) }}</pre>
    </section>

    <section v-if="sshCmd" class="panel">
      <h2>SSH bootstrap</h2>
      <textarea class="code" readonly :value="sshCmd" rows="8" />
    </section>

    <p v-if="okMsg" class="ok">{{ okMsg }}</p>
  </div>
</template>

<script setup lang="ts">
const route = useRoute()
const { api } = useApi()
const toast = useToast()
const { togglePin } = useWorkspace()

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
    if (command === 'inventory') await load()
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
    await load()
  } catch (e: any) {
    error.value = e.message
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
.back { margin: 0 0 8px; }
.display { font-family: var(--font-display); font-size: 1.6rem; margin: 0; }
.meta { color: var(--muted); }
.panel { margin-bottom: var(--space-4); }
.grid-2 { display: grid; gap: var(--space-4); grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); }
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
</style>
