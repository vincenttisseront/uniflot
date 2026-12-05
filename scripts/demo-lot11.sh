#!/usr/bin/env bash
# Démo / smoke lot 11 — sticky KV-cache + routage charge/VRAM.
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
USER="${DEMO_ADMIN_USER:-admin}"
PASS="${DEMO_ADMIN_PASSWORD:-demo-admin-password}"
KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"

echo "== login admin =="
TOK=$(curl -sf -X POST "$BASE/api/admin/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER\",\"password\":\"$PASS\"}" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
test -n "$TOK"

echo "== activer politique vram_load + sticky =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/routing" \
  -d '{"routing_policy":"vram_load","sticky_enabled":true,"sticky_ttl_seconds":1800}' \
  >/tmp/uniflot-lot11-routing.json

echo "== sticky: première requête (new) =="
HDR1=$(curl -sD - -o /tmp/uniflot-lot11-chat1.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"sticky-1"}]}' \
  "$BASE/v1/chat/completions")
echo "$HDR1" | grep -qi 'X-Uniflot-Sticky: *new' || {
  echo "attendu X-Uniflot-Sticky: new"
  echo "$HDR1"
  exit 1
}
SID=$(echo "$HDR1" | tr -d '\r' | awk -F': ' 'tolower($1)=="x-uniflot-session"{print $2; exit}')
SVC1=$(echo "$HDR1" | tr -d '\r' | awk -F': ' 'tolower($1)=="x-uniflot-service"{print $2; exit}')
test -n "$SID"
test -n "$SVC1"
echo "session=$SID service=$SVC1"

echo "== sticky: même session (hit) =="
HDR2=$(curl -sD - -o /tmp/uniflot-lot11-chat2.json -X POST \
  -H "Authorization: Bearer $KEY" -H "X-Uniflot-Session: $SID" -H 'Content-Type: application/json' \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"sticky-2"}]}' \
  "$BASE/v1/chat/completions")
echo "$HDR2" | grep -qi 'X-Uniflot-Sticky: *hit' || {
  echo "attendu X-Uniflot-Sticky: hit"
  echo "$HDR2"
  exit 1
}
SVC2=$(echo "$HDR2" | tr -d '\r' | awk -F': ' 'tolower($1)=="x-uniflot-service"{print $2; exit}')
test "$SVC1" = "$SVC2"

echo "== sticky miss après drain du nœud collé =="
FLEET=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet")
HOST=$(echo "$FLEET" | python3 -c "
import json,sys
data=json.load(sys.stdin)
svc='$SVC1'
for s in data.get('services') or []:
    if s.get('service_id')==svc:
        print(s.get('host_name') or ''); break
")
test -n "$HOST"
curl -sf -X POST -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/hosts/$HOST/services/ollama/drain" >/tmp/uniflot-lot11-drain.json

HDR3=$(curl -sD - -o /tmp/uniflot-lot11-chat3.json -X POST \
  -H "Authorization: Bearer $KEY" -H "X-Uniflot-Session: $SID" -H 'Content-Type: application/json' \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"sticky-3"}]}' \
  "$BASE/v1/chat/completions")
echo "$HDR3" | grep -qi 'X-Uniflot-Sticky: *miss' || {
  echo "attendu X-Uniflot-Sticky: miss"
  echo "$HDR3"
  exit 1
}
SVC3=$(echo "$HDR3" | tr -d '\r' | awk -F': ' 'tolower($1)=="x-uniflot-service"{print $2; exit}')
test "$SVC3" != "$SVC1"

echo "== timeline fleet_sticky_failover =="
EVENTS=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet/events?limit=50")
echo "$EVENTS" | grep -q 'fleet_sticky_failover' || {
  echo "fleet_sticky_failover absent"
  echo "$EVENTS"
  exit 1
}

echo "== vram_load : B (plus de VRAM libre) doit être préféré hors sticky =="
curl -sf -X POST -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/hosts/$HOST/services/ollama/admit" >/tmp/uniflot-lot11-admit.json
# nouvelle session → politique vram_load (seed : ubuntu-b a plus de free VRAM)
HDR4=$(curl -sD - -o /tmp/uniflot-lot11-chat4.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"vram-pick"}]}' \
  "$BASE/v1/chat/completions")
SVC4=$(echo "$HDR4" | tr -d '\r' | awk -F': ' 'tolower($1)=="x-uniflot-service"{print $2; exit}')
HOST4=$(echo "$FLEET" | python3 -c "
import json,sys
data=json.load(sys.stdin)
svc='$SVC4'
# refresh not needed for id→host; use previous fleet then re-fetch
" >/dev/null)
FLEET2=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet")
HOST4=$(echo "$FLEET2" | python3 -c "
import json,sys
data=json.load(sys.stdin)
svc='$SVC4'
for s in data.get('services') or []:
    if s.get('service_id')==svc:
        print(s.get('host_name') or ''); break
")
echo "vram pick service=$SVC4 host=$HOST4"
test "$HOST4" = "ubuntu-b"

echo "== remettre politique min_load =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/routing" \
  -d '{"routing_policy":"min_load"}' >/dev/null

echo "OK smoke lot 11 (sticky + vram_load)"
