# Permissions

## Source of Truth

`permissions.json` is the **single source of truth** for all permission bits. It contains
the full Discord-compatible permission bit set (all 40+ bits). No permission constant may
be hardcoded in application code; all constants are generated from `permissions.json`.

### Generator (mandatory build step)
```
tools/gen-permissions/main.go
  input:   permissions.json
  output:  internal/permissions/constants.go   (Go)
           web/src/permissions/constants.ts    (TypeScript)
```

CI fails if the generated files are out of date with `permissions.json`.

---

## permissions.json (Full Discord-Compatible Bit Set)

```json
{
  "version": 1,
  "bits": [
    { "name": "CREATE_INSTANT_INVITE",       "shift": 0,  "description": "Create server invites" },
    { "name": "KICK_MEMBERS",                "shift": 1,  "description": "Kick members from server" },
    { "name": "BAN_MEMBERS",                 "shift": 2,  "description": "Ban members from server" },
    { "name": "ADMINISTRATOR",               "shift": 3,  "description": "Bypass all permissions and channel overwrites" },
    { "name": "MANAGE_CHANNELS",             "shift": 4,  "description": "Create, edit, delete channels" },
    { "name": "MANAGE_GUILD",                "shift": 5,  "description": "Edit server settings" },
    { "name": "ADD_REACTIONS",               "shift": 6,  "description": "Add reactions to messages" },
    { "name": "VIEW_AUDIT_LOG",              "shift": 7,  "description": "View audit log entries" },
    { "name": "PRIORITY_SPEAKER",            "shift": 8,  "description": "Use priority speaker in voice" },
    { "name": "STREAM",                      "shift": 9,  "description": "Share screen / go live" },
    { "name": "VIEW_CHANNEL",                "shift": 10, "description": "Read messages and see channel" },
    { "name": "SEND_MESSAGES",               "shift": 11, "description": "Send messages in text channels" },
    { "name": "SEND_TTS_MESSAGES",           "shift": 12, "description": "Send text-to-speech messages" },
    { "name": "MANAGE_MESSAGES",             "shift": 13, "description": "Delete others' messages, pin messages" },
    { "name": "EMBED_LINKS",                 "shift": 14, "description": "Show link previews" },
    { "name": "ATTACH_FILES",               "shift": 15, "description": "Upload files and assets" },
    { "name": "READ_MESSAGE_HISTORY",        "shift": 16, "description": "Read past messages in channel" },
    { "name": "MENTION_EVERYONE",            "shift": 17, "description": "Use @everyone and @here mentions" },
    { "name": "USE_EXTERNAL_EMOJIS",         "shift": 18, "description": "Use emojis from other servers" },
    { "name": "VIEW_GUILD_INSIGHTS",         "shift": 19, "description": "View server statistics" },
    { "name": "CONNECT",                     "shift": 20, "description": "Connect to voice channels" },
    { "name": "SPEAK",                       "shift": 21, "description": "Speak in voice channels" },
    { "name": "MUTE_MEMBERS",               "shift": 22, "description": "Mute other members in voice" },
    { "name": "DEAFEN_MEMBERS",             "shift": 23, "description": "Deafen other members in voice" },
    { "name": "MOVE_MEMBERS",               "shift": 24, "description": "Move members between voice channels" },
    { "name": "USE_VAD",                     "shift": 25, "description": "Use voice activity detection" },
    { "name": "CHANGE_NICKNAME",             "shift": 26, "description": "Change own server nickname" },
    { "name": "MANAGE_NICKNAMES",            "shift": 27, "description": "Change others' nicknames" },
    { "name": "MANAGE_ROLES",               "shift": 28, "description": "Create and manage roles below own position" },
    { "name": "MANAGE_WEBHOOKS",            "shift": 29, "description": "Create and manage webhooks" },
    { "name": "MANAGE_EMOJIS_AND_STICKERS", "shift": 30, "description": "Add and remove server emojis" },
    { "name": "USE_APPLICATION_COMMANDS",    "shift": 31, "description": "Use slash commands from apps" },
    { "name": "REQUEST_TO_SPEAK",           "shift": 32, "description": "Request to speak in stage channels" },
    { "name": "MANAGE_EVENTS",             "shift": 33, "description": "Create and manage server events" },
    { "name": "MANAGE_THREADS",            "shift": 34, "description": "Delete and archive any thread" },
    { "name": "CREATE_PUBLIC_THREADS",     "shift": 35, "description": "Create public threads in a channel" },
    { "name": "CREATE_PRIVATE_THREADS",    "shift": 36, "description": "Create private threads in a channel" },
    { "name": "USE_EXTERNAL_STICKERS",    "shift": 37, "description": "Use stickers from other servers" },
    { "name": "SEND_MESSAGES_IN_THREADS", "shift": 38, "description": "Send messages inside threads" },
    { "name": "USE_EMBEDDED_ACTIVITIES",  "shift": 39, "description": "Use Activities in voice channels" },
    { "name": "MODERATE_MEMBERS",         "shift": 40, "description": "Timeout members (remove ability to chat)" }
  ]
}
```

