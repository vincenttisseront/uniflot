<template>
  <div class="shell" :class="{ 'chat-bleed': isChatView, 'incident-mode': ws.incidentMode }">
    <a class="skip-link" href="#main-content">Aller au contenu</a>
    <UfStaleBanner :on-retry="retryStale" />
    <div v-if="showNav" class="workspace">
      <aside id="main-nav" class="side" :class="{ open: navOpen }" aria-label="Navigation">
        <div class="side-head">
          <NuxtLink class="brand" :to="isChatOnly ? '/chat' : '/vue-ensemble'" :title="`Uniflot ${appVersion}`">
            <span class="brand-mark" aria-hidden="true">U</span>
            <span class="brand-name">Uniflot</span>
          </NuxtLink>
          <button class="side-search" type="button" @click="cmdOpen = true">
            <span>Rechercher…</span>
            <kbd>⌘K</kbd>
          </button>
        </div>
        <nav class="side-nav">
          <div v-for="group in navGroups" :key="group.label" class="nav-group">
            <div class="nav-group-label">{{ group.label }}</div>
            <NuxtLink
              v-for="item in group.items"
              :key="item.to"
              :to="item.to"
              class="nav-link"
              :class="{ 'is-active': isActive(item.to) }"
              @click="navOpen = false"
            >
              {{ item.label }}
            </NuxtLink>
          </div>
        </nav>
        <footer class="side-foot">
          <div class="who">
            <span class="avatar" aria-hidden="true">{{ initial }}</span>
            <span class="who-text">
              <strong>{{ user || 'session' }}</strong>
              <span>{{ roleLabel }}</span>
            </span>
          </div>
          <button class="btn btn-ghost" type="button" @click="logout">{{ t('nav.logout') }}</button>
        </footer>
      </aside>
      <div class="main-col">
        <header class="top">
          <button class="btn nav-toggle" type="button" aria-controls="main-nav" :aria-expanded="navOpen ? 'true' : 'false'" @click="navOpen = !navOpen">
            Menu
          </button>
          <UfEnvChip v-if="env" :env="env" />
          <span class="spacer" />
          <button
            v-if="!isChatOnly"
            class="btn incident-pill"
            type="button"
            :aria-pressed="ws.incidentMode ? 'true' : 'false'"
            @click="setIncidentMode(!ws.incidentMode)"
          >
            <span class="incident-dot" aria-hidden="true" />
            {{ ws.incidentMode ? 'Incident actif' : 'Incident' }}
          </button>
          <button class="btn btn-ghost" type="button" title="Langue" @click="toggleLocale">{{ locale.toUpperCase() }}</button>
        </header>
        <div class="main-wrap">
          <main
            id="main-content"
            class="main page-enter full-bleed"
            :class="{ 'chat-main': isChatView }"
            tabindex="-1"
          >
            <slot />
          </main>
          <UfContextRail :open="railOpen" :title="railTitle" @close="closeRail">
            <slot name="rail" />
            <div v-if="railHost">
              <p><strong>{{ railHost.name }}</strong></p>
              <UfHealthBadge :score="railHost.health_score" :quarantined="railHost.quarantined" />
              <p class="note">heartbeat {{ railHost.heartbeat_at || '—' }}</p>
              <p v-if="railHost.quarantine_reason" class="note">{{ railHost.quarantine_reason }}</p>
              <NuxtLink class="btn btn-primary" :to="`/flotte/${railHost.name}`">Ouvrir l’hôte</NuxtLink>
            </div>
          </UfContextRail>
        </div>
      </div>
    </div>
    <main v-else id="main-content" class="main alone page-enter" tabindex="-1">
      <slot />
    </main>
    <UfCommandPalette v-model:open="cmdOpen" />
    <ToastHost />
  </div>
</template>

<script setup lang="ts">
const route = useRoute()
const config = useRuntimeConfig()
const { token, api } = useApi()
const { initDensity } = useDensity()
const { initTheme } = useTheme()
const { ws, setIncidentMode, initWorkspace } = useWorkspace()
const { t, locale, toggleLocale } = useI18n()
const { markStale } = useStale()
const user = useState<string | null>('user', () => null)
const role = useState<string | null>('role', () => null)
const env = useState<string | null>('env', () => null)
const railHost = useState<any>('rail-host', () => null)
const railTitle = useState('rail-title', () => 'Hôte')
const railOpen = computed(() => !!railHost.value)
const cmdOpen = ref(false)
const navOpen = ref(false)
const appVersion = computed(() => String(config.public.appVersion || '0.9.1'))

const showNav = computed(() => !route.path.startsWith('/login') && !!token.value)
const isChatOnly = computed(() => role.value === 'utilisateur_chat')
const isChatView = computed(() => route.path === '/chat' || route.path.startsWith('/chat/'))
const roleLabel = computed(() => {
  switch (role.value) {
    case 'administrateur': return 'Administrateur'
    case 'operateur': return 'Opérateur'
    case 'utilisateur_chat': return 'Chat'
    default: return role.value || ''
  }
})
const initial = computed(() => (user.value || 'U').slice(0, 1).toUpperCase())

