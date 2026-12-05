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
      </div>
    </div>

    <div class="chat-page">
      <h1>Chat</h1>
      <p class="meta">
        Espace distinct de l’exploitation. Même routeur et droits que l’API.
        Aucun appel automatique aux outils MCP. Conversations non conservées côté serveur.
      </p>

      <div class="panel composer">
        <label class="field">
          Modèle autorisé (compatible chat)
          <select v-model="model" :disabled="streaming || !models.length">
            <option disabled value="">Choisir un modèle</option>
            <option v-for="m in models" :key="m.id" :value="m.id">{{ m.name }}</option>
          </select>
        </label>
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

      <div class="panel thread" aria-live="polite">
        <div v-for="(msg, i) in messages" :key="i" class="msg" :class="msg.role">
          <div class="role">{{ msg.role === 'user' ? 'Vous' : 'Assistant' }}</div>
          <div class="content">{{ msg.content }}<span v-if="streaming && i === messages.length - 1 && msg.role === 'assistant'" class="caret">▍</span></div>
        </div>
        <p v-if="!messages.length" class="empty">Aucun message pour l’instant.</p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
type ChatModel = { id: string; name: string }
type Msg = { role: 'user' | 'assistant'; content: string }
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
let abort: AbortController | null = null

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

async function loadModels() {
  try {
    const data = await api<{ models: ChatModel[] }>('/api/admin/chat/models')
    models.value = data.models || []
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

function applyOpsHeaders(res: Response) {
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
}

async function send() {
  if (!canSend.value) return
  error.value = ''
  const text = input.value.trim()
  input.value = ''
  messages.value.push({ role: 'user', content: text })
  messages.value.push({ role: 'assistant', content: '' })
  streaming.value = true
  abort = new AbortController()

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
    applyOpsHeaders(res)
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
            if (last?.role === 'assistant') last.content += delta
          }
        } catch {
          /* ignore partial JSON */
        }
      }
    }
  } catch (e: any) {
    if (e?.name === 'AbortError') {
      const last = messages.value[messages.value.length - 1]
      if (last?.role === 'assistant' && !last.content) {
        last.content = '…'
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
.chat-shell {
  margin: calc(var(--space-5) * -1);
  width: calc(100% + 2 * var(--space-5));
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
  max-width: 820px;
  padding: var(--space-5);
}
.meta { color: var(--muted); margin-top: -8px; }
.composer { margin: var(--space-4) 0; }
.composer textarea, .composer select {
  padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius); background: var(--surface-raised);
}
.actions { display: flex; gap: var(--space-2); }
.thread { min-height: 240px; }
.msg { margin-bottom: var(--space-4); }
.msg .role { font-size: 0.85rem; color: var(--muted); margin-bottom: 4px; }
.msg.user .content { white-space: pre-wrap; }
.msg.assistant .content {
  white-space: pre-wrap; font-family: var(--mono); font-size: 0.92em;
  padding: var(--space-3); background: var(--surface); border: 1px solid var(--border); border-radius: var(--radius);
}
.caret { animation: blink 1s step-end infinite; }
@keyframes blink { 50% { opacity: 0; } }
.empty { color: var(--muted); }
@media (prefers-reduced-motion: reduce) {
  .caret { animation: none; }
}
</style>
