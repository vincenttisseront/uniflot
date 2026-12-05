#!/usr/bin/env bash
# Démo / smoke lot 19 — vision multimodal + MCP-as-tools OpenAI.
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"

PNG_B64="$(python3 - <<'PY'
import base64
print(base64.b64encode(b"fake-png-bytes-for-demo-lot19-image").decode())
PY
)"

echo "== vision reject on text-only model (expect 400 vision_unsupported) =="
set +e
curl -s -D /tmp/uniflot-lot19-reject.hdr -o /tmp/uniflot-lot19-reject.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d "{
    \"model\":\"code\",
    \"stream\":false,
    \"messages\":[{\"role\":\"user\",\"content\":[
      {\"type\":\"text\",\"text\":\"describe\"},
      {\"type\":\"image_url\",\"image_url\":{\"url\":\"data:image/png;base64,$PNG_B64\"}}
    ]}]
  }" \
  "$BASE/v1/chat/completions"
set -e
grep -qi 'HTTP/.* 400' /tmp/uniflot-lot19-reject.hdr || grep -qi ' 400' /tmp/uniflot-lot19-reject.hdr || {
  # curl -D may not include status line depending on version; check body/code header
  grep -qi 'vision_unsupported\|does not support vision' /tmp/uniflot-lot19-reject.json || {
    echo "attendu refus vision"
    cat /tmp/uniflot-lot19-reject.hdr /tmp/uniflot-lot19-reject.json
    exit 1
  }
}
grep -qi 'X-Uniflot-Vision: unsupported' /tmp/uniflot-lot19-reject.hdr || {
  echo "attendu X-Uniflot-Vision: unsupported"
  cat /tmp/uniflot-lot19-reject.hdr
  exit 1
}
echo "vision reject ok"

echo "== vision passthrough on llava (if catalogue has it) =="
if curl -sf -H "Authorization: Bearer $KEY" "$BASE/v1/models" | grep -q '"llava'; then
  curl -sf -D /tmp/uniflot-lot19-vision.hdr -o /tmp/uniflot-lot19-vision.json -X POST \
    -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
    -d "{
      \"model\":\"llava\",
      \"stream\":false,
      \"messages\":[{\"role\":\"user\",\"content\":[
        {\"type\":\"text\",\"text\":\"describe\"},
        {\"type\":\"image_url\",\"image_url\":{\"url\":\"data:image/png;base64,$PNG_B64\"}}
      ]}]
    }" \
    "$BASE/v1/chat/completions"
  grep -qi 'X-Uniflot-Vision: passthrough' /tmp/uniflot-lot19-vision.hdr || {
    echo "attendu X-Uniflot-Vision: passthrough"
    cat /tmp/uniflot-lot19-vision.hdr /tmp/uniflot-lot19-vision.json
    exit 1
  }
  echo "vision passthrough ok"
else
  echo "skip (llava absent du catalogue)"
fi

echo "== GET /v1/mcp/tools =="
curl -sf -H "Authorization: Bearer $KEY" "$BASE/v1/mcp/tools" | tee /tmp/uniflot-lot19-tools.json | grep -q 'demo_info' || {
  echo "catalogue MCP OpenAI incomplet"
  cat /tmp/uniflot-lot19-tools.json
  exit 1
}
echo "mcp tools list ok"

echo "== chat with X-Uniflot-MCP-Tools (inject + execute) =="
curl -sf -D /tmp/uniflot-lot19-mcp.hdr -o /tmp/uniflot-lot19-mcp.json -X POST \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -H 'X-Uniflot-MCP-Tools: 1' \
  -d '{
    "model":"code",
    "stream":false,
    "messages":[{"role":"user","content":"use fleet mcp"}]
  }' \
  "$BASE/v1/chat/completions"
grep -qi 'X-Uniflot-OpenAI-Compat:.*mcp_tools' /tmp/uniflot-lot19-mcp.hdr || {
  echo "attendu compat mcp_tools"
  cat /tmp/uniflot-lot19-mcp.hdr
  exit 1
}
grep -qi 'X-Uniflot-MCP-Tools:.*injected=' /tmp/uniflot-lot19-mcp.hdr || {
  echo "attendu X-Uniflot-MCP-Tools injected"
  cat /tmp/uniflot-lot19-mcp.hdr
  exit 1
}
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot19-mcp.json"))
c=d["choices"][0]
assert c["finish_reason"] in ("stop","tool_calls"), c
print("mcp-as-tools ok", c["finish_reason"], (c["message"].get("content") or "")[:80])
PY

echo "lot19 smoke OK"
