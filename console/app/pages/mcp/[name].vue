<template>
  <div>
    <p><NuxtLink to="/mcp">← Services MCP</NuxtLink></p>
    <h1>Service MCP <span class="mono">{{ name }}</span></h1>
    <p v-if="error" class="error-box">{{ error }}</p>
    <div v-if="detail" class="panel">
      <dl class="grid">
        <dt>Adresse cliente</dt>
        <dd>
          <code class="mono">{{ detail.client_url }}</code>
          <button class="btn" type="button" @click="copy(detail.client_url)">Copier</button>
        </dd>
        <dt>URL flotte</dt>
        <dd>
          <code class="mono">{{ detail.fleet_url }}</code>
          <button class="btn" type="button" @click="copy(detail.fleet_url)">Copier</button>
        </dd>
        <dt>Version testée</dt>
        <dd class="mono">{{ detail.protocol_version }} (révision validée : {{ detail.protocol_tested }})</dd>
        <dt>État</dt>
        <dd>
          <span class="badge" :class="detail.reachable ? 'badge-ok' : 'badge-err'">
            {{ detail.reachable ? 'Service joignable' : detail.health_label }}
          </span>
        </dd>
        <dt>Circuit breaker</dt>
        <dd class="breaker-dd">
          <div
            class="breaker-gauge"
            :data-state="breakerState"
            role="img"
            :aria-label="`Breaker : ${breakerLabel}`"
          >
            <div class="breaker-dial">
              <span class="breaker-needle" />
            </div>
            <span class="breaker-label">{{ breakerLabel }}</span>
          </div>
          <span class="note"> · Échecs consécutifs : {{ detail.consecutive_fail || 0 }}</span>
          <span v-if="detail.suspended_until" class="note"> · jusqu’à {{ formatTime(detail.suspended_until) }}</span>
        </dd>
      </dl>
      <p class="note">{{ detail.tools_note }}</p>
      <h2>Outils</h2>
      <ul v-if="detail.tools?.length">
        <li v-for="t in detail.tools" :key="t.name">
          <span class="mono">{{ t.name }}</span> — {{ t.description }}
        </li>
      </ul>
      <p v-else>Aucun outil listé.</p>
    </div>
  </div>
</template>

<script setup lang="ts">
const route = useRoute()
const name = computed(() => String(route.params.name || ''))
const { api } = useApi()
const detail = ref<any>(null)
const error = ref('')

const breakerState = computed(() => {
  if (!detail.value) return 'closed'
  if (detail.value.breaker_open) return 'open'
  if ((detail.value.consecutive_fail || 0) > 0) return 'half'
  return 'closed'
})

const breakerLabel = computed(() => {
  if (breakerState.value === 'open') return 'open'
  if (breakerState.value === 'half') return 'half'
  return 'closed'
})

function formatTime(v?: string) {
  if (!v) return '—'
  try {
    return new Date(v).toLocaleString('fr-FR', { timeZone: 'Europe/Paris' }) + ' (Europe/Paris)'
  } catch {
    return v
  }
}

async function load() {
  error.value = ''
  try {
    detail.value = await api(`/api/admin/mcp/${encodeURIComponent(name.value)}`)
  } catch (e: any) {
    error.value = e?.message || 'Chargement impossible'
  }
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    /* ignore */
  }
}

onMounted(load)
watch(name, load)
</script>

<style scoped>
.grid { display: grid; grid-template-columns: 160px 1fr; gap: 8px 16px; }
.grid dt { color: var(--muted); }
.note { color: var(--muted); }
.btn { margin-left: 8px; }
.breaker-dd {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
</style>
