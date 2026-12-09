<template>
  <div class="shell" :class="{ 'chat-bleed': isChatView, 'incident-mode': ws.incidentMode }">
    <a class="skip-link" href="#main-content">Aller au contenu</a>
    <UfStaleBanner :on-retry="retryStale" />
    <header v-if="showNav" class="top">
      <div class="brand-nav">
        <NuxtLink class="brand" :to="isChatOnly ? '/chat' : '/dependances'" :title="`Uniflot ${appVersion}`">
          <span class="brand-dot" aria-hidden="true" />
          <span class="brand-name">Uniflot</span>
        </NuxtLink>
        <nav id="main-nav" class="primary-nav" aria-label="Navigation principale">
          <NuxtLink
            v-for="item in primaryNav"
            :key="item.to"
            :to="item.to"
            class="nav-link"
            :class="{ 'is-active': isActive(item.to) }"
          >
            {{ item.label }}
          </NuxtLink>
        </nav>
      </div>
      <div class="top-actions">
        <NuxtLink
          v-for="item in secondaryNav"
          :key="item.to"
          :to="item.to"
          class="nav-link quiet"
          :class="{ 'is-active': isActive(item.to) }"
        >
          {{ item.label }}
        </NuxtLink>
        <UfEnvChip v-if="env" :env="env" />
        <span v-if="user" class="user">{{ user }}</span>
        <button
          v-if="!isChatOnly"
          class="btn incident-pill"
          type="button"
          :aria-pressed="ws.incidentMode ? 'true' : 'false'"
          :title="t('top.incident')"
          @click="setIncidentMode(!ws.incidentMode)"
        >
          <span class="incident-dot" aria-hidden="true" />
          {{ ws.incidentMode ? 'Mode incident actif · Quitter' : 'Mode incident' }}
        </button>
        <button class="btn btn-ghost" type="button" :title="t('top.command')" @click="cmdOpen = true">
          ⌘K
        </button>
        <button class="btn btn-ghost" type="button" title="Langue" @click="toggleLocale">
          {{ locale.toUpperCase() }}
        </button>
        <button class="btn btn-ghost" type="button" :title="t('nav.logout')" @click="logout">
          {{ t('nav.logout') }}
        </button>
      </div>
    </header>
    <div class="body" v-if="showNav">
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
const appVersion = computed(() => String(config.public.appVersion || '0.9.1'))

const showNav = computed(() => !route.path.startsWith('/login') && !!token.value)
const isChatOnly = computed(() => role.value === 'utilisateur_chat')
const isFleetView = computed(() =>
  route.path.startsWith('/vue-ensemble')
  || route.path.startsWith('/flotte')
  || route.path.startsWith('/activite'),
)
const isChatView = computed(() => route.path === '/chat' || route.path.startsWith('/chat/'))

const primaryNav = computed(() => {
  if (isChatOnly.value) return [{ to: '/chat', label: t('nav.chat') }]
  return [
    { to: '/dependances', label: t('nav.deps') },
    { to: '/assistant', label: t('nav.assistant') },
    { to: '/applications', label: t('nav.keys') },
    { to: '/integration', label: t('nav.integration') },
  ]
})

const secondaryNav = computed(() => {
  if (isChatOnly.value) return []
  return [
    { to: '/profils', label: t('nav.profiles') },
    { to: '/chat', label: t('nav.chat') },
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
.shell { min-height: 100vh; display: flex; flex-direction: column; background: var(--bg); }
.top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  padding: 16px 32px;
  background: var(--bg);
  border-bottom: 1px solid var(--border);
  flex-wrap: wrap;
}
.brand-nav { display: flex; align-items: center; gap: 32px; min-width: 0; }
.brand {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--text);
  text-decoration: none;
}
.brand:hover { text-decoration: none; }
.brand-dot {
  width: 12px;
  height: 12px;
  border-radius: 9999px;
  background: var(--accent);
  flex-shrink: 0;
}
.brand-name {
  font-family: var(--font-display);
  font-size: 20px;
  line-height: 26px;
  letter-spacing: -0.1px;
}
.primary-nav { display: flex; align-items: center; gap: 24px; flex-wrap: wrap; }
.nav-link {
  color: var(--muted);
  text-decoration: none;
  font-weight: 600;
  font-size: 14px;
  line-height: 18px;
  padding-bottom: 2px;
  border-bottom: 2px solid transparent;
}
.nav-link:hover { color: var(--text); text-decoration: none; }
.nav-link.is-active {
  color: var(--accent);
  border-bottom-color: var(--accent);
}
.nav-link.quiet { font-weight: 500; }
.top-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-left: auto; }
.user { color: var(--muted); font-size: 13px; }
.incident-pill {
  background: var(--danger-soft);
  color: var(--on-error-container);
  border-color: var(--err);
}
.incident-dot {
  width: 8px;
  height: 8px;
  border-radius: 9999px;
  background: var(--err);
}
.incident-pill[aria-pressed="true"] {
  background: var(--err);
  color: #fff;
  border-color: var(--err);
}
.incident-pill[aria-pressed="true"] .incident-dot { background: #fff; }
.body { display: flex; flex: 1; min-height: 0; }
.shell.incident-mode .top { box-shadow: inset 0 -2px 0 var(--err); }
.main { flex: 1; padding: 32px; min-width: 0; width: 100%; }
.main.alone { max-width: 520px; margin: 8vh auto; }
.main.chat-main { padding: 0; display: flex; flex-direction: column; }
.note { color: var(--muted); font-size: 0.9rem; }

@media (max-width: 900px) {
  .top { padding: 12px 16px; gap: 12px; }
  .brand-nav { gap: 16px; }
  .user { display: none; }
  .main { padding: 16px; }
}
</style>
