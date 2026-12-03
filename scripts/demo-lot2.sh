#!/usr/bin/env bash
# Recette lot 2 — client pointant uniquement sur la passerelle (sans alias manuel).
set -euo pipefail
BASE="${UNIFLOT_URL:-http://localhost:8080}"
FLEET_KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"
RED_KEY="${DEMO_REDACTION_API_KEY:-demo-redaction-key}"

echo "== GET /api/tags (flotte) =="
curl -sS -H "Authorization: Bearer $FLEET_KEY" "$BASE/api/tags" | tee /tmp/uniflot-tags.json
echo
echo "== GET /api/tags (clé rédaction seule) =="
curl -sS -H "Authorization: Bearer $RED_KEY" "$BASE/api/tags"
echo
echo "== GET /v1/models =="
curl -sS -H "Authorization: Bearer $FLEET_KEY" "$BASE/v1/models"
echo
echo "== POST /v1/chat/completions (non stream) =="
curl -sS -H "Authorization: Bearer $FLEET_KEY" -H "Content-Type: application/json" \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"ping"}]}' \
  "$BASE/v1/chat/completions"
echo
echo "OK — voir aussi console Modèles et scripts/demo-generate.sh"
