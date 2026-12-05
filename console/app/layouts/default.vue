<template>
  <div class="shell" :class="{ 'chat-bleed': isChatView }">
    <header class="top">
      <BrandLogo
        v-if="showNav"
        size="md"
        :link-to="isChatOnly ? '/chat' : '/vue-ensemble'"
      />
      <BrandLogo v-else size="sm" :show-wordmark="true" />
      <div class="env" v-if="env">Environnement : {{ env }}</div>
      <div class="user" v-if="user">{{ user }} · {{ roleLabel }}</div>
      <button
        v-if="showNav"
        class="density btn"
        type="button"
        :aria-pressed="density === 'compact' ? 'true' : 'false'"
        :title="density === 'compact' ? 'Passer en confort' : 'Passer en compact'"
        @click="toggleDensity"
      >
        {{ density === 'compact' ? 'Confort' : 'Compact' }}
      </button>
      <button
        v-if="showNav"
        class="nav-toggle btn"
        type="button"
        aria-controls="main-nav"
        :aria-expanded="navOpen ? 'true' : 'false'"
        @click="navOpen = !navOpen"
      >
        Menu
      </button>
    </header>
    <div class="body" v-if="showNav">
      <!-- #27 — nav latérale iconique : labels au hover, actif net -->
      <nav id="main-nav" class="side nav-enter iconic" :class="{ open: navOpen }" aria-label="Navigation principale">
        <template v-if="isChatOnly">
          <NuxtLink
            v-for="item in chatOnlyLinks"
            :key="item.to"
            :to="item.to"
            class="nav-item"
            :title="item.label"
            @click="navOpen = false"
          >
            <span class="nav-ico" aria-hidden="true" v-html="item.icon" />
            <span class="nav-label">{{ item.label }}</span>
          </NuxtLink>
        </template>
        <template v-else>
          <NuxtLink
            v-for="item in mainLinks"
            :key="item.to"
            :to="item.to"
            class="nav-item"
            :title="item.label"
            @click="navOpen = false"
          >
            <span class="nav-ico" aria-hidden="true" v-html="item.icon" />
            <span class="nav-label">{{ item.label }}</span>
          </NuxtLink>
        </template>
        <button class="nav-item linkish" type="button" title="Déconnexion" @click="logout">
          <span class="nav-ico" aria-hidden="true" v-html="icons.logout" />
          <span class="nav-label">Déconnexion</span>
        </button>
      </nav>
      <main class="main" :class="{ 'fleet-motif': isFleetView, 'chat-main': isChatView }">
        <slot />
      </main>
    </div>
    <main v-else class="main alone">
      <slot />
    </main>
    <ToastHost />
  </div>
</template>

<script setup lang="ts">
const route = useRoute()
const { token, api } = useApi()
const { density, toggleDensity, initDensity } = useDensity()
const user = useState<string | null>('user', () => null)
const role = useState<string | null>('role', () => null)
const env = useState<string | null>('env', () => null)
const navOpen = ref(false)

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

const icons = {
  overview: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><circle cx="12" cy="12" r="3"/><path d="M12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6l1.4 1.4M17 17l1.4 1.4M5.6 18.4l1.4-1.4M17 7l1.4-1.4"/></svg>',
  activity: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><path d="M4 14l4-4 4 5 4-7 4 6"/><path d="M4 19h16"/></svg>',
  fleet: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><circle cx="7" cy="12" r="3"/><circle cx="17" cy="8" r="3"/><circle cx="17" cy="16" r="3"/><path d="M10 12h4M14.5 9.5l-1 3"/></svg>',
  models: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><rect x="4" y="5" width="16" height="5" rx="1"/><rect x="4" y="14" width="16" height="5" rx="1"/><path d="M8 7.5h.01M8 16.5h.01"/></svg>',
  mcp: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><path d="M8 7h8v3H8zM8 14h8v3H8z"/><path d="M12 10v4M6 8.5H4M6 15.5H4M20 8.5h-2M20 15.5h-2"/></svg>',
  apps: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><path d="M7 7h4v4H7zM13 7h4v4h-4zM7 13h4v4H7zM13 13h4v4h-4z"/></svg>',
  audit: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><path d="M8 4h8l2 3v13H6V7l2-3z"/><path d="M9 11h6M9 15h4"/></svg>',
  chat: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><path d="M5 6h14v9H9l-4 3V6z"/></svg>',
  presets: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><path d="M5 7h9M5 12h14M5 17h11"/><circle cx="17" cy="7" r="2"/><circle cx="8" cy="12" r="2"/><circle cx="14" cy="17" r="2"/></svg>',
  logout: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><path d="M10 7V5h9v14h-9v-2"/><path d="M13 12H4m0 0l3-3m-3 3l3 3"/></svg>',
}

