<template>
  <div class="discover-page">
    <p class="back"><NuxtLink to="/flotte">← Flotte</NuxtLink></p>
    <header class="page-head">
      <h1 class="display">Discover réseau</h1>
      <p class="meta">Probe `/healthz` sur un CIDR (max /26) ou une liste d’URL agents — sans shell distant.</p>
    </header>

    <section class="panel">
      <label>
        CIDR
        <input v-model="cidr" placeholder="10.0.1.0/24" />
      </label>
      <label>
        Port agent
        <input v-model.number="port" type="number" min="1" max="65535" />
      </label>
      <label>
        Cibles manuelles (une URL ou host:port par ligne)
        <textarea v-model="targetsText" rows="4" placeholder="http://10.0.1.12:9100" />
      </label>
      <div class="actions">
        <button class="btn btn-primary" type="button" :disabled="busy" @click="runDiscover">Scanner</button>
        <NuxtLink class="btn" to="/flotte/onboarding">Wizard onboarding</NuxtLink>
      </div>
    </section>

    <p v-if="error" class="error-box">{{ error }}</p>
    <p v-if="note" class="note">{{ note }}</p>

    <section v-if="results.length" class="panel">
      <h2>Résultats ({{ results.length }})</h2>
      <table class="table">
        <thead>
          <tr>
            <th>URL</th>
            <th>Santé</th>
            <th>Enrôlé</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in results" :key="r.url">
            <td class="mono">{{ r.url }}</td>
            <td>
              <span class="badge" :class="r.ok ? 'badge-ok' : 'badge-warn'">{{ r.ok ? 'OK' : 'KO' }}</span>
              <span v-if="r.error" class="svc">{{ r.error }}</span>
            </td>
            <td>{{ r.enrolled ? 'oui' : 'non' }}</td>
            <td>
              <NuxtLink
                v-if="r.ok && !r.enrolled"
                class="btn btn-primary"
                :to="{ path: '/flotte/onboarding', query: { agent_base_url: r.url } }"
              >
                Onboarder
              </NuxtLink>
            </td>
          </tr>
        </tbody>
      </table>
    </section>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const cidr = ref('')
const port = ref(9100)
const targetsText = ref('')
const results = ref<any[]>([])
const note = ref('')
const error = ref('')
const busy = ref(false)

async function runDiscover() {
  busy.value = true
  error.value = ''
  note.value = ''
  try {
    const targets = targetsText.value
      .split(/\n|,/)
      .map((s) => s.trim())
      .filter(Boolean)
    const res = await api('/api/admin/host-discover', {
      method: 'POST',
      body: JSON.stringify({
        cidr: cidr.value.trim() || undefined,
        port: port.value || 9100,
        targets,
      }),
    })
    results.value = res.results || []
    note.value = res.note || ''
  } catch (e: any) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
.back { margin: 0 0 8px; }
.display { font-family: var(--font-display); font-size: 1.6rem; margin: 0; }
.meta { color: var(--muted); }
.panel label { display: block; margin-bottom: 12px; }
.panel input, .panel textarea {
  display: block; width: 100%; margin-top: 4px; box-sizing: border-box;
  padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius);
  font-family: var(--mono);
}
.actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 8px; }
.svc { display: block; color: var(--muted); font-size: 0.85rem; }
</style>
