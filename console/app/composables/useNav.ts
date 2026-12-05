const STORAGE_KEY = 'uniflot-nav-expanded'

export function useNav() {
  const expanded = useState<boolean>('nav-expanded', () => true)

  function initNav() {
    if (!import.meta.client) return
    try {
      const raw = localStorage.getItem(STORAGE_KEY)
      if (raw === '0' || raw === 'false') expanded.value = false
      else if (raw === '1' || raw === 'true') expanded.value = true
    } catch {
      /* ignore */
    }
  }

  function setExpanded(on: boolean) {
    expanded.value = on
    if (!import.meta.client) return
    try {
      localStorage.setItem(STORAGE_KEY, on ? '1' : '0')
    } catch {
      /* ignore */
    }
  }

  function toggleExpanded() {
    setExpanded(!expanded.value)
  }

  return { expanded, initNav, setExpanded, toggleExpanded }
}
