export function useApi() {
  const config = useRuntimeConfig()
  const token = useCookie<string | null>('uniflot_token', { sameSite: 'lax' })
  const { markOk, markStale } = useStale()

  async function api<T>(path: string, opts: RequestInit = {}): Promise<T> {
    const headers = new Headers(opts.headers || {})
    headers.set('Accept', 'application/json')
    if (opts.body && !headers.has('Content-Type')) {
      headers.set('Content-Type', 'application/json')
    }
    if (token.value) {
      headers.set('Authorization', `Bearer ${token.value}`)
    }
    let res: Response
    try {
      res = await fetch(`${config.public.apiBase}${path}`, {
        ...opts,
        headers,
        credentials: 'include',
      })
    } catch (e: any) {
      markStale(e?.message || 'réseau')
      throw e
    }
    if (!res.ok) {
      let message = `Erreur HTTP ${res.status}`
      try {
        const data = await res.json()
        if (data?.error) message = data.error
      } catch {
        /* ignore */
      }
      if (res.status === 401 && !path.startsWith('/api/admin/login') && !path.startsWith('/api/admin/auth/')) {
        token.value = null
      }
      if (res.status >= 500) markStale(message)
      throw new Error(message)
    }
    markOk()
    if (res.status === 204) return undefined as T
    return res.json() as Promise<T>
  }

  return { api, token, apiBase: config.public.apiBase }
}
