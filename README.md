# Uniflot

Passerelle et console d’exploitation pour une flotte Ollama / LLM / MCP.

- **Lot 1** : inventaire démo A/B, drainage, bascule `code`, console flotte.
- **Lot 2** : catalogue fédéré `/api/tags`, répartiteur global, façades Ollama + OpenAI.
- **Lot 3** : proxy MCP Streamable HTTP, chat web.
- **Lot 4** : SSO OIDC + locaux, rôles, clés/quotas, audit, activité, backup, a11y.
- **Lot 5** : agent local `uniflot-host-agent` + adaptateur `ServiceController` (drain → stop/restart → santé → rotation).
- **Lot 6** : timeline événements flotte (drain / bascule / enroll / erreurs) + bandeau chat ops (nœud, drain, maintenance).
- **Lot 7** : shadow traffic (% vers nœud candidat) + canary de modèle (% vers nouvelle révision), config console et métriques.
- **Lot 8** : inventaire matériel via host-agent, heartbeat/version/capacité par hôte, wizard onboarding + test de connectivité.
- **Lot 23** : détection onboarding & ops hôte (items 1–16) — fingerprint, discover CIDR, labels/bulk, modèles, GPU telemetry, drift, quarantine (bloque admission), health score ; console `/flotte/discover` + `/flotte/{host}`.
- **Lot 9** : catalogue MCP flotte unifié `/mcp`, audit des `tools/call` (args redactés) et circuit breaker MCP par backend.
- **Lot 10** : restrictions fines sur clés clientes (modèles, services/tools MCP, IPs, fenêtres UTC) + mapping groupes OIDC vers rôles console.
- **Lot 11** : sticky KV-cache (`X-Uniflot-Session`) + routage `vram_load` (score charge + VRAM libre).
- **Lot 12** : warm pool (pin/unpin, N modèles chauds / nœud) + truncation contexte (`sliding` / `summary`).
- **Lot 13** : streaming backpressure / chunk coalescing + `POST /v1/embeddings` batché.
- **Lot 14** : cache sémantique de réponses (TTL, hash prompt + modèle) + limites soft RPM / file VIP vs batch.
- **Lot 15** : métriques p50/p95 TTFT & tokens/s par clé (Prometheus `/metrics` + OTel `/v1/metrics`) + canary dual-path (écart latence A/B avant bascule).
- **Lot 16** : SDK clients officiels Python/TypeScript (drop-in OpenAI) + compat OpenAI étendue (`tools`, `response_format` JSON, embeddings).
- **Lot 17** : webhooks flotte (`node_drain`, `model_unavailable`, `quota_soft`) + presets IDE Cursor/Continue/OpenWebUI (`OPENAI_BASE_URL`).
- **Lot 18** : discovery machine-readable `/.well-known/uniflot.json` + passthrough `X-Request-Id` / `traceparent` (Ollama + audit MCP).
- **Lot 19** : vision multimodal (images base64/URL, refus si pas de capacité) + MCP flotte exposé comme `tools` OpenAI (`X-Uniflot-MCP-Tools`, `GET /v1/mcp/tools`).
- **Lot 20** : jetons JWT/TTL pour CI éphémère (`POST /v1/auth/token`) + suite contract tests (`contracts/`, Compose profile `contracts`).

## Démarrage démo (sans GPU)

```bash
docker compose --profile demo up --build
```

| Service | URL |
|---|---|
| Console | http://localhost:3000 |
| Passerelle | http://localhost:8080 |
| Faux Ollama A / B | :11434 / :11435 |
| Faux MCP | :8090 |
| PostgreSQL | :5432 |

Identifiants **démo uniquement** (placeholders fictifs, voir `.env.example` — **jamais** de vrais secrets en Git ni en production) :

| Compte / clé | Valeur |
|---|---|
| Admin local | `admin` / `demo-admin-password` |
| Opérateur | `operateur` / `demo-operator-password` |
| Utilisateur chat | `chat` / `demo-chat-password` |
| Secours | `secours` / `demo-emergency-password` |
| Clé flotte | `demo-client-key` |
| Clé rédaction | `demo-redaction-key` |
| Clé quota 2 rpm | `demo-quota-key` |

