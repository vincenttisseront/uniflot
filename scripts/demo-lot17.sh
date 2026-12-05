#!/usr/bin/env bash
# Démo / smoke lot 17 — webhooks flotte + presets IDE.
set -euo pipefail
BASE="${GATEWAY_URL:-http://localhost:8080}"
KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"
ADMIN_USER="${DEMO_ADMIN_USER:-admin}"
ADMIN_PASS="${DEMO_ADMIN_PASSWORD:-demo-admin-password}"

echo "== login admin =="
TOKEN=$(curl -sf -X POST -H 'Content-Type: application/json' \
  -d "{\"username\":\"$ADMIN_USER\",\"password\":\"$ADMIN_PASS\"}" \
  "$BASE/api/admin/login" | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')

echo "== ide presets (OPENAI_BASE_URL one-liner) =="
curl -sf -H "Authorization: Bearer $TOKEN" "$BASE/api/admin/ide-presets" | tee /tmp/uniflot-lot17-presets.json
python3 - <<'PY'
import json
d=json.load(open("/tmp/uniflot-lot17-presets.json"))
assert "OPENAI_BASE_URL=" in d["one_liner"], d
ids={p["id"] for p in d["presets"]}
assert {"cursor","continue","open-webui"} <= ids, ids
print("presets ok", d["one_liner"])
PY

echo "== local webhook receiver =="
rm -f /tmp/uniflot-lot17-hook.json
python3 - <<'PY' &
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
seen=[]
class H(BaseHTTPRequestHandler):
    def do_POST(self):
        n=int(self.headers.get("Content-Length","0"))
        body=self.rfile.read(n)
        seen.append({"event": self.headers.get("X-Uniflot-Event"), "sig": self.headers.get("X-Uniflot-Signature"), "body": json.loads(body)})
        open("/tmp/uniflot-lot17-hook.json","w").write(json.dumps(seen))
        self.send_response(204); self.end_headers()
    def log_message(self,*a): pass
HTTPServer(("127.0.0.1",18090), H).serve_forever()
PY
HOOK_PID=$!
trap 'kill $HOOK_PID 2>/dev/null || true' EXIT
sleep 0.4

echo "== create webhook endpoint =="
EP=$(curl -sf -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"label":"lot17-demo","url":"http://127.0.0.1:18090/hook","secret":"demo-hook","events":["node_drain","model_unavailable","quota_soft"]}' \
  "$BASE/api/admin/webhooks")
EP_ID=$(echo "$EP" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
echo "endpoint $EP_ID"

echo "== admin test delivery (node_drain) =="
curl -sf -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"event":"node_drain"}' \
  "$BASE/api/admin/webhooks/$EP_ID/test" | tee /tmp/uniflot-lot17-test.json
python3 - <<'PY'
import json,time
d=json.load(open("/tmp/uniflot-lot17-test.json"))
assert d.get("ok") is True, d
seen=None
for _ in range(50):
    try:
        seen=json.load(open("/tmp/uniflot-lot17-hook.json"))
        if seen: break
    except Exception:
        pass
    time.sleep(0.05)
assert seen and seen[-1]["event"]=="node_drain", seen
assert (seen[-1].get("sig") or "").startswith("sha256="), seen[-1]
print("webhook test ok")
PY

echo "== real drain → node_drain webhook =="
rm -f /tmp/uniflot-lot17-hook.json
curl -sf -X POST -H "Authorization: Bearer $TOKEN" \
  "$BASE/api/admin/hosts/ubuntu-a/services/ollama/drain" >/tmp/uniflot-lot17-drain.json
python3 - <<'PY'
import json,time
seen=None
for _ in range(50):
    try:
        seen=json.load(open("/tmp/uniflot-lot17-hook.json"))
        if any(x.get("event")=="node_drain" for x in seen):
            break
    except Exception:
        pass
    time.sleep(0.05)
assert seen and any(x.get("event")=="node_drain" for x in seen), seen
print("drain webhook ok", seen[-1]["body"].get("data"))
PY

# Remettre en rotation pour ne pas casser la démo suivante
curl -sf -X POST -H "Authorization: Bearer $TOKEN" \
  "$BASE/api/admin/hosts/ubuntu-a/services/ollama/admit" >/dev/null || true

echo "== list webhooks =="
curl -sf -H "Authorization: Bearer $TOKEN" "$BASE/api/admin/webhooks" | python3 -c '
import json,sys
d=json.load(sys.stdin)
assert "node_drain" in d["events"] and "model_unavailable" in d["events"] and "quota_soft" in d["events"]
assert any(e["id"] for e in d["endpoints"])
print("list ok", len(d["endpoints"]), "endpoints")
'

echo "lot 17 smoke OK"
