# Jetons TTL signés (CI éphémère)

Lot 20 — émettre un JWT court durée pour GitHub Actions / jobs éphémères **sans embarquer la clé longue durée dans le job** (ou pour limiter la fenêtre d’exposition).

## Principe

1. Une **clé cliente parente** reste en coffre (vault / secret store / admin).
2. Au démarrage du job (ou via un step admin), Uniflot mint un **JWT HS256** (`purpose=ci`) avec TTL borné (défaut 15 min, max 24 h).
3. Le job utilise `Authorization: Bearer <jwt>` comme une clé API.
4. Les ACL / quotas / restrictions de la clé parente s’appliquent ; **révoquer ou suspendre la clé parente invalide immédiatement** les jetons (résolution par `key_id`).

Header de diagnostic : `X-Uniflot-Auth: ttl` (JWT) ou `api_key` (clé longue).

## Mint depuis la clé parente

```bash
curl -sS -X POST "$UNIFLOT/v1/auth/token" \
  -H "Authorization: Bearer $PARENT_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"ttl_seconds":900,"label":"gha-build-42"}'
# → { "access_token": "<jwt>", "expires_in": 900, "jti": "...", "key_id": "..." }
```

## Mint admin

```bash
# session admin
curl -sS -X POST "$UNIFLOT/api/admin/tokens" \
  -H "Authorization: Bearer $ADMIN_SESSION" \
  -H "Content-Type: application/json" \
  -d '{"key_id":"<uuid>","ttl_seconds":600,"label":"release"}'

# ou
curl -sS -X POST "$UNIFLOT/api/admin/keys/<id>/tokens" \
  -H "Authorization: Bearer $ADMIN_SESSION" \
  -H "Content-Type: application/json" \
  -d '{"ttl_seconds":600}'
```

## Exemple GitHub Actions

```yaml
jobs:
  infer:
    runs-on: ubuntu-latest
    steps:
      - name: Mint Uniflot TTL token
        id: tok
        env:
          PARENT: ${{ secrets.UNIFLOT_PARENT_KEY }}
          UNIFLOT: ${{ vars.UNIFLOT_BASE_URL }}
        run: |
          RESP=$(curl -sf -X POST "$UNIFLOT/v1/auth/token" \
            -H "Authorization: Bearer $PARENT" \
            -H "Content-Type: application/json" \
            -d '{"ttl_seconds":900,"label":"gha-${{ github.run_id }}"}')
          echo "::add-mask::$(jq -r .access_token <<<"$RESP")"
          echo "token=$(jq -r .access_token <<<"$RESP")" >> "$GITHUB_OUTPUT"
      - name: Call Uniflot
        env:
          OPENAI_BASE_URL: ${{ vars.UNIFLOT_BASE_URL }}/v1
          OPENAI_API_KEY: ${{ steps.tok.outputs.token }}
        run: |
          curl -sf "$OPENAI_BASE_URL/models" -H "Authorization: Bearer $OPENAI_API_KEY"
```

> Idéal : le secret parent vit dans un vault accessible seulement au runner d’émission, ou l’admin mint hors job et injecte uniquement le JWT (TTL court) dans l’environnement du job.

## Discovery

`GET /.well-known/uniflot.json` → `protocols.uniflot.ttl_tokens` décrit mint, algorithme, TTL max.
