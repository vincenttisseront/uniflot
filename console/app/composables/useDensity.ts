export type DensityMode = 'comfort' | 'compact'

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

  function toggleDensity() {
    setDensity(density.value === 'compact' ? 'comfort' : 'compact')
  }

  function initDensity() {
    if (!import.meta.client) return
    let next: DensityMode = 'comfort'
    try {
      const stored = localStorage.getItem(STORAGE_KEY)
      if (stored === 'compact' || stored === 'comfort') next = stored
    } catch { /* ignore */ }
    setDensity(next)
  }

  return { density, setDensity, toggleDensity, initDensity }
}
