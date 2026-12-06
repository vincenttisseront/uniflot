# Matrice de compatibilité Uniflot

Routes, paramètres et versions **réellement testés**. Une option non listée peut renvoyer une erreur explicite.

## Façades clients

| Interface | Route | Paramètres / notes | Version / statut |
|---|---|---|---|
| Ollama | TLS amont self-signed | `services.tls_skip_verify` (console fiche service) + `DEMO_MODE` ou `ALLOW_INSECURE_UPSTREAM_TLS=true` — équivalent `curl -k` | Lab uniquement |
| Ollama | `GET /api/tags` | Catalogue fédéré filtrée par droits clé | Testé lots 2–4 |
| Ollama | `POST /api/show` | `model` | Testé lot 2 |
| Ollama | `POST /api/chat`, `/api/generate` | `model`, stream NDJSON / JSON | Testé lots 1–2 |
| Ollama | `POST /api/embed` | si modèle embeddings | Présent |
| Ollama | `pull` / `delete` / `create` / `push` | **non exposés** → 405 | Testé |
| OpenAI | `GET /v1/models` | Même registre | Testé lot 2 |
| OpenAI | `POST /v1/chat/completions` | ± SSE ; tools / `response_format` → Ollama (`kind=ollama`) ; **passthrough** `/v1/chat/completions` pour amont OpenAI-compat (`kind=openai` / llama.cpp / vLLM / TGI) ; vision + MCP-as-tools (lots 16, **19**) | Testé lots 2–3, 13, 16, **19** + openai upstream |
| OpenAI | `GET /v1/mcp/tools` | Catalogue MCP flotte au format `tools[]` OpenAI | Testé lot **19** |
| OpenAI | `POST /v1/embeddings` | `input` string ou `string[]` ; batch gateway ; amont Ollama `/api/embed` ou OpenAI `/v1/embeddings` selon `kind` | Testé lot 13 + openai upstream |
| Amont | `kind=openai` (llama.cpp / vLLM / TGI) | Sonde `GET /v1/models` ; chat/embed natifs OpenAI ; warm pool Ollama-only (skip) ; façade client Ollama `/api/*` → 501 (utiliser `/v1`) | Présent |
| SDK Python | `sdk/python` (`uniflot.Uniflot`) | Drop-in OpenAI SDK ; retries ; `last_headers` `X-Uniflot-*` | Testé lot 16 |
| SDK TypeScript | `sdk/typescript` (`@uniflot/sdk`) | Drop-in OpenAI SDK ; retries ; `lastHeaders` | Testé lot 16 |
| MCP | `/mcp/{service}` | Streamable HTTP, `tools/list`, `tools/call` | **2025-03-26** lot 3 |
| Admin | `/api/admin/*` | Cookie / Bearer session ; RBAC rôles | Lot 4 |
| Admin pilotage | `POST .../services/{svc}/start\|stop\|restart` | `confirm=true` ; drain+timeout sans force ; phases opération | Lot 5 |
| Admin pilotage | `GET .../operations/{id}`, `.../remote-status` | Suivi phase / état agent | Lot 5 |
| Admin hôte | `PUT /api/admin/hosts/{host}/agent` | URL + jeton agent (admin) | Lot 5 |
| Host agent | `/v1/services/*`, `/v1/operations/*` | Bearer fort ; allow-list uniquement | Lot 5 |

## Authentification

| Mécanisme | Config | Testé |
|---|---|---|
| Clé cliente Bearer / `X-API-Key` | DB + seed démo | Oui |
| Quota RPM par clé | `rpm_limit` ; 429 `kind=client_quota` avant amont | Oui (unit) |
| Suspendre / révoquer | Statuts `suspended` / `revoked` | Oui (unit) |
| Session locale | Comptes DB ; désactivable `LOCAL_AUTH_ENABLED` | Oui |
| Bootstrap 1er admin | `POST /api/admin/auth/bootstrap` si aucun compte local non-emergency | Oui (unit) |
| Compte de secours | `EMERGENCY_ADMIN_*` + flag `emergency` | Documenté + seed |
| OIDC code flow | Env `OIDC_*` ; mock `OIDC_MOCK=true` | Oui (mock unit) |
| Jetons TTL (CI) | JWT HS256 `POST /v1/auth/token` / admin mint ; héritage ACL clé parente ; `X-Uniflot-Auth: ttl` | Oui (lot 20) |

## Rôles serveur

| Rôle | Droits |
|---|---|
| `administrateur` | Tout admin + clés + backup |
| `operateur` | Flotte / activité / audit lecture ; pas révocation clés |
| `utilisateur_chat` | Chat uniquement ; arrêt/pilotage **refusé** (403) |

## Pilotage (lot 5)

| Situation | Comportement |
|---|---|
| Pas d’agent sur l’hôte | UI « Pilotage distant non configuré » ; API `501` |
| Drain timeout | Phase `timed_out` ; **pas** d’arrêt forcé |
| Commande agent OK | Phase `completed` ≠ admission trafic (rotation manuelle après santé) |

