#!/usr/bin/env bash
# Démo / smoke lot 18 — discovery well-known + request ID / traceparent.
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"
FAKE_A="${FAKE_OLLAMA_A_URL:-http://localhost:11434}"

echo "== public discovery /.well-known/uniflot.json =="
curl -sf "$BASE/.well-known/uniflot.json" | tee /tmp/uniflot-lot18-discovery.json
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot18-discovery.json"))
assert d["schema_version"]==1 and d["name"]=="uniflot", d
assert "/v1/chat/completions" in str(d["protocols"]), d["protocols"]
assert "2025-03-26" in d["mcp"]["protocol_versions"], d["mcp"]
assert "X-Request-Id" in d["headers"]["passthrough_inbound"], d["headers"]
print("discovery ok", "models=", len(d["models"].get("available") or []))
PY

echo "== chat with X-Request-Id + traceparent =="
RID="lot18-$(date +%s)"
TP="00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
HDRS=$(mktemp)
curl -sf -D "$HDRS" -o /tmp/uniflot-lot18-chat.json \
  -X POST -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -H "X-Request-Id: $RID" -H "traceparent: $TP" \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"lot18"}]}' \
  "$BASE/api/chat"
python3 - <<PY
import re
rid="$RID"
tp="$TP"
hdrs=open("$HDRS").read()
assert re.search(r"(?i)^X-Request-Id:\s*%s\s*$"%re.escape(rid), hdrs, re.M), hdrs
assert re.search(r"(?i)^X-Uniflot-Request:\s*req_", hdrs, re.M), hdrs
print("response echo ok")
PY

echo "== fake-ollama saw passthrough headers (optional) =="
if curl -sf "$FAKE_A/debug/last-headers" >/tmp/uniflot-lot18-up.json 2>/dev/null; then
  python3 - <<PY
import json
d=json.load(open("/tmp/uniflot-lot18-up.json"))
h=d.get("headers") or {}
rid="$RID"
assert h.get("X-Request-Id")==rid or h.get("X-Request-ID")==rid, d
assert h.get("traceparent")=="$TP", d
print("upstream headers ok", d.get("path"))
PY
else
  echo "(skip fake-ollama debug — $FAKE_A unreachable)"
fi

echo "== openai facade echoes request id =="
curl -sf -D /tmp/uniflot-lot18-oa.hdrs -o /tmp/uniflot-lot18-oa.json \
  -X POST -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -H "X-Request-Id: oa-$RID" \
  -d '{"model":"code","stream":false,"messages":[{"role":"user","content":"lot18-oa"}]}' \
  "$BASE/v1/chat/completions"
grep -qi "X-Request-Id: oa-$RID" /tmp/uniflot-lot18-oa.hdrs

echo "lot 18 smoke OK"
