<template>
  <div>
    <h1>SSO OpenID Connect</h1>
    <p v-if="!error">Finalisation de la session…</p>
    <div v-else class="error-box" role="alert">{{ error }}</div>
  </div>
</template>

<script setup lang="ts">
const route = useRoute()
const { api, token } = useApi()
const user = useState<string | null>('user', () => null)
const role = useState<string | null>('role', () => null)
const env = useState<string | null>('env', () => null)
const error = ref('')

onMounted(async () => {
  const code = String(route.query.code || '')
  const state = String(route.query.state || '')
  if (!code) {
    error.value = 'Code OIDC manquant'
    return
  }
  try {
    const res = await api<{ token: string; user: string; role: string; environment: string; home?: string }>(
      `/api/admin/oidc/callback?code=${encodeURIComponent(code)}&state=${encodeURIComponent(state)}`,
      { method: 'GET' },
    )
    token.value = res.token
    user.value = res.user
    role.value = res.role
    env.value = res.environment
    await navigateTo(res.role === 'utilisateur_chat' ? '/chat' : '/vue-ensemble')
  } catch (e: any) {
    error.value = e.message || 'Échec SSO'
  }
})
</script>
