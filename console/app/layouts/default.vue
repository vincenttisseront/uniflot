<template>
  <div class="shell" :class="{ 'chat-bleed': isChatView, 'incident-mode': ws.incidentMode }">
    <a class="skip-link" href="#main-content">Aller au contenu</a>
    <UfStaleBanner :on-retry="retryStale" />
    <header class="top">
      <BrandLogo
        v-if="showNav"
        size="md"
        :link-to="isChatOnly ? '/chat' : '/vue-ensemble'"
      />
      <BrandLogo v-else size="sm" :show-wordmark="true" />
      <UfEnvChip v-if="env" :env="env" />
      <div v-if="showNav && !isChatOnly" class="top-search">
        <UfIcon name="search" />
        <input
          v-model="globalQ"
          :placeholder="t('top.search')"
          aria-label="Recherche globale"
          @keydown.enter.prevent="runGlobalSearch"
          @focus="cmdOpen = false"
        />
      </div>
      <div class="user" v-if="user">{{ user }} · {{ roleLabel }}</div>
      <div v-if="showNav" class="top-actions">
        <button
          class="btn btn-ghost"
          type="button"
          :title="t('top.command')"
          @click="cmdOpen = true"
        >
          <UfIcon name="command" />
          <span class="hide-sm">⌘K</span>
        </button>
        <button
          v-if="!isChatOnly"
          class="btn"
          type="button"
          :aria-pressed="ws.incidentMode ? 'true' : 'false'"
          :title="t('top.incident')"
          @click="setIncidentMode(!ws.incidentMode)"
        >
          <UfIcon name="alert" />
          <span class="hide-sm">{{ ws.incidentMode ? 'Incident ON' : 'Incident' }}</span>
        </button>
        <button class="btn" type="button" :title="t('top.theme')" @click="cycleTheme">
          <UfIcon :name="resolved === 'dark' ? 'moon' : 'sun'" />
        </button>
        <button
          class="btn"
          type="button"
          :aria-pressed="density !== 'comfort' ? 'true' : 'false'"
          :title="t('top.density')"
          @click="cycleDensity"
        >
          {{ label }}
        </button>
        <button class="btn btn-ghost" type="button" title="Langue" @click="toggleLocale">
          {{ locale.toUpperCase() }}
        </button>
        <button
          class="nav-toggle btn"
          type="button"
          aria-controls="main-nav"
          :aria-expanded="navOpen ? 'true' : 'false'"
          @click="navOpen = !navOpen"
        >
          Menu
        </button>
      </div>
    </header>
    <div class="body" v-if="showNav">
      <nav
        id="main-nav"
        class="side nav-enter"
        :class="{ open: navOpen, expanded: sideExpanded, iconic: !sideExpanded }"
        aria-label="Navigation principale"
      >
        <div class="side-scroll">
          <template v-if="isChatOnly">
            <NuxtLink
              v-for="item in chatOnlyLinks"
              :key="item.to"
              :to="item.to"
              class="nav-item"
              :title="item.label"
              @click="navOpen = false"
            >
              <span class="nav-ico"><UfIcon :name="item.icon" /></span>
              <span class="nav-label">{{ item.label }}</span>
            </NuxtLink>
          </template>
          <template v-else>
            <div v-if="ws.pins.length" class="pin-row" aria-label="Favoris">
              <NuxtLink v-for="p in ws.pins" :key="p" class="pin-chip" :to="pinTo(p)" :title="p">{{ shortPin(p) }}</NuxtLink>
            </div>
            <template v-for="group in navGroups" :key="group.id">
              <div v-if="(!ws.incidentMode || group.incident) && sideExpanded" class="nav-group-label">{{ group.label }}</div>
              <div v-else-if="(!ws.incidentMode || group.incident) && !sideExpanded" class="nav-group-label hide-iconic">{{ group.label }}</div>
              <NuxtLink
                v-for="item in group.items"
                v-show="!ws.incidentMode || item.incident"
                :key="item.to"
                :to="item.to"
                class="nav-item"
                :title="item.label"
                @click="navOpen = false"
              >
                <span class="nav-ico"><UfIcon :name="item.icon" /></span>
                <span class="nav-label">{{ item.label }}</span>
              </NuxtLink>
            </template>
          </template>
          <button class="nav-item linkish" type="button" :title="t('nav.logout')" @click="logout">
            <span class="nav-ico"><UfIcon name="logout" /></span>
            <span class="nav-label">{{ t('nav.logout') }}</span>
          </button>
        </div>
        <footer class="side-foot">
          <button
            class="nav-item side-toggle"
            type="button"
            :title="sideExpanded ? t('nav.collapse') : t('nav.expand')"
            :aria-pressed="sideExpanded ? 'true' : 'false'"
            @click="toggleExpanded"
          >
            <span class="nav-ico">
              <UfIcon :name="sideExpanded ? 'panel-collapse' : 'panel-expand'" />
            </span>
            <span class="nav-label">{{ sideExpanded ? t('nav.collapse') : t('nav.expand') }}</span>
          </button>
          <div class="side-version" :title="`Uniflot ${appVersion}`">
            <span class="ver-mark">Uniflot</span>
            <span class="ver-num">v{{ appVersion }}</span>
          </div>
        </footer>
      </nav>
      <div class="main-wrap">
        <main
          id="main-content"
          class="main page-enter full-bleed"
          :class="{
            'fleet-motif': isFleetView,
            'chat-main': isChatView,
          }"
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
const { density, cycleDensity, initDensity, label } = useDensity()
const { resolved, cycleTheme, initTheme } = useTheme()
const { ws, setIncidentMode, initWorkspace } = useWorkspace()
const { t, locale, toggleLocale } = useI18n()
const { markStale } = useStale()
const { expanded: sideExpanded, initNav, toggleExpanded } = useNav()
const user = useState<string | null>('user', () => null)
const role = useState<string | null>('role', () => null)
const env = useState<string | null>('env', () => null)
const railHost = useState<any>('rail-host', () => null)
const railTitle = useState('rail-title', () => 'Hôte')
const railOpen = computed(() => !!railHost.value)
const navOpen = ref(false)
const cmdOpen = ref(false)
const globalQ = ref('')
const appVersion = computed(() => String(config.public.appVersion || '0.9.0'))

