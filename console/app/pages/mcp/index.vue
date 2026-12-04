<template>
  <div>
    <h1>Services MCP</h1>
    <p class="meta">
      Dernière actualisation : {{ formatTime(data?.refreshed_at) }}
      · Protocole testé : <span class="mono">{{ data?.protocol_tested }}</span>
    </p>
    <div class="panel fleet-box">
      <strong>URL MCP flotte</strong>
      <div class="fleet-row">
        <code class="mono url">{{ data?.fleet_url || '—' }}</code>
        <button class="btn btn-copy" type="button" :disabled="!data?.fleet_url" @click="copy(data?.fleet_url || '')">Copier</button>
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

    <div class="panel table-wrap">
      <table class="table">
        <thead>
          <tr>
            <th>Service</th>
            <th>Adresse cliente</th>
            <th>Version</th>
            <th>Joignable</th>
            <th>Breaker</th>
            <th>Outils (selon droits clients)</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="s in data?.services || []" :key="s.service_id">
            <td>
              <NuxtLink :to="`/mcp/${s.name}`" class="mono">{{ s.name }}</NuxtLink>
            </td>
            <td>
              <code class="mono url">{{ s.client_url }}</code>
              <button class="btn btn-copy" type="button" @click="copy(s.client_url)">Copier</button>
            </td>
            <td class="mono">{{ s.protocol_version }}</td>
            <td>
              <span class="badge" :class="s.reachable ? 'badge-ok' : 'badge-err'">
                {{ s.reachable ? 'Service joignable' : s.health_label }}
              </span>
              <div class="hint">Distinct de « appel autorisé » (droits de la clé cliente).</div>
            </td>
            <td>
              <span class="badge" :class="s.breaker_open ? 'badge-err' : 'badge-ok'">
                {{ s.breaker_open ? 'Ouvert' : 'Fermé' }}
              </span>
              <div class="hint">Échecs consécutifs : {{ s.consecutive_failures }}</div>
              <div class="hint" v-if="s.suspended_until">Jusqu’à {{ formatTime(s.suspended_until) }}</div>
            </td>
            <td>
              <ul v-if="s.tools?.length" class="tools">
                <li v-for="t in s.tools" :key="t.name">
                  <span class="mono">{{ t.name }}</span>
                  <span v-if="t.read_only" class="badge badge-ok">lecture seule</span>
                  — {{ t.description }}
                </li>
              </ul>
              <p v-else class="hint">{{ s.tools_note }}</p>
            </td>
          </tr>
          <tr v-if="!(data?.services?.length)">
            <td colspan="6">Aucun service MCP enregistré.</td>
          </tr>
        </tbody>
      </table>
    </div>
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

const { api } = useApi()
const data = ref<McpList | null>(null)
const busy = ref(false)
const error = ref('')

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
.meta { color: var(--muted); margin-top: -8px; }
.note { color: var(--muted); font-size: 0.92rem; }
.fleet-box { margin: var(--space-4) 0; }
.fleet-row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-top: 6px; }
.filters { display: flex; gap: var(--space-2); margin: var(--space-4) 0; flex-wrap: wrap; }
.url { word-break: break-all; }
.btn-copy { margin-left: 8px; padding: 4px 8px; font-size: 0.85rem; }
.hint { color: var(--muted); font-size: 0.85rem; margin-top: 4px; }
.tools { margin: 0; padding-left: 1.1rem; }
.table-wrap { overflow-x: auto; }
</style>
