export type IncidentMode = boolean

export interface WorkspaceState {
  pins: string[] // host names or paths
  incidentMode: boolean
  fleetColumns: string[]
  modelsView: 'list' | 'grid'
  locale: 'fr' | 'en'
}

const STORAGE_KEY = 'uniflot-workspace'
const DEFAULT_COLUMNS = ['health', 'agent', 'version', 'capacity', 'cpu', 'gpu', 'vram']

function load(): WorkspaceState {
  const base: WorkspaceState = {
    pins: [],
    incidentMode: false,
    fleetColumns: [...DEFAULT_COLUMNS],
    modelsView: 'list',
    locale: 'fr',
  }
  if (!import.meta.client) return base
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return base
    return { ...base, ...JSON.parse(raw) }
  } catch {
    return base
  }
}

function save(state: WorkspaceState) {
  if (!import.meta.client) return
  try { localStorage.setItem(STORAGE_KEY, JSON.stringify(state)) } catch { /* ignore */ }
}

export function useWorkspace() {
  const ws = useState<WorkspaceState>('workspace', () => load())

  function persist() {
    save(ws.value)
  }

  function togglePin(id: string) {
    const set = new Set(ws.value.pins)
    if (set.has(id)) set.delete(id)
    else {
      if (set.size >= 5) {
        const first = [...set][0]
        set.delete(first)
      }
      set.add(id)
    }
    ws.value = { ...ws.value, pins: [...set] }
    persist()
  }

  function setIncidentMode(on: boolean) {
    ws.value = { ...ws.value, incidentMode: on }
    persist()
  }

  function setFleetColumns(cols: string[]) {
    ws.value = { ...ws.value, fleetColumns: cols }
    persist()
  }

  function setModelsView(v: 'list' | 'grid') {
    ws.value = { ...ws.value, modelsView: v }
    persist()
  }

  function setLocale(locale: 'fr' | 'en') {
    ws.value = { ...ws.value, locale }
    persist()
  }

  function exportWorkspace(): string {
    return JSON.stringify(ws.value, null, 2)
  }

  function importWorkspace(raw: string) {
    const parsed = JSON.parse(raw) as WorkspaceState
    ws.value = { ...load(), ...parsed }
    persist()
  }

  function initWorkspace() {
    ws.value = load()
  }

  return {
    ws,
    togglePin,
    setIncidentMode,
    setFleetColumns,
    setModelsView,
    setLocale,
    exportWorkspace,
    importWorkspace,
    initWorkspace,
    DEFAULT_COLUMNS,
  }
}
