<template>
  <div class="chat-shell">
    <!-- #15 — bandeau maintenance plein largeur (nœud + drain), sans overlay sticker -->
    <div
      v-if="opsBanner.visible"
      class="ops-banner ops-banner-full"
      :class="{ warn: opsBanner.warn }"
      role="status"
      aria-live="polite"
    >
      <div class="ops-banner-inner">
        <div class="ops-line">
          <span v-if="opsBanner.node">Nœud : <strong>{{ opsBanner.node }}</strong></span>
          <span v-if="opsBanner.admission"> · Admission : {{ opsBanner.admission }}</span>
          <span v-if="opsBanner.desired"> · État désiré : {{ opsBanner.desired }}</span>
          <span v-if="opsBanner.sticky"> · Sticky : {{ opsBanner.sticky }}</span>
        </div>
        <div v-if="opsBanner.hint" class="ops-hint">{{ opsBanner.hint }}</div>
        <ul v-if="opsBanner.maintenance.length" class="ops-maint">
          <li v-for="m in opsBanner.maintenance" :key="m.service_id">
            <span class="ops-node mono">{{ m.host_name }} / {{ m.service_name }}</span>
            <span v-if="m.draining" class="ops-drain"> · drain</span>
            <span v-if="m.maintenance"> · maintenance</span>
            <span class="muted"> — {{ m.admission_label }}</span>
          </li>
        </ul>
        <div class="ops-actions">
          <NuxtLink class="btn" to="/flotte">Voir la flotte</NuxtLink>
          <NuxtLink class="btn" to="/activite">Activité</NuxtLink>
        </div>
      </div>
    </div>

    <div class="chat-page">
      <h1 class="display">Chat</h1>
      <p class="meta">
        Espace distinct de l’exploitation. Même routeur et droits que l’API.
        Aucun appel automatique aux outils MCP. Conversations non conservées côté serveur.
      </p>

      <div class="composer">
        <!-- #17 — sélecteur modèle éditorial (pas dropdown système) -->
        <div class="model-picker" role="listbox" aria-label="Modèle autorisé">
          <div class="picker-label">Modèle autorisé</div>
          <p v-if="!models.length" class="muted">Aucun modèle chat disponible.</p>
          <ul v-else class="model-list">
            <li
              v-for="m in models"
              :key="m.id"
              role="option"
              class="model-option"
              :class="{ selected: model === m.id, disabled: streaming }"
              :aria-selected="model === m.id ? 'true' : 'false'"
              :tabindex="streaming ? -1 : 0"
              @click="!streaming && (model = m.id)"
              @keydown.enter.prevent="!streaming && (model = m.id)"
              @keydown.space.prevent="!streaming && (model = m.id)"
            >
              <span class="model-name mono">{{ m.name }}</span>
              <span class="caps">
                <span class="cap" :class="{ on: m.vision }" title="Vision / multimodal">Vision</span>
                <span class="cap" :class="{ on: m.mcp }" title="MCP flotte disponible côté API">MCP</span>
              </span>
            </li>
          </ul>
          <p v-if="mcpFleetNote" class="picker-note muted">{{ mcpFleetNote }}</p>
        </div>

        <label class="field">
          Message
          <textarea
            v-model="input"
            rows="3"
            placeholder="Écrire un message…"
            :disabled="streaming"
            @keydown.enter.exact.prevent="send"
          />
        </label>
        <div class="actions">
          <button class="btn btn-primary" type="button" :disabled="!canSend" @click="send">Envoyer</button>
          <button class="btn" type="button" :disabled="!streaming" @click="interrupt">Interrompre</button>
        </div>
        <p v-if="error" class="error-box">{{ error }}</p>
      </div>

      <div class="thread" aria-live="polite">
        <div
          v-for="(msg, i) in messages"
          :key="i"
          class="msg"
          :class="[
            msg.role,
            msg.role === 'assistant' && msg.canary ? 'stripe-canary' : '',
            msg.role === 'assistant' && msg.shadow ? 'stripe-shadow' : '',
          ]"
        >
          <div class="role-row">
            <span class="role">{{ msg.role === 'user' ? 'Vous' : 'Assistant' }}</span>
            <span v-if="msg.role === 'assistant' && msg.canary" class="lane-tag canary">canary</span>
            <span v-if="msg.role === 'assistant' && msg.shadow" class="lane-tag shadow">shadow</span>
          </div>
          <!-- #16 — bulle streaming typée + tokens/s discret en coin -->
          <div class="bubble" :class="{ streaming: streaming && i === messages.length - 1 && msg.role === 'assistant' }">
            <div class="content">{{ msg.content }}<span v-if="streaming && i === messages.length - 1 && msg.role === 'assistant'" class="caret">▍</span></div>
            <span
              v-if="msg.role === 'assistant' && (msg.tokensPerSec != null || (streaming && i === messages.length - 1))"
              class="tok-rate mono tabular"
              aria-label="Débit tokens par seconde"
            >{{ formatTokRate(msg, i) }}</span>
            <NuxtLink
              v-if="msg.role === 'assistant' && msg.requestId"
              class="request-link"
              :to="`/dependances?request=${encodeURIComponent(msg.requestId)}`"
            >Chemin réel {{ msg.requestId }}</NuxtLink>
          </div>
        </div>
        <p v-if="!messages.length" class="empty">Aucun message pour l’instant.</p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
