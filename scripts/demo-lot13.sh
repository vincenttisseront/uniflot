#!/usr/bin/env bash
# Démo / smoke lot 13 — streaming coalesce + batch embeddings.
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

echo "== config stream coalesce + embed batch =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/stream-embed" \
  -d '{"stream_coalesce_ms":40,"stream_coalesce_max_bytes":4096,"stream_write_timeout_ms":5000,"embed_batch_max":2,"embed_batch_concurrency":2}' \
  >/tmp/uniflot-lot13-settings.json
python3 - <<'PY'
import json
s=json.load(open("/tmp/uniflot-lot13-settings.json"))
assert s.get("stream_coalesce_ms") == 40, s
assert s.get("embed_batch_max") == 2, s
print("settings ok", s)
PY

echo "== streaming SSE header X-Uniflot-Stream =="
HDR=$(curl -sD - -o /tmp/uniflot-lot13-chat.sse -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"model":"code","stream":true,"messages":[{"role":"user","content":"ping"}]}' \
  "$BASE/v1/chat/completions")
echo "$HDR" | grep -qi 'X-Uniflot-Stream: *coalesce' || {
  echo "attendu X-Uniflot-Stream: coalesce"
  echo "$HDR"
  exit 1
}
grep -q '\[DONE\]' /tmp/uniflot-lot13-chat.sse || {
  echo "SSE sans [DONE]"
  cat /tmp/uniflot-lot13-chat.sse
  exit 1
}

echo "== batch embeddings =="
HDR2=$(curl -sD - -o /tmp/uniflot-lot13-embed.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"model":"code","input":["alpha","beta","gamma"]}' \
  "$BASE/v1/embeddings")
echo "$HDR2" | grep -qi 'X-Uniflot-Embed-Batch: *3/2' || {
  echo "attendu X-Uniflot-Embed-Batch: 3/2"
  echo "$HDR2"
  cat /tmp/uniflot-lot13-embed.json
  exit 1
}
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot13-embed.json"))
assert d.get("object")=="list", d
assert len(d.get("data") or [])==3, d
assert d["data"][0]["index"]==0 and d["data"][2]["index"]==2, d
print("embeddings ok n=", len(d["data"]))
PY

echo "OK lot 13"
