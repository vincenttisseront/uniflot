export default defineNuxtRouteMiddleware(async (to) => {
  const token = useCookie<string | null>('uniflot_token')
  const role = useState<string | null>('role', () => null)
  const user = useState<string | null>('user', () => null)
  const env = useState<string | null>('env', () => null)

  if (to.path.startsWith('/login')) {
    if (token.value && to.path === '/login') {
      return navigateTo(role.value === 'utilisateur_chat' ? '/chat' : '/vue-ensemble')
    }
    return
  }
  if (!token.value) {
    return navigateTo('/login')
  }

  // Refresh me once per session for role-based nav / redirects.
  if (!role.value) {
    try {
      const config = useRuntimeConfig()
      const res = await fetch(`${config.public.apiBase}/api/admin/me`, {
        headers: { Authorization: `Bearer ${token.value}`, Accept: 'application/json' },
        credentials: 'include',
      })
      if (res.ok) {
        const data = await res.json()
        user.value = data.user
        role.value = data.role
        env.value = data.environment
      }
    } catch {
      /* ignore — pages will error if needed */
    }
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