const mainLinks = computed(() => [
  { to: '/vue-ensemble', label: 'Vue d’ensemble', icon: icons.overview },
  { to: '/activite', label: 'Activité', icon: icons.activity },
  { to: '/flotte', label: 'Flotte', icon: icons.fleet },
  { to: '/modeles', label: 'Modèles', icon: icons.models },
  { to: '/mcp', label: 'Services MCP', icon: icons.mcp },
  { to: '/applications', label: 'Applications', icon: icons.apps },
  { to: '/audit', label: 'Audit', icon: icons.audit },
  { to: '/presets', label: 'Presets IDE', icon: icons.presets },
  { to: '/chat', label: 'Chat', icon: icons.chat },
])

const chatOnlyLinks = computed(() => [
  { to: '/chat', label: 'Chat', icon: icons.chat },
])

watch(() => route.path, () => { navOpen.value = false })

onMounted(() => {
  initDensity()
})

async function logout() {
  try {
    await api('/api/admin/logout', { method: 'POST' })
  } catch { /* ignore */ }
  token.value = null
  user.value = null
  role.value = null
  navigateTo('/login')
}
</script>

<style scoped>
.shell { min-height: 100vh; display: flex; flex-direction: column; }
.top {
  display: flex; align-items: center; gap: var(--space-5);
  padding: var(--space-3) var(--space-5);
  background: var(--surface-raised);
  border-bottom: 1px solid var(--border);
}
.env { color: var(--muted); }
.user { margin-left: auto; color: var(--muted); }
.density { margin-left: 0; }
.nav-toggle { display: none; }
.body { display: flex; flex: 1; min-height: 0; }

/* #27 iconic rail */
.side.iconic {
  width: 56px;
  flex-shrink: 0;
  background: var(--surface-raised);
  border-right: 1px solid var(--border);
  padding: var(--space-3) var(--space-2);
  display: flex;
  flex-direction: column;
  gap: 4px;
  overflow: visible;
}
.nav-item {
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
.nav-ico {
  display: inline-flex;
  width: 22px;
  height: 22px;
}
.nav-ico :deep(svg) {
  width: 22px;
  height: 22px;
  display: block;
}
.nav-label {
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
  transition: opacity 0.15s ease, transform 0.15s ease;
}
.nav-item:hover,
.nav-item:focus-visible {
  color: var(--accent-cyan);
  background: color-mix(in srgb, var(--accent-cyan) 10%, transparent);
  text-decoration: none;
}
.nav-item:hover .nav-label,
.nav-item:focus-visible .nav-label {
  opacity: 1;
  transform: translateY(-50%) translateX(0);
}
.nav-item.router-link-active {
  color: var(--accent-cyan);
  background: var(--nav-active-bg);
  box-shadow: inset 3px 0 0 var(--accent-cyan);
  font-weight: 600;
}

/* #4 — fade-up nav */
.nav-enter .nav-item {
  animation: nav-fade-up 0.4s ease-out both;
}
.nav-enter .nav-item:nth-child(1) { animation-delay: 0.04s; }
.nav-enter .nav-item:nth-child(2) { animation-delay: 0.08s; }
.nav-enter .nav-item:nth-child(3) { animation-delay: 0.12s; }
.nav-enter .nav-item:nth-child(4) { animation-delay: 0.16s; }
.nav-enter .nav-item:nth-child(5) { animation-delay: 0.2s; }
.nav-enter .nav-item:nth-child(6) { animation-delay: 0.24s; }
.nav-enter .nav-item:nth-child(7) { animation-delay: 0.28s; }
.nav-enter .nav-item:nth-child(8) { animation-delay: 0.32s; }
.nav-enter .nav-item:nth-child(9) { animation-delay: 0.36s; }
.nav-enter .nav-item:nth-child(10) { animation-delay: 0.4s; }

.main { flex: 1; padding: var(--space-5); min-width: 0; }
.main.alone { max-width: 520px; margin: 8vh auto; }
.main.chat-main {
  padding: 0;
  display: flex;
  flex-direction: column;
}

@media (max-width: 768px) {
  .user { display: none; }
  .nav-toggle { display: inline-flex; }
  .density { margin-left: auto; }
  .body { flex-direction: column; }
  .side.iconic {
    display: none;
    width: 100%;
    flex-direction: row;
    flex-wrap: wrap;
    justify-content: flex-start;
    gap: 6px;
    border-right: 0;
    border-bottom: 1px solid var(--border);
    padding: var(--space-3);
    overflow: visible;
  }
  .side.iconic.open { display: flex; }
  .side.iconic .nav-item {
    width: auto;
    height: auto;
    margin: 0;
    padding: 8px 10px;
    gap: 8px;
    justify-content: flex-start;
  }
  .side.iconic .nav-label {
    position: static;
    transform: none;
    opacity: 1;
    pointer-events: auto;
    background: transparent;
    border: 0;
    color: inherit;
    padding: 0;
    font-weight: 500;
  }
  .side.iconic .nav-item.router-link-active {
    box-shadow: inset 0 -2px 0 var(--accent-cyan);
  }
  /* #28 chat full-bleed on mobile */
  .shell.chat-bleed .main.chat-main {
    padding: 0;
  }
}
</style>