### Generated constant examples

**Go** (`internal/permissions/constants.go`):
```go
package permissions

const (
    CREATE_INSTANT_INVITE       = int64(1) << 0
    KICK_MEMBERS                = int64(1) << 1
    BAN_MEMBERS                 = int64(1) << 2
    ADMINISTRATOR               = int64(1) << 3
    MANAGE_CHANNELS             = int64(1) << 4
    // ... (all 41 bits)
    MODERATE_MEMBERS            = int64(1) << 40
)

// ALL_PERMISSIONS is the bitwise OR of all defined permissions.
const ALL_PERMISSIONS = int64((1 << 41) - 1)
```

**TypeScript** (`web/src/permissions/constants.ts`):
```typescript
export const Permissions = {
  CREATE_INSTANT_INVITE:       1n << 0n,
  KICK_MEMBERS:                1n << 1n,
  BAN_MEMBERS:                 1n << 2n,
  ADMINISTRATOR:               1n << 3n,
  MANAGE_CHANNELS:             1n << 4n,
  // ... (all 41 bits)
  MODERATE_MEMBERS:            1n << 40n,
} as const satisfies Record<string, bigint>;

export type PermissionName = keyof typeof Permissions;
```

Note: permissions are serialized as **decimal strings** in the API (e.g., `"8"` for ADMINISTRATOR)
to avoid JSON integer overflow. Clients and servers parse them as BigInt.

---

## Resolution Algorithm

The effective permissions for a member in a channel are computed as follows:

### Step 1 — Check ADMINISTRATOR shortcut
```
if member has any role where (role.permissions_bitfield & ADMINISTRATOR) != 0:
    return ALL_PERMISSIONS  // all permissions granted, no overwrites apply
```

### Step 2 — Base permissions from roles
```
base = @everyone.permissions_bitfield
for each role in member.roles (ordered by position, lowest first):
    base = base | role.permissions_bitfield
```

### Step 3 — Apply channel overwrites
Channel overwrites are applied in order: @everyone, then roles (by position), then member.

```
// @everyone overwrite
overwrite = channel.overwrites[@everyone]
if overwrite exists:
    base = (base & ~overwrite.deny_bits) | overwrite.allow_bits

// Role overwrites (ascending position)
for each role in member.roles (ordered by position, lowest first):
    overwrite = channel.overwrites[role.id]
    if overwrite exists:
        base = (base & ~overwrite.deny_bits) | overwrite.allow_bits

// Member overwrite (highest priority after ADMINISTRATOR)
overwrite = channel.overwrites[member.user_id]
if overwrite exists:
    base = (base & ~overwrite.deny_bits) | overwrite.allow_bits
```

### Step 4 — Result
`effective_permissions = base`

Check a specific permission:
```
has_permission(perm) = (effective_permissions & perm) != 0
```

### Example
A user is in roles: `@everyone` (SEND_MESSAGES | VIEW_CHANNEL) and `Moderator` (MANAGE_MESSAGES | VIEW_CHANNEL).
Channel `#announcements` has overwrite for `@everyone`: deny SEND_MESSAGES; allow VIEW_CHANNEL.

