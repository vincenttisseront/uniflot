<template>
  <div>
    <UfBreadcrumb :crumbs="[{ label: 'Intégration API' }]" />
    <h1>Intégration API</h1>
    <p class="meta">Une URL, une clé, le nom <span class="mono">auto</span>. Le filtrage IP se règle sur la clé d’application.</p>

    <section class="panel">
      <h2>Point d’entrée</h2>
      <p><span class="mono">{{ base }}/v1</span></p>
      <p class="muted">Modèle logique : <span class="mono">auto</span></p>
      <p>
        <NuxtLink class="btn" to="/applications">Clés et IP</NuxtLink>
        <NuxtLink class="btn" to="/assistant">Assistant</NuxtLink>
      </p>
    </section>

    <section class="panel">
      <h2>curl</h2>
      <pre class="mono">curl -s {{ base }}/v1/chat/completions \
  -H "Authorization: Bearer $UNIFLOT_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"auto","messages":[{"role":"user","content":"ping"}]}'</pre>
    </section>

    <section class="panel">
      <h2>Python</h2>
      <pre class="mono">from openai import OpenAI
client = OpenAI(base_url="{{ base }}/v1", api_key="…")
client.chat.completions.create(model="auto", messages=[{"role":"user","content":"ping"}])</pre>
    </section>

    <section class="panel">
      <h2>TypeScript</h2>
      <pre class="mono">import OpenAI from "openai"
const client = new OpenAI({ baseURL: "{{ base }}/v1", apiKey: process.env.UNIFLOT_API_KEY })
await client.chat.completions.create({ model: "auto", messages: [{ role: "user", content: "ping" }] })</pre>
    </section>
  </div>
</template>

<script setup lang="ts">
const config = useRuntimeConfig()
const base = computed(() => {
  const pub = String(config.public.publicBase || '').replace(/\/$/, '')
  if (pub) return pub
  if (import.meta.client) return window.location.origin
  return ''
})
</script>

<style scoped>
pre { white-space: pre-wrap; padding: 12px; background: var(--surface-2, #f4f4f4); }
</style>
