#!/usr/bin/env bash
# Démo / smoke lot 8 — inventaire host-agent, heartbeat multi-agent, wizard onboarding.
# Nécessite une gateway locale déjà lancée ; n'exige pas un vrai hôte Ubuntu.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BASE="${GATEWAY_URL:-http://localhost:8080}"
USER="${DEMO_ADMIN_USER:-admin}"
PASS="${DEMO_ADMIN_PASSWORD:-demo-admin-password}"
AGENT_URL="${LOT8_AGENT_URL:-http://127.0.0.1:19100}"
AGENT_TOKEN="${LOT8_AGENT_TOKEN:-lot8-demo-token-123456}"
TMP="$(mktemp -d)"
PID=""

cleanup() {
  if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
    kill "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT

cat >"$TMP/host-agent.yaml" <<EOF
listen: "${AGENT_URL#http://}"
token: "${AGENT_TOKEN}"
declared_capacity: 2
services:
  - name: ollama
    backend: process
    pid_file: "$TMP/demo.pid"
    start_cmd: ["sleep", "60"]
EOF

echo "== démarrer host-agent local simulé =="
(
  cd "$ROOT/host-agent"
  go run ./cmd/uniflot-host-agent -config "$TMP/host-agent.yaml"
) >/tmp/uniflot-lot8-agent.log 2>&1 &
PID=$!
sleep 1

echo "== login admin =="
TOK=$(curl -sf -X POST "$BASE/api/admin/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER\",\"password\":\"$PASS\"}" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
test -n "$TOK"

echo "== générer le wizard onboarding =="
WIZ=$(curl -sf -X POST -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/host-onboarding" \
  -d "{\"host_name\":\"ubuntu-a\",\"agent_base_url\":\"$AGENT_URL\",\"agent_token\":\"$AGENT_TOKEN\",\"service_name\":\"ollama\",\"systemd_unit\":\"ollama.service\",\"declared_capacity\":2}")
echo "$WIZ" | grep -q 'install_one_liner' || { echo "wizard incomplet"; echo "$WIZ"; exit 1; }

echo "== test de connectivité console → host-agent =="
TEST=$(curl -sf -X POST -H "Authorization: Bearer $TOK" \
  "$BASE/api/admin/hosts/ubuntu-a/agent/test")
echo "$TEST" | grep -q '"ok":true' || { echo "test connectivité échoué"; echo "$TEST"; exit 1; }

echo "== flotte : heartbeat/version/hardware =="
FLEET=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet")
echo "$FLEET" | python3 -c '
import json,sys
d=json.load(sys.stdin)
hosts=d.get("hosts") or []
target=next((h for h in hosts if h.get("name")=="ubuntu-a"), None)
assert target, d
assert target.get("agent_version"), target
assert target.get("agent_status_label") in ("Joignable","En attente"), target
print("host", target["name"], "version", target.get("agent_version"), "gpu", target.get("gpu"))
'

echo "== timeline flotte =="
EVENTS=$(curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet/events?limit=30")
echo "$EVENTS" | grep -q 'fleet_enroll\|fleet_agent_online' || { echo "événement lot8 absent"; echo "$EVENTS"; exit 1; }

echo "OK smoke lot 8 (wizard + inventaire host-agent, sans recette Ubuntu réelle)"