## Routage perf (lot 11)

| Mécanisme | Détail | Statut |
|---|---|---|
| Sticky KV-cache | Header `X-Uniflot-Session` in/out ; `X-Uniflot-Sticky` = `new`/`hit`/`miss`/`disabled` ; TTL via `fleet_settings.sticky_*` | Testé lot 11 |
| Politique `vram_load` | Score `0.55×load + 0.45×(1−freeVRAM)` ; fallback charge si pas de GPU | Testé lot 11 |
| Tie-break `min_load` | À charge égale, préfère plus de VRAM libre | Testé lot 11 |
| Timeline | `fleet_sticky_failover` quand l’affinité est remappée | Testé lot 11 |

## Warm pool & contexte (lot 12)

| Mécanisme | Détail | Statut |
|---|---|---|
| Warm pool | `fleet_settings.warm_pool_*` ; pins `POST /api/admin/warm-pool/pin` ; reconcile charge via Ollama `keep_alive` ; timeline `fleet_warm_pool` | Testé lot 12 |
| Truncation contexte | Modes `off` / `sliding` / `summary` ; plafond `context_max_tokens` ; header `X-Uniflot-Context` | Testé lot 12 |

## Streaming & embeddings (lot 13)

| Mécanisme | Détail | Statut |
|---|---|---|
| Chunk coalescing | `stream_coalesce_ms` / `stream_coalesce_max_bytes` ; header `X-Uniflot-Stream` = `coalesce`/`passthrough`/`backpressure` | Testé lot 13 |
| Slow-client abort | `stream_write_timeout_ms` : annule l’amont si l’écriture client bloque (libère le worker Ollama + siège) | Testé lot 13 |
| Batch embeddings | `POST /v1/embeddings` ; découpe `embed_batch_max` + parallélisme `embed_batch_concurrency` vers `/api/embed` ; header `X-Uniflot-Embed-Batch: inputs/batches` | Testé lot 13 |
| Admin | `GET\|PUT /api/admin/stream-embed` (+ champs sur `/api/admin/routing`) | Testé lot 13 |

## Cache & files VIP (lot 14)

| Mécanisme | Détail | Statut |
|---|---|---|
| Cache sémantique | Clé `sha256(model + prompt)` ; TTL / max entrées ; non-stream seulement ; header `X-Uniflot-Cache` = `hit`/`miss`/`bypass`/`disabled` | Testé lot 14 |
| Soft RPM | `soft_limits_enabled` : attente bornée (`soft_rpm_wait_ms`) au lieu d’un 429 immédiat ; `X-Uniflot-Quota` = `soft_wait` / `soft_exhausted` | Testé lot 14 |
| File VIP / batch | Header `X-Uniflot-Priority: vip\|interactive\|batch` ; embeddings défaut `batch` ; VIP servi avant batch sous saturation | Testé lot 14 |
| Admin | `GET\|PUT /api/admin/cache-vip` (+ champs sur `/api/admin/routing`) | Testé lot 14 |

## SDK & compat OpenAI étendue (lot 16)

Header de diagnostic : `X-Uniflot-OpenAI-Compat` = `basic` | `tools` | `json` | `tool_choice` | `vision` | `mcp_tools` (combinables).

### Matrice de relay OpenAI → Ollama (`POST /v1/chat/completions`)

| Champ OpenAI | Relais Ollama `/api/chat` | Notes |
|---|---|---|
| `model` | `model` (nom upstream) | Mapping catalogue public → upstream |
| `messages[].role` / `content` | `content` + `images[]` | Multimodal : `image_url` data URL / http(s) → base64 Ollama (lot 19) |
| `messages[].tool_calls` | `tool_calls` | `function.arguments` string JSON → objet Ollama |
| `messages[].tool_call_id` / `name` | conservés | Rôle `tool` |
| `tools[]` | `tools` | Schéma function OpenAI (même forme) |
| `tool_choice` | `tool_choice` | `auto` / `none` / objet function |
| `response_format.type=json_object` | `format: "json"` | |
| `response_format.type=json_schema` | `format: <schema>` | Extrait `json_schema.schema` si présent |
| `response_format.type=text` | *(omis)* | Pas de champ `format` |
| `stream` | `stream` | SSE OpenAI ; `tool_calls` sur chunk final |
| `temperature`, `top_p`, `max_tokens`, `n`, `stop`, `seed`, `user`, penalties, `logit_bias` | **non relayés** | Ignorés silencieusement |
| `functions` / `function_call` (legacy) | **non relayés** | Utiliser `tools` |
| `parallel_tool_calls` | **non relayé** | |

Réponse : `message.tool_calls` Ollama → OpenAI (`arguments` re-sérialisés en string JSON, `finish_reason=tool_calls`, ids synthétiques si absents).

Embeddings : déjà `POST /v1/embeddings` → Ollama `/api/embed` (lot 13) ; SDKs exposent `client.embeddings.create`.

## Vision multimodal (lot 19)