type ChatModel = { id: string; name: string; vision?: boolean; mcp?: boolean }
type Msg = {
  role: 'user' | 'assistant'
  content: string
  canary?: boolean
  shadow?: boolean
  requestId?: string
  tokensPerSec?: number | null
  startedAt?: number
  tokenCount?: number
}
type MaintRow = {
  service_id: string
  service_name: string
  host_name: string
  admission_label: string
  maintenance: boolean
  draining: boolean
}

const { api, token, apiBase } = useApi()
const models = ref<ChatModel[]>([])
const model = ref('')
const input = ref('')
const messages = ref<Msg[]>([])
const streaming = ref(false)
const error = ref('')
const mcpFleet = ref(false)
let abort: AbortController | null = null
let streamStartedAt = 0
let streamChars = 0

const lastNode = ref('')
const lastAdmission = ref('')
const lastDesired = ref('')
const lastSticky = ref('')
const stickySession = ref('')
const maintRows = ref<MaintRow[]>([])
const bannerHint = ref('')

const opsBanner = computed(() => {
  const warn = maintRows.value.length > 0
  return {
    visible: !!(lastNode.value || warn || bannerHint.value || lastSticky.value),
    warn,
    node: lastNode.value,
    admission: lastAdmission.value,
    desired: lastDesired.value,
    sticky: lastSticky.value,
    hint: bannerHint.value,
    maintenance: maintRows.value,
  }
})

const canSend = computed(() => !!model.value && !!input.value.trim() && !streaming.value)
const mcpFleetNote = computed(() => {
  if (!models.value.length) return ''
  if (mcpFleet.value) {
    return 'Caps MCP = flotte MCP joignable côté API (le chat console n’injecte pas d’outils).'
  }
  return 'Aucun service MCP enregistré — cap MCP inactive.'
})

function formatTokRate(msg: Msg, i: number) {
  const live = streaming.value && i === messages.value.length - 1 && msg.role === 'assistant'
  const rate = live ? liveTokRate() : msg.tokensPerSec
  if (rate == null || !Number.isFinite(rate)) return '— tok/s'
  return `${rate.toFixed(1)} tok/s`
}

function liveTokRate() {
  const elapsed = (performance.now() - streamStartedAt) / 1000
  if (elapsed < 0.15 || streamChars <= 0) return null
  // Approx tokens ≈ chars / 4 (ops-friendly discrete corner metric).
  return (streamChars / 4) / elapsed
}

async function loadModels() {
  try {
    const data = await api<{ models: ChatModel[]; mcp_fleet?: boolean }>('/api/admin/chat/models')
    models.value = data.models || []
    mcpFleet.value = !!data.mcp_fleet
    if (!model.value && models.value.length) {
      model.value = models.value[0].id
    }
  } catch (e: any) {
    error.value = e?.message || 'Impossible de charger les modèles'
  }
}

