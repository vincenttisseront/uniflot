<template>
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
</template>

<script setup lang="ts">
type ChatModel = { id: string; name: string }
type Msg = { role: 'user' | 'assistant'; content: string }

const { api, token, apiBase } = useApi()
const models = ref<ChatModel[]>([])
const model = ref('')
const input = ref('')
const messages = ref<Msg[]>([])
const streaming = ref(false)
const error = ref('')
let abort: AbortController | null = null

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
      },
      credentials: 'include',
      signal: abort.signal,
      body: JSON.stringify({
        model: model.value,
        stream: true,
        messages: history,
      }),
    })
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
  }
}

function interrupt() {
  abort?.abort()
}

onMounted(loadModels)
</script>

<style scoped>
.chat-page { max-width: 820px; }
.meta { color: var(--muted); margin-top: -8px; }
.composer { margin: var(--space-4) 0; }
.composer textarea, .composer select {
  padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius); background: #fff;
}
.actions { display: flex; gap: var(--space-2); }
.thread { min-height: 240px; }
.msg { margin-bottom: var(--space-4); }
.msg .role { font-size: 0.85rem; color: var(--muted); margin-bottom: 4px; }
.msg.user .content { white-space: pre-wrap; }
.msg.assistant .content {
  white-space: pre-wrap; font-family: var(--mono); font-size: 0.92em;
  padding: var(--space-3); background: #f6f7f9; border: 1px solid var(--border); border-radius: var(--radius);
}
.caret { animation: blink 1s step-end infinite; }
@keyframes blink { 50% { opacity: 0; } }
.empty { color: var(--muted); }
@media (prefers-reduced-motion: reduce) {
  .caret { animation: none; }
}
</style>
