<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'MCP' }]" />
    <h1 class="display">Services MCP</h1>
    <p class="meta">
      Dernière actualisation : {{ formatTime(data?.refreshed_at) }}
      · Protocole testé : <span class="mono">{{ data?.protocol_tested }}</span>
    </p>
    <div class="panel fleet-box">
      <strong>URL MCP flotte</strong>
      <div class="fleet-row">
        <code class="mono url">{{ data?.fleet_url || '—' }}</code>
        <UfCopyButton v-if="data?.fleet_url" :text="data.fleet_url" label="Copier" />
      </div>
      <p class="hint">{{ data?.acl_note }}</p>
    </div>
    <p class="note" v-if="data?.protocol_note">{{ data.protocol_note }}</p>
    <p class="note">{{ data?.tools_on_refresh }}</p>

    <div class="filters">
      <button class="btn" type="button" :disabled="busy" @click="load(false)">Actualiser l’état</button>
      <button class="btn btn-primary" type="button" :disabled="busy" @click="load(true)">
        Rafraîchir la liste des outils
      </button>
    </div>
    <p v-if="error" class="error-box">{{ error }}</p>

    <!-- #21 — circuit breaker gauges per MCP backend -->
    <section class="breaker-row" v-if="data?.services?.length" aria-labelledby="breaker-title">
      <h2 id="breaker-title">Circuit breakers</h2>
      <p class="hint">Jauge animée open / half / closed par backend MCP.</p>
      <div class="breaker-grid">
        <div v-for="s in data.services" :key="s.service_id" class="breaker-card">
          <NuxtLink :to="`/mcp/${s.name}`" class="mono svc-link">{{ s.name }}</NuxtLink>
          <div
            class="breaker-gauge"
            :data-state="breakerState(s)"
            :title="breakerTitle(s)"
            role="img"
            :aria-label="`Breaker ${s.name} : ${breakerLabel(s)}`"
          >
            <div class="breaker-dial">
              <span class="breaker-needle" />
            </div>
            <span class="breaker-label">{{ breakerLabel(s) }}</span>
          </div>
          <span class="badge" :class="s.reachable ? 'badge-ok' : 'badge-err'">
            {{ s.reachable ? 'Joignable' : s.health_label }}
          </span>
          <span v-if="s.consecutive_failures" class="fail-note mono">
            {{ s.consecutive_failures }} échec{{ s.consecutive_failures > 1 ? 's' : '' }}
          </span>
        </div>
      </div>
    </section>

    <!-- #20 — catalogue MCP interactif : tool = unité d’action (cartes OK) -->
    <section class="catalog" aria-labelledby="mcp-catalog-title">
      <h2 id="mcp-catalog-title">Catalogue d’outils</h2>
      <p class="hint">Chaque carte est un outil — action unitaire (copier le nom, ouvrir le service).</p>

      <div v-if="toolCards.length" class="tool-grid">
        <article
          v-for="t in toolCards"
          :key="t.key"
          class="tool-card"
          :class="{ active: activeTool === t.key, 'read-only': t.read_only }"
          @click="selectTool(t)"
          @keydown.enter.prevent="selectTool(t)"
          tabindex="0"
          role="button"
          :aria-pressed="activeTool === t.key ? 'true' : 'false'"
        >
          <header class="tool-head">
            <h3 class="mono">{{ t.name }}</h3>
            <span v-if="t.read_only" class="badge badge-ok">lecture seule</span>
          </header>
          <p class="tool-desc">{{ t.description || 'Sans description.' }}</p>
          <footer class="tool-foot">
            <span class="svc mono">{{ t.service }}</span>
            <div class="tool-actions" @click.stop>
              <button class="btn btn-copy" type="button" @click="copy(t.name)">Copier le nom</button>
              <NuxtLink class="btn" :to="`/mcp/${t.service}`">Service</NuxtLink>
            </div>
          </footer>
          <div v-if="activeTool === t.key" class="tool-panel" @click.stop>
            <p class="mono invoke">outil <strong>{{ t.name }}</strong> · service <strong>{{ t.service }}</strong></p>
            <p class="hint">Unité d’action ACL : autorisez ce nom dans les scopes clé cliente.</p>
            <div class="tool-actions">
              <button class="btn btn-primary" type="button" @click="copy(t.aclName)">Copier pour ACL</button>
              <button class="btn" type="button" @click="copy(t.client_url)">Copier URL cliente</button>
            </div>
          </div>
        </article>
      </div>

      <div v-else class="panel empty-catalog">
        <p v-if="busy">Chargement des outils…</p>
        <p v-else-if="data?.services?.length">
          Aucun outil listé. Rafraîchissez la liste des outils, ou vérifiez les droits / breaker.
        </p>
        <p v-else>Aucun service MCP enregistré.</p>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
type Tool = { name: string; description: string; read_only: boolean }
type McpRow = {
  service_id: string
  name: string
  client_url: string
  fleet_url: string
  protocol_version: string
  health: string
  health_label: string
  reachable: boolean
  breaker_open: boolean
  consecutive_failures: number
  suspended_until?: string
  tools: Tool[]
  tools_note: string
}
type McpList = {
  refreshed_at: string
  fleet_url: string
  acl_note: string
  protocol_tested: string
  protocol_note: string
  tools_on_refresh: string
  services: McpRow[]
}
type ToolCard = {
  key: string
  name: string
  description: string
  read_only: boolean
  service: string
  client_url: string
  aclName: string
}
type BreakerState = 'open' | 'half' | 'closed'