const showNav = computed(() => !route.path.startsWith('/login') && !!token.value)
const isChatOnly = computed(() => role.value === 'utilisateur_chat')
const isFleetView = computed(() =>
  route.path.startsWith('/vue-ensemble')
  || route.path.startsWith('/flotte')
  || route.path.startsWith('/activite'),
)
const isChatView = computed(() => route.path === '/chat' || route.path.startsWith('/chat/'))
const roleLabel = computed(() => {
  switch (role.value) {
    case 'administrateur': return 'Administrateur'
    case 'operateur': return 'Opérateur'
    case 'utilisateur_chat': return 'Utilisateur chat'
    default: return role.value || ''
  }
})

const navGroups = computed(() => [
  {
    id: 'pilotage',
    label: t('nav.group.pilotage'),
    incident: true,
    items: [
      { to: '/vue-ensemble', label: t('nav.overview'), icon: 'overview', incident: true },
      { to: '/activite', label: t('nav.activity'), icon: 'activity', incident: true },
      { to: '/flotte', label: t('nav.fleet'), icon: 'fleet', incident: true },
    ],
  },
  {
    id: 'catalogue',
    label: t('nav.group.catalogue'),
    incident: false,
    items: [
      { to: '/modeles', label: t('nav.models'), icon: 'models', incident: false },
      { to: '/profils', label: t('nav.profiles'), icon: 'models', incident: false },
      { to: '/mcp', label: t('nav.mcp'), icon: 'mcp', incident: false },
    ],
  },
  {
    id: 'acces',
    label: t('nav.group.acces'),
    incident: false,
    items: [
      { to: '/applications', label: t('nav.apps'), icon: 'apps', incident: false },
      { to: '/presets', label: t('nav.presets'), icon: 'presets', incident: false },
    ],
  },
  {
    id: 'conformite',
    label: t('nav.group.conformite'),
    incident: true,
    items: [
      { to: '/audit', label: t('nav.audit'), icon: 'audit', incident: true },
      { to: '/chat', label: t('nav.chat'), icon: 'chat', incident: false },
      { to: '/workspace', label: t('nav.workspace'), icon: 'settings', incident: false },
    ],
  },
])

const chatOnlyLinks = computed(() => [
  { to: '/chat', label: t('nav.chat'), icon: 'chat' },
])

