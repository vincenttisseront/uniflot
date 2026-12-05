#!/usr/bin/env bash
# Démo / smoke lot 20 — jetons TTL + contract tests sandbox.
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

echo "== mint short-lived JWT via /v1/auth/token =="
curl -sf -D /tmp/uniflot-lot20-mint.hdr -o /tmp/uniflot-lot20-mint.json \
  -X POST -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"ttl_seconds":600,"label":"demo-lot20"}' \
  "$BASE/v1/auth/token"
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot20-mint.json"))
assert d.get("token_type")=="Bearer" and d.get("access_token"), d
assert d.get("purpose")=="ci" and d.get("jti"), d
assert int(d["expires_in"])==600, d
open("/tmp/uniflot-lot20.jwt","w").write(d["access_token"])
print("mint ok jti=", d["jti"], "exp_in=", d["expires_in"])
PY
JWT="$(cat /tmp/uniflot-lot20.jwt)"

echo "== chat with TTL JWT (expect X-Uniflot-Auth: ttl) =="
curl -sf -D /tmp/uniflot-lot20-chat.hdr -o /tmp/uniflot-lot20-chat.json \
  -X POST -H "Authorization: Bearer $JWT" -H 'Content-Type: application/json' \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"lot20-ttl"}]}' \
  "$BASE/v1/chat/completions"
grep -qi 'X-Uniflot-Auth: ttl' /tmp/uniflot-lot20-chat.hdr || {
  echo "attendu X-Uniflot-Auth: ttl"
  cat /tmp/uniflot-lot20-chat.hdr
  exit 1
}

echo "== discovery advertises ttl_tokens =="
curl -sf "$BASE/.well-known/uniflot.json" | tee /tmp/uniflot-lot20-discovery.json >/dev/null
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot20-discovery.json"))
ttl=d["protocols"]["uniflot"]["ttl_tokens"]
assert ttl["mint"]=="/v1/auth/token", ttl
assert "auth_token" in d["protocols"]["openai_compatible"], d["protocols"]["openai_compatible"]
print("discovery ttl_tokens ok")
PY

echo "== sandbox contract suite =="
(
  cd "$ROOT/contracts"
  UNIFLOT_BASE_URL="$BASE" UNIFLOT_API_KEY="$KEY" go test -count=1 -v ./...
)

echo "lot 20 smoke OK"