const { api } = useApi()
const data = ref<McpList | null>(null)
const busy = ref(false)
const error = ref('')
const activeTool = ref('')

const toolCards = computed<ToolCard[]>(() => {
  const out: ToolCard[] = []
  for (const s of data.value?.services || []) {
    for (const t of s.tools || []) {
      const aclName = t.name.includes('.') ? t.name : `${s.name}.${t.name}`
      out.push({
        key: `${s.name}::${t.name}`,
        name: t.name,
        description: t.description,
        read_only: t.read_only,
        service: s.name,
        client_url: s.client_url,
        aclName,
      })
    }
  }
  return out
})

function breakerState(s: { breaker_open: boolean; consecutive_failures: number }): BreakerState {
  if (s.breaker_open) return 'open'
  if ((s.consecutive_failures || 0) > 0) return 'half'
  return 'closed'
}

function breakerLabel(s: { breaker_open: boolean; consecutive_failures: number }) {
  const st = breakerState(s)
  if (st === 'open') return 'open'
  if (st === 'half') return 'half'
  return 'closed'
}

function breakerTitle(s: McpRow) {
  const st = breakerState(s)
  if (st === 'open' && s.suspended_until) {
    return `Ouvert jusqu’à ${formatTime(s.suspended_until)}`
  }
  if (st === 'half') return `Semi-ouvert — ${s.consecutive_failures} échec(s) consécutif(s)`
  return 'Fermé — backend joignable'
}

function selectTool(t: ToolCard) {
  activeTool.value = activeTool.value === t.key ? '' : t.key
}

async function load(withTools: boolean) {
  busy.value = true
  error.value = ''
  try {
    const q = withTools ? '?refresh=1' : ''
    data.value = await api<McpList>(`/api/admin/mcp${q}`)
  } catch (e: any) {
    error.value = e?.message || 'Chargement impossible'
  } finally {
    busy.value = false
  }
}

function formatTime(v?: string) {
  if (!v) return '—'
  try {
    return new Date(v).toLocaleString('fr-FR', { timeZone: 'Europe/Paris' }) + ' (Europe/Paris)'
  } catch {
    return v
  }
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    /* ignore */
  }
}

onMounted(() => load(true))
</script>

<style scoped>
.display { font-family: var(--font-display); font-size: 1.75rem; margin: 0 0 4px; }
.meta { color: var(--muted); margin-top: 0; }
.note { color: var(--muted); font-size: 0.92rem; }
.fleet-box { margin: var(--space-4) 0; }
.fleet-row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-top: 6px; }
.filters { display: flex; gap: var(--space-2); margin: var(--space-4) 0; flex-wrap: wrap; }
.url { word-break: break-all; }
.btn-copy { padding: 4px 8px; font-size: 0.85rem; }
.hint { color: var(--muted); font-size: 0.85rem; margin-top: 4px; }

.breaker-row { margin-bottom: var(--space-5); }
.breaker-row h2 { margin: 0 0 4px; font-size: 1.1rem; }
.breaker-grid {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
  margin-top: var(--space-3);
}
.breaker-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: var(--space-3) var(--space-4);
  border: 1px solid var(--border);
  background: var(--surface-raised);
  min-width: 120px;
}
.svc-link { font-size: 0.9rem; }
.fail-note { font-size: 0.75rem; color: var(--warn); }

.catalog h2 {
  margin: 0 0 4px;
  font-size: 1.1rem;
}

.tool-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: var(--space-3);
  margin-top: var(--space-3);
}

.tool-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: var(--space-3);
  border: 1px solid var(--border);
  border-left: 3px solid color-mix(in srgb, var(--accent-cyan) 55%, var(--border));
  background: var(--surface-raised);
  cursor: pointer;
  transition: border-color 0.2s ease, transform 0.2s ease;
  animation: tool-rise 0.4s ease-out both;
}
.tool-card:nth-child(2) { animation-delay: 0.04s; }
.tool-card:nth-child(3) { animation-delay: 0.08s; }
.tool-card:nth-child(4) { animation-delay: 0.12s; }
.tool-card:nth-child(5) { animation-delay: 0.16s; }
.tool-card:hover {
  border-color: color-mix(in srgb, var(--accent-cyan) 40%, var(--border));
  transform: translateY(-1px);
}
.tool-card.active {
  border-color: var(--accent);
  border-left-color: var(--accent);
  background: color-mix(in srgb, var(--accent) 6%, var(--surface-raised));
}
.tool-card.read-only {
  border-left-color: var(--ok);
}
.tool-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.tool-head h3 {
  margin: 0;
  font-size: 0.98rem;
  word-break: break-all;
}
.tool-desc {
  margin: 0;
  color: var(--muted);
  font-size: 0.9rem;
  flex: 1;
}
.tool-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.svc { font-size: 0.8rem; color: var(--muted); }
.tool-actions { display: flex; gap: 6px; flex-wrap: wrap; }
.tool-panel {
  margin-top: 4px;
  padding-top: var(--space-3);
  border-top: 1px dashed var(--border);
  animation: panel-in 0.25s ease-out;
}
.invoke { font-size: 0.85rem; margin: 0 0 6px; }
.empty-catalog { color: var(--muted); }

@keyframes tool-rise {
  from { opacity: 0; transform: translateY(8px); }
  to { opacity: 1; transform: translateY(0); }
}
@keyframes panel-in {
  from { opacity: 0; transform: translateY(4px); }
  to { opacity: 1; transform: translateY(0); }
}
@media (prefers-reduced-motion: reduce) {
  .tool-card, .tool-panel { animation: none; }
  .tool-card:hover { transform: none; }
}
</style>
