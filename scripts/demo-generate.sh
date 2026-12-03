#!/usr/bin/env sh
# Génération longue via la passerelle (clé démo).
set -eu
BASE="${UNIFLOT_URL:-http://localhost:8080}"
KEY="${DEMO_CLIENT_API_KEY:-demo-client-key}"
curl -N -sS \
  -H "Authorization: Bearer ${KEY}" \
  -H "Content-Type: application/json" \
  -d '{"model":"code","prompt":"demo lot1","stream":true}' \
  "${BASE}/api/generate"
