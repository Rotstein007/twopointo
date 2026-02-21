#!/usr/bin/env bash
# scripts/dev-delete-user.sh — permanently delete a user from the local dev DB.
# Usage:  EMAIL=user@example.com ./scripts/dev-delete-user.sh
#     or: ./scripts/dev-delete-user.sh user@example.com
#
# DEV ONLY — no undo. Deletes the user and all owned data (servers, messages, assets, 2FA …).

set -euo pipefail

EMAIL="${1:-${EMAIL:-}}"
if [[ -z "$EMAIL" ]]; then
  echo "Usage: EMAIL=user@example.com $0   or   $0 user@example.com" >&2
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

printf '\033[33m[dev-delete-user]\033[0m deleting user: %s\n' "$EMAIL"

docker compose -f "$REPO_ROOT/infra/docker-compose.dev.yml" exec -T postgres \
  psql -U twopointo -d twopointo -c "
DO \$\$
DECLARE uid TEXT;
BEGIN
  SELECT id INTO uid FROM users WHERE email = '$EMAIL' AND deleted_at IS NULL;
  IF uid IS NULL THEN RAISE EXCEPTION 'user not found: $EMAIL'; END IF;

  -- 1. message_asset_refs for messages in channels owned by this user's servers
  DELETE FROM message_asset_refs WHERE message_id IN (
    SELECT m.id FROM messages m
    JOIN channels c ON c.id = m.channel_id
    JOIN servers  s ON s.id = c.server_id
    WHERE s.owner_user_id = uid);

  -- 2. messages in owned-server channels (must go before server/channel cascade delete)
  DELETE FROM messages WHERE channel_id IN (
    SELECT c.id FROM channels c
    JOIN servers s ON s.id = c.server_id
    WHERE s.owner_user_id = uid);

  -- 3. message_asset_refs for messages authored by this user in OTHER servers
  DELETE FROM message_asset_refs WHERE message_id IN (
    SELECT id FROM messages WHERE author_user_id = uid);

  -- 4. messages authored by this user in other servers
  DELETE FROM messages WHERE author_user_id = uid;

  -- 5. asset share tokens, lingering refs, and assets uploaded by this user
  DELETE FROM asset_share_tokens WHERE asset_id IN (
    SELECT id FROM assets WHERE uploader_id = uid);
  DELETE FROM message_asset_refs WHERE asset_id IN (
    SELECT id FROM assets WHERE uploader_id = uid);
  DELETE FROM assets WHERE uploader_id = uid;

  -- 6. invites created by this user in servers they don't own
  DELETE FROM invites WHERE created_by_user_id = uid;

  -- 7. owned servers (cascades: channels, server_members, roles, member_roles, invites)
  DELETE FROM servers WHERE owner_user_id = uid;

  -- 8. memberships in servers this user does NOT own
  DELETE FROM server_members WHERE user_id = uid;

  -- 9. identity tables
  DELETE FROM refresh_tokens WHERE user_id = uid;
  DELETE FROM two_fa         WHERE user_id = uid;
  DELETE FROM users          WHERE id      = uid;

  RAISE NOTICE 'deleted user % (%)', '$EMAIL', uid;
END;
\$\$;
"

printf '\033[32m[done]\033[0m user deleted: %s\n' "$EMAIL"
printf '       Any /api/* requests with the old user'\''s JWT will now return 401\n'
printf '       (Edge user-existence check is active).\n'
printf '       Clear browser localStorage if the web client still shows the old session.\n'
