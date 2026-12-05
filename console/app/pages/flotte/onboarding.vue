<template>
  <div>
    <p class="back"><NuxtLink to="/flotte">← Flotte</NuxtLink></p>
    <h1 class="display">Wizard onboarding hôte</h1>
    <p class="meta">Install → test → enroll — une étape visible. Bootstrap host-agent, connectivité, puis enrôlement flotte.</p>

    <!-- #24 — progress install → test → enroll -->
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

    <!-- Step 1: Install -->
    <section v-if="step === 'install'" class="panel wizard-pane" aria-labelledby="wiz-install">
      <h2 id="wiz-install">1 · Install</h2>
      <p class="hint">Génère le bootstrap et la commande one-liner pour l’hôte cible.</p>
      <div class="grid">
        <label>
          Hôte
          <input v-model="form.host_name" placeholder="ubuntu-c" />
        </label>
        <label>
          URL agent
          <input v-model="form.agent_base_url" placeholder="http://ubuntu-c:9100" />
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
        </label>
        <label class="checkbox">
          <input v-model="form.agent_tls_skip_verify" type="checkbox" />
          <span>Autoriser TLS skip verify (lab uniquement)</span>
        </label>
      </div>
      <div class="actions">
        <button class="btn btn-primary" type="button" :disabled="busy" @click="generate">Générer le bootstrap</button>
      </div>
      <p v-if="error" class="error-box">{{ error }}</p>
      <p v-if="success && step === 'install'" class="ok">{{ success }}</p>

      <div v-if="recipe" class="one-liner-block">
        <h3>Commande one-liner</h3>
        <textarea class="code" readonly :value="recipe.install_one_liner" rows="10" />
        <!-- #25 — copy flash success -->
        <div class="copy-row">
          <button
            class="btn btn-primary copy-flash"
            type="button"
            :class="{ copied: copied }"
            data-flash="Copié ✓"
            @click="copyOneLiner"
          >
            Copier le one-liner
          </button>
          <button class="btn" type="button" @click="goTest" :disabled="!recipe">
            Continuer → Test
          </button>
        </div>
        <p class="note">{{ recipe.save_note }}</p>
      </div>
    </section>

    <!-- Step 2: Test -->
    <section v-else-if="step === 'test'" class="panel wizard-pane" aria-labelledby="wiz-test">
      <h2 id="wiz-test">2 · Test</h2>
      <p class="hint">Valide la connectivité agent après installation sur l’hôte.</p>
      <p class="mono host-line">hôte <strong>{{ recipe?.host || form.host_name }}</strong> · {{ form.agent_base_url }}</p>
      <div class="actions">
        <button class="btn" type="button" @click="step = 'install'">← Install</button>
        <button class="btn btn-primary" type="button" :disabled="busy || !recipe?.host" @click="testConnectivity">
          Tester la connectivité
        </button>
      </div>
      <p v-if="error" class="error-box">{{ error }}</p>
      <p v-if="success && step === 'test'" class="ok">{{ success }}</p>

      <div v-if="testResult" class="test-result">
        <h3>Résultat du test</h3>
        <p><strong>Version agent :</strong> {{ testResult.agent_version || '—' }}</p>
        <p><strong>Capacité déclarée :</strong> {{ testResult.declared_capacity || '—' }}</p>
        <p><strong>Heartbeat :</strong> {{ formatTime(testResult.heartbeat_at) }}</p>
        <!-- #26 — fiche machine -->
        <div class="fiche-machine" aria-label="Inventaire matériel">
          <div class="fiche-cell">
            <span class="fiche-label">CPU</span>
            <div class="fiche-value">{{ testResult.hardware?.cpu_model || '—' }}</div>
            <div class="fiche-sub">{{ testResult.hardware?.cpu_cores || '—' }} cœurs</div>
          </div>
          <div class="fiche-cell">
            <span class="fiche-label">GPU</span>
            <div class="fiche-value">{{ testResult.hardware?.gpu_summary || '—' }}</div>
            <div class="fiche-vram" v-if="testResult.hardware?.gpu_vram_mb_total">
              <span class="vram-bar" aria-hidden="true"><span style="width:100%" /></span>
              <span class="tabular mono">{{ Math.round(testResult.hardware.gpu_vram_mb_total / 1024) }} Go</span>
            </div>
          </div>
          <div class="fiche-cell">
            <span class="fiche-label">Driver</span>
            <div class="fiche-value">{{ testResult.hardware?.gpu_driver || '—' }}</div>
          </div>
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
      <p class="hint">Confirme l’enrôlement flotte — l’hôte est inventorié et prêt pour l’admission trafic.</p>
      <p class="mono host-line">hôte <strong>{{ recipe?.host || form.host_name }}</strong> · service <strong>{{ form.service_name }}</strong></p>

      <div v-if="enrolled" class="enroll-ok">
        <p class="ok">Hôte enrôlé — connectivité validée (événement flotte <span class="mono">fleet_enroll</span>).</p>
        <p class="note">{{ recipe?.real_host_gap }}</p>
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
const { api } = useApi()
const toast = useToast()