const navGroups = computed(() => {
  if (isChatOnly.value) {
    return [{ label: 'Chat', items: [{ to: '/chat', label: t('nav.chat') }] }]
  }
  return [
    {
      label: 'Observabilité',
      items: [
        { to: '/vue-ensemble', label: 'Tableau de bord' },
        { to: '/activite', label: 'Activité' },
        { to: '/dependances', label: 'Carte' },
        { to: '/modeles', label: 'Modèles' },
      ],
    },
    {
      label: 'Passerelle',
      items: [
        { to: '/applications', label: 'Clés API' },
        { to: '/integration', label: 'Intégration' },
        { to: '/profils', label: 'Profils' },
        { to: '/assistant', label: 'Ajouter une machine' },
      ],
    },
    {
      label: 'Flotte',
      items: [
        { to: '/flotte', label: 'Hôtes' },
        { to: '/mcp', label: 'Outils MCP' },
      ],
    },
    {
      label: 'Organisation',
      items: [
        { to: '/audit', label: 'Journal d’audit' },
        { to: '/chat', label: 'Chat' },
      ],
    },
  ]
})

function isActive(path: string) {
  return route.path === path || route.path.startsWith(path + '/')
}

function closeRail() {
  railHost.value = null
}
function retryStale() {
  window.location.reload()
}

function onKey(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    cmdOpen.value = true
  }
}

onMounted(() => {
  initDensity()
  initTheme()
  initWorkspace()
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  if (import.meta.client) window.removeEventListener('keydown', onKey)
})

async function logout() {
  try {
    await api('/api/admin/logout', { method: 'POST' })
  } catch {
    markStale('logout')
  }
  token.value = null
  user.value = null
  role.value = null
  navigateTo('/login')
}
</script>

<style scoped>
.shell { min-height: 100vh; background: var(--bg); color: var(--text); }
.workspace { min-height: 100vh; display: flex; }
.side {
  width: 248px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background: #fff;
  border-right: 1px solid var(--border);
  min-height: 100vh;
  position: sticky;
  top: 0;
  height: 100vh;
}
.side-head { padding: 16px 14px 8px; }
.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--text);
  text-decoration: none;
  font-weight: 700;
  letter-spacing: -0.03em;
  font-size: 16px;
}
.brand:hover { text-decoration: none; }
.brand-mark {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  background: #111;
  color: #fff;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
}
.side-search {
  margin-top: 14px;
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--muted);
  border-radius: 10px;
  padding: 8px 10px;
  cursor: pointer;
  font: inherit;
  font-size: 13px;
}
.side-search kbd {
  font-family: var(--mono);
  font-size: 11px;
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 1px 5px;
  background: #fff;
}
.side-nav { flex: 1; overflow: auto; padding: 8px 10px 16px; }
.nav-group { margin-top: 14px; }
.nav-group-label {
  padding: 4px 10px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  color: #9ca3af;
}
.nav-link {
  display: block;
  margin-top: 2px;
  padding: 7px 10px;
  border-radius: 8px;
  color: #374151;
  text-decoration: none;
  font-size: 14px;
  font-weight: 500;
}
.nav-link:hover { background: var(--bg); text-decoration: none; color: var(--text); }
.nav-link.is-active { background: var(--nav-active-bg); color: var(--text); font-weight: 600; }
.side-foot {
  border-top: 1px solid var(--border);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.who { display: flex; align-items: center; gap: 8px; min-width: 0; }
.avatar {
  width: 28px; height: 28px; border-radius: 999px;
  background: #111; color: #fff;
  display: inline-flex; align-items: center; justify-content: center;
  font-size: 12px; font-weight: 700; flex-shrink: 0;
}
.who-text { display: flex; flex-direction: column; min-width: 0; font-size: 12px; color: var(--muted); }
.who-text strong { color: var(--text); font-size: 13px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.main-col { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.top {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 20px;
  background: #fff;
  border-bottom: 1px solid var(--border);
  position: sticky;
  top: 0;
  z-index: 5;
}
.spacer { flex: 1; }
.nav-toggle { display: none; }
.incident-pill { background: var(--danger-soft); color: var(--on-error-container); border-color: #fecaca; }
.incident-dot { width: 8px; height: 8px; border-radius: 999px; background: var(--err); }
.incident-pill[aria-pressed="true"] { background: var(--err); color: #fff; border-color: var(--err); }
.incident-pill[aria-pressed="true"] .incident-dot { background: #fff; }
.shell.incident-mode .top { box-shadow: inset 0 -2px 0 var(--err); }
.main-wrap { display: flex; flex: 1; min-width: 0; }
.main { flex: 1; padding: 28px 32px 48px; min-width: 0; }
.main.alone { max-width: 520px; margin: 8vh auto; }
.main.chat-main { padding: 0; display: flex; flex-direction: column; }
.note { color: var(--muted); font-size: 0.9rem; }
@media (max-width: 900px) {
  .nav-toggle { display: inline-flex; }
  .side {
    display: none;
    position: fixed;
    z-index: 30;
    height: 100vh;
  }
  .side.open { display: flex; }
  .main { padding: 16px; }
}
</style>
