#!/usr/bin/env bash
# Démo / smoke lot 9 — catalogue MCP flotte unifié, audit des tool calls, circuit breaker MCP.
set -euo pipefail

BASE="${GATEWAY_URL:-http://localhost:8080}"
USER="${DEMO_ADMIN_USER:-admin}"
PASS="${DEMO_ADMIN_PASSWORD:-demo-admin-password}"
CLIENT_KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"
TMP="$(mktemp -d)"

cleanup() {
  rm -rf "$TMP"
}
trap cleanup EXIT

echo "== login admin =="
TOK=$(curl -sf -X POST "$BASE/api/admin/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER\",\"password\":\"$PASS\"}" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
test -n "$TOK"

echo "== tools/list via URL flotte /mcp =="
LIST=$(curl -sf -X POST "$BASE/mcp" \
  -H "X-API-Key: $CLIENT_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}')
echo "$LIST" | grep -q 'demo_info' || { echo "catalogue MCP flotte incomplet"; echo "$LIST"; exit 1; }

echo "== tools/call via URL flotte /mcp =="
CALL=$(curl -sf -X POST "$BASE/mcp" \
  -H "X-API-Key: $CLIENT_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"demo_info","arguments":{"topic":"lot9","token":"secret-a-ne-pas-journaliser"}}}')
echo "$CALL" | grep -q 'Aucune modification effectuée' || { echo "tools/call flotte échoué"; echo "$CALL"; exit 1; }

echo "== audit admin des tool calls MCP =="
AUDIT=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/audit?limit=20")
echo "$AUDIT" | python3 -c '
import json,sys
d=json.load(sys.stdin)
calls=d.get("mcp_tool_calls") or []
assert calls, d
row=calls[0]
assert row.get("tool_name") == "demo_info", row
assert row.get("backend_service") == "demo-readonly", row
assert "[REDACTED]" in (row.get("args_redacted") or ""), row
print("audit", row["tool_name"], row["backend_service"], row["result"])
'

echo "== ouvrir le circuit breaker en arrêtant fake-mcp =="
docker compose stop fake-mcp >/dev/null
for attempt in 1 2 3; do
  code=$(curl -sS -o "$TMP/breaker-$attempt.out" -w '%{http_code}' -X POST "$BASE/mcp/demo-readonly" \
    -H "X-API-Key: $CLIENT_KEY" \
    -H 'Content-Type: application/json' \
    -d '{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"demo_info","arguments":{"topic":"breaker"}}}' || true)
  test "$code" = "502" || { echo "attendu 502 tentative $attempt, obtenu $code"; cat "$TMP/breaker-$attempt.out"; exit 1; }
done

echo "== 4e appel: breaker déjà ouvert =="
code=$(curl -sS -o "$TMP/breaker-open.out" -w '%{http_code}' -X POST "$BASE/mcp/demo-readonly" \
  -H "X-API-Key: $CLIENT_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"demo_info","arguments":{"topic":"breaker-open"}}}' || true)
test "$code" = "503" || { echo "attendu 503 breaker ouvert, obtenu $code"; cat "$TMP/breaker-open.out"; exit 1; }
grep -q 'circuit breaker MCP ouvert' "$TMP/breaker-open.out" || { echo "message breaker absent"; cat "$TMP/breaker-open.out"; exit 1; }

echo "== redémarrer fake-mcp pour laisser la démo propre =="
docker compose start fake-mcp >/dev/null

echo "OK smoke lot 9 (catalogue flotte + audit + circuit breaker MCP)"
