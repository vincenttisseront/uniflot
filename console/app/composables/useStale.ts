/** Tracks last successful API refresh for offline / stale banner (#49). */
export function useStale() {
  const lastOkAt = useState<number | null>('stale-last-ok', () => null)
  const stale = useState('stale', () => false)
  const message = useState('stale-msg', () => '')

  function markOk() {
    lastOkAt.value = Date.now()
    stale.value = false
    message.value = ''
  }

  function markStale(err?: string) {
    stale.value = true
    const since = lastOkAt.value
      ? new Intl.DateTimeFormat('fr-FR', {
          timeZone: 'Europe/Paris',
          hour: '2-digit',
          minute: '2-digit',
          second: '2-digit',
        }).format(new Date(lastOkAt.value))
      : null
    message.value = since
      ? `Données figées depuis ${since} Europe/Paris${err ? ` — ${err}` : ''}`
      : `API indisponible${err ? ` — ${err}` : ''}. Actions destructives désactivées.`
  }

  return { lastOkAt, stale, message, markOk, markStale }
}
