const fr: Record<string, string> = {
  'nav.overview': 'Vue d’ensemble',
  'nav.activity': 'Activité',
  'nav.fleet': 'Flotte',
  'nav.models': 'Modèles',
  'nav.profiles': 'Profils',
  'nav.mcp': 'Services MCP',
  'nav.apps': 'Applications',
  'nav.audit': 'Audit',
  'nav.presets': 'Presets IDE',
  'nav.chat': 'Chat',
  'nav.workspace': 'Workspace',
  'nav.logout': 'Déconnexion',
  'nav.collapse': 'Replier le menu',
  'nav.expand': 'Déplier le menu',
  'nav.assistant': 'Assistant',
  'nav.integration': 'Intégration API',
  'nav.deps': 'Dépendances',
  'nav.group.guide': 'Guide',
  'nav.group.pilotage': 'Pilotage',
  'nav.group.catalogue': 'Catalogue',
  'nav.group.acces': 'Accès',
  'nav.group.conformite': 'Conformité',
  'top.search': 'Rechercher…',
  'top.command': 'Palette ⌘K',
  'top.incident': 'Mode incident',
  'top.theme': 'Thème',
  'top.density': 'Densité',
  'stale.retry': 'Réessayer',
  'empty.default': 'Aucun élément',
  'copy.done': 'Copié ✓',
}

const en: Record<string, string> = {
  'nav.overview': 'Overview',
  'nav.activity': 'Activity',
  'nav.fleet': 'Fleet',
  'nav.models': 'Models',
  'nav.profiles': 'Profiles',
  'nav.mcp': 'MCP services',
  'nav.apps': 'Applications',
  'nav.audit': 'Audit',
  'nav.presets': 'IDE presets',
  'nav.chat': 'Chat',
  'nav.workspace': 'Workspace',
  'nav.logout': 'Sign out',
  'nav.collapse': 'Collapse menu',
  'nav.expand': 'Expand menu',
  'nav.assistant': 'Assistant',
  'nav.integration': 'API integration',
  'nav.deps': 'Dependencies',
  'nav.group.guide': 'Guide',
  'nav.group.pilotage': 'Ops',
  'nav.group.catalogue': 'Catalog',
  'nav.group.acces': 'Access',
  'nav.group.conformite': 'Compliance',
  'top.search': 'Search…',
  'top.command': 'Command ⌘K',
  'top.incident': 'Incident mode',
  'top.theme': 'Theme',
  'top.density': 'Density',
  'stale.retry': 'Retry',
  'empty.default': 'Nothing here',
  'copy.done': 'Copied ✓',
}

export function useI18n() {
  const { ws, setLocale } = useWorkspace()
  const locale = computed(() => ws.value.locale)

  function t(key: string): string {
    const table = locale.value === 'en' ? en : fr
    return table[key] || fr[key] || key
  }

  function toggleLocale() {
    setLocale(locale.value === 'fr' ? 'en' : 'fr')
  }

  return { locale, t, toggleLocale, setLocale }
}
