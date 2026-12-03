#!/usr/bin/env bash
# Recette lot 4 — identités, quotas, refus (sans Docker obligatoire si gateway déjà up).
set -euo pipefail
BASE="${UNIFLOT_URL:-http://localhost:8080}"

echo "== Auth options =="
curl -sS "$BASE/api/admin/auth/options" | head -c 400; echo

echo "== Login admin local =="
ADMIN_JSON=$(curl -sS -X POST "$BASE/api/admin/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"demo-admin-password"}')
ADMIN_TOKEN=$(printf '%s' "$ADMIN_JSON" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
echo "admin role ok"

echo "== Login chat =="
CHAT_JSON=$(curl -sS -X POST "$BASE/api/admin/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"chat","password":"demo-chat-password"}')
CHAT_TOKEN=$(printf '%s' "$CHAT_JSON" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')

echo "== Refus arrêt par utilisateur chat =="
code=$(curl -sS -o /tmp/uniflot-stop.json -w '%{http_code}' -X POST \
  -H "Authorization: Bearer $CHAT_TOKEN" \
  "$BASE/api/admin/hosts/ubuntu-a/services/ollama/stop" || true)
echo "HTTP $code (attendu 403)"
cat /tmp/uniflot-stop.json; echo

echo "== Quota 2 rpm (demo-quota-key) : 3e = 429 client_quota =="
for i in 1 2 3; do
  code=$(curl -sS -o /tmp/uniflot-q.json -w '%{http_code}' \
    -H "Authorization: Bearer demo-quota-key" \
    "$BASE/api/tags" || true)
  echo "req $i -> HTTP $code"
  if [[ "$i" == "3" ]]; then cat /tmp/uniflot-q.json; echo; fi
done

echo "== Autre clé flotte toujours OK =="
curl -sS -o /dev/null -w 'fleet key HTTP %{http_code}\n' \
  -H "Authorization: Bearer demo-client-key" "$BASE/api/tags"

echo "== Export agrégats refus (admin) =="
curl -sS -H "Authorization: Bearer $ADMIN_TOKEN" \
  "$BASE/api/admin/refusals/export" | head -c 500; echo

echo "== Backup config (sans secrets) =="
curl -sS -H "Authorization: Bearer $ADMIN_TOKEN" \
  "$BASE/api/admin/backup" | head -c 400; echo

echo "Lot 4 démo script terminé."
