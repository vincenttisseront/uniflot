<template>
  <div class="integration-page">
    <header class="presets-hero" aria-label="Intégration API">
      <UfBreadcrumb :crumbs="[{ label: 'Assistant', to: '/assistant' }, { label: 'Intégration API' }]" />
      <UfLinkPath :segments="pathSegments" />
      <h1 class="display hero-title">Intégration API</h1>
      <p class="lead">Le client envoie toujours le modèle logique « auto ». Il ne voit jamais le vrai modèle ni le serveur.</p>
      <code class="hero-code mono" aria-label="URL de base">{{ origin || '…' }}</code>
      <p class="sdk-note">
        Le SDK OpenAI utilise un <span class="mono">base_url</span> qui se termine par <span class="mono">/v1</span>
        — <span class="mono">{{ openaiBase }}</span>
      </p>
      <div class="hero-actions">
        <UfCopyButton v-if="origin" :text="origin" label="Copier l’URL" primary />
        <UfCopyButton :text="openaiBase" label="Copier …/v1" />
      </div>
    </header>

    <section class="panel model-panel" aria-labelledby="model-title">
      <h2 id="model-title">Application</h2>
      <label>
        Clé
        <select v-model="selectedKeyId">
          <option value="">Choisir une application</option>
          <option v-for="key in keys" :key="key.id" :value="key.id">{{ key.label }}</option>
        </select>
      </label>
      <p>Envoyez <strong class="mono">{{ modelName }}</strong>. IP acceptées : <span class="mono">{{ cidrText }}</span>.</p>
    </section>

    <section class="ide-mockups" aria-label="Exemples d’appel">
      <article class="ide-mock" aria-labelledby="ex-chat">
        <div class="ide-chrome">
          <div class="dots" aria-hidden="true"><span /><span /><span /></div>
          <strong id="ex-chat">curl · POST /v1/chat/completions</strong>
        </div>
        <div class="ide-body">
          <pre class="mono ide-json">{{ curlChat }}</pre>
        </div>
        <div class="ide-actions">
          <UfCopyButton :text="curlChat" label="Copier" />
        </div>
      </article>

      <article class="ide-mock" aria-labelledby="ex-models">
        <div class="ide-chrome">
          <div class="dots" aria-hidden="true"><span /><span /><span /></div>
          <strong id="ex-models">curl · GET /v1/models</strong>
        </div>
        <div class="ide-body">
          <pre class="mono ide-json">{{ curlModels }}</pre>
        </div>
        <div class="ide-actions">
          <UfCopyButton :text="curlModels" label="Copier" />
        </div>
      </article>

      <article class="ide-mock" aria-labelledby="ex-py">
        <div class="ide-chrome">
          <div class="dots" aria-hidden="true"><span /><span /><span /></div>
          <strong id="ex-py">Python</strong>
        </div>
        <div class="ide-body">
          <pre class="mono ide-json">{{ pythonSnippet }}</pre>
        </div>
        <div class="ide-actions">
          <UfCopyButton :text="pythonSnippet" label="Copier" />
        </div>
      </article>

      <article class="ide-mock" aria-labelledby="ex-ts">
        <div class="ide-chrome">
          <div class="dots" aria-hidden="true"><span /><span /><span /></div>
          <strong id="ex-ts">TypeScript</strong>
        </div>
        <div class="ide-body">
          <pre class="mono ide-json">{{ tsSnippet }}</pre>
        </div>
        <div class="ide-actions">
          <UfCopyButton :text="tsSnippet" label="Copier" />
        </div>
      </article>

      <article class="ide-mock" aria-labelledby="ex-ide">
        <div class="ide-chrome">
          <div class="dots" aria-hidden="true"><span /><span /><span /></div>
          <strong id="ex-ide">Cursor et Continue</strong>
        </div>
        <div class="ide-body">
          <pre class="mono ide-json">{{ ideSnippet }}</pre>
        </div>
        <div class="ide-actions">
          <UfCopyButton :text="ideSnippet" label="Copier" />
        </div>
      </article>
    </section>

    <form class="panel access" @submit.prevent="lookup">
      <h2>Chemin d’un request_id</h2>
      <p>Réservé à l’opérateur. Le client ne reçoit que le nom logique.</p>
      <label>
        request_id
        <input v-model="requestId" type="text" autocomplete="off" spellcheck="false" />
      </label>
      <button class="btn" type="submit">Ouvrir</button>
      <p v-if="trace">
        {{ trace.logical_model || 'nom logique inconnu' }}
        <template v-if="trace.host"> → {{ trace.host }}</template>
        <template v-if="trace.failover"> · bascule avant le premier token</template>
        <NuxtLink :to="`/dependances?request=${encodeURIComponent(requestId)}`">Voir sur la carte</NuxtLink>
      </p>
    </form>

    <section class="panel access" aria-labelledby="access-title">
      <h2 id="access-title">Clé d’application</h2>
      <p>L’allowlist IP se règle par clé d’application. Placeholder des exemples : <span class="mono">$UNIFLOT_API_KEY</span>.</p>
      <p class="actions">
        <NuxtLink class="btn btn-primary" to="/applications">Applications</NuxtLink>
        <NuxtLink class="btn" to="/assistant">Assistant</NuxtLink>
      </p>
    </section>
  </div>
</template>

<script setup lang="ts">
const route = useRoute()
const { api } = useApi()
const modelName = ref('auto')
const windowOrigin = ref('')
const publicOrigin = ref('')
const keys = ref<any[]>([])
const selectedKeyId = ref('')
const requestId = ref(typeof route.query.request === 'string' ? route.query.request : '')
const trace = ref<any>(null)