type WizardStep = 'install' | 'test' | 'enroll'

const steps = [
  { id: 'install' as const, label: 'Install' },
  { id: 'test' as const, label: 'Test' },
  { id: 'enroll' as const, label: 'Enroll' },
]

const step = ref<WizardStep>('install')
const form = ref({
  host_name: 'ubuntu-c',
  agent_base_url: 'http://ubuntu-c:9100',
  service_name: 'ollama',
  systemd_unit: 'ollama.service',
  declared_capacity: 1,
  agent_tls_skip_verify: false,
})
const busy = ref(false)
const error = ref('')
const success = ref('')
const recipe = ref<any>(null)
const testResult = ref<any>(null)
const enrolled = ref(false)
const copied = ref(false)
let copyTimer: ReturnType<typeof setTimeout> | null = null

function stepIndex(id: WizardStep) {
  return steps.findIndex((s) => s.id === id)
}

function formatTime(v?: string) {
  if (!v) return '—'
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    dateStyle: 'short',
    timeStyle: 'medium',
  }).format(new Date(v))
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

async function copyOneLiner() {
  if (!recipe.value?.install_one_liner) return
  try {
    await navigator.clipboard.writeText(recipe.value.install_one_liner)
    copied.value = true
    toast.success('One-liner copié')
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => {
      copied.value = false
    }, 1300)
  } catch {
    error.value = 'Copie presse-papiers impossible'
    toast.error('Copie impossible', 'Presse-papiers indisponible')
  }
}

async function generate() {
  busy.value = true
  error.value = ''
  success.value = ''
  enrolled.value = false
  testResult.value = null
  try {
    recipe.value = await api('/api/admin/host-onboarding', {
      method: 'POST',
      body: JSON.stringify(form.value),
    })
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
    success.value = 'Connectivité validée.'
    enrolled.value = !!testResult.value?.ok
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
  // Connectivity test is the enroll signal (fleet_enroll audit). Re-run if needed.
  if (!testResult.value?.ok) {
    await testConnectivity()
  }
  if (testResult.value?.ok) {
    enrolled.value = true
    success.value = 'Enrôlement confirmé — hôte inventorié dans la flotte.'
  }
}
</script>

<style scoped>
.back { margin: 0 0 8px; }
.display { font-family: var(--font-display); font-size: 1.6rem; margin: 0 0 4px; }
h2 { margin: 0 0 8px; font-size: 1.1rem; }
h3 { margin: var(--space-4) 0 8px; font-size: 0.98rem; }
.meta { color: var(--muted); margin-bottom: var(--space-2); }
.hint { color: var(--muted); font-size: 0.9rem; margin: 0 0 var(--space-3); }
.grid { display: grid; gap: 12px; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); }
label { display: flex; flex-direction: column; gap: 4px; color: var(--muted); font-size: 0.9rem; }
input, textarea { width: 100%; box-sizing: border-box; padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius); background: #fff; color: var(--text); }
.checkbox { display: flex; flex-direction: row; align-items: center; gap: 8px; margin-top: 24px; }
.checkbox input { width: auto; }
.actions { display: flex; gap: 12px; margin-top: 16px; flex-wrap: wrap; align-items: center; }
.code { font-family: var(--mono); min-height: 80px; }
.note { color: var(--muted); }
.ok { color: var(--ok); }
.host-line { font-size: 0.9rem; margin: 0 0 var(--space-3); }
.one-liner-block { margin-top: var(--space-4); padding-top: var(--space-3); border-top: 1px dashed var(--border); }
.copy-row { display: flex; gap: 10px; flex-wrap: wrap; margin-top: 10px; }
.test-result, .curl-box, .enroll-ok, .enroll-pending { margin-top: var(--space-4); }
.fiche-machine { margin: var(--space-3) 0; }
</style>
