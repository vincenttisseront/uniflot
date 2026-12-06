<template>
  <div class="ssh-term">
    <div class="ssh-term-toolbar">
      <span class="mono">{{ host }} · session SSH</span>
      <button class="btn" type="button" :disabled="connected" @click="connect">Connecter</button>
      <button class="btn" type="button" :disabled="!connected" @click="disconnect">Déconnecter</button>
      <span class="status" :class="{ on: connected }">{{ connected ? 'connecté' : 'hors ligne' }}</span>
    </div>
    <div ref="el" class="ssh-term-body" />
    <p v-if="error" class="error-box">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
const props = defineProps<{ host: string }>()
const { token, apiBase } = useApi()
const el = ref<HTMLElement | null>(null)
const connected = ref(false)
const error = ref('')
let term: any = null
let fit: any = null
let ws: WebSocket | null = null

onMounted(async () => {
  if (!el.value || !import.meta.client) return
  const [{ Terminal }, { FitAddon }] = await Promise.all([
    import('@xterm/xterm'),
    import('@xterm/addon-fit'),
  ])
  await import('@xterm/xterm/css/xterm.css')
  term = new Terminal({
    cursorBlink: true,
    fontFamily: 'IBM Plex Mono, Menlo, Consolas, monospace',
    fontSize: 13,
    theme: {
      background: '#0c2430',
      foreground: '#e8f2f6',
      cursor: '#22d3ee',
    },
  })
  fit = new FitAddon()
  term.loadAddon(fit)
  term.open(el.value)
  fit.fit()
  term.writeln('Prêt — cliquez Connecter pour ouvrir une session SSH persistante.')
  window.addEventListener('resize', onResize)
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  disconnect()
  term?.dispose()
})

function onResize() {
  fit?.fit()
  sendResize()
}

function wsURL() {
  const base = String(apiBase || '').replace(/\/$/, '')
  const wsBase = base.replace(/^http/, 'ws')
  const tok = encodeURIComponent(token.value || '')
  return `${wsBase}/api/admin/hosts/${encodeURIComponent(props.host)}/ssh/ws?token=${tok}`
}

function sendResize() {
  if (!ws || ws.readyState !== WebSocket.OPEN || !term) return
  ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
}

function connect() {
  error.value = ''
  disconnect()
  if (!token.value) {
    error.value = 'Session absente'
    return
  }
  try {
    ws = new WebSocket(wsURL())
  } catch (e: any) {
    error.value = e?.message || 'WebSocket impossible'
    return
  }
  ws.binaryType = 'arraybuffer'
  ws.onopen = () => {
    connected.value = true
    fit?.fit()
    sendResize()
    term?.writeln('\r\n— session ouverte —\r\n')
  }
  ws.onmessage = (ev) => {
    if (!term) return
    if (typeof ev.data === 'string') term.write(ev.data)
    else term.write(new Uint8Array(ev.data as ArrayBuffer))
  }
  ws.onerror = () => {
    error.value = 'Erreur WebSocket (passerelle / CORS / auth)'
  }
  ws.onclose = () => {
    connected.value = false
    term?.writeln('\r\n— session fermée —\r\n')
  }
  term?.onData((data) => {
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(data)
  })
}

function disconnect() {
  if (ws) {
    try { ws.close() } catch { /* ignore */ }
    ws = null
  }
  connected.value = false
}
</script>

<style scoped>
.ssh-term {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 360px;
}
.ssh-term-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.status { color: var(--muted); font-size: 0.85rem; }
.status.on { color: var(--ok); font-weight: 600; }
.ssh-term-body {
  flex: 1;
  min-height: 320px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: #0c2430;
  padding: 8px;
  overflow: hidden;
}
.mono { font-family: var(--mono); font-size: 0.85rem; }
</style>
