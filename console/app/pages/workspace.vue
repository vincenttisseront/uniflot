<template>
  <div class="workspace-page">
    <UfBreadcrumb :crumbs="[{ label: 'Workspace' }]" />
    <h1 class="display">Workspace ops</h1>
    <p class="meta">Personnalisation locale (densité, thème, pins, colonnes, locale) — export / import JSON.</p>

    <section class="panel">
      <h2 class="section-title">État</h2>
      <ul class="list">
        <li>Thème : {{ theme }} (résolu {{ resolved }})</li>
        <li>Densité : {{ density }}</li>
        <li>Locale : {{ locale }}</li>
        <li>Mode incident : {{ ws.incidentMode ? 'oui' : 'non' }}</li>
        <li>Pins : {{ ws.pins.join(', ') || '—' }}</li>
        <li>Vue modèles : {{ ws.modelsView }}</li>
        <li>Colonnes flotte : {{ ws.fleetColumns.join(', ') }}</li>
      </ul>
      <div class="actions">
        <button class="btn" type="button" @click="cycleTheme">Thème</button>
        <button class="btn" type="button" @click="cycleDensity">Densité</button>
        <button class="btn" type="button" @click="toggleLocale">Locale</button>
        <button class="btn" type="button" @click="setIncidentMode(!ws.incidentMode)">Incident</button>
        <button class="btn" type="button" @click="setModelsView(ws.modelsView === 'list' ? 'grid' : 'list')">Vue modèles</button>
      </div>
    </section>

    <section class="panel">
      <h2 class="section-title">Export / import</h2>
      <textarea v-model="raw" class="code" rows="12" />
      <div class="actions">
        <button class="btn" type="button" @click="raw = exportWorkspace()">Exporter</button>
        <UfCopyButton v-if="raw" :text="raw" label="Copier JSON" />
        <button class="btn btn-primary" type="button" @click="doImport">Importer</button>
      </div>
      <p v-if="msg" class="ok">{{ msg }}</p>
      <p v-if="err" class="error-box">{{ err }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
const { theme, resolved, cycleTheme } = useTheme()
const { density, cycleDensity } = useDensity()
const { locale, toggleLocale } = useI18n()
const { ws, setIncidentMode, setModelsView, exportWorkspace, importWorkspace } = useWorkspace()
const raw = ref('')
const msg = ref('')
const err = ref('')

function doImport() {
  err.value = ''
  msg.value = ''
  try {
    importWorkspace(raw.value)
    msg.value = 'Workspace importé.'
  } catch (e: any) {
    err.value = e.message || 'JSON invalide'
  }
}

onMounted(() => {
  raw.value = exportWorkspace()
})
</script>

<style scoped>
.meta { color: var(--muted); }
.list { padding-left: 1.1rem; }
.actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }
.code {
  width: 100%; box-sizing: border-box; font-family: var(--mono);
  padding: 10px; border: 1px solid var(--border); border-radius: var(--radius);
  background: var(--surface-sunken); color: var(--text);
}
.ok { color: var(--ok); }
.panel { margin-bottom: var(--space-4); }
</style>
