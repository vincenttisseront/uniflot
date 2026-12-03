# Uniflot

Passerelle et console d’exploitation pour une flotte Ollama / LLM / MCP.

- **Lot 1** : inventaire démo A/B, drainage, bascule `code`, console flotte.
- **Lot 2** : catalogue fédéré `/api/tags`, répartiteur global (charge croisée), façades Ollama + OpenAI, diagnostic amont, écran Modèles.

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
| PostgreSQL | localhost:5432 |

Identifiants **démo uniquement** (voir `.env.example`) :

- Console admin : `admin` / `demo-admin-password`
- Clé flotte : `demo-client-key`
- Clé limitée à `redaction:latest` : `demo-redaction-key`
- Jetons amont : `fake-token-a`, `fake-token-b`
- Capacité seed : 4 places / hôte (groupes de capacité)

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

## Tests automatisés

```bash
cd gateway && go test ./internal/router/ -count=1 -v
```

Couverture lot 2 : recette §3 (tags, charge croisée, 503, sync), politiques (min load / priorité / pondérée / dérogation), plafond groupe, file, empreinte divergente, OpenAI ± SSE, jeton amont vs panne réseau, drain lot 1.

## Architecture

- `gateway/` — Go (routeur, catalogue, admin, stub `ServiceController`)
- `console/` — Nuxt 3 (vue d’ensemble, flotte, **modèles/routage**)
- `fake-ollama/` — faux Ollama + endpoints `/debug/*` pour la recette
- `gateway/migrations/` — `001_init` + `002_lot2`

Limite V1 : une instance gateway ; compteurs / drainage / file en mémoire processus.
