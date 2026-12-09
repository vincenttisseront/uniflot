<template>
  <div>
    <h1>Ajouter une machine</h1>
    <p class="meta">Quatre temps sur la même page. La carte se remplit à mesure que l’accès SSH est saisi. Le profil <span class="mono">auto</span> se relie tout seul.</p>

    <ol class="steps" aria-label="Étapes">
      <li v-for="(s, i) in steps" :key="s.id" :class="{ on: step === i, done: step > i }">
        <span class="n">{{ i + 1 }}</span> {{ s }}
      </li>
    </ol>

    <section v-if="step === 0" class="panel">
      <h2>1. Accès SSH</h2>
      <p class="muted">Adresse, utilisateur, mot de passe. Le reste (GPU, Ollama, llama.cpp) est détecté et enregistré automatiquement.</p>
      <form class="form" @submit.prevent="onboard">
        <label>Adresse <input v-model="ssh.host" required placeholder="192.168.1.20" autocomplete="off" /></label>
        <label>Utilisateur <input v-model="ssh.user" required placeholder="ubuntu" /></label>
        <label>Mot de passe <input v-model="ssh.password" type="password" autocomplete="new-password" /></label>
        <button class="btn btn-primary" type="submit" :disabled="busy">Découvrir et enrôler</button>
      </form>
    </section>

    <section v-else-if="step === 1" class="panel">
      <h2>2. Services découverts</h2>
      <p v-if="disc">{{ disc.note || 'Terminé.' }}</p>
      <ul v-if="services.length">
        <li v-for="s in services" :key="s.name + (s.port || '')">{{ s.name }} · {{ s.base_url || s.port }}</li>
      </ul>
      <p v-else class="muted">Aucun service LLM annoncé — vous pourrez relancer plus tard depuis la flotte.</p>
      <button class="btn btn-primary" type="button" @click="step = 2">Continuer</button>
    </section>

    <section v-else-if="step === 2" class="panel">
      <h2>3. Clé d’application</h2>
      <p class="muted">Un nom et les IP autorisées. Sans IP, la clé est acceptée de partout.</p>
      <form class="form" @submit.prevent="createKey">
        <label>Application <input v-model="key.label" required placeholder="mon-app" /></label>
        <label>IP / CIDR (une par ligne) <textarea v-model="key.cidrs" rows="3" placeholder="192.168.1.0/24" /></label>
        <button class="btn btn-primary" type="submit" :disabled="busy">Créer la clé</button>
      </form>
      <p v-if="secret" class="warn">Copiez-la maintenant : <code class="mono">{{ secret }}</code></p>
      <button v-if="secret" class="btn" type="button" @click="step = 3">Voir l’intégration</button>
    </section>

    <section v-else class="panel">
      <h2>4. Profil auto</h2>
      <p>La clé est reliée au profil <span class="mono">auto</span>. Les clients appellent ce nom. Le modèle réel reste invisible.</p>
      <UfLinkPath :segments="pathSegments" />
      <ul v-if="services.length">
        <li v-for="s in services" :key="s.name + (s.port || '')">{{ ssh.host }} → {{ s.name }} → auto → {{ key.label }}</li>
      </ul>
      <pre class="mono snippet">curl -s "$BASE/v1/chat/completions" \
  -H "Authorization: Bearer $UNIFLOT_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"auto","messages":[{"role":"user","content":"ping"}]}'</pre>
      <p>
        <NuxtLink class="btn btn-primary" :to="`/integration?app=${encodeURIComponent(key.label)}`">Intégration API</NuxtLink>
        <NuxtLink class="btn" :to="`/dependances?q=${encodeURIComponent(key.label || ssh.host)}`">Voir sur la carte</NuxtLink>
      </p>
    </section>

    <p v-if="error" class="error-box" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const steps = ['Accès SSH', 'Services découverts', 'Clé d’application', 'Profil auto']
const step = ref(0)
const busy = ref(false)
const error = ref('')
const disc = ref<any>(null)
const secret = ref('')
const ssh = reactive({ host: '', user: '', password: '' })
const key = reactive({ label: '', cidrs: '' })

const services = computed(() => disc.value?.discovered_services || disc.value?.enrolled_services || [])
const pathSegments = computed(() => [
  { label: key.label || 'application', to: `/dependances?q=${encodeURIComponent(key.label || '')}` },
  { label: key.cidrs.trim() || 'toutes les IP' },
  { label: 'auto', to: '/profils' },
  { label: services.value[0]?.name || 'service', to: `/dependances?q=${encodeURIComponent(ssh.host || key.label)}` },
  { label: ssh.host || 'hôte', to: ssh.host ? `/flotte/${encodeURIComponent(ssh.host)}` : '/assistant' },
])

async function onboard() {
  busy.value = true
  error.value = ''
  try {
    disc.value = await api('/api/admin/host-ssh-onboard', {
      method: 'POST',
      body: JSON.stringify({
        host_name: ssh.host.trim(),
        ssh_host: ssh.host.trim(),
        ssh_user: ssh.user.trim(),
        ssh_auth_mode: 'password',
        ssh_password: ssh.password,
        ssh_port: 22,
        run_discovery: true,
        enroll_services: true,
      }),
    })
    step.value = 1
  } catch (e: any) {
    error.value = e.message || 'échec SSH'
  } finally {
    busy.value = false
  }
}

async function createKey() {
  busy.value = true
  error.value = ''
  try {
    const cidrs = key.cidrs.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean)
    const res = await api<any>('/api/admin/keys', {
      method: 'POST',
      body: JSON.stringify({
        label: key.label.trim(),
        scope: 'fleet',
        rpm_limit: 0,
        allowed_cidrs: cidrs,
      }),
    })
    secret.value = res.key_value_once || res.token || ''
    if (!secret.value) error.value = 'Clé créée, mais la valeur secrète n’est pas dans la réponse — ouvrez Applications.'
  } catch (e: any) {
    error.value = e.message || 'échec clé'
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
.steps { display: flex; gap: 12px; list-style: none; padding: 0; margin: 0 0 16px; }
.steps li { opacity: 0.45; }
.steps li.on, .steps li.done { opacity: 1; }
.n { display: inline-flex; width: 1.4rem; height: 1.4rem; border-radius: 99px; align-items: center; justify-content: center; background: var(--surface-2, #eee); margin-right: 4px; }
.form { display: grid; gap: 10px; max-width: 28rem; }
.form label { display: grid; gap: 4px; }
.snippet { white-space: pre-wrap; padding: 12px; background: var(--surface-2, #f4f4f4); }
.warn { color: var(--warn, #a60); }
</style>
