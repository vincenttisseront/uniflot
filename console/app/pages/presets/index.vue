<template>
  <div class="presets-page">
    <!-- #30 — hero OPENAI_BASE_URL -->
    <header class="presets-hero" aria-label="Uniflot presets IDE">
      <BrandLogo class="presets-brand" size="lg" light />
      <p class="lead">Presets IDE — pointer Cursor ou Continue sur la façade OpenAI de la passerelle.</p>
      <code class="hero-code" aria-label="One-liner OPENAI_BASE_URL">{{ oneLiner }}</code>
      <div class="hero-actions">
        <UfCopyButton :text="oneLiner" label="Copier" primary />
      </div>
    </header>

    <p class="meta">
      Clé = Bearer Uniflot (Applications). Docs :
      <span class="mono">docs/ide-presets.md</span>
      <span v-if="data?.openai_base_url"> · base <span class="mono">{{ data.openai_base_url }}</span></span>
    </p>

    <section class="ide-mockups" aria-label="Mockups Cursor et Continue">
      <article class="ide-mock" aria-labelledby="mock-cursor">
        <div class="ide-chrome">
          <div class="dots" aria-hidden="true"><span /><span /><span /></div>
          <strong id="mock-cursor">Cursor · Settings → Models</strong>
        </div>
        <div class="ide-body">
          <div><span class="c">// OpenAI Compatible</span></div>
          <div><span class="k">OpenAI Base URL</span> = <span class="v">{{ baseUrl }}</span></div>
          <div><span class="k">API Key</span> = <span class="v">$UNIFLOT_API_KEY</span></div>
          <div><span class="c">// Override OpenAI Base URL : activé</span></div>
        </div>
        <div class="ide-actions">
          <UfCopyButton :text="baseUrl" label="Copier base URL" />
          <a class="btn" :href="cursorBlob" download="cursor-uniflot.json">Télécharger preset</a>
        </div>
      </article>

      <article class="ide-mock" aria-labelledby="mock-continue">
        <div class="ide-chrome">
          <div class="dots" aria-hidden="true"><span /><span /><span /></div>
          <strong id="mock-continue">Continue · config.json</strong>
        </div>
        <div class="ide-body">
          <pre class="ide-json">{{ continueSnippet }}</pre>
        </div>
        <div class="ide-actions">
          <UfCopyButton :text="continueSnippet" label="Copier snippet" />
          <a class="btn" :href="continueBlob" download="continue-uniflot.json">Télécharger preset</a>
        </div>
      </article>
    </section>

    <section class="panel more" v-if="data?.presets?.length">
      <h2>Catalogue admin</h2>
      <ul class="preset-list">
        <li v-for="p in data.presets" :key="p.id">
          <strong>{{ p.name }}</strong>
          <span class="muted"> — {{ p.description }}</span>
          <span class="mono file">{{ p.file }}</span>
        </li>
      </ul>
    </section>
    <p v-if="error" class="error-box">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
const { api } = useApi()
const toast = useToast()
const data = ref<any>(null)
const error = ref('')

const oneLiner = computed(() => data.value?.one_liner || 'OPENAI_BASE_URL=http://localhost:8080/v1')
const baseUrl = computed(() => data.value?.openai_base_url || 'http://localhost:8080/v1')

const continueSnippet = computed(() => `{
  "title": "Uniflot",
  "provider": "openai",
  "model": "code",
  "apiBase": "${baseUrl.value}",
  "apiKey": "\${UNIFLOT_API_KEY}"
}`)

const cursorBlob = computed(() => {
  const json = JSON.stringify({
    name: 'Uniflot',
    provider: 'openai',
    openaiCompatible: true,
    baseURL: baseUrl.value,
    apiKeyEnv: 'UNIFLOT_API_KEY',
  }, null, 2)
  return `data:application/json,${encodeURIComponent(json)}`
})

const continueBlob = computed(() => {
  const json = JSON.stringify({
    models: [{
      title: 'Uniflot',
      provider: 'openai',
      model: 'code',
      apiBase: baseUrl.value,
      apiKey: '${UNIFLOT_API_KEY}',
    }],
  }, null, 2)
  return `data:application/json,${encodeURIComponent(json)}`
})

onMounted(async () => {
  try {
    data.value = await api('/api/admin/ide-presets')
  } catch (e: any) {
    error.value = e.message
    toast.error('Presets indisponibles', e.message)
  }
})
</script>

<style scoped>
.presets-page { min-height: 60vh; }
.hero-actions {
  position: relative;
  margin-top: var(--space-4);
}
.hero-actions .btn {
  background: color-mix(in srgb, var(--accent-cyan) 22%, transparent);
  border-color: color-mix(in srgb, var(--accent-cyan) 55%, transparent);
  color: var(--hero-fg);
}
.meta { color: var(--muted); margin: 0 0 var(--space-4); }
.more { margin-top: var(--space-5); }
.more h2 {
  margin: 0 0 var(--space-3);
  font-family: var(--font-display);
  font-size: 1.05rem;
}
.preset-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 10px;
}
.preset-list .file {
  display: block;
  margin-top: 2px;
  color: var(--muted);
  font-size: 0.85em;
}
.muted { color: var(--muted); }
.ide-json {
  margin: 0;
  white-space: pre-wrap;
  font: inherit;
  color: var(--text);
}
</style>
