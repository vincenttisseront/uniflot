export type DensityMode = 'comfort' | 'compact' | 'dense'

const STORAGE_KEY = 'uniflot-density'

function applyDensity(mode: DensityMode) {
  if (!import.meta.client) return
  document.documentElement.dataset.density = mode
}

export function useDensity() {
  const density = useState<DensityMode>('density', () => 'comfort')

  function setDensity(mode: DensityMode) {
    density.value = mode
    applyDensity(mode)
    if (import.meta.client) {
      try {
        localStorage.setItem(STORAGE_KEY, mode)
      } catch { /* ignore */ }
    }
  }

  function cycleDensity() {
    const order: DensityMode[] = ['comfort', 'compact', 'dense']
    const i = order.indexOf(density.value)
    setDensity(order[(i + 1) % order.length])
  }

  /** @deprecated use cycleDensity — kept for older call sites */
  function toggleDensity() {
    cycleDensity()
  }

  function initDensity() {
    if (!import.meta.client) return
    let next: DensityMode = 'comfort'
    try {
      const stored = localStorage.getItem(STORAGE_KEY)
      if (stored === 'compact' || stored === 'comfort' || stored === 'dense') next = stored
    } catch { /* ignore */ }
    setDensity(next)
  }

  const label = computed(() => {
    switch (density.value) {
      case 'compact': return 'Compact'
      case 'dense': return 'Dense'
      default: return 'Confort'
    }
  })

  return { density, setDensity, cycleDensity, toggleDensity, initDensity, label }
}
