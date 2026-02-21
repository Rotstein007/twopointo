#!/usr/bin/env bash
# scripts/dev-reset-db.sh — TRUNCATE all app tables in the local dev DB.
# Usage: ./scripts/dev-reset-db.sh
#
# DEV ONLY — completely irreversible. Wipes every row in every app table.
# schema_migrations (go-migrate tracking table) is intentionally left alone.
# Run `make migrate-up` afterwards only if you drop/recreate tables — TRUNCATE
# leaves the schema intact, so no migration re-run is needed.

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

printf '\033[31m[dev-reset-db]\033[0m This will DELETE ALL DATA in the local dev database.\n'
printf 'Type \033[1mRESET\033[0m to confirm: '
read -r confirm

if [[ "$confirm" != "RESET" ]]; then
  echo "Aborted."
  exit 1
fi

printf '\033[33m[dev-reset-db]\033[0m truncating all app tables …\n'

docker compose -f "$REPO_ROOT/infra/docker-compose.dev.yml" exec -T postgres \
  psql -U twopointo -d twopointo -c "
TRUNCATE
  message_asset_refs,
  asset_share_tokens,
  assets,
  member_roles,
  server_members,
  messages,
  invites,
  channels,
  roles,
  servers,
  refresh_tokens,
  two_fa,
  users
CASCADE;
"

printf '\033[32m[done]\033[0m All app tables empty. Schema and migrations untouched.\n'
printf '       Re-run services as usual — no migrate-up needed.\n'
