<template>
  <div class="onboard-page">
    <p class="back"><NuxtLink to="/flotte">← Flotte</NuxtLink></p>
    <h1 class="display">Wizard onboarding hôte</h1>
    <p class="meta">
      Mode recommandé : <strong>SSH</strong> (mot de passe ou clé) — inventaire et terminal live sans agent :9100.
      L’ancien flux agent reste disponible ci-dessous.
    </p>

    <section class="panel ssh-onboard" aria-labelledby="ssh-onboard-title">
      <h2 id="ssh-onboard-title">Onboarding SSH</h2>
      <p class="hint">
        Un clic : connexion SSH, inventaire matériel, fingerprint, scan services LLM (Ollama/vLLM/…),
        catalogue modèles, et enregistrement automatique des services dans la flotte.
      </p>
      <div class="detect-primary">
        <label>
          Nom hôte
          <input v-model="sshForm.host_name" placeholder="ollamabuntupc" />
        </label>
        <label class="grow">
          IP / hostname SSH
          <input v-model="sshForm.ssh_host" placeholder="192.168.1.241" />
        </label>
        <label>
          Port
          <input v-model.number="sshForm.ssh_port" type="number" min="1" max="65535" />
        </label>
        <label>
          Utilisateur
          <input v-model="sshForm.ssh_user" placeholder="admin" />
        </label>
      </div>
      <div class="detect-primary">
        <label>
          Auth
          <select v-model="sshForm.ssh_auth_mode">
            <option value="password">Mot de passe</option>
            <option value="key">Clé privée</option>
          </select>
        </label>
        <label v-if="sshForm.ssh_auth_mode === 'password'" class="grow">
          Mot de passe
          <input v-model="sshForm.ssh_password" type="password" autocomplete="new-password" />
        </label>
        <label v-else class="grow">
          Clé privée PEM
          <textarea v-model="sshForm.ssh_private_key" rows="4" class="code" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" />
        </label>
      </div>
      <div class="actions">
        <button class="btn btn-primary" type="button" :disabled="sshBusy" @click="runSSHOnboard">
          {{ sshBusy ? 'Découverte…' : 'Ajouter + découverte auto' }}
        </button>
        <NuxtLink
          v-if="sshResult?.host"
          class="btn"
          :to="`/flotte/${sshResult.host}`"
        >
          Ouvrir la fiche (terminal)
        </NuxtLink>
      </div>
      <UfDiscoveryProgress
        :steps="sshProgress.steps"
        :percent="sshProgress.percent"
        :running="sshProgress.running"
        :current-label="sshProgress.currentLabel"
        :failed="!!sshError"
        :show-when-idle="!!sshResult"
        title="Découverte SSH"
      />
      <p v-if="sshError" class="error-box">{{ sshError }}</p>
      <ul v-if="sshResult?.detections?.length" class="detect-chips">
        <li v-for="d in sshResult.detections" :key="d">{{ d }}</li>
      </ul>
      <div v-if="sshResult?.discovered_services?.length" class="discovered">
        <h3>Services détectés &amp; enrollés</h3>
        <ul>
          <li v-for="s in sshResult.discovered_services" :key="s.name + s.port">
            {{ s.name }} · {{ s.kind }} · {{ s.state }} · {{ s.base_url }}
          </li>
        </ul>
        <p v-if="sshResult.enrolled_services?.length" class="note">
          {{ sshResult.enrolled_services.filter((x: any) => x.ok).length }} service(s) enregistré(s) dans la flotte
        </p>
      </div>
      <div v-if="sshResult?.models?.length" class="discovered">
        <h3>Modèles Ollama</h3>
        <ul>
          <li v-for="m in sshResult.models" :key="m.name">{{ m.name }}</li>
        </ul>
      </div>
      <pre v-if="sshResult?.test" class="code mono">{{ sshResult.test.output || JSON.stringify(sshResult.test, null, 2) }}</pre>
      <details v-if="sshResult?.hardware">
        <summary>Matériel / fingerprint</summary>
        <pre class="code mono">{{ JSON.stringify({
          hardware: sshResult.hardware,
          hardware_profile: sshResult.hardware_profile,
          suggested_capacity: sshResult.suggested_capacity,
          fingerprint: sshResult.fingerprint,
        }, null, 2) }}</pre>
      </details>
    </section>

    <nav class="wizard-progress" aria-label="Progression onboarding">
      <div
        v-for="s in steps"
        :key="s.id"
        class="wizard-step-tab"
        :class="{ active: step === s.id, done: stepIndex(s.id) < stepIndex(step) }"
      >
        {{ s.label }}
      </div>
    </nav>

    <!-- Step 1: Detect + Install -->
    <section v-if="step === 'install'" class="panel wizard-pane" aria-labelledby="wiz-install">
      <h2 id="wiz-install">1 · Détecter &amp; installer</h2>
      <p class="hint">
        Collez l’URL de l’agent (ou un CIDR). Un clic lance identité, healthz, inventaire GPU, fingerprint et scan services.
      </p>

      <div class="detect-primary">
        <label class="grow">
          URL agent
          <input
            v-model="form.agent_base_url"
            placeholder="http://10.0.1.12:9100"
            @keydown.enter.prevent="runDetect"
          />
        </label>
        <label>
          Jeton agent (si déjà installé)
          <input v-model="form.agent_token" type="password" autocomplete="off" placeholder="optionnel pour inventaire complet" />
        </label>
        <label>
          CIDR (scan réseau)
          <input v-model="cidr" placeholder="10.0.1.0/24" />
        </label>
      </div>
      <div class="actions">
        <button class="btn btn-primary" type="button" :disabled="busy" @click="runDetect">
          {{ busy && detecting ? 'Détection…' : 'Lancer la détection auto' }}
        </button>
        <NuxtLink class="btn" to="/flotte/discover">Discover réseau dédié</NuxtLink>
        <label class="checkbox inline">
          <input v-model="form.agent_tls_skip_verify" type="checkbox" />
          <span>TLS skip verify (lab)</span>
        </label>
      </div>

      <p v-if="error" class="error-box">{{ error }}</p>
      <p v-if="probe?.note" class="note">{{ probe.note }}</p>

      <!-- Network hits from CIDR -->
      <div v-if="probe?.network?.length" class="detect-block">
        <h3>Agents trouvés sur le CIDR</h3>
        <ul class="hit-list">
          <li v-for="h in probe.network.filter((x: any) => x.ok)" :key="h.url">
            <button class="btn" type="button" :disabled="h.enrolled" @click="pickNetworkHit(h)">
              {{ h.url }} {{ h.enrolled ? '(déjà enrôlé)' : '→ utiliser' }}
            </button>
          </li>
        </ul>
      </div>

      <!-- Detection results -->
      <div v-if="probe" class="detect-block results" :class="{ ok: probe.ok || probe.healthz_ok }">
        <h3>Détections</h3>
        <ul class="check-grid" aria-label="Checklist détection">
          <li :class="{ on: !!form.host_name }">identité</li>
          <li :class="{ on: !!probe.healthz_ok }">healthz</li>
          <li :class="{ on: !!probe.fingerprint }">fingerprint</li>
          <li :class="{ on: !!(probe.hardware?.gpu_summary || probe.hardware_profile?.vendor) }">GPU</li>
          <li :class="{ on: !!(probe.discovered_services?.length) }">services</li>
          <li :class="{ on: !!(probe.suggested_capacity || form.declared_capacity) }">capacité</li>
        </ul>
        <ul class="chip-row" v-if="probe.detections?.length">
          <li v-for="d in probe.detections" :key="d" class="chip">{{ d }}</li>
        </ul>
        <div class="fiche-machine" aria-label="Inventaire détecté">
          <div class="fiche-cell">
            <span class="fiche-label">Identité</span>
            <div class="fiche-value">{{ form.host_name || '—' }}</div>
            <div class="fiche-sub">
              <span v-if="identity?.is_ip">IP → nom éditable</span>
              <span v-else>{{ identity?.hostname_hint || '—' }}</span>
            </div>
          </div>
          <div class="fiche-cell">
            <span class="fiche-label">Agent</span>
            <div class="fiche-value">{{ probe.healthz_ok ? (probe.agent_ok ? 'inventaire OK' : 'healthz OK') : 'injoignable' }}</div>
            <div class="fiche-sub">{{ probe.agent_version || 'install requise si KO' }}</div>
          </div>
          <div class="fiche-cell">
            <span class="fiche-label">GPU / CPU</span>
            <div class="fiche-value">{{ probe.hardware?.gpu_summary || probe.hardware_profile?.vendor || '—' }}</div>
            <div class="fiche-sub">
              suggéré {{ probe.suggested_capacity ?? form.declared_capacity }} places
              <span v-if="probe.hardware?.gpu_vram_mb_total"> · {{ Math.round(probe.hardware.gpu_vram_mb_total / 1024) }} Go</span>
            </div>
          </div>
          <div class="fiche-cell">
            <span class="fiche-label">Fingerprint</span>
            <div class="fiche-value mono">{{ probe.fingerprint || '—' }}</div>
            <div class="fiche-sub" v-if="probe.re_enroll_of">ré-enroll de {{ probe.re_enroll_of }}</div>
          </div>
        </div>

        <div v-if="probe.re_enroll_of" class="reenroll panel-inner" role="status">
          <strong>Même empreinte que {{ probe.re_enroll_of }}</strong>
          <p class="hint">Ré-enrôlement : conserver le nom existant, ou renommer avant bootstrap.</p>
          <div class="actions">
            <button class="btn btn-primary" type="button" @click="form.host_name = probe.re_enroll_of">
              Fusionner → {{ probe.re_enroll_of }}
            </button>
            <button class="btn" type="button" @click="showOverrides = true">Renommer</button>
          </div>
        </div>

        <div v-if="probe.discovered_services?.length" class="discovered">
          <h3>Services détectés — cliquer pour préremplir</h3>
          <ul>
            <li v-for="s in probe.discovered_services" :key="s.name + s.port">
              <button
                class="btn"
                type="button"
                :class="{ 'btn-primary': form.service_name === s.name }"
                @click="applyDiscovered(s)"
              >
                {{ s.name }} · {{ s.state }} · :{{ s.port }}
              </button>
            </li>
          </ul>
        </div>
      </div>

      <!-- Autofill summary + overrides -->
      <details class="overrides" :open="showOverrides">
        <summary>Valeurs préremplies (ajuster si besoin)</summary>
        <div class="grid">
          <label>
            Hôte
            <input v-model="form.host_name" placeholder="déduit automatiquement" />
          </label>
          <label>
            SSH bastion (optionnel)
            <input v-model="form.ssh_target" placeholder="ubuntu@10.0.1.12" />
          </label>
          <label>
            Service contrôlé
            <input v-model="form.service_name" placeholder="ollama" />
          </label>
          <label>
            Unit systemd
            <input v-model="form.systemd_unit" placeholder="ollama.service" />
          </label>
          <label>
            Capacité déclarée
            <input v-model.number="form.declared_capacity" type="number" min="1" />
            <span v-if="probe?.suggested_capacity" class="hint-inline">suggérée : {{ probe.suggested_capacity }}</span>
          </label>
          <label>
            Labels (k=v, …)
            <input v-model="labelsRaw" placeholder="dc=paris,tier=lab" />
          </label>
        </div>
      </details>

      <div class="actions">
        <button class="btn btn-primary" type="button" :disabled="busy || !canBootstrap" @click="generate">
          Générer le bootstrap
        </button>
      </div>
      <p v-if="success && step === 'install'" class="ok">{{ success }}</p>

      <div v-if="recipe" class="one-liner-block">
        <h3>Commande one-liner</h3>
        <textarea class="code" readonly :value="recipe.install_one_liner" rows="10" />
        <div class="copy-row">
          <span class="copy-wrap" @click="startHealthzPoll">
            <UfCopyButton
              v-if="recipe.install_one_liner"
              :text="recipe.install_one_liner"
              label="Copier le one-liner"
              primary
            />
          </span>
          <button class="btn" type="button" @click="startHealthzPoll" :disabled="!recipe">
            Surveiller healthz
          </button>
          <button class="btn" type="button" @click="goTest" :disabled="!recipe">
            Continuer → Test
          </button>
        </div>
        <p v-if="healthzPoll.active" class="note poll-note">
          Attente healthz… essai {{ healthzPoll.tries }}
          <span v-if="healthzPoll.ok" class="ok"> — agent joignable, passage au Test</span>
        </p>
        <p v-if="healthzPoll.active && healthzPoll.lastError" class="error-box" role="status">
          Dernier échec (depuis la passerelle) : {{ healthzPoll.lastError }}
          <span class="hint"> — URL attendue <code class="mono">http://&lt;ip-hôte&gt;:9100</code> (pas Ollama :11434/:11443). Firewall : Uniflot → hôte:9100.</span>
        </p>
        <details class="drawer">
          <summary>SSH bootstrap (bastion)</summary>
          <textarea v-if="recipe.ssh_bootstrap" class="code" readonly :value="recipe.ssh_bootstrap" rows="6" />
          <p v-else class="hint">Renseignez un SSH bastion dans les overrides pour générer le one-shot.</p>
          <UfCopyButton v-if="recipe.ssh_bootstrap" :text="recipe.ssh_bootstrap" label="Copier SSH" />
        </details>
        <details class="drawer">
          <summary>TLS enroll / skip-verify</summary>
          <p class="hint">
            Lab : cochez « TLS skip verify ». Prod : fournissez un certificat agent valide ; le probe refuse les chaînes invalides sans skip.
          </p>
          <label class="checkbox inline">
            <input v-model="form.agent_tls_skip_verify" type="checkbox" />
            <span>TLS skip verify (lab)</span>
          </label>
        </details>
        <p class="note">{{ recipe.save_note }}</p>
      </div>
    </section>

    <!-- Step 2: Test -->
    <section v-else-if="step === 'test'" class="panel wizard-pane" aria-labelledby="wiz-test">
      <h2 id="wiz-test">2 · Test</h2>
      <p class="hint">Valide la connectivité et rafraîchit les détections (services, fingerprint, GPU, score santé).</p>
      <p class="mono host-line">hôte <strong>{{ recipe?.host || form.host_name }}</strong> · {{ form.agent_base_url }}</p>
      <div class="actions">
        <button class="btn" type="button" @click="step = 'install'">← Détecter</button>
        <button class="btn btn-primary" type="button" :disabled="busy || !recipe?.host" @click="testConnectivity">
          Tester &amp; re-détecter
        </button>
      </div>
      <p v-if="error" class="error-box">{{ error }}</p>
      <p v-if="success && step === 'test'" class="ok">{{ success }}</p>

      <div v-if="testResult" class="test-result">
        <h3>Résultat du test</h3>
        <ul class="chip-row">
          <li class="chip">version {{ testResult.agent_version || '—' }}</li>
          <li class="chip">capacité {{ testResult.declared_capacity || '—' }}</li>
          <li class="chip">suggérée {{ testResult.suggested_capacity ?? '—' }}</li>
          <li class="chip">score {{ testResult.health_score ?? '—' }}</li>
        </ul>
        <div class="fiche-machine" aria-label="Inventaire matériel">
          <div class="fiche-cell">
            <span class="fiche-label">CPU</span>
            <div class="fiche-value">{{ testResult.hardware?.cpu_model || '—' }}</div>
            <div class="fiche-sub">{{ testResult.hardware?.cpu_cores || '—' }} cœurs</div>
          </div>
          <div class="fiche-cell">
            <span class="fiche-label">GPU</span>
            <div class="fiche-value">{{ testResult.hardware?.gpu_summary || '—' }}</div>
            <div class="fiche-sub">{{ testResult.hardware_profile?.vendor || '—' }}</div>
          </div>
          <div class="fiche-cell">
            <span class="fiche-label">Driver</span>
            <div class="fiche-value">{{ testResult.hardware?.gpu_driver || '—' }}</div>
          </div>
          <div class="fiche-cell">
            <span class="fiche-label">Fingerprint</span>
            <div class="fiche-value mono">{{ testResult.fingerprint || '—' }}</div>
          </div>
        </div>
        <div v-if="testResult.discovered_services?.length" class="discovered">
          <h3>Services détectés</h3>
          <ul>
            <li v-for="s in testResult.discovered_services" :key="s.name + s.port">
              <button class="btn" type="button" @click="applyDiscovered(s)">
                {{ s.name }} · {{ s.state }} · :{{ s.port }}
              </button>
            </li>
          </ul>
        </div>
        <p class="note">{{ testResult.note }}</p>
        <div class="actions">
          <button class="btn btn-primary" type="button" @click="goEnroll">Continuer → Enroll</button>
        </div>
      </div>

      <div v-if="recipe?.connectivity_test_curl" class="curl-box">
        <h3>Test hors console</h3>
        <textarea class="code" readonly :value="recipe.connectivity_test_curl" rows="3" />
      </div>
    </section>

    <!-- Step 3: Enroll -->
    <section v-else class="panel wizard-pane" aria-labelledby="wiz-enroll">
      <h2 id="wiz-enroll">3 · Enroll</h2>
      <p class="hint">Confirme l’enrôlement flotte — inventaire + labels + fingerprint prêts pour l’admission.</p>
      <p class="mono host-line">
        hôte <strong>{{ recipe?.host || form.host_name }}</strong>
        · service <strong>{{ form.service_name }}</strong>
        · capacité <strong>{{ form.declared_capacity }}</strong>
      </p>

      <div v-if="enrolled" class="enroll-ok page-enter">
        <p class="ok display" style="font-size:1.2rem">Enrôlement réussi</p>
        <p class="ok">Hôte inventorié — événement flotte <span class="mono">fleet_enroll</span>.</p>
        <p class="note">{{ recipe?.real_host_gap }}</p>
        <div class="actions">
          <NuxtLink v-if="recipe?.host" class="btn btn-primary" :to="`/flotte/${recipe.host}`">Gérer l’hôte</NuxtLink>
          <NuxtLink class="btn" to="/flotte">Voir la flotte</NuxtLink>
        </div>
      </div>
      <div v-else class="enroll-pending">
        <p class="note">Le test de connectivité enregistre l’enrôlement. Relancez le test si besoin, ou confirmez ci-dessous.</p>
      </div>

      <div class="actions">
        <button class="btn" type="button" @click="step = 'test'">← Test</button>
        <button
          class="btn btn-primary"
          type="button"
          :disabled="busy || enrolled"
          @click="confirmEnroll"
        >
          {{ enrolled ? 'Enrôlé' : 'Confirmer l’enrôlement' }}
        </button>
        <NuxtLink v-if="recipe?.host" class="btn btn-primary" :to="`/flotte/${recipe.host}`">
          Gérer l’hôte
        </NuxtLink>
        <NuxtLink
          v-if="recipe?.host"
          class="btn"
          :to="`/flotte/${recipe.host}/services/${form.service_name}`"
        >
          Ouvrir la fiche service
        </NuxtLink>
        <NuxtLink class="btn" to="/flotte">Voir la flotte</NuxtLink>
      </div>
      <p v-if="error" class="error-box">{{ error }}</p>
      <p v-if="success && step === 'enroll'" class="ok">{{ success }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
const route = useRoute()
const { api } = useApi()
const toast = useToast()

type WizardStep = 'install' | 'test' | 'enroll'

const steps = [
  { id: 'install' as const, label: 'Détecter' },
  { id: 'test' as const, label: 'Test' },
  { id: 'enroll' as const, label: 'Enroll' },
]

const step = ref<WizardStep>('install')
const form = ref({
  host_name: '',
  agent_base_url: '',
  agent_token: '',
  ssh_target: '',
  service_name: 'ollama',
  systemd_unit: 'ollama.service',
  declared_capacity: 1,
  agent_tls_skip_verify: false,
})
const sshBusy = ref(false)
const sshError = ref('')
const sshResult = ref<any>(null)
const sshForm = reactive({
  host_name: '',
  ssh_host: '',
  ssh_port: 22,
  ssh_user: 'admin',
  ssh_auth_mode: 'password',
  ssh_password: '',
  ssh_private_key: '',
})
const cidr = ref('')
const labelsRaw = ref('')
const identity = ref<any>(null)
const probe = ref<any>(null)
const detecting = ref(false)
const sshProgress = reactive(useDiscoveryProgress())

async function runSSHOnboard() {
  sshBusy.value = true
  sshError.value = ''
  sshResult.value = null
  sshProgress.start()
  try {
    sshResult.value = await api('/api/admin/host-ssh-onboard', {
      method: 'POST',
      body: JSON.stringify({
        ...sshForm,
        run_discovery: true,
        enroll_services: true,
        labels: { managed_by: 'ssh' },
      }),
    })
    if (!sshResult.value?.ok) {
      sshError.value = sshResult.value?.test?.error || 'SSH KO depuis la passerelle'
      sshProgress.finishFromResult(sshResult.value, true)
    } else {
      sshProgress.finishFromResult(sshResult.value, false)
      const n = (sshResult.value.discovered_services || []).length
      toast.success('SSH + découverte OK', `${sshResult.value.host} · ${n} service(s)`)
      if (!sshForm.host_name && sshResult.value.suggested_name) {
        sshForm.host_name = sshResult.value.suggested_name
      }
    }
  } catch (e: any) {
    sshError.value = e.message
    sshProgress.fail(e.message)
  } finally {
    sshBusy.value = false
  }
}
const showOverrides = ref(false)
const busy = ref(false)
const error = ref('')
const success = ref('')
const recipe = ref<any>(null)
const testResult = ref<any>(null)
const enrolled = ref(false)
const healthzPoll = reactive({ active: false, tries: 0, ok: false, lastError: '' })
let healthzTimer: ReturnType<typeof setInterval> | null = null

const canBootstrap = computed(() => !!(form.value.agent_base_url.trim() && (form.value.host_name.trim() || probe.value)))

function stopHealthzPoll() {
  if (healthzTimer) {
    clearInterval(healthzTimer)
    healthzTimer = null
  }
  healthzPoll.active = false
}

function startHealthzPoll() {
  stopHealthzPoll()
  healthzPoll.active = true
  healthzPoll.tries = 0
  healthzPoll.ok = false
  healthzPoll.lastError = ''
  healthzTimer = setInterval(async () => {
    healthzPoll.tries += 1
    try {
      const p = await api('/api/admin/host-probe', {
        method: 'POST',
        body: JSON.stringify({
          agent_base_url: form.value.agent_base_url,
          agent_token: form.value.agent_token || undefined,
          agent_tls_skip_verify: form.value.agent_tls_skip_verify,
          host_name: form.value.host_name,
        }),
      })
      if (p?.healthz_ok || p?.ok) {
        healthzPoll.ok = true
        healthzPoll.lastError = ''
        probe.value = p
        stopHealthzPoll()
        toast.success('Agent joignable', 'Passage au Test')
        goTest()
      } else {
        healthzPoll.lastError = p?.error || p?.note || 'healthz KO depuis la passerelle'
      }
    } catch (e: any) {
      healthzPoll.lastError = e?.message || 'probe en erreur'
    }
    if (healthzPoll.tries >= 40) stopHealthzPoll()
  }, 3000)
}

function parseLabels() {
  const out: Record<string, string> = {}
  for (const part of labelsRaw.value.split(',')) {
    const [k, ...rest] = part.split('=')
    if (!k?.trim() || !rest.length) continue
    out[k.trim()] = rest.join('=').trim()
  }
  return out
}

function applyAutofill(af: any) {
  if (!af) return
  if (af.host_name) form.value.host_name = af.host_name
  else if (af.suggested_name) form.value.host_name = af.suggested_name
  if (af.agent_base_url) form.value.agent_base_url = af.agent_base_url
  if (af.service_name) form.value.service_name = af.service_name
  if (af.systemd_unit) form.value.systemd_unit = af.systemd_unit
  if (af.declared_capacity > 0) form.value.declared_capacity = af.declared_capacity
}

async function runDetect() {
  busy.value = true
  detecting.value = true
  error.value = ''
  success.value = ''
  try {
    probe.value = await api('/api/admin/host-probe', {
      method: 'POST',
      body: JSON.stringify({
        agent_base_url: form.value.agent_base_url,
        agent_token: form.value.agent_token || undefined,
        agent_tls_skip_verify: form.value.agent_tls_skip_verify,
        host_name: form.value.host_name,
        cidr: cidr.value.trim() || undefined,
        port: 9100,
      }),
    })
    identity.value = probe.value?.identity || null
    if (probe.value?.autofill) {
      applyAutofill(probe.value.autofill)
    } else if (identity.value?.suggested_name && !form.value.host_name) {
      form.value.host_name = identity.value.suggested_name
    }
    if (probe.value?.suggested_capacity > 0 && form.value.declared_capacity <= 1) {
      form.value.declared_capacity = probe.value.suggested_capacity
    }
    // Auto-pick first discovered service
    const services = probe.value?.discovered_services || []
    if (services.length === 1) applyDiscovered(services[0])
    showOverrides.value = true
    toast.success('Détection terminée', (probe.value?.detections || []).slice(0, 3).join(' · ') || 'OK')
  } catch (e: any) {
    error.value = e.message
    toast.error('Détection', e.message)
  } finally {
    busy.value = false
    detecting.value = false
  }
}

function pickNetworkHit(h: any) {
  form.value.agent_base_url = h.url
  cidr.value = ''
  runDetect()
}

function applyDiscovered(s: any) {
  if (s?.name) form.value.service_name = s.name
  if (s?.systemd_unit) form.value.systemd_unit = s.systemd_unit
  toast.success('Service prérempli', s.name)
}

function stepIndex(id: WizardStep) {
  return steps.findIndex((s) => s.id === id)
}

function goTest() {
  error.value = ''
  success.value = ''
  step.value = 'test'
}

function goEnroll() {
  error.value = ''
  success.value = ''
  if (testResult.value?.ok) enrolled.value = true
  step.value = 'enroll'
}

async function generate() {
  busy.value = true
  error.value = ''
  success.value = ''
  enrolled.value = false
  testResult.value = null
  try {
    if (!form.value.host_name.trim()) {
      const id = await api('/api/admin/host-resolve-identity', {
        method: 'POST',
        body: JSON.stringify({
          agent_base_url: form.value.agent_base_url,
          host_name: form.value.host_name,
        }),
      })
      identity.value = id
      if (id?.suggested_name) form.value.host_name = id.suggested_name
    }
    recipe.value = await api('/api/admin/host-onboarding', {
      method: 'POST',
      body: JSON.stringify({
        ...form.value,
        agent_token: form.value.agent_token || undefined,
        labels: parseLabels(),
      }),
    })
    if (recipe.value?.host) form.value.host_name = recipe.value.host
    if (recipe.value?.agent_token && !form.value.agent_token) {
      form.value.agent_token = recipe.value.agent_token
    }
    success.value = 'Bootstrap généré et endpoint enregistré côté console.'
    toast.success('Bootstrap généré', form.value.host_name)
  } catch (e: any) {
    error.value = e.message
    toast.error('Bootstrap échoué', e.message)
  } finally {
    busy.value = false
  }
}

async function testConnectivity() {
  if (!recipe.value?.host) return
  busy.value = true
  error.value = ''
  success.value = ''
  try {
    testResult.value = await api(`/api/admin/hosts/${recipe.value.host}/agent/test`, { method: 'POST' })
    success.value = 'Connectivité validée — détections rafraîchies.'
    enrolled.value = !!testResult.value?.ok
    if (testResult.value?.suggested_capacity > 0) {
      form.value.declared_capacity = testResult.value.suggested_capacity
    }
    const services = testResult.value?.discovered_services || []
    if (services.length && form.value.service_name === 'ollama') {
      applyDiscovered(services[0])
    }
    toast.success('Connectivité validée', recipe.value.host)
  } catch (e: any) {
    error.value = e.message
    enrolled.value = false
    toast.error('Test agent échoué', e.message)
  } finally {
    busy.value = false
  }
}

async function confirmEnroll() {
  if (!recipe.value?.host) return
  if (!testResult.value?.ok) {
    await testConnectivity()
  }
  if (testResult.value?.ok) {
    enrolled.value = true
    success.value = 'Enrôlement confirmé — hôte inventorié dans la flotte.'
  }
}

onMounted(() => {
  const q = route.query.agent_base_url
  if (typeof q === 'string' && q.trim()) {
    form.value.agent_base_url = q.trim()
    runDetect()
  }
})
onBeforeUnmount(() => stopHealthzPoll())
</script>

<style scoped>
.drawer { margin-top: var(--space-3); border-top: 1px solid var(--border); padding-top: var(--space-2); }
.drawer summary { cursor: pointer; font-weight: 600; }
.reenroll { margin-top: var(--space-3); padding: var(--space-3); border: 1px solid var(--border); border-radius: var(--radius); background: var(--surface-sunken); }
.poll-note { margin-top: 8px; }
.back { margin: 0 0 8px; }
.display { font-family: var(--font-display); font-size: 1.6rem; margin: 0 0 4px; }
h2 { margin: 0 0 8px; font-size: 1.1rem; }
h3 { margin: var(--space-4) 0 8px; font-size: 0.98rem; }
.meta { color: var(--muted); margin-bottom: var(--space-2); }
.hint { color: var(--muted); font-size: 0.9rem; margin: 0 0 var(--space-3); }
.hint-inline { color: var(--muted); font-size: 0.8rem; }
.detect-primary {
  display: grid;
  gap: 12px;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  margin-bottom: 8px;
}
.detect-primary .grow { grid-column: 1 / -1; }
@media (min-width: 900px) {
  .detect-primary .grow { grid-column: span 2; }
}
.detect-block {
  margin-top: var(--space-4);
  padding: var(--space-3);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: color-mix(in srgb, var(--surface-raised, #fff) 88%, transparent);
}
.detect-block.results.ok { border-color: color-mix(in srgb, var(--ok) 45%, var(--border)); }
.check-grid {
  list-style: none; padding: 0; margin: 0 0 12px;
  display: grid; grid-template-columns: repeat(auto-fit, minmax(110px, 1fr)); gap: 6px;
}
.check-grid li {
  padding: 6px 8px; border-radius: var(--radius); border: 1px solid var(--border);
  color: var(--muted); font-size: 0.85rem;
}
.check-grid li.on {
  border-color: color-mix(in srgb, var(--ok) 50%, var(--border));
  color: var(--ok); font-weight: 600;
  background: color-mix(in srgb, var(--ok) 8%, transparent);
}
.chip-row { list-style: none; padding: 0; margin: 0 0 12px; display: flex; flex-wrap: wrap; gap: 8px; }
.chip {
  padding: 4px 10px;
  border-radius: var(--radius);
  background: color-mix(in srgb, var(--accent, #0891b2) 12%, transparent);
  color: var(--text);
  font-size: 0.85rem;
}
.hit-list { list-style: none; padding: 0; display: flex; flex-wrap: wrap; gap: 8px; }
.discovered ul { list-style: none; padding: 0; display: flex; flex-wrap: wrap; gap: 8px; }
.detect-chips {
  list-style: none; padding: 0; margin: 12px 0 0;
  display: flex; flex-wrap: wrap; gap: 8px;
}
.detect-chips li {
  padding: 4px 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  font-size: 0.85rem;
  background: color-mix(in srgb, var(--bg, #fff) 92%, var(--accent, #2563eb));
}
.overrides {
  margin-top: var(--space-4);
  padding: var(--space-3);
  border: 1px dashed var(--border);
  border-radius: var(--radius);
}
.overrides summary {
  cursor: pointer;
  font-weight: 600;
  margin-bottom: 8px;
}
.ssh-box { margin-top: var(--space-3); }
.grid { display: grid; gap: 12px; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); }
label { display: flex; flex-direction: column; gap: 4px; color: var(--muted); font-size: 0.9rem; }
input, textarea {
  width: 100%; box-sizing: border-box; padding: 10px 12px;
  border: 1px solid var(--border); border-radius: var(--radius);
  background: #fff; color: var(--text); font-family: var(--mono);
}
.checkbox { display: flex; flex-direction: row; align-items: center; gap: 8px; }
.checkbox.inline { margin: 0; }
.checkbox input { width: auto; }
.actions { display: flex; gap: 12px; margin-top: 16px; flex-wrap: wrap; align-items: center; }
.code { font-family: var(--mono); min-height: 80px; }
.note { color: var(--muted); }
.ok { color: var(--ok); }
.host-line { font-size: 0.9rem; margin: 0 0 var(--space-3); }
.one-liner-block { margin-top: var(--space-4); padding-top: var(--space-3); border-top: 1px dashed var(--border); }
.copy-row { display: flex; gap: 10px; flex-wrap: wrap; margin-top: 10px; }
.test-result, .curl-box, .enroll-ok, .enroll-pending { margin-top: var(--space-4); }
.fiche-machine {
  display: grid;
  gap: 12px;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  margin: var(--space-3) 0;
}
.fiche-cell {
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
}
.fiche-label { display: block; font-size: 0.75rem; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
.fiche-value { font-weight: 600; margin-top: 4px; word-break: break-word; }
.fiche-sub { color: var(--muted); font-size: 0.85rem; margin-top: 2px; }
</style>
