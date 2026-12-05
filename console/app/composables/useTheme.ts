export type ThemeMode = 'light' | 'dark' | 'system'

const STORAGE_KEY = 'uniflot-theme'

function resolveTheme(mode: ThemeMode): 'light' | 'dark' {
  if (mode === 'light' || mode === 'dark') return mode
  if (!import.meta.client) return 'light'
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

function applyTheme(mode: ThemeMode) {
  if (!import.meta.client) return
  document.documentElement.dataset.theme = resolveTheme(mode)
}

export function useTheme() {
  const theme = useState<ThemeMode>('theme', () => 'system')

  function setTheme(mode: ThemeMode) {
    theme.value = mode
    applyTheme(mode)
    if (import.meta.client) {
      try { localStorage.setItem(STORAGE_KEY, mode) } catch { /* ignore */ }
    }
  }

  function cycleTheme() {
    const order: ThemeMode[] = ['system', 'light', 'dark']
    const i = order.indexOf(theme.value)
    setTheme(order[(i + 1) % order.length])
  }

  function initTheme() {
    if (!import.meta.client) return
    let next: ThemeMode = 'system'
    try {
      const stored = localStorage.getItem(STORAGE_KEY)
      if (stored === 'light' || stored === 'dark' || stored === 'system') next = stored
    } catch { /* ignore */ }
    setTheme(next)
    window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
      if (theme.value === 'system') applyTheme('system')
    })
  }

  const resolved = computed(() => resolveTheme(theme.value))

  return { theme, resolved, setTheme, cycleTheme, initTheme }
}
