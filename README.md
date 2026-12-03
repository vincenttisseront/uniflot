# Uniflot

Passerelle et console d’exploitation pour une flotte Ollama / LLM / MCP.

- **Lot 1** : inventaire démo A/B, drainage, bascule `code`, console flotte.
- **Lot 2** : catalogue fédéré `/api/tags`, répartiteur global (charge croisée), façades Ollama + OpenAI, diagnostic amont, écran Modèles.
- **Lot 3** : proxy MCP Streamable HTTP `/mcp/{service}`, chat web (fragments + Interrompre), écran Services MCP.

## Démarrage démo (sans GPU)

```bash
docker compose --profile demo up --build
```

| Service | URL |
|---|---|
| Console | http://localhost:3000 |
| Passerelle | http://localhost:8080 |
| Faux Ollama A | http://localhost:11434 |
| Faux Ollama B | http://localhost:11435 |
| Faux MCP | http://localhost:8090 |
| PostgreSQL | localhost:5432 |

Identifiants **démo uniquement** (voir `.env.example`) :

- Console admin : `admin` / `demo-admin-password`
- Clé flotte : `demo-client-key` (MCP + modèles)
- Clé limitée à `redaction:latest` : `demo-redaction-key` (**sans** droit MCP → 403)
- Jetons amont : `fake-token-a`, `fake-token-b`, `fake-mcp-token`
- Capacité seed : 4 places / hôte (groupes de capacité)
- MCP démo : `demo-readonly` → `http://localhost:8080/mcp/demo-readonly`
- Protocole MCP testé : **2025-03-26** (Streamable HTTP)

Arrêt : `docker compose --profile demo down`

## Recette lot 2 (brief §3)

Client Ollama / curl pointant **uniquement** sur la passerelle — aucun alias manuel.

```bash
# Catalogue fédéré : code + redaction + traduction (code une seule fois)
curl -s -H "Authorization: Bearer demo-client-key" http://localhost:8080/api/tags

# Clé restreinte : uniquement redaction
curl -s -H "Authorization: Bearer demo-redaction-key" http://localhost:8080/api/tags

# OpenAI
curl -s -H "Authorization: Bearer demo-client-key" http://localhost:8080/v1/models

# Ou script
bash scripts/demo-lot2.sh
```

Attendu clé flotte : **3** modèles. Après ajout d’un modèle sur B (`POST` faux Ollama `/debug/add-model`) puis sync console / `POST /api/admin/sync`, le client le liste sans changer d’URL ni de clé.

Routage : places actives **tous modèles** / capacité ; `redaction` ne part jamais sur B ; drain A mid-flux → flux finit, `redaction` → `503`, `code` sur B.

**TTL inventaire** : en cas d’échec de sync partiel, le dernier inventaire connu du service est conservé **300 s** par défaut (`fleet_settings.inventory_ttl_seconds`), sans vider les autres serveurs.

## Recette lot 3 (MCP + chat)

```bash
bash scripts/demo-lot3.sh
# Chat navigateur : http://localhost:3000/chat — fragments au fil de l’eau + Interrompre
# Console MCP : http://localhost:3000/mcp — adresse à copier, version, outils (rafraîchir = tools/list seulement)
```

## Tests automatisés

```bash
cd gateway && go test ./internal/router/ ./internal/mcp/ -count=1 -v
```

Couverture lot 2 : recette §3, politiques, plafond, file, empreinte, OpenAI ± SSE, diagnostic amont, drain.

Couverture lot 3 : `tools/list` + `tools/call` lecture seule, refus clé sans droit MCP, pas de rejeu auto d’outil, streaming chat + interruption (libération de place).

## Architecture

- `gateway/` — Go (routeur, catalogue, admin, proxy MCP, stub `ServiceController`)
- `console/` — Nuxt 3 (vue d’ensemble, flotte, modèles, **Services MCP**, **Chat**)
- `fake-ollama/` — faux Ollama + endpoints `/debug/*`
- `fake-mcp/` — faux serveur MCP Streamable HTTP (outil `demo_info` lecture seule)
- `gateway/migrations/` — `001_init` + `002_lot2` + `003_lot3`

Limite V1 : une instance gateway ; compteurs / drainage / file en mémoire processus. Pas de fusion de catalogues MCP.