async function loadOps() {
  try {
    const data = await api<{
      maintenance?: MaintRow[]
      banner_hint?: string
      services?: Array<{
        service_id: string
        host_name: string
        service_name: string
        admission_label: string
        desired_label: string
      }>
    }>('/api/admin/chat/ops')
    maintRows.value = data.maintenance || []
    bannerHint.value = data.banner_hint || ''
    if (lastNode.value && data.services?.length) {
      const match = data.services.find((s) => {
        const label = `${s.host_name} / ${s.service_name}`
        return label === lastNode.value || s.service_id === lastNode.value
      })
      if (match) {
        lastAdmission.value = match.admission_label
        lastDesired.value = match.desired_label
      }
    }
  } catch {
    /* chat ops optional for older gateways */
  }
}

function applyOpsHeaders(res: Response, assistant: Msg) {
  const host = res.headers.get('X-Uniflot-Host') || ''
  const service = res.headers.get('X-Uniflot-Service') || ''
  const admission = res.headers.get('X-Uniflot-Admission') || ''
  const desired = res.headers.get('X-Uniflot-Desired') || ''
  const session = res.headers.get('X-Uniflot-Session') || ''
  const sticky = res.headers.get('X-Uniflot-Sticky') || ''
  if (host || service) {
    lastNode.value = host && service ? `${host} · ${service}` : host || service
  }
  if (admission) {
    const map: Record<string, string> = {
      admitting: 'Admet le trafic',
      draining: 'Drainage en cours (nouvelles refusées)',
      closed: 'Fermé (hors trafic)',
    }
    lastAdmission.value = map[admission] || admission
  }
  if (desired) {
    const map: Record<string, string> = {
      admitting: 'En rotation',
      maintenance: 'Maintenance',
    }
    lastDesired.value = map[desired] || desired
  }
  if (session) {
    stickySession.value = session
  }
  if (sticky) {
    const map: Record<string, string> = {
      new: 'nouvelle session',
      hit: 'même nœud (KV-cache)',
      miss: 'remappé',
      disabled: 'désactivé',
    }
    lastSticky.value = map[sticky] || sticky
  }
  // #18 — liseré canary / shadow
  assistant.canary = res.headers.get('X-Uniflot-Canary') === '1'
  assistant.shadow = res.headers.get('X-Uniflot-Shadow') === '1'
  assistant.requestId = res.headers.get('X-Uniflot-Request') || res.headers.get('X-Request-Id') || ''
}

async function send() {
  if (!canSend.value) return
  error.value = ''
  const text = input.value.trim()
  input.value = ''
  messages.value.push({ role: 'user', content: text })
  const assistant: Msg = { role: 'assistant', content: '', tokensPerSec: null, tokenCount: 0 }
  messages.value.push(assistant)
  streaming.value = true
  abort = new AbortController()
  streamStartedAt = performance.now()
  streamChars = 0

  const history = messages.value.slice(0, -1).map((m) => ({ role: m.role, content: m.content }))
  try {
    const res = await fetch(`${apiBase}/api/admin/chat/completions`, {
      method: 'POST',
      headers: {
        Accept: 'text/event-stream, application/json',
        'Content-Type': 'application/json',
        ...(token.value ? { Authorization: `Bearer ${token.value}` } : {}),
        ...(stickySession.value ? { 'X-Uniflot-Session': stickySession.value } : {}),
      },
      credentials: 'include',
      signal: abort.signal,
      body: JSON.stringify({
        model: model.value,
        stream: true,
        messages: history,
      }),
    })
    applyOpsHeaders(res, assistant)
    await loadOps()
    if (!res.ok) {
      let msg = `Erreur HTTP ${res.status}`
      try {
        const data = await res.json()
        if (data?.error) msg = typeof data.error === 'string' ? data.error : data.error.message || msg
      } catch {
        /* ignore */
      }
      if (res.status === 429) msg = msg || 'Capacité saturée.'
      if (res.status === 503) msg = msg || 'Modèle indisponible.'
      throw new Error(msg)
    }
    const reader = res.body?.getReader()
    if (!reader) throw new Error('Flux indisponible')
    const dec = new TextDecoder()
    let buf = ''
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      buf += dec.decode(value, { stream: true })
      const parts = buf.split('\n')
      buf = parts.pop() || ''
      for (const line of parts) {
        const trimmed = line.trim()
        if (!trimmed.startsWith('data:')) continue
        const payload = trimmed.slice(5).trim()
        if (payload === '[DONE]') continue
        try {
          const chunk = JSON.parse(payload)
          const delta = chunk?.choices?.[0]?.delta?.content
          if (typeof delta === 'string' && delta) {
            const last = messages.value[messages.value.length - 1]
            if (last?.role === 'assistant') {
              last.content += delta
              streamChars += delta.length
              last.tokenCount = Math.round(streamChars / 4)
              last.tokensPerSec = liveTokRate()
            }
          }
        } catch {
          /* ignore partial JSON */
        }
      }
    }
    const last = messages.value[messages.value.length - 1]
    if (last?.role === 'assistant') {
      last.tokensPerSec = liveTokRate()
    }
  } catch (e: any) {
    if (e?.name === 'AbortError') {
      const last = messages.value[messages.value.length - 1]
      if (last?.role === 'assistant') {
        if (!last.content) last.content = '…'
        last.tokensPerSec = liveTokRate()
      }
      error.value = 'Génération interrompue.'
    } else {
      error.value = e?.message || 'Échec de la génération'
      const last = messages.value[messages.value.length - 1]
      if (last?.role === 'assistant' && !last.content) {
        messages.value.pop()
      }
    }
  } finally {
    streaming.value = false
    abort = null
    loadOps().catch(() => {})
  }
}