const selectedKey = computed(() => keys.value.find((key) => key.id === selectedKeyId.value) || null)
const cidrText = computed(() => {
  const cidrs = selectedKey.value?.allowed_cidrs || []
  return cidrs.length ? cidrs.join(', ') : 'toutes les IP'
})
const pathSegments = computed(() => [
  { label: selectedKey.value?.label || 'application', to: selectedKey.value ? `/dependances?q=${encodeURIComponent(selectedKey.value.label)}` : '/applications' },
  { label: cidrText.value },
  { label: modelName.value, to: '/profils' },
  { label: 'carte', to: '/dependances' },
])

const origin = computed(() => publicOrigin.value || windowOrigin.value)

const openaiBase = computed(() => (origin.value ? `${origin.value}/v1` : '/v1'))

const curlChat = computed(() => {
  const body = JSON.stringify({
    model: modelName.value,
    messages: [{ role: 'user', content: 'Bonjour' }],
  })
  return [
    `curl -sS ${openaiBase.value}/chat/completions \\`,
    '  -H "Authorization: Bearer $UNIFLOT_API_KEY" \\',
    '  -H "Content-Type: application/json" \\',
    `  -d '${body}'`,
  ].join('\n')
})

const curlModels = computed(
  () => `curl -sS -H "Authorization: Bearer $UNIFLOT_API_KEY" ${openaiBase.value}/models`,
)

const pythonSnippet = computed(() => `from openai import OpenAI
import os

client = OpenAI(base_url="${openaiBase.value}", api_key=os.environ["UNIFLOT_API_KEY"])
client.chat.completions.create(
    model="${modelName.value}",
    messages=[{"role": "user", "content": "Bonjour"}],
)`)

const tsSnippet = computed(() => `import OpenAI from "openai"

const client = new OpenAI({
  baseURL: "${openaiBase.value}",
  apiKey: process.env.UNIFLOT_API_KEY,
})
await client.chat.completions.create({
  model: "${modelName.value}",
  messages: [{ role: "user", content: "Bonjour" }],
})`)

const ideSnippet = computed(() => `OpenAI Base URL = ${openaiBase.value}
API Key = $UNIFLOT_API_KEY
Model = ${modelName.value}
IP acceptées = ${cidrText.value}

Continue · config.json
{
  "title": "Uniflot",
  "provider": "openai",
  "model": "${modelName.value}",
  "apiBase": "${openaiBase.value}",
  "apiKey": "\${UNIFLOT_API_KEY}"
}`)

function firstProfileName(data: unknown): string | null {
  const raw = Array.isArray(data)
    ? data
    : data && typeof data === 'object' && Array.isArray((data as { profiles?: unknown }).profiles)
      ? (data as { profiles: unknown[] }).profiles
      : null
  const first = raw?.[0]
  if (typeof first === 'string' && first.trim()) return first.trim()
  if (first && typeof first === 'object') {
    const rec = first as Record<string, unknown>
    for (const key of ['name', 'profile', 'id']) {
      const value = rec[key]
      if (typeof value === 'string' && value.trim()) return value.trim()
    }
  }
  return null
}

async function lookup() {
  const id = requestId.value.trim()
  if (!id) return
  try {
    trace.value = await api(`/api/admin/trace?id=${encodeURIComponent(id)}`)
  } catch {
    trace.value = null
  }
}

onMounted(async () => {
  windowOrigin.value = window.location.origin
  try {
    const keyRes = await api<any>('/api/admin/keys')
    keys.value = keyRes.keys || []
  } catch {
    try {
      const keyRes = await api<any>('/api/admin/keys-readonly')
      keys.value = keyRes.keys || []
    } catch { /* ignore */ }
  }
  const wanted = typeof route.query.app === 'string' ? route.query.app : ''
  const match = keys.value.find((key) => key.label === wanted) || keys.value[0]
  if (match) selectedKeyId.value = match.id
  if (requestId.value) lookup()
  try {
    const presets = await api<{ openai_base_url?: string }>('/api/admin/ide-presets')
    const url = String(presets?.openai_base_url || '').trim().replace(/\/v1\/?$/, '').replace(/\/+$/, '')
    if (url) publicOrigin.value = url
  } catch {
    publicOrigin.value = ''
  }
  try {
    const data = await api<unknown>('/api/admin/profiles')
    const name = firstProfileName(data)
    if (name) modelName.value = name
  } catch {
    modelName.value = 'auto'
  }
})
</script>

<style scoped>
.integration-page { min-height: 60vh; }
.hero-title {
  position: relative;
  margin: 0 0 var(--space-3);
  color: var(--hero-fg);
}
.sdk-note {
  position: relative;
  max-width: 44rem;
  margin: var(--space-3) 0 0;
  color: var(--hero-muted);
}
.presets-hero :deep(.uf-bc) { position: relative; }
.presets-hero :deep(.uf-bc li) { color: var(--hero-muted); }
.presets-hero :deep(.uf-bc a) { color: var(--accent-cyan); }
.presets-hero :deep([aria-current="page"]) { color: var(--hero-fg); }
.model-panel { margin-top: var(--space-5); }
.model-panel h2,
.access h2 {
  margin: 0 0 var(--space-3);
  font-family: var(--font-display);
  font-size: 1.05rem;
}
.access { margin-top: var(--space-5); }
.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: var(--space-3) 0 0;
}
</style>
