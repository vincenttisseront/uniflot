<template>
  <div class="shell">
    <header class="top">
      <div class="brand">Uniflot</div>
      <div class="env" v-if="env">Environnement : {{ env }}</div>
      <div class="user" v-if="user">{{ user }} · {{ roleLabel }}</div>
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
      <nav id="main-nav" class="side" :class="{ open: navOpen }" aria-label="Navigation principale">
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
      <main class="main">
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
const user = useState<string | null>('user', () => null)
const role = useState<string | null>('role', () => null)
const env = useState<string | null>('env', () => null)
const navOpen = ref(false)

const showNav = computed(() => !route.path.startsWith('/login') && !!token.value)
const isChatOnly = computed(() => role.value === 'utilisateur_chat')
const roleLabel = computed(() => {
  switch (role.value) {
    case 'administrateur': return 'Administrateur'
    case 'operateur': return 'Opérateur'
    case 'utilisateur_chat': return 'Utilisateur chat'
    default: return role.value || ''
  }
})

watch(() => route.path, () => { navOpen.value = false })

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
  padding: 12px 20px; background: var(--surface); border-bottom: 1px solid var(--border);
}
.brand { font-weight: 700; font-size: 1.15rem; letter-spacing: 0.01em; }
.env { color: var(--muted); }
.user { margin-left: auto; color: var(--muted); }
.nav-toggle { display: none; }
.body { display: flex; flex: 1; min-height: 0; }
.side {
  width: 200px; flex-shrink: 0; background: var(--surface);
  border-right: 1px solid var(--border); padding: var(--space-4);
  display: flex; flex-direction: column; gap: 4px;
}
.side a, .side .linkish {
  padding: 8px 10px; border-radius: var(--radius); color: var(--text); text-decoration: none;
  border: 0; background: transparent; text-align: left; cursor: pointer;
}
.side a.router-link-active { background: #e8f0fe; color: var(--accent); font-weight: 600; }
.main { flex: 1; padding: var(--space-5); min-width: 0; }
.main.alone { max-width: 520px; margin: 8vh auto; }
@media (max-width: 768px) {
  .nav-toggle { display: inline-flex; margin-left: 8px; }
  .body { flex-direction: column; }
  .side {
    display: none; width: 100%; flex-direction: row; flex-wrap: wrap;
    border-right: 0; border-bottom: 1px solid var(--border);
  }
  .side.open { display: flex; }
}
@media (prefers-reduced-motion: reduce) {
  * { transition: none !important; animation: none !important; }
}
</style>
