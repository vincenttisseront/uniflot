# Uniflot TypeScript SDK

Drop-in autour du [OpenAI Node SDK](https://github.com/openai/openai-node) pointé sur une passerelle Uniflot.

## Install

```bash
cd sdk/typescript && npm install && npm run build
# consommation locale :
npm install ../sdk/typescript
```

## Usage

```ts
import { Uniflot } from "@uniflot/sdk";

const client = new Uniflot({
  baseURL: "http://localhost:8080", // /v1 ajouté automatiquement
  apiKey: "demo-client-key",
  maxRetries: 3,
});

const resp = await client.chat.completions.create({
  model: "code",
  messages: [{ role: "user", content: "bonjour" }],
  // tools / response_format relayés vers Ollama (lot 16)
});

console.log(resp.choices[0]?.message?.content);
console.log(client.lastHeaders); // X-Uniflot-Service, X-Uniflot-OpenAI-Compat, …
```

Variables d’environnement : `UNIFLOT_BASE_URL` / `UNIFLOT_API_KEY` (ou `OPENAI_BASE_URL` / `OPENAI_API_KEY`).

## Tests

```bash
cd sdk/typescript && npm install && npm test
```
