export function useApi() {
  const config = useRuntimeConfig()
  const token = useCookie<string | null>('uniflot_token', { sameSite: 'lax' })

  async function api<T>(path: string, opts: RequestInit = {}): Promise<T> {
    const headers = new Headers(opts.headers || {})
    headers.set('Accept', 'application/json')
    if (opts.body && !headers.has('Content-Type')) {
      headers.set('Content-Type', 'application/json')
    }
    if (token.value) {
      headers.set('Authorization', `Bearer ${token.value}`)
    }
    const res = await fetch(`${config.public.apiBase}${path}`, {
      ...opts,
      headers,
      credentials: 'include',
    })
    if (!res.ok) {
      let message = `Erreur HTTP ${res.status}`
      try {
        const data = await res.json()
        if (data?.error) message = data.error
      } catch {
        /* ignore */
      }
      throw new Error(message)
    }
    if (res.status === 204) return undefined as T
    return res.json() as Promise<T>
  }

  return { api, token, apiBase: config.public.apiBase }
}
