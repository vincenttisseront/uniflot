#!/usr/bin/env bash
# Démo / smoke lot 15 — métriques TTFT/tokens/s + dual-path canary perf.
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

echo "== enable metrics =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/perf-metrics" \
  -d '{"metrics_enabled":true,"metrics_sample_size":512}' \
  >/tmp/uniflot-lot15-metrics.json
python3 - <<'PY'
import json
s=json.load(open("/tmp/uniflot-lot15-metrics.json"))
assert s.get("metrics_enabled") is True, s
assert s.get("prometheus_path")=="/metrics", s
assert s.get("otel_path")=="/v1/metrics", s
print("metrics settings ok")
PY

echo "== resolve canary service (prefer B) =="
curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/fleet" >/tmp/uniflot-lot15-fleet.json
CANARY_SVC=$(python3 - <<'PY'
import json
fl=json.load(open("/tmp/uniflot-lot15-fleet.json"))
cands=[]
for s in fl.get("services") or []:
    if s.get("kind")=="mcp":
        continue
    host=(s.get("host_name") or "")
    sid=s.get("service_id") or ""
    if "b" in host.lower() or sid.endswith("b"):
        cands.append(sid)
    elif sid:
        cands.append(sid)
print(cands[-1] if cands else "")
PY
)
test -n "$CANARY_SVC"

echo "== ensure canary upstream on fake B (best-effort) =="
curl -sf -X POST "${FAKE_B_URL:-http://localhost:11435}/debug/add-model" \
  -H 'Content-Type: application/json' \
  -d '{"name":"code:canary"}' >/dev/null 2>&1 || true

echo "== configure dual-path canary (no live canary %) =="
curl -sf -X PUT -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' \
  "$BASE/api/admin/canary" \
  -d "{\"public_model\":\"code\",\"percent\":0,\"enabled\":false,\"canary_service_id\":\"$CANARY_SVC\",\"canary_upstream_name\":\"code:canary\",\"dual_path_enabled\":true,\"dual_path_percent\":100}" \
  >/tmp/uniflot-lot15-canary.json
python3 - <<'PY'
import json
c=json.load(open("/tmp/uniflot-lot15-canary.json"))
assert c.get("dual_path_enabled") is True, c
assert c.get("dual_path_percent")==100, c
print("canary dual-path ok", c.get("public_model"), c.get("canary_service_id"))
PY

echo "== completions to populate TTFT + dual-path =="
for i in 1 2 3 4 5; do
  curl -sf -X POST -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
    -d "{\"model\":\"code\",\"stream\":false,\"messages\":[{\"role\":\"user\",\"content\":\"lot15-$i\"}]}" \
    "$BASE/v1/chat/completions" >/tmp/uniflot-lot15-chat.json
done

echo "== prometheus /metrics =="
curl -sf "$BASE/metrics" >/tmp/uniflot-lot15-prom.txt
grep -q 'uniflot_ttft_milliseconds' /tmp/uniflot-lot15-prom.txt
grep -q 'uniflot_tokens_per_second' /tmp/uniflot-lot15-prom.txt
grep -q 'quantile="0.95"' /tmp/uniflot-lot15-prom.txt
echo "prometheus ok"

echo "== otel /v1/metrics =="
curl -sf "$BASE/v1/metrics" >/tmp/uniflot-lot15-otel.json
python3 - <<'PY'
import json
o=json.load(open("/tmp/uniflot-lot15-otel.json"))
assert o.get("resourceMetrics"), o
print("otel ok")
PY

echo "== admin perf-metrics keys =="
curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/perf-metrics" >/tmp/uniflot-lot15-admin-metrics.json
python3 - <<'PY'
import json
m=json.load(open("/tmp/uniflot-lot15-admin-metrics.json"))
keys=m.get("keys") or []
assert keys, m
k=keys[0]
assert k.get("ttft_ms_p50",0)>0 or k.get("ttft_samples",0)>0, k
print("admin keys ok", {x:k.get(x) for x in ("key_id","key_label","ttft_ms_p50","ttft_ms_p95","tokens_per_sec_p50","samples")})
PY

echo "== wait dual-path outcomes =="
sleep 1
curl -sf -H "Authorization: Bearer $TOK" "$BASE/api/admin/canary/perf?model=code" >/tmp/uniflot-lot15-perf.json
python3 - <<'PY'
import json
p=json.load(open("/tmp/uniflot-lot15-perf.json"))
m=p.get("metrics") or {}
assert (m.get("total") or 0) >= 1, p
assert "gap_ms_p50" in m and "gap_ms_p95" in m and "recommendation" in m, m
print("dual-path perf ok", {k:m[k] for k in ("total","gap_ms_p50","gap_ms_p95","recommendation")})
PY

echo "OK lot 15"
