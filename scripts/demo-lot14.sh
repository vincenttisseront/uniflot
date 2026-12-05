#!/usr/bin/env bash
# Démo / smoke lot 14 — cache sémantique + soft limits / VIP queue.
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

echo "== enable response cache + soft limits + VIP queue =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/cache-vip" \
  -d '{"response_cache_enabled":true,"response_cache_ttl_seconds":300,"response_cache_max_entries":1024,"soft_limits_enabled":true,"soft_rpm_wait_ms":5000,"priority_queue_enabled":true,"queue_wait_ms":2000,"queue_max":16}' \
  >/tmp/uniflot-lot14-settings.json
python3 - <<'PY'
import json
s=json.load(open("/tmp/uniflot-lot14-settings.json"))
assert s.get("response_cache_enabled") is True, s
assert s.get("soft_limits_enabled") is True, s
assert s.get("priority_queue_enabled") is True, s
print("settings ok", {k:s[k] for k in ("response_cache_enabled","soft_limits_enabled","priority_queue_enabled")})
PY

echo "== cache miss then hit =="
BODY='{"model":"code","stream":false,"messages":[{"role":"user","content":"lot14-cache-ping"}]}'
HDR1=$(curl -sD - -o /tmp/uniflot-lot14-miss.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -H 'X-Uniflot-Priority: vip' \
  -d "$BODY" \
  "$BASE/v1/chat/completions")
echo "$HDR1" | grep -qi 'X-Uniflot-Cache: *miss' || {
  echo "attendu X-Uniflot-Cache: miss"
  echo "$HDR1"
  cat /tmp/uniflot-lot14-miss.json
  exit 1
}
echo "$HDR1" | grep -qi 'X-Uniflot-Priority: *vip' || {
  echo "attendu X-Uniflot-Priority: vip"
  echo "$HDR1"
  exit 1
}

HDR2=$(curl -sD - -o /tmp/uniflot-lot14-hit.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d "$BODY" \
  "$BASE/v1/chat/completions")
echo "$HDR2" | grep -qi 'X-Uniflot-Cache: *hit' || {
  echo "attendu X-Uniflot-Cache: hit"
  echo "$HDR2"
  cat /tmp/uniflot-lot14-hit.json
  exit 1
}
python3 - <<'PY'
import json
a=json.load(open("/tmp/uniflot-lot14-miss.json"))
b=json.load(open("/tmp/uniflot-lot14-hit.json"))
assert a.get("object")=="chat.completion", a
assert b.get("choices") and a.get("choices"), (a,b)
print("cache hit body ok")
PY

echo "== embeddings default batch priority =="
HDR3=$(curl -sD - -o /tmp/uniflot-lot14-embed.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"model":"code","input":"prio"}' \
  "$BASE/v1/embeddings")
echo "$HDR3" | grep -qi 'X-Uniflot-Priority: *batch' || {
  echo "attendu X-Uniflot-Priority: batch sur embeddings"
  echo "$HDR3"
  exit 1
}

echo "OK lot 14"