function interrupt() {
  abort?.abort()
}

onMounted(() => {
  loadModels()
  loadOps()
  const id = setInterval(() => loadOps().catch(() => {}), 5000)
  onBeforeUnmount(() => clearInterval(id))
})
</script>

<style scoped>
/* #28 — chat full-bleed (layout.main.chat-main already zeroes padding) */
.chat-shell {
  width: 100%;
  min-height: 100%;
  display: flex;
  flex-direction: column;
  background:
    linear-gradient(180deg, color-mix(in srgb, var(--accent-cyan) 5%, var(--bg-soft)), var(--bg));
}
.ops-banner-full {
  width: 100%;
  margin: 0;
  padding: var(--space-3) var(--space-5);
  border: 0;
  border-bottom: 1px solid var(--border);
  border-radius: 0;
  background: color-mix(in srgb, var(--accent-cyan) 8%, var(--surface));
}
.ops-banner-full.warn {
  border-bottom-color: color-mix(in srgb, var(--warn) 55%, var(--border));
  background: color-mix(in srgb, var(--accent-amber) 12%, var(--surface-raised));
}
.ops-banner-inner { max-width: none; }
.ops-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; align-items: center; }
.ops-line { font-size: 0.95rem; }
.ops-hint { margin-top: 6px; color: var(--muted); }
.ops-maint {
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 0.9rem;
}
.ops-node { color: var(--text); }
.ops-drain { color: var(--node-drain); font-weight: 600; }
.muted { color: var(--muted); }

.chat-page {
  flex: 1;
  width: 100%;
  max-width: none;
  padding: var(--space-5);
  box-sizing: border-box;
}
.chat-page h1 {
  margin: 0 0 4px;
  font-size: 1.75rem;
}
.meta { color: var(--muted); margin-top: 0; }

.composer { margin: var(--space-4) 0 var(--space-5); }
.composer textarea {
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface-raised);
  resize: vertical;
  min-height: 4.5rem;
}
.actions { display: flex; gap: var(--space-2); }