```
base = VIEW_CHANNEL | SEND_MESSAGES              // @everyone role
base |= MANAGE_MESSAGES | VIEW_CHANNEL           // Moderator role
base = VIEW_CHANNEL | SEND_MESSAGES | MANAGE_MESSAGES

// Apply @everyone overwrite for #announcements:
// deny SEND_MESSAGES, allow VIEW_CHANNEL
base = (base & ~SEND_MESSAGES) | VIEW_CHANNEL
base = VIEW_CHANNEL | MANAGE_MESSAGES            // SEND_MESSAGES removed

// No role overwrite for Moderator in this channel.
// No member overwrite.

effective = VIEW_CHANNEL | MANAGE_MESSAGES
// User can view and manage messages but cannot send messages in #announcements.
```

---

## Storage Schema

```sql
-- Roles
CREATE TABLE roles (
  id                  TEXT PRIMARY KEY,
  server_id           TEXT NOT NULL REFERENCES servers(id),
  name                TEXT NOT NULL,
  position            INT NOT NULL,
  permissions_bitfield TEXT NOT NULL DEFAULT '0',  -- BigInt string
  color               INT,
  hoist               BOOL NOT NULL DEFAULT FALSE,
  mentionable         BOOL NOT NULL DEFAULT FALSE,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Member-Role mapping
CREATE TABLE member_roles (
  server_id   TEXT NOT NULL,
  user_id     TEXT NOT NULL,
  role_id     TEXT NOT NULL REFERENCES roles(id),
  PRIMARY KEY (server_id, user_id, role_id)
);

-- Channel overwrites
CREATE TABLE channel_overwrites (
  channel_id   TEXT NOT NULL REFERENCES channels(id),
  target_type  TEXT NOT NULL CHECK (target_type IN ('role', 'member')),
  target_id    TEXT NOT NULL,
  allow_bits   TEXT NOT NULL DEFAULT '0',   -- BigInt string
  deny_bits    TEXT NOT NULL DEFAULT '0',   -- BigInt string
  PRIMARY KEY (channel_id, target_type, target_id)
);
```

---

## Default Roles

| Role | Permissions |
|---|---|
| **Owner** | `ALL_PERMISSIONS` — cannot be removed from owner |
| **Admin** | `ALL_PERMISSIONS & ~ADMINISTRATOR` — all capabilities except server ownership transfer |
| **Member** | `VIEW_CHANNEL \| SEND_MESSAGES \| READ_MESSAGE_HISTORY \| ADD_REACTIONS \| EMBED_LINKS \| ATTACH_FILES \| USE_APPLICATION_COMMANDS \| CHANGE_NICKNAME \| USE_VAD \| CONNECT \| SPEAK \| STREAM \| CREATE_INSTANT_INVITE` |
| **@everyone** | Same as Member by default; server admin can restrict |

Additional custom roles can always be created. Default roles are a starting point, not a limit.

---

## Role Hierarchy Rules

1. A member can only manage roles with a **position lower than their own highest role**.
2. The Owner role is always at the highest position and cannot be modified by anyone but the owner.
3. ADMINISTRATOR does not override the hierarchy for role management; you cannot give someone a role above your own.

---

## Thread Semantics

Threads inherit the parent channel's permissions by default. Channel overwrites on the
parent channel apply to threads within it. Thread-specific overwrites may be added (same
`ChannelOverwrite` mechanism with `channel_id` = thread ID).

This means the permission system fully supports threads from the start, even if threads
themselves are not shipped until v1.0.

---

## API Endpoints

### GET /channels/:id/permissions/:user_id
Returns the computed effective permissions for a user in a channel.
```json
{ "effective_permissions": "1024" }
```

### GET /channels/:id/overwrites
Returns all overwrites for a channel.
```json
{
  "overwrites": [
    { "target_type": "role", "target_id": "everyone", "allow": "1024", "deny": "2048" }
  ]
}
```

### PUT /channels/:id/overwrites/:target_id
Set or update a channel overwrite. Requires `MANAGE_CHANNELS`.

### DELETE /channels/:id/overwrites/:target_id
Remove a channel overwrite. Requires `MANAGE_CHANNELS`.
