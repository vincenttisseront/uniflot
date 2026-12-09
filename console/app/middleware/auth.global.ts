export default defineNuxtRouteMiddleware(async (to) => {
  const token = useCookie<string | null>('uniflot_token', { sameSite: 'lax' })
  const role = useState<string | null>('role', () => null)
  const user = useState<string | null>('user', () => null)
  const env = useState<string | null>('env', () => null)

  function clearSession() {
    token.value = null
    role.value = null
    user.value = null
    env.value = null
  }

  async function refreshMe(): Promise<'ok' | 'unauthorized' | 'skip'> {
    if (!token.value) return 'unauthorized'
    if (role.value) return 'skip'
    try {
      const config = useRuntimeConfig()
      const res = await fetch(`${config.public.apiBase}/api/admin/me`, {
        headers: { Authorization: `Bearer ${token.value}`, Accept: 'application/json' },
        credentials: 'include',
      })
      if (res.status === 401) {
        clearSession()
        return 'unauthorized'
      }
      if (!res.ok) return 'skip'
      const data = await res.json()
      user.value = data.user
      role.value = data.role
      env.value = data.environment
      return 'ok'
    } catch {
      return 'skip'
    }
  }

  if (to.path.startsWith('/login')) {
    if (token.value && to.path === '/login') {
      const status = await refreshMe()
      if (status === 'unauthorized') return
      if (role.value) {
        return navigateTo(role.value === 'utilisateur_chat' ? '/chat' : '/vue-ensemble')
      }
    }
    return
  }
  if (!token.value) {
    return navigateTo('/login')
  }

  const status = await refreshMe()
  if (status === 'unauthorized') {
    return navigateTo('/login')
  }

  const chatOnly = role.value === 'utilisateur_chat'
  const opsPaths = ['/vue-ensemble', '/activite', '/flotte', '/modeles', '/mcp', '/applications', '/audit']
  if (chatOnly && opsPaths.some((p) => to.path === p || to.path.startsWith(p + '/'))) {
    return navigateTo('/chat')
  }
  if (to.path === '/' || to.path === '/index') {
    return navigateTo(chatOnly ? '/chat' : '/vue-ensemble')
  }
})