SSO démo : `OIDC_ENABLED=true` + `OIDC_MOCK=true` (fournisseur de test intégré à la gateway — **pas de tenant réel**).

Arrêt : `docker compose --profile demo down`

## Recette lot 4

```bash
bash scripts/demo-lot4.sh
# Console : connexion SSO ou locale → parcours admin / opérateur / chat
# Applications : suspendre / révoquer ; Activité : filtrages refus + export
# Backup : Applications (admin) → télécharger / restaurer
```

Attendu : 3ᵉ requête avec `demo-quota-key` → `429` `kind=client_quota` **avant** amont ; clé flotte intacte ; arrêt distant refusé pour `chat` (403) ; audit sans secrets.

## Recette lot 5 (pilotage)

```bash
bash scripts/demo-lot5.sh
# Install agent Ubuntu : docs/host-agent.md
# Recette hôte autorisé : docs/lot5-recette.md
```

Sans essai sur hôte Ubuntu réel : **lot 5 non validé sur hôte réel** (même si simulateur / CI verts).

Lot 6 (timeline + chat ops) :

```bash
bash scripts/demo-lot6.sh
```

Vérifie `GET /api/admin/fleet/events` (drain/enroll), `GET /api/admin/chat/ops`, en-têtes `X-Uniflot-*` sur le chat, et incidents drain sur la vue d’ensemble.

Lot 7 (shadow + canary) :

```bash
bash scripts/demo-lot7.sh
```

Configure shadow/canary via `PUT /api/admin/shadow` et `PUT /api/admin/canary` (aussi page Modèles), envoie des complétions, vérifie métriques + événements `fleet_shadow` / `fleet_canary`.

Lot 8 (host-agent ops) :

```bash
bash scripts/demo-lot8.sh
```

Vérifie `/api/admin/host-onboarding`, `/api/admin/hosts/{host}/agent/test`, la remontée heartbeat/version/inventaire CPU/GPU et la timeline `fleet_enroll`/état agent — sans considérer la recette Ubuntu réelle comme validée.

Lot 9 (MCP flotte) :

```bash
bash scripts/demo-lot9.sh
```

Vérifie `POST /mcp` (`tools/list` + `tools/call`) comme URL MCP flotte unique, l’audit des tool calls dans `/api/admin/audit`, puis l’ouverture du circuit breaker après 3 échecs consécutifs sur `/mcp/demo-readonly`.

Lot 10 (gouvernance clés + SSO groupes) :

```bash
cd gateway && go test ./internal/auth ./internal/mcp ./internal/oidc -count=1
cd console && pnpm run build
```

Vérifie dans **Applications** la création/édition d’une clé avec IPs/CIDR, fenêtres UTC, services/tools MCP, puis le bloc **Mapping groupes SSO → rôles console**. Côté API, les refus `ip_forbidden` / `schedule_forbidden` apparaissent dans `/api/admin/refusals`.

Lot 11 (sticky KV-cache + routage VRAM) :

```bash
bash scripts/demo-lot11.sh
```

Active `vram_load` + sticky, vérifie `X-Uniflot-Session` / `X-Uniflot-Sticky` (`new` → `hit` → `miss` après drain), l’événement timeline `fleet_sticky_failover`, et la préférence du nœud à VRAM libre la plus haute.

Lot 12 (warm pool + truncation) :

```bash
bash scripts/demo-lot12.sh
```

Active le warm pool + pin, réconcilie (`keep_alive`), et vérifie `X-Uniflot-Context: sliding…` sous plafond tokens.

Lot 13 (stream coalesce + batch embeddings) :

```bash
bash scripts/demo-lot13.sh
```

Configure coalesce / timeout / `embed_batch_max`, vérifie `X-Uniflot-Stream: coalesce` sur le SSE et `X-Uniflot-Embed-Batch: 3/2` sur `/v1/embeddings`.

Lot 14 (cache sémantique + soft limits / VIP) :

```bash
bash scripts/demo-lot14.sh
```

Active le cache TTL + soft RPM + file VIP/batch, vérifie `X-Uniflot-Cache: miss` → `hit` et `X-Uniflot-Priority` (`vip` chat / `batch` embeddings).