function pinTo(p: string) {
  if (p.startsWith('/')) return p
  return `/flotte/${p}`
}
function shortPin(p: string) {
  const s = p.replace(/^\/flotte\//, '')
  return s.length > 14 ? s.slice(0, 12) + '…' : s
}
function closeRail() {
  railHost.value = null
}
function runGlobalSearch() {
  const q = globalQ.value.trim()
  if (!q) {
    cmdOpen.value = true
    return
  }
  navigateTo(`/flotte?q=${encodeURIComponent(q)}`)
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

watch(() => route.path, () => { navOpen.value = false })

onMounted(() => {
  initDensity()
  initTheme()
  initWorkspace()
  initNav()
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
.shell { min-height: 100vh; display: flex; flex-direction: column; }
.top {
  display: flex; align-items: center; gap: var(--space-3);
  padding: var(--space-3) var(--space-5);
  background: var(--surface-raised);
  border-bottom: 1px solid var(--border);
  flex-wrap: wrap;
}
.top-search {
  display: flex; align-items: center; gap: 8px;
  flex: 1; min-width: 140px; max-width: 320px;
  padding: 6px 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--muted);
}
.top-search input {
  border: 0; background: transparent; color: var(--text);
  width: 100%; font: inherit; outline: none;
}
.user { margin-left: auto; color: var(--muted); font-size: 0.9rem; }
.top-actions { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.nav-toggle { display: none; }
.body { display: flex; flex: 1; min-height: 0; }
.shell.incident-mode .top { box-shadow: inset 0 -2px 0 var(--warn); }

.side {
  flex-shrink: 0;
  background: var(--surface-raised);
  border-right: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  min-height: 0;
  transition: width var(--duration-med) ease;
}
.side-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: var(--space-3) var(--space-2);
}
.side-foot {
  flex-shrink: 0;
  position: sticky;
  bottom: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: var(--space-2);
  border-top: 1px solid var(--border);
  background: var(--surface-raised);
}
.side-version {
  display: flex;
  align-items: baseline;
  justify-content: center;
  gap: 6px;
  padding: 4px 6px 6px;
  font-family: var(--mono);
  font-size: 0.72rem;
  color: var(--muted);
  letter-spacing: 0.02em;
}
.side.expanded .side-version { justify-content: flex-start; padding-left: 12px; }
.ver-mark { font-family: var(--font-display); font-weight: 700; color: var(--text); font-size: 0.78rem; }
.side.iconic .ver-mark { display: none; }
.ver-num { opacity: 0.9; }

.side.iconic { width: 56px; }
.side.expanded { width: 220px; }

.side.iconic .hide-iconic { display: none; }
.side.iconic .nav-item {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  margin: 0 auto;
  border-radius: var(--radius);
  color: var(--muted);
  text-decoration: none;
  border: 0;
  background: transparent;
  cursor: pointer;
  padding: 0;
}
.side.iconic .nav-ico { display: inline-flex; width: 22px; height: 22px; }
.side.iconic .nav-label {
  position: absolute;
  left: calc(100% + 10px);
  top: 50%;
  transform: translateY(-50%) translateX(-4px);
  white-space: nowrap;
  padding: 6px 10px;
  font-size: 0.82rem;
  font-weight: 600;
  color: var(--hero-fg);
  background: var(--bg-depth-1);
  border: 1px solid color-mix(in srgb, var(--accent-cyan) 35%, transparent);
  border-radius: var(--radius);
  opacity: 0;
  pointer-events: none;
  z-index: 40;
  transition: opacity var(--duration-fast) ease, transform var(--duration-fast) ease;
}
.side.iconic .nav-item:hover .nav-label,
.side.iconic .nav-item:focus-visible .nav-label {
  opacity: 1;
  transform: translateY(-50%) translateX(0);
}

.side.expanded .nav-group-label {
  display: block;
  text-align: left;
  padding: 10px 12px 4px;
}
.side.expanded .nav-item {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 10px;
  width: 100%;
  height: auto;
  margin: 0;
  padding: 8px 10px;
  border-radius: var(--radius);
  color: var(--muted);
  text-decoration: none;
  border: 0;
  background: transparent;
  cursor: pointer;
}
.side.expanded .nav-ico { display: inline-flex; width: 22px; height: 22px; flex-shrink: 0; }
.side.expanded .nav-label {
  position: static;
  transform: none;
  opacity: 1;
  pointer-events: auto;
  background: transparent;
  border: 0;
  color: inherit;
  padding: 0;
  font-size: 0.9rem;
  font-weight: 500;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.side.expanded .side-toggle .nav-label { font-size: 0.82rem; }

.nav-item:hover,
.nav-item:focus-visible {
  color: var(--accent-cyan);
  background: color-mix(in srgb, var(--accent-cyan) 10%, transparent);
  text-decoration: none;
}
.nav-item.router-link-active {
  color: var(--accent-cyan);
  background: var(--nav-active-bg);
  box-shadow: inset 3px 0 0 var(--accent-cyan);
  font-weight: 600;
}
.nav-enter .nav-item { animation: nav-fade-up 0.4s ease-out both; }
.main { flex: 1; padding: var(--space-5); min-width: 0; width: 100%; }
.main.alone { max-width: 520px; margin: 8vh auto; }
.main.chat-main { padding: 0; display: flex; flex-direction: column; }
.note { color: var(--muted); font-size: 0.9rem; }

@media (max-width: 900px) {
  .hide-sm { display: none; }
  .user { display: none; }
}
@media (max-width: 768px) {
  .nav-toggle { display: inline-flex; }
  .body { flex-direction: column; }
  .side {
    display: none;
    width: 100% !important;
    border-right: 0;
    border-bottom: 1px solid var(--border);
  }
  .side.open { display: flex; }
  .side-scroll {
    flex-direction: row;
    flex-wrap: wrap;
    justify-content: flex-start;
    gap: 6px;
    padding: var(--space-3);
  }
  .side-foot {
    flex-direction: row;
    align-items: center;
    justify-content: space-between;
    position: static;
  }
  .side .nav-item {
    width: auto !important; height: auto !important; margin: 0 !important;
    padding: 8px 10px !important; gap: 8px !important; justify-content: flex-start !important;
  }
  .side .nav-label {
    position: static !important; transform: none !important; opacity: 1 !important;
    pointer-events: auto !important; background: transparent !important; border: 0 !important;
    color: inherit !important; padding: 0 !important; font-weight: 500 !important;
  }
  .side .nav-group-label { display: block; text-align: left; width: 100%; }
  .side .ver-mark { display: inline; }
  .side .nav-item.router-link-active { box-shadow: inset 0 -2px 0 var(--accent-cyan); }
  .side-toggle { display: none; }
}
</style>