/* #17 editorial model selector */
.model-picker { margin-bottom: var(--space-4); }
.picker-label {
  font-size: 0.85rem;
  color: var(--muted);
  font-weight: 600;
  margin-bottom: var(--space-2);
}
.model-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
  border: 1px solid var(--border);
  background: color-mix(in srgb, var(--accent-cyan) 4%, var(--surface));
  padding: var(--space-2);
}
.model-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
  padding: 10px 12px;
  border: 1px solid transparent;
  border-left: 3px solid transparent;
  background: var(--surface-raised);
  cursor: pointer;
  animation: model-fade 0.35s ease-out both;
}
.model-option:nth-child(2) { animation-delay: 0.04s; }
.model-option:nth-child(3) { animation-delay: 0.08s; }
.model-option:nth-child(4) { animation-delay: 0.12s; }
.model-option:hover:not(.disabled) {
  border-color: color-mix(in srgb, var(--accent-cyan) 35%, var(--border));
}
.model-option.selected {
  border-color: color-mix(in srgb, var(--accent) 45%, var(--border));
  border-left-color: var(--accent);
  background: color-mix(in srgb, var(--accent) 8%, var(--surface-raised));
}
.model-option.disabled { opacity: 0.6; cursor: not-allowed; }
.model-name { font-weight: 600; }
.caps { display: flex; gap: 6px; flex-shrink: 0; }
.cap {
  font-size: 0.72rem;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  padding: 2px 6px;
  border: 1px solid var(--border);
  color: var(--muted);
  background: var(--surface);
}
.cap.on {
  color: var(--text);
  border-color: color-mix(in srgb, var(--accent-cyan) 50%, var(--border));
  background: color-mix(in srgb, var(--accent-cyan) 12%, var(--surface-raised));
}
.picker-note { font-size: 0.85rem; margin: 8px 0 0; }

.thread { min-height: 240px; }
.msg { margin-bottom: var(--space-4); }
.role-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}
.msg .role { font-size: 0.85rem; color: var(--muted); }
.lane-tag {
  font-size: 0.7rem;
  letter-spacing: 0.05em;
  text-transform: uppercase;
  padding: 1px 6px;
  border: 1px solid var(--border);
}
.lane-tag.canary {
  color: var(--node-canary);
  border-color: color-mix(in srgb, var(--node-canary) 45%, var(--border));
}
.lane-tag.shadow {
  color: var(--accent-amber);
  border-color: color-mix(in srgb, var(--accent-amber) 45%, var(--border));
}

/* #16 typed streaming bubble */
.bubble {
  position: relative;
  padding: var(--space-3) var(--space-3) calc(var(--space-3) + 4px);
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}
.msg.user .bubble {
  background: transparent;
  border: 0;
  padding: 0;
}
.msg.user .content { white-space: pre-wrap; }
.msg.assistant .content {
  white-space: pre-wrap;
  font-family: var(--mono);
  font-size: 0.92em;
  padding-right: 5.5rem;
}
.tok-rate {
  position: absolute;
  top: 8px;
  right: 10px;
  font-size: 0.7rem;
  color: var(--muted);
  opacity: 0.85;
  letter-spacing: 0.02em;
  pointer-events: none;
}
.bubble.streaming .tok-rate {
  color: var(--accent-cyan);
  opacity: 1;
}

/* #18 canary / shadow side stripe */
.msg.assistant.stripe-canary .bubble {
  box-shadow: inset 3px 0 0 var(--node-canary);
}
.msg.assistant.stripe-shadow .bubble {
  box-shadow: inset 3px 0 0 var(--accent-amber);
}
.msg.assistant.stripe-canary.stripe-shadow .bubble {
  box-shadow:
    inset 3px 0 0 var(--node-canary),
    inset 6px 0 0 var(--accent-amber);
}

.caret { animation: blink 1s step-end infinite; }
@keyframes blink { 50% { opacity: 0; } }
@keyframes model-fade {
  from { opacity: 0; transform: translateY(4px); }
  to { opacity: 1; transform: translateY(0); }
}
.empty { color: var(--muted); }

@media (max-width: 768px) {
  /* #28 — full-bleed mobile */
  .chat-page {
    padding: var(--space-3) var(--space-3) var(--space-5);
  }
  .ops-banner-full {
    padding: var(--space-3);
  }
  .chat-page h1 {
    font-size: 1.45rem;
  }
  .model-list {
    border-left: 0;
    border-right: 0;
    border-radius: 0;
  }
  .thread {
    min-height: 40vh;
  }
}

@media (prefers-reduced-motion: reduce) {
  .caret { animation: none; }
  .model-option { animation: none; }
}
</style>
