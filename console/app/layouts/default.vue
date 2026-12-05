<template>
  <div class="shell">
    <header class="top">
      <div class="brand display">Uniflot</div>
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
      <nav id="main-nav" class="side nav-enter" :class="{ open: navOpen }" aria-label="Navigation principale">
        <template v-if="isChatOnly">
          <NuxtLink to="/chat" @click="navOpen = false">Chat</NuxtLink>
        </template>
        <template v-else>
          <NuxtLink to="/vue-ensemble" @click="navOpen = false">Vue d’ensemble</NuxtLink>
          <NuxtLink to="/activite" @click="navOpen = false">Activité</NuxtLink>
          <NuxtLink to="/flotte" @click="navOpen = false">Flotte</NuxtLink>
          <NuxtLink to="/modeles" @click="navOpen = false">Modèles</NuxtLink>
          <NuxtLink to="/mcp" @click="navOpen = false">Services MCP</NuxtLink>
          <NuxtLink to="/applications" @click="navOpen = false">Applications</NuxtLink>
          <NuxtLink to="/audit" @click="navOpen = false">Audit</NuxtLink>
          <NuxtLink to="/chat" @click="navOpen = false">Chat</NuxtLink>
        </template>
        <button class="linkish" type="button" @click="logout">Déconnexion</button>
      </nav>
      <main class="main" :class="{ 'fleet-motif': isFleetView }">
        <slot />
      </main>
    </div>
    <main v-else class="main alone">
      <slot />
    </main>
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
const roleLabel = computed(() => {
  switch (role.value) {
    case 'administrateur': return 'Administrateur'
    case 'operateur': return 'Opérateur'
    case 'utilisateur_chat': return 'Utilisateur chat'
    default: return role.value || ''
  }
})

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
.brand {
  font-size: 1.35rem;
  color: var(--bg-depth-1);
}
.env { color: var(--muted); }
.user { margin-left: auto; color: var(--muted); }
.density { margin-left: 0; }
.nav-toggle { display: none; }
.body { display: flex; flex: 1; min-height: 0; }
.side {
  width: 200px; flex-shrink: 0; background: var(--surface-raised);
  border-right: 1px solid var(--border); padding: var(--space-4);
  display: flex; flex-direction: column; gap: var(--space-1);
}
.side a, .side .linkish {
  padding: var(--space-2) 10px; border-radius: var(--radius); color: var(--text); text-decoration: none;
  border: 0; background: transparent; text-align: left; cursor: pointer;
}
.side a.router-link-active {
  background: var(--nav-active-bg);
  color: var(--accent-cyan);
  font-weight: 600;
}

/* #4 — fade-up nav */
.nav-enter a,
.nav-enter .linkish {
  animation: nav-fade-up 0.4s ease-out both;
}
.nav-enter a:nth-child(1), .nav-enter > *:nth-child(1) { animation-delay: 0.04s; }
.nav-enter a:nth-child(2), .nav-enter > *:nth-child(2) { animation-delay: 0.08s; }
.nav-enter a:nth-child(3), .nav-enter > *:nth-child(3) { animation-delay: 0.12s; }
.nav-enter a:nth-child(4), .nav-enter > *:nth-child(4) { animation-delay: 0.16s; }
.nav-enter a:nth-child(5), .nav-enter > *:nth-child(5) { animation-delay: 0.2s; }
.nav-enter a:nth-child(6), .nav-enter > *:nth-child(6) { animation-delay: 0.24s; }
.nav-enter a:nth-child(7), .nav-enter > *:nth-child(7) { animation-delay: 0.28s; }
.nav-enter a:nth-child(8), .nav-enter > *:nth-child(8) { animation-delay: 0.32s; }
.nav-enter a:nth-child(9), .nav-enter > *:nth-child(9) { animation-delay: 0.36s; }

.main { flex: 1; padding: var(--space-5); min-width: 0; }
.main.alone { max-width: 520px; margin: 8vh auto; }
@media (max-width: 768px) {
  .user { display: none; }
  .nav-toggle { display: inline-flex; }
  .density { margin-left: auto; }
  .body { flex-direction: column; }
  .side {
    display: none; width: 100%; flex-direction: row; flex-wrap: wrap;
    border-right: 0; border-bottom: 1px solid var(--border);
  }
  .side.open { display: flex; }
}
</style>
