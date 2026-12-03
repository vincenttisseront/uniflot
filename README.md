# Uniflot

Passerelle et console d’exploitation pour une flotte Ollama / LLM / MCP.

Lot 1 : premier trajet complet — inventaire démo A/B, drainage, bascule du modèle public `code`, console ops FR.

## Démarrage démo (sans GPU)

```bash
docker compose --profile demo up --build
```

Services :

| Service | URL |
|---|---|
| Console | http://localhost:3000 |
| Passerelle (API Ollama) | http://localhost:8080 |
| Faux Ollama A | http://localhost:11434 |
| Faux Ollama B | http://localhost:11435 |
| PostgreSQL | localhost:5432 |

Identifiants **démo uniquement** (voir aussi `.env.example`) :

- Console admin : `admin` / `demo-admin-password`
- Clé cliente API : `demo-client-key` (`Authorization: Bearer demo-client-key`)
- Jetons amont fictifs : `fake-token-a`, `fake-token-b`

Arrêt :

```bash
docker compose --profile demo down
```

## Recette lot 1

1. Démarrer le profil demo (commande ci-dessus).
2. Ouvrir la console, se connecter, vérifier le badge **Démonstration**.
3. Vue **Flotte** : `ubuntu-a` / `ubuntu-b`, modèle `code:latest` sur les deux.
4. Lancer une génération longue via la passerelle :

```bash
curl -N -H "Authorization: Bearer demo-client-key" \
  -H "Content-Type: application/json" \
  -d '{"model":"code","prompt":"bonjour","stream":true}' \
  http://localhost:8080/api/generate
```

5. Ouvrir la fiche `ubuntu-a` (ou le serveur qui a pris le flux) → requête active visible.
6. **Retirer du trafic** → confirmer. Le flux en cours se termine ; l’admission passe en drainage puis hors trafic.
7. Relancer la même requête `code` : elle part sur l’autre serveur (en-tête `X-Uniflot-Service` / compteurs `/debug/stats` des faux Ollama).

## Tests automatisés

Depuis la racine (Go 1.22+) :

```bash
cd gateway && go test ./internal/router/ -count=1 -v
```

Couverture actuelle : drainage non interruptif + bascule `code` vers l’autre réplique ; préférence de charge.

Tests / recettes **restants** (hors lot 1 ou non exécutés ici) : `docker compose` healthy end-to-end (nécessite Docker), fédération tags complète, SDK OpenAI, MCP, SSO, connecteur Ubuntu réel, a11y navigateur.

## Architecture (lot 1)

- `gateway/` — binaire Go (routeur + admin + stub `ServiceController`)
- `console/` — Nuxt 3 / Vue / TypeScript
- `fake-ollama/` — faux serveurs Ollama à jetons
- `compose.yaml` — profil `demo`
- `gateway/migrations/` — schéma PostgreSQL minimal

Limite V1 : une seule instance gateway ; compteurs et drainage en mémoire processus.
