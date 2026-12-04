#!/usr/bin/env bash
# Démo / smoke lot 6 — timeline flotte + bandeau chat ops (sans GPU).
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
USER="${DEMO_ADMIN_USER:-admin}"
PASS="${DEMO_ADMIN_PASSWORD:-demo-admin-password}"

echo "== login admin =="
TOK=$(curl -sf -X POST "$BASE/api/admin/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER\",\"password\":\"$PASS\"}" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
test -n "$TOK"

echo "== timeline flotte (enrôlements seed attendus) =="
EVENTS=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet/events?limit=50")
echo "$EVENTS" | grep -q 'fleet_enroll\|events' || { echo "timeline vide / erreur"; echo "$EVENTS"; exit 1; }

echo "== chat ops snapshot =="
OPS=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/chat/ops")
echo "$OPS" | grep -q '"services"' || { echo "chat/ops manquant"; echo "$OPS"; exit 1; }

echo "== drain ubuntu-a → événement fleet_drain =="
curl -sf -X POST -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/hosts/ubuntu-a/services/ollama/drain" >/tmp/uniflot-lot6-drain.json
EVENTS2=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet/events?limit=20")
echo "$EVENTS2" | grep -q 'fleet_drain' || { echo "fleet_drain absent de la timeline"; echo "$EVENTS2"; exit 1; }

echo "== chat completions headers ops =="
HDRS=$(curl -sD - -o /tmp/uniflot-lot6-chat.json -X POST \
  -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"ping"}]}' \
  "$BASE/api/admin/chat/completions")
echo "$HDRS" | grep -qi 'X-Uniflot-Service' || { echo "X-Uniflot-Service manquant"; echo "$HDRS"; exit 1; }
echo "$HDRS" | grep -qi 'X-Uniflot-Admission' || { echo "X-Uniflot-Admission manquant"; echo "$HDRS"; exit 1; }

# Après drain A, la bascule doit viser B (failover event possible).
EVENTS3=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet/events?limit=30")
echo "$EVENTS3" | grep -q 'fleet_failover\|fleet_drain' || true

echo "== overview incidents drain/maintenance =="
OV=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/overview")
echo "$OV" | grep -q 'draining\|maintenance\|hors trafic' || {
  echo "incident drain attendu sur overview"
  echo "$OV"
  exit 1
}

echo "== remiser A =="
curl -sf -X POST -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/hosts/ubuntu-a/services/ollama/admit" >/tmp/uniflot-lot6-admit.json || true
EVENTS4=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet/events?limit=20")
echo "$EVENTS4" | grep -q 'fleet_admit\|fleet_drain'

echo "OK smoke lot 6 (timeline + chat ops)"
