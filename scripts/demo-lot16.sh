#!/usr/bin/env bash
# Démo / smoke lot 16 — SDK OpenAI + tools / response_format / embeddings.
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"

echo "== chat tools (expect finish_reason=tool_calls) =="
curl -sf -D /tmp/uniflot-lot16-tools.hdr -o /tmp/uniflot-lot16-tools.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{
    "model":"code",
    "stream":false,
    "messages":[{"role":"user","content":"weather?"}],
    "tools":[{"type":"function","function":{"name":"get_weather","parameters":{"type":"object"}}}],
    "tool_choice":"auto"
  }' \
  "$BASE/v1/chat/completions"
grep -qi 'X-Uniflot-OpenAI-Compat:.*tools' /tmp/uniflot-lot16-tools.hdr || {
  echo "attendu X-Uniflot-OpenAI-Compat contenant tools"
  cat /tmp/uniflot-lot16-tools.hdr
  exit 1
}
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot16-tools.json"))
c=d["choices"][0]
assert c["finish_reason"]=="tool_calls", c
assert c["message"]["tool_calls"][0]["function"]["name"]=="get_weather", c
args=c["message"]["tool_calls"][0]["function"]["arguments"]
assert isinstance(args,str) and json.loads(args), args
print("tools ok", c["message"]["tool_calls"][0]["function"]["name"])
PY

echo "== chat response_format json_object =="
curl -sf -D /tmp/uniflot-lot16-json.hdr -o /tmp/uniflot-lot16-json.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{
    "model":"code",
    "stream":false,
    "messages":[{"role":"user","content":"json please"}],
    "response_format":{"type":"json_object"}
  }' \
  "$BASE/v1/chat/completions"
grep -qi 'X-Uniflot-OpenAI-Compat:.*json' /tmp/uniflot-lot16-json.hdr || {
  echo "attendu X-Uniflot-OpenAI-Compat contenant json"
  cat /tmp/uniflot-lot16-json.hdr
  exit 1
}
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot16-json.json"))
content=d["choices"][0]["message"]["content"]
json.loads(content)
print("json_object ok", content[:80])
PY

echo "== embeddings =="
curl -sf -D /tmp/uniflot-lot16-emb.hdr -o /tmp/uniflot-lot16-emb.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"model":"code","input":["alpha","beta"]}' \
  "$BASE/v1/embeddings"
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot16-emb.json"))
assert d["object"]=="list" and len(d["data"])==2, d
print("embeddings ok", len(d["data"]))
PY

echo "== SDK python smoke (optional if package installed) =="
if python3 -c 'import uniflot' 2>/dev/null; then
  python3 - <<PY
from uniflot import Uniflot
c = Uniflot(base_url="$BASE", api_key="$KEY", max_retries=2)
r = c.chat.completions.create(model="code", messages=[{"role":"user","content":"ping"}], stream=False)
assert r.choices[0].message.content
assert c.uniflot_header("service")
print("python sdk ok", c.last_headers)
c.close()
PY
else
  echo "(skip) pip install -e sdk/python pour le smoke SDK"
fi

echo "lot 16 smoke OK"
