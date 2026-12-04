#!/usr/bin/env bash
# Démo / smoke lot 7 — shadow traffic + canary de modèle (sans GPU).
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
FAKE_B="${FAKE_OLLAMA_B_URL:-http://localhost:11435}"
USER="${DEMO_ADMIN_USER:-admin}"
PASS="${DEMO_ADMIN_PASSWORD:-demo-admin-password}"
KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"

echo "== login admin =="
TOK=$(curl -sf -X POST "$BASE/api/admin/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER\",\"password\":\"$PASS\"}" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
test -n "$TOK"

echo "== inventaire services (ubuntu-b = candidat) =="
FLEET=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet")
SVC_B=$(echo "$FLEET" | python3 -c '
import json,sys
data=json.load(sys.stdin)
for s in data.get("services") or []:
    if s.get("host_name")=="ubuntu-b" and s.get("kind")!="mcp":
        print(s["service_id"]); break
')
test -n "$SVC_B"
echo "candidate service_id=$SVC_B"

echo "== ajouter code:canary sur faux Ollama B =="
curl -sf -X POST "$FAKE_B/debug/add-model" \
  -H 'Content-Type: application/json' \
  -d '{"name":"code:canary","digest":"sha256:fake-code-canary"}' >/tmp/uniflot-lot7-add-model.json

echo "== sync inventaire =="
curl -sf -X POST -H "Authorization: Bearer $TOK" "$BASE/api/admin/sync" >/tmp/uniflot-lot7-sync.json

echo "== s'assurer que canary est off pendant le test shadow =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/canary" \
  -d "{\"public_model\":\"code\",\"enabled\":false,\"percent\":0,\"canary_service_id\":\"$SVC_B\",\"canary_upstream_name\":\"code:canary\"}" >/dev/null || true

echo "== forcer primaire sur A (drain B) pour shadow A→B =="
curl -sf -X POST -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/hosts/ubuntu-b/services/ollama/drain" >/tmp/uniflot-lot7-drain-b.json

echo "== configurer shadow 100% vers B =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/shadow" \
  -d "{\"public_model\":\"code\",\"enabled\":true,\"percent\":100,\"candidate_service_id\":\"$SVC_B\"}" \
  >/tmp/uniflot-lot7-shadow.json

echo "== requêtes shadow (client key) =="
for i in 1 2 3; do
  curl -sf -X POST \
    -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
    -d "{\"model\":\"code\",\"stream\":false,\"messages\":[{\"role\":\"user\",\"content\":\"shadow-$i\"}]}" \
    "$BASE/v1/chat/completions" >/tmp/uniflot-lot7-shadow-chat-$i.json
done

echo "== attendre outcomes shadow (async) =="
ok=0
for _ in $(seq 1 30); do
  SHADOW=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/shadow")
  total=$(echo "$SHADOW" | python3 -c 'import json,sys; print(int((json.load(sys.stdin).get("metrics") or {}).get("total") or 0))')
  if [ "$total" -ge 1 ]; then
    ok=1
    echo "$SHADOW" | python3 -c '
import json,sys
d=json.load(sys.stdin)
m=d.get("metrics") or {}
print("shadow total", m.get("total"), "divergent", m.get("divergent"), "errors", m.get("errors"))
'
    break
  fi
  sleep 0.2
done
test "$ok" = 1 || { echo "aucun shadow outcome"; echo "$SHADOW"; exit 1; }

echo "== remettre B + activer canary 100% =="
curl -sf -X POST -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/hosts/ubuntu-b/services/ollama/admit" >/tmp/uniflot-lot7-admit-b.json
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/shadow" \
  -d "{\"public_model\":\"code\",\"enabled\":false,\"percent\":0,\"candidate_service_id\":\"$SVC_B\"}" >/dev/null
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/canary" \
  -d "{\"public_model\":\"code\",\"enabled\":true,\"percent\":100,\"canary_service_id\":\"$SVC_B\",\"canary_upstream_name\":\"code:canary\"}" \
  >/tmp/uniflot-lot7-canary.json

echo "== requêtes canary =="
for i in 1 2 3; do
  HDRS=$(curl -sD - -o /tmp/uniflot-lot7-canary-chat-$i.json -X POST \
    -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
    -d "{\"model\":\"code\",\"stream\":false,\"messages\":[{\"role\":\"user\",\"content\":\"canary-$i\"}]}" \
    "$BASE/v1/chat/completions")
  echo "$HDRS" | grep -qi 'X-Uniflot-Canary' || {
    echo "X-Uniflot-Canary manquant (req $i)"
    echo "$HDRS"
    cat /tmp/uniflot-lot7-canary-chat-$i.json
    exit 1
  }
done

CANARY=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/canary")
echo "$CANARY" | python3 -c '
import json,sys
d=json.load(sys.stdin)
m=d.get("metrics") or {}
assert int(m.get("canary") or 0) >= 1, d
print("canary hits", m.get("canary"), "errors", m.get("canary_errors"), "share", m.get("canary_share"))
'

echo "== timeline flotte shadow/canary =="
EVENTS=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet/events?limit=50")
echo "$EVENTS" | grep -q 'fleet_canary' || { echo "fleet_canary absent"; echo "$EVENTS"; exit 1; }
echo "$EVENTS" | grep -q 'fleet_shadow' || { echo "fleet_shadow absent"; echo "$EVENTS"; exit 1; }

echo "== désactiver canary/shadow (nettoyage) =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/canary" \
  -d "{\"public_model\":\"code\",\"enabled\":false,\"percent\":0,\"canary_service_id\":\"$SVC_B\",\"canary_upstream_name\":\"code:canary\"}" >/dev/null
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/shadow" \
  -d "{\"public_model\":\"code\",\"enabled\":false,\"percent\":0,\"candidate_service_id\":\"$SVC_B\"}" >/dev/null

echo "OK smoke lot 7 (shadow + canary)"
