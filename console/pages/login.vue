<template>
  <div>
    <h1>Connexion</h1>
    <p class="hint">Compte local de démonstration (profil demo).</p>
    <div v-if="error" class="error-box" role="alert">{{ error }}</div>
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
        {{ loading ? 'Connexion…' : 'Se connecter' }}
      </button>
    </form>
  </div>
</template>

<script setup lang="ts">
const { api, token } = useApi()
const username = ref('admin')
const password = ref('demo-admin-password')
const loading = ref(false)
const error = ref('')
const user = useState<string | null>('user', () => null)
const role = useState<string | null>('role', () => null)
const env = useState<string | null>('env', () => null)

async function submit() {
  loading.value = true
  error.value = ''
  try {
    const res = await api<{ token: string; user: string; role: string; environment: string }>('/api/admin/login', {
      method: 'POST',
      body: JSON.stringify({ username: username.value, password: password.value }),
    })
    token.value = res.token
    user.value = res.user
    role.value = res.role
    env.value = res.environment
    await navigateTo('/flotte')
  } catch (e: any) {
    error.value = e.message || 'Échec de connexion'
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
h1 { margin: 0 0 8px; font-size: 1.5rem; }
.hint { color: var(--muted); margin-bottom: 20px; }
</style>
