#!/usr/bin/env bash
# Recette lot 3 — MCP list/call + refus droits (chat UI à valider au navigateur).
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
FLEET_KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"
NO_MCP_KEY="${DEMO_REDACTION_API_KEY:-demo-redaction-key}"
MCP_SVC="${DEMO_MCP_NAME:-demo-readonly}"

echo "== tools/list (clé flotte) =="
curl -sS -H "Authorization: Bearer ${FLEET_KEY}" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "MCP-Protocol-Version: 2025-03-26" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' \
  "${BASE}/mcp/${MCP_SVC}"
echo

echo "== tools/call lecture seule =="
curl -sS -H "Authorization: Bearer ${FLEET_KEY}" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "MCP-Protocol-Version: 2025-03-26" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"demo_info","arguments":{"topic":"lot3"}}}' \
  "${BASE}/mcp/${MCP_SVC}"
echo

echo "== refus clé sans droit MCP (attendu 403) =="
code=$(curl -sS -o /tmp/uniflot-mcp-deny.json -w '%{http_code}' \
  -H "Authorization: Bearer ${NO_MCP_KEY}" \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":3,"method":"tools/list"}' \
  "${BASE}/mcp/${MCP_SVC}" || true)
echo "HTTP ${code}"
cat /tmp/uniflot-mcp-deny.json
echo
test "${code}" = "403"

echo "OK lot 3 MCP. Chat : http://localhost:3000/chat (fragments + Interrompre)."