| Surface | Comportement |
|---|---|
| OpenAI `image_url` | `data:image/...;base64,...` ou URL `http(s)` (fetch gateway ≤15s / 20 MiB) → `messages[].images` Ollama |
| Capacité nœud | Probe `/api/show` : `capabilities` contient `vision` (fallback familles `clip` / nom `llava`…) |
| Refus | HTTP **400** `code=vision_unsupported` + header `X-Uniflot-Vision: unsupported` |
| OK | Header `X-Uniflot-Vision: passthrough` ; Ollama natif `/api/chat` idem si `images` présents |
| Fake | `fake-ollama` expose `capabilities` vision pour modèles `llava`/`vision`/… ; `/debug/last-chat` |

## MCP-as-tools OpenAI (lot 19)

| Surface | Comportement |
|---|---|
| `GET /v1/mcp/tools` | Catalogue MCP flotte (ACL clé) au format OpenAI `tools[]` |
| Header `X-Uniflot-MCP-Tools: 1` | Injecte le catalogue dans `tools` de `/v1/chat/completions` |
| Exécution | Si tous les `tool_calls` sont MCP : exécution server-side (`tools/call`) + re-prompt Ollama (max 3 tours, non-stream) |
| Headers | `X-Uniflot-MCP-Tools: injected=N,executed=M` ; compat `mcp_tools` |
| Stream | Injection OK ; pas de boucle d’exécution (le client reçoit les `tool_calls`) |

## Codes d’erreur routage

| Situation | HTTP | `kind` / corps |
|---|---|---|
| Quota application | 429 | `client_quota` (soft : après attente `soft_rpm_wait_ms`) |
| Flotte saturée / file | 429 | `fleet saturated` (+ journal `fleet_saturated`) ; VIP prioritaire si file activée |
| Modèle sans réplique | 503 | no healthy replica |
| Modèle inconnu / interdit | 404 | model not found |
| Vision non supportée | 400 | `vision_unsupported` (`X-Uniflot-Vision: unsupported`) |
| Clé suspendue | 403 | `suspended_key` |
| Clé révoquée / invalide | 401 | — |

## Webhooks flotte (lot 17)

Endpoints admin : `GET|POST /api/admin/webhooks`, `GET|PUT|DELETE /api/admin/webhooks/{id}`, `POST …/test`, `GET …/deliveries`.

| Événement | Déclencheur | Payload `data` (indicatif) |
|---|---|---|
| `node_drain` | `Fleet.Drain` (admin / remote / sync) | `service_id`, `admission` |
| `model_unavailable` | 503 `ErrNoReplica` (debounce 30s / modèle) | `model` |
| `quota_soft` | soft RPM `soft_wait` / `soft_exhausted` (debounce / clé) | `key_id`, `phase`, `rpm_limit` |

Livraison : `POST` JSON `{id,type,created_at,data}` ; en-têtes `X-Uniflot-Event`, `X-Uniflot-Delivery`, `X-Uniflot-Signature: sha256=<hmac>`.

## Presets IDE (lot 17)

One-liner : `OPENAI_BASE_URL=<gateway>/v1` — voir `docs/ide-presets.md` et `presets/{cursor,continue,open-webui}.*`. Admin : `GET /api/admin/ide-presets`.

## Discovery & corrélation (lot 18)

| Surface | Détail | Statut |
|---|---|---|
| `GET /.well-known/uniflot.json` | Public ; `schema_version`, modèles flotte, caps MCP (`2025-03-26`), limites (`queue_*`, soft RPM, priorités), protocoles OpenAI/Ollama/MCP | Testé lot 18 |
| `X-Request-Id` | Inbound → écho réponse + amont Ollama/MCP ; généré si absent | Testé lot 18 |
| `traceparent` / `tracestate` | Passthrough uniquement (jamais synthétisés) | Testé lot 18 |
| `X-Uniflot-Request` | Siège gateway (`req_<uuid>`) — distinct du request id client | Inchangé |
| Audit MCP | `mcp_tool_calls.correlation_id` = `X-Request-Id` | Testé lot 18 |
| Refus | `refusal_events.correlation_id` renseigné depuis le même header | Testé lot 18 |

## Jetons TTL & contract tests (lot 20)

| Surface | Détail | Statut |
|---|---|---|
| `POST /v1/auth/token` | Mint JWT depuis clé parente ; `ttl_seconds` (défaut 900, max 86400) | Testé lot 20 |
| `POST /api/admin/tokens` | Mint admin `{key_id,ttl_seconds}` | Testé lot 20 |
| `POST /api/admin/keys/{id}/tokens` | Idem sous la clé | Testé lot 20 |
| Auth Bearer JWT | Résolution `key_id` + statut parent ; header `X-Uniflot-Auth: ttl` | Testé lot 20 |
| Discovery | `protocols.uniflot.ttl_tokens` + `openai_compatible.auth_token` | Testé lot 20 |
| Contract suite | `contracts/` + Compose profile `contracts` | Testé lot 20 |

Docs : `docs/ci-tokens.md`, `docs/contract-tests.md`.
