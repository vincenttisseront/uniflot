<template>
  <div class="shell">
    <header class="top">
      <div class="brand">Uniflot</div>
      <div class="env" v-if="env">Environnement : {{ env }}</div>
      <div class="user" v-if="user">{{ user }} · {{ role }}</div>
    </header>
    <div class="body" v-if="showNav">
      <nav class="side" aria-label="Navigation principale">
        <NuxtLink to="/vue-ensemble">Vue d’ensemble</NuxtLink>
        <NuxtLink to="/flotte">Flotte</NuxtLink>
        <span class="soon" title="Lot ultérieur">Modèles</span>
        <span class="soon" title="Lot ultérieur">MCP</span>
        <span class="soon" title="Lot ultérieur">Applis</span>
        <span class="soon" title="Lot ultérieur">Chat</span>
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
const { token } = useApi()
const user = useState<string | null>('user', () => null)
const role = useState<string | null>('role', () => null)
const env = useState<string | null>('env', () => null)

const showNav = computed(() => route.path !== '/login' && !!token.value)

function logout() {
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
.body { display: flex; flex: 1; min-height: 0; }
.side {
  width: 200px; flex-shrink: 0; background: var(--surface);
  border-right: 1px solid var(--border); padding: var(--space-4);
  display: flex; flex-direction: column; gap: 4px;
}
.side a, .side .soon, .side .linkish {
  padding: 8px 10px; border-radius: var(--radius); color: var(--text); text-decoration: none;
  border: 0; background: transparent; text-align: left; cursor: pointer;
}
.side a.router-link-active { background: #e8f0fe; color: var(--accent); font-weight: 600; }
.side .soon { color: var(--muted); cursor: default; }
.main { flex: 1; padding: var(--space-5); }
.main.alone { max-width: 420px; margin: 10vh auto; }
@media (max-width: 768px) {
  .body { flex-direction: column; }
  .side { width: 100%; flex-direction: row; flex-wrap: wrap; border-right: 0; border-bottom: 1px solid var(--border); }
}
</style>
