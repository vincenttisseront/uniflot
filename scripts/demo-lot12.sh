#!/usr/bin/env bash
# Démo / smoke lot 12 — warm pool + truncation contexte.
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

echo "== activer warm pool + context sliding =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/warm-pool" \
  -d '{"warm_pool_enabled":true,"warm_pool_size":2,"warm_keep_alive":"30m","context_mode":"sliding","context_max_tokens":64,"reconcile":true}' \
  >/tmp/uniflot-lot12-warm.json

FLEET=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet")
SVC=$(echo "$FLEET" | python3 -c "
import json,sys
data=json.load(sys.stdin)
for s in data.get('services') or []:
    if s.get('kind')=='mcp': continue
    print(s.get('service_id') or ''); break
")
test -n "$SVC"
echo "service=$SVC"

echo "== pin code:latest =="
curl -sf -X POST -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/warm-pool/pin" \
  -d "{\"service_id\":\"$SVC\",\"upstream_name\":\"code:latest\"}" \
  >/tmp/uniflot-lot12-pin.json

echo "== reconcile =="
curl -sf -X POST -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/warm-pool/reconcile" >/tmp/uniflot-lot12-reconcile.json
python3 - <<'PY'
import json
rep=json.load(open("/tmp/uniflot-lot12-reconcile.json"))
assert rep.get("enabled") is True, rep
print("reconcile ok enabled=", rep.get("enabled"), "services=", len(rep.get("services") or []))
PY

echo "== truncation sliding (header) =="
LONG=$(python3 -c 'print("word "*120)')
HDR=$(curl -sD - -o /tmp/uniflot-lot12-chat.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d "{\"model\":\"code\",\"stream\":false,\"messages\":[
    {\"role\":\"user\",\"content\":\"$LONG\"},
    {\"role\":\"assistant\",\"content\":\"$LONG\"},
    {\"role\":\"user\",\"content\":\"fin\"}
  ]}" \
  "$BASE/v1/chat/completions")
echo "$HDR" | grep -qi 'X-Uniflot-Context: *sliding' || {
  echo "attendu X-Uniflot-Context: sliding…"
  echo "$HDR"
  exit 1
}
echo "OK lot 12"
