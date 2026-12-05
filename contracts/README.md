# Uniflot contract tests (sandbox)

Suite publique pour valider un client / intégrateur contre une passerelle Uniflot (lot 20).

## Prérequis

- Gateway joignable (`UNIFLOT_BASE_URL`)
- Clé cliente active (`UNIFLOT_API_KEY`) — la suite mint aussi un jeton TTL et le rejoue

## Lancer localement

```bash
# stack démo déjà up
export UNIFLOT_BASE_URL=http://localhost:8080
export UNIFLOT_API_KEY=demo-client-key
cd contracts && go test -count=1 -v ./...
```

## Compose profile `contracts`

Ajoute le profile aux services démo et exécute le runner :

```bash
docker compose --profile contracts up --build --abort-on-container-exit
# ou contre une démo déjà montée :
docker compose --profile demo --profile contracts run --rm contracts
```

## Couverture

| Test | Surface |
|---|---|
| `TestHealthz` | `GET /healthz` |
| `TestDiscoveryWellKnown` | `GET /.well-known/uniflot.json` (+ `ttl_tokens`) |
| `TestOpenAIModels` | `GET /v1/models` |
| `TestChatCompletions` | `POST /v1/chat/completions` + echo `X-Request-Id` |
| `TestEmbeddings` | `POST /v1/embeddings` |
| `TestTTLTokenMintAndUse` | `POST /v1/auth/token` puis chat avec JWT |
| `TestUnauthorized` | 401 sans clé valide |
| `TestOllamaTags` | `GET /api/tags` |

Variables optionnelles : `UNIFLOT_MODEL` (défaut `code`), `UNIFLOT_EMBED_MODEL`.
