#!/usr/bin/env bash
# smoke.sh — quick health + JWKS check (bash)
# Usage: bash scripts/smoke.sh
# Does NOT create any accounts. Exits 1 on any failure.

set -euo pipefail

IDENTITY="${IDENTITY_URL:-http://localhost:8081}"
OFFICIAL="${OFFICIAL_URL:-http://localhost:8080}"
EDGE="${EDGE_URL:-http://localhost:60420}"

pass() { echo "  [OK]  $1"; }
fail() { echo "  [FAIL] $1"; exit 1; }

echo "=== twopointo smoke test ==="

# Identity health
STATUS=$(curl -sf -o /dev/null -w "%{http_code}" "$IDENTITY/health") \
  && [ "$STATUS" = "200" ] && pass "identity /health" || fail "identity /health (got $STATUS)"

# Official health
STATUS=$(curl -sf -o /dev/null -w "%{http_code}" "$OFFICIAL/health") \
  && [ "$STATUS" = "200" ] && pass "official /health" || fail "official /health (got $STATUS)"

# Edge health
STATUS=$(curl -sf -o /dev/null -w "%{http_code}" "$EDGE/health") \
  && [ "$STATUS" = "200" ] && pass "edge /health" || fail "edge /health (got $STATUS)"

# JWKS — must have at least one key
KEY_COUNT=$(curl -sf "$IDENTITY/auth/jwks" | jq '.keys | length')
[ "$KEY_COUNT" -ge 1 ] && pass "identity /auth/jwks ($KEY_COUNT key(s))" \
  || fail "identity /auth/jwks: no keys returned"

# Edge rejects request without token
STATUS=$(curl -sf -o /dev/null -w "%{http_code}" "$EDGE/servers" 2>/dev/null || true)
[ "$STATUS" = "401" ] && pass "edge rejects unauthenticated request (401)" \
  || fail "edge did not return 401 for unauthenticated request (got $STATUS)"

echo ""
echo "All checks passed."
