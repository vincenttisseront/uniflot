<template>
  <div>
    <p class="back"><NuxtLink to="/flotte">← Flotte</NuxtLink></p>
    <h1>Wizard onboarding hôte</h1>
    <p class="meta">Génère un bootstrap host-agent, enregistre l’endpoint côté console, puis teste la connectivité sans exiger une recette Ubuntu réelle.</p>

    <section class="panel">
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
        <button class="btn" type="button" :disabled="busy || !recipe?.host" @click="testConnectivity">Tester la connectivité</button>
      </div>
      <p v-if="error" class="error-box">{{ error }}</p>
      <p v-if="success" class="ok">{{ success }}</p>
    </section>

    <section v-if="recipe" class="panel">
      <h2>Commande one-liner</h2>
      <textarea class="code" readonly :value="recipe.install_one_liner" rows="14" />
      <h2>Test hors console</h2>
      <textarea class="code" readonly :value="recipe.connectivity_test_curl" rows="3" />
      <h2>Étapes</h2>
      <ol>
        <li v-for="(step, i) in recipe.next_steps" :key="i">{{ step }}</li>
      </ol>
      <p class="note">{{ recipe.real_host_gap }}</p>
    </section>

    <section v-if="testResult" class="panel">
      <h2>Résultat du test</h2>
      <p><strong>Version agent :</strong> {{ testResult.agent_version || '—' }}</p>
      <p><strong>Capacité déclarée :</strong> {{ testResult.declared_capacity || '—' }}</p>
      <p><strong>Heartbeat :</strong> {{ formatTime(testResult.heartbeat_at) }}</p>
      <p><strong>CPU :</strong> {{ testResult.hardware?.cpu_model || '—' }} ({{ testResult.hardware?.cpu_cores || '—' }} cœurs)</p>
      <p><strong>GPU :</strong> {{ testResult.hardware?.gpu_summary || '—' }}</p>
      <p><strong>Driver :</strong> {{ testResult.hardware?.gpu_driver || '—' }}</p>
      <p><strong>VRAM :</strong> {{ testResult.hardware?.gpu_vram_mb_total ? `${Math.round(testResult.hardware.gpu_vram_mb_total / 1024)} Go` : '—' }}</p>
      <p class="note">{{ testResult.note }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()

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

function formatTime(v?: string) {
  if (!v) return '—'
  return new Intl.DateTimeFormat('fr-FR', {
    timeZone: 'Europe/Paris',
    dateStyle: 'short',
    timeStyle: 'medium',
  }).format(new Date(v))
}

async function generate() {
  busy.value = true
  error.value = ''
  success.value = ''
  try {
    recipe.value = await api('/api/admin/host-onboarding', {
      method: 'POST',
      body: JSON.stringify(form.value),
    })
    success.value = 'Bootstrap généré et endpoint enregistré côté console.'
  } catch (e: any) {
    error.value = e.message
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
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
.back { margin: 0 0 8px; }
h1 { margin: 0 0 4px; font-size: 1.45rem; }
h2 { margin: 0 0 12px; font-size: 1.05rem; }
.meta { color: var(--muted); margin-bottom: var(--space-4); }
.grid { display: grid; gap: 12px; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); }
label { display: flex; flex-direction: column; gap: 4px; color: var(--muted); font-size: 0.9rem; }
input, textarea { width: 100%; box-sizing: border-box; padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius); background: #fff; color: var(--text); }
.checkbox { display: flex; flex-direction: row; align-items: center; gap: 8px; margin-top: 24px; }
.checkbox input { width: auto; }
.actions { display: flex; gap: 12px; margin-top: 16px; flex-wrap: wrap; }
.code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; min-height: 80px; }
.note { color: var(--muted); }
.ok { color: var(--ok); }
</style>
