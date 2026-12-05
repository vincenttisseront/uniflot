<template>
  <div class="login">
    <BrandLogo class="login-brand" size="lg" stacked />
    <h1>Connexion</h1>
    <p class="hint">
      Distinguez le <strong>SSO OpenID Connect</strong> et la <strong>connexion locale</strong>.
      Aucun identifiant par défaut en production.
    </p>

    <div v-if="error" class="error-box" role="alert">{{ error }}</div>

    <section class="panel bootstrap" aria-labelledby="bootstrap-title" v-if="options?.bootstrap_admin">
      <h2 id="bootstrap-title">Créer le compte administrateur</h2>
      <p class="muted">
        {{ options?.bootstrap_hint || 'Premier démarrage : définissez l’administrateur local (stocké en base).' }}
      </p>
      <form @submit.prevent="bootstrap">
        <label class="field">
          <span>Identifiant administrateur</span>
          <input v-model="username" autocomplete="username" required />
        </label>
        <label class="field">
          <span>Mot de passe</span>
          <input v-model="password" type="password" autocomplete="new-password" required minlength="8" />
        </label>
        <label class="field">
          <span>Confirmer le mot de passe</span>
          <input v-model="passwordConfirm" type="password" autocomplete="new-password" required minlength="8" />
        </label>
        <button class="btn btn-primary" type="submit" :disabled="loading">
          {{ loading ? 'Création…' : 'Créer et se connecter' }}
        </button>
      </form>
    </section>

    <section class="panel sso" aria-labelledby="sso-title" v-else>
      <h2 id="sso-title">SSO OpenID Connect</h2>
      <p class="muted" v-if="!options?.oidc_enabled">
        SSO non configuré. Pour la démo : <code>OIDC_ENABLED=true</code> et <code>OIDC_MOCK=true</code>
        (fournisseur de test intégré — pas de tenant réel requis).
      </p>
      <div v-else class="sso-actions">
        <button class="btn btn-primary" type="button" :disabled="loading" @click="startOIDC('operateur')">
          Continuer avec le SSO (opérateur démo)
        </button>
        <button class="btn" type="button" :disabled="loading" @click="startOIDC('administrateur')">
          SSO admin démo
        </button>
        <button class="btn" type="button" :disabled="loading" @click="startOIDC('utilisateur_chat')">
          SSO utilisateur chat démo
        </button>
      </div>
    </section>

    <section
      class="panel local"
      aria-labelledby="local-title"
      v-if="!options?.bootstrap_admin && options?.local_enabled !== false"
    >
      <h2 id="local-title">Connexion locale</h2>
      <form @submit.prevent="submit">
        <label class="field">
          <span>Identifiant</span>
          <input v-model="username" autocomplete="username" required />
        </label>
        <label class="field">
          <span>Mot de passe</span>
          <input v-model="password" type="password" autocomplete="current-password" required />
        </label>
        <button class="btn btn-primary" type="submit" :disabled="loading">
          {{ loading ? 'Connexion…' : 'Se connecter localement' }}
        </button>
      </form>
      <p class="muted tip">
        Démo : <code>admin</code> / <code>operateur</code> / <code>chat</code> (mots de passe dans
        <code>.env.example</code>). Compte de secours : <code>secours</code> si la connexion locale est coupée.
      </p>
    </section>
    <p v-else-if="!options?.bootstrap_admin" class="muted">{{ options?.emergency_hint }}</p>
  </div>
</template>

<script setup lang="ts">
const { api, token } = useApi()
const username = ref('')
const password = ref('')
const passwordConfirm = ref('')
const loading = ref(false)
const error = ref('')
const user = useState<string | null>('user', () => null)
const role = useState<string | null>('role', () => null)
const env = useState<string | null>('env', () => null)
const options = ref<any>(null)

onMounted(async () => {
  try {
    options.value = await api('/api/admin/auth/options')
  } catch {
    options.value = { local_enabled: true, oidc_enabled: false, bootstrap_admin: false }
  }
})

function applySession(res: { token: string; user: string; role: string; environment: string; home?: string }) {
  token.value = res.token
  user.value = res.user
  role.value = res.role
  env.value = res.environment
  return navigateTo(res.home || (res.role === 'utilisateur_chat' ? '/chat' : '/vue-ensemble'))
}

async function submit() {
  loading.value = true
  error.value = ''
  try {
    const res = await api<{ token: string; user: string; role: string; environment: string; home?: string }>('/api/admin/login', {
      method: 'POST',
      body: JSON.stringify({ username: username.value, password: password.value }),
    })
    await applySession(res)
  } catch (e: any) {
    error.value = e.message || 'Échec de connexion'
  } finally {
    loading.value = false
  }
}

async function bootstrap() {
  loading.value = true
  error.value = ''
  if (password.value !== passwordConfirm.value) {
    error.value = 'Les mots de passe ne correspondent pas'
    loading.value = false
    return
  }
  if (password.value.length < 8) {
    error.value = 'Mot de passe trop court (8 caractères minimum)'
    loading.value = false
    return
  }
  try {
    const res = await api<{ token: string; user: string; role: string; environment: string; home?: string }>(
      '/api/admin/auth/bootstrap',
      {
        method: 'POST',
        body: JSON.stringify({ username: username.value, password: password.value }),
      },
    )
    await applySession(res)
  } catch (e: any) {
    error.value = e.message || 'Échec de création du compte'
  } finally {
    loading.value = false
  }
}

async function startOIDC(demoRole: string) {
  loading.value = true
  error.value = ''
  try {
    const res = await api<{ authorize_url: string }>(`/api/admin/oidc/start?demo_role=${encodeURIComponent(demoRole)}`)
    window.location.href = res.authorize_url
  } catch (e: any) {
    error.value = e.message || 'SSO indisponible'
    loading.value = false
  }
}
</script>

<style scoped>
.login { max-width: 28rem; }
.login-brand { margin-bottom: var(--space-5); }
h1 { margin: 0 0 8px; font-size: 1.5rem; }
h2 { margin: 0 0 12px; font-size: 1.05rem; }
.hint { color: var(--muted); margin-bottom: 20px; }
.panel { margin-bottom: var(--space-4); }
.sso-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.muted { color: var(--muted); font-size: 0.92rem; }
.tip { margin-top: 12px; }
code { font-family: var(--mono); font-size: 0.88em; }
.field { display: flex; flex-direction: column; gap: 4px; margin-bottom: 12px; }
</style>
