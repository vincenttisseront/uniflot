# Uniflot

Passerelle et console d’exploitation pour une flotte Ollama / LLM / MCP.

- **Lot 1** : inventaire démo A/B, drainage, bascule `code`, console flotte.
- **Lot 2** : catalogue fédéré `/api/tags`, répartiteur global, façades Ollama + OpenAI.
- **Lot 3** : proxy MCP Streamable HTTP, chat web.
- **Lot 4** : SSO OIDC + locaux, rôles, clés/quotas, audit, activité, backup, a11y.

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

Identifiants **démo uniquement** (voir `.env.example` — **jamais** en production) :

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

## Tests automatisés

```bash
cd gateway && go test ./internal/router/ ./internal/mcp/ ./internal/auth/ ./internal/quota/ ./internal/oidc/ ./internal/admin/ -count=1 -v
cd console && pnpm install && pnpm run build
```

Docs : `docs/webui.md` (composants + a11y), `docs/compatibility.md` (matrice routes).

## Architecture

- `gateway/` — Go (routeur, admin RBAC, OIDC mock, quotas, audit)
- `console/` — Nuxt 3
- `fake-ollama/`, `fake-mcp/`
- Migrations `001`…`004_lot4`

Limite V1 : une instance gateway ; compteurs / quotas / drainage en mémoire processus.
