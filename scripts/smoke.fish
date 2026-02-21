#!/usr/bin/env fish
# smoke.fish — quick health + JWKS check (fish shell)
# Usage: fish scripts/smoke.fish
# Does NOT create any accounts. Exits 1 on any failure.

set IDENTITY (test -n "$IDENTITY_URL"; and echo $IDENTITY_URL; or echo "http://localhost:8081")
set OFFICIAL (test -n "$OFFICIAL_URL"; and echo $OFFICIAL_URL; or echo "http://localhost:8080")
set EDGE     (test -n "$EDGE_URL";     and echo $EDGE_URL;     or echo "http://localhost:60420")

function pass
    echo "  [OK]  $argv"
end
function fail
    echo "  [FAIL] $argv"
    exit 1
end

echo "=== twopointo smoke test ==="

# Identity health
set STATUS (curl -sf -o /dev/null -w "%{http_code}" $IDENTITY/health)
if test "$STATUS" = "200"
    pass "identity /health"
else
    fail "identity /health (got $STATUS)"
end

# Official health
set STATUS (curl -sf -o /dev/null -w "%{http_code}" $OFFICIAL/health)
if test "$STATUS" = "200"
    pass "official /health"
else
    fail "official /health (got $STATUS)"
end

# Edge health
set STATUS (curl -sf -o /dev/null -w "%{http_code}" $EDGE/health)
if test "$STATUS" = "200"
    pass "edge /health"
else
    fail "edge /health (got $STATUS)"
end

# JWKS — must have at least one key
set KEY_COUNT (curl -sf $IDENTITY/auth/jwks | jq '.keys | length')
if test "$KEY_COUNT" -ge 1
    pass "identity /auth/jwks ($KEY_COUNT key(s))"
else
    fail "identity /auth/jwks: no keys returned"
end

# Edge must reject unauthenticated requests
set STATUS (curl -sf -o /dev/null -w "%{http_code}" $EDGE/servers 2>/dev/null; or echo "000")
if test "$STATUS" = "401"
    pass "edge rejects unauthenticated request (401)"
else
    fail "edge did not return 401 for unauthenticated request (got $STATUS)"
end

echo ""
echo "All checks passed."
