#!/usr/bin/env bash
# Démo / smoke lot 5 — sans GPU. Vérifie le message « non configuré » en démo
# et documente les endpoints de pilotage. Ne valide pas un hôte Ubuntu réel.
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
USER="${DEMO_ADMIN_USER:-admin}"
PASS="${DEMO_ADMIN_PASSWORD:-demo-admin-password}"

echo "== login admin =="
TOK=$(curl -sf -X POST "$BASE/api/admin/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER\",\"password\":\"$PASS\"}" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
test -n "$TOK"

echo "== fiche service (pilotage) =="
DETAIL=$(curl -sf -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/hosts/ubuntu-a/services/ollama")
echo "$DETAIL" | grep -q 'remote_control' || { echo "remote_control manquant"; exit 1; }

if echo "$DETAIL" | grep -q '"remote_configured":true'; then
  echo "Agent configuré — tentative restart (confirm)"
  curl -sf -X POST -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
    -d '{"confirm":true}' \
    "$BASE/api/admin/hosts/ubuntu-a/services/ollama/restart" | tee /tmp/uniflot-lot5-restart.json
else
  echo "Pilotage distant non configuré (attendu sans DEMO_HOST_AGENT_*)"
  CODE=$(curl -s -o /tmp/uniflot-lot5-stop.json -w '%{http_code}' -X POST \
    -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
    -d '{"confirm":true,"skip_drain":true}' \
    "$BASE/api/admin/hosts/ubuntu-a/services/ollama/stop")
  test "$CODE" = "501"
  grep -q 'Pilotage distant non configuré' /tmp/uniflot-lot5-stop.json
fi

echo "OK smoke lot 5 (hôte réel non exercé par ce script)"
echo "Statut validation : lot 5 non validé sur hôte réel"