Lot 15 (métriques TTFT + canary dual-path) :

```bash
bash scripts/demo-lot15.sh
```

Active la collecte p50/p95, vérifie `/metrics` + `/v1/metrics` + `/api/admin/perf-metrics`, configure dual-path canary et lit `gap_ms_p50` / `recommendation` sur `/api/admin/canary/perf`.

Lot 16 (SDK OpenAI + compat tools/JSON) :

```bash
bash scripts/demo-lot16.sh
cd sdk/python && pip install -e '.[dev]' && pytest -q
cd sdk/typescript && npm install && npm test
```

Vérifie `tools` / `response_format` sur `/v1/chat/completions` (`X-Uniflot-OpenAI-Compat`), embeddings, et les SDKs `uniflot` / `@uniflot/sdk` (retries + `last_headers`). Matrice de relay : `docs/compatibility.md`.

Lot 17 (webhooks flotte + presets IDE) :

```bash
bash scripts/demo-lot17.sh
```

One-liner proxy : `OPENAI_BASE_URL=http://localhost:8080/v1` — presets dans `presets/` et `docs/ide-presets.md`. Admin : `GET|POST /api/admin/webhooks`, `GET /api/admin/ide-presets`. Événements : `node_drain`, `model_unavailable`, `quota_soft` (HMAC `X-Uniflot-Signature`).

Lot 18 (discovery + request ID / trace) :

```bash
bash scripts/demo-lot18.sh
```

Vérifie `GET /.well-known/uniflot.json` (modèles, caps MCP, limites, protocoles), l’écho `X-Request-Id` / `traceparent` sur chat + OpenAI, et le passthrough amont (`fake-ollama /debug/last-headers`). L’audit MCP stocke `correlation_id` = `X-Request-Id`.

Lot 19 (vision + MCP-as-tools) :

```bash
bash scripts/demo-lot19.sh
```

Vérifie le refus vision sur un modèle text-only, `GET /v1/mcp/tools`, et l’injection/exécution MCP via `X-Uniflot-MCP-Tools` sur `/v1/chat/completions`.

Lot 20 (jetons TTL + contract tests) :

```bash
bash scripts/demo-lot20.sh
# ou : docker compose --profile contracts up --build --abort-on-container-exit
```

Mint `POST /v1/auth/token` (JWT HS256, `X-Uniflot-Auth: ttl`), docs `docs/ci-tokens.md` + `docs/contract-tests.md`, suite publique `contracts/`.

## Tests automatisés

```bash
cd gateway && go test ./internal/connectors/ ./internal/admin/ ./internal/router/ ./internal/mcp/ ./internal/auth/ ./internal/quota/ ./internal/oidc/ ./internal/metrics/ ./internal/discovery/ ./internal/trace/ ./internal/webhooks/ -count=1
cd host-agent && go test ./... -count=1
cd console && pnpm install && pnpm run build
cd sdk/python && pip install -e '.[dev]' && pytest -q
cd sdk/typescript && npm install && npm test && npm run build
cd contracts && UNIFLOT_BASE_URL=http://localhost:8080 UNIFLOT_API_KEY=demo-client-key go test -count=1 ./...
```

Docs : `docs/webui.md`, `docs/compatibility.md`, `docs/ide-presets.md`, `docs/host-agent.md`, `docs/lot5-recette.md`, `sdk/python/README.md`, `sdk/typescript/README.md`.

Déploiement AWX / Traefik (externe) : `ansible/README.md` — playbook `ansible/playbooks/deploy.yml`, labels Traefik uniquement (pas d’installation Traefik).

## Architecture

- `gateway/` — Go (routeur, admin RBAC, OIDC mock, quotas, audit, webhooks, discovery, connecteur host-agent)
- `host-agent/` — binaire `uniflot-host-agent` (API restreinte sur l’hôte)
- `console/` — Nuxt 4.6.4
- `sdk/python`, `sdk/typescript` — clients officiels OpenAI drop-in
- `presets/` — Cursor / Continue / Open WebUI
- `fake-ollama/`, `fake-mcp/`
- Migrations `001`…`016_lot17`

Limite V1 : une instance gateway ; compteurs / quotas / drainage en mémoire processus.
