# Apps & Commands

## Model Overview

twopointo Apps are not bots-as-users. They are separate entities with system-level rights.
The key architectural difference from Discord is the **outbound App Agent model**: App
Agents dial outbound to the Twopointo App Gateway — no inbound port, TLS certificate, or
public domain is required for app operators.

---

## App Agent Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                    OPERATOR HARDWARE                            │
│                                                                 │
│   ┌─────────────────────────────────────────────────────────┐   │
│   │  App Agent (Docker container or binary)                 │   │
│   │                                                         │   │
│   │  - Reads APP_TOKEN from env                             │   │
│   │  - Dials outbound WSS → App Gateway (port 443)          │   │
│   │  - Authenticates with APP_TOKEN                         │   │
│   │  - Receives INTERACTION_CREATE events                   │   │
│   │  - Sends responses in-band on same WS connection        │   │
│   └─────────────────────────────────────────────────────────┘   │
│                                                                 │
│   No inbound port required.                                     │
│   No TLS certificate required.                                  │
│   No public domain required.                                    │
└───────────────────────────────────┬─────────────────────────────┘
                                    │ outbound WSS (port 443)
                                    ▼
┌─────────────────────────────────────────────────────────────────┐
│                    TWOPOINTO APP GATEWAY                        │
│                                                                 │
│  - Agent registry: { app_id → WS connection }                  │
│  - Forwards INTERACTION_CREATE to correct agent                 │
│  - Collects response, routes back to Edge                       │
│  - Enforces app token authentication                            │
│  - Delivers subscribed channel events to agent                  │
└──────────────┬──────────────────────────────────────────────────┘
               │
               ▼
        Twopointo Edge
               │
               ▼
         Web Client
```

---

## Slash Command Invocation Flow

```
1. User types /mycommand arg1 in client
2. Client resolves command → app_id (from server's installed app list)
3. Client → POST /interactions → Edge
4. Edge → App Gateway (route by app_id)
5. App Gateway → sends INTERACTION_CREATE event over WS to App Agent
6. App Agent processes request (can call external APIs, etc.)
7. App Agent → sends INTERACTION_RESPONSE on same WS connection
8. App Gateway → forwards to Edge
9. Edge → sends APP_INTERACTION_RESPONSE WS event to client
10. Client renders response (ephemeral message or channel message)
```

Maximum response time: 3 seconds before client shows "App did not respond" error.
App Agent can send a deferred response within 15 minutes for long-running operations.

---

## Slash Command Conflict Resolution

If two installed apps both register `/help`, the client shows a selection UI:

```
Which /help did you mean?
  ● /help  —  MyBot (by alice)
  ○ /help  —  AdminTools (by Gaming Hub)
```

User selects one; the interaction proceeds with the selected app's command.

Commands are namespaced by app at the server level. There is no global namespace.

---

## App Permissions Model

- Apps **always have all permissions** within channels they are subscribed to.
- You **cannot** assign roles to apps.
- Permission control is via **channel subscriptions**: the server admin configures which
  channels the App Agent receives events from.
- Apps with broad subscriptions can read many channels; restrict subscriptions to limit scope.

This model simplifies reasoning: either an app has access to a channel (via subscription) or it doesn't.

---

## App Management UI

Server admins access App management via Server Settings → Apps.

Available actions:

| Action | Required Permission |
|---|---|
| Install app | `MANAGE_GUILD` |
| Uninstall app | `MANAGE_GUILD` |
| Enable / disable slash command | `MANAGE_GUILD` |
| Set channel subscriptions | `MANAGE_GUILD` |
| View app audit log | `VIEW_AUDIT_LOG` |

All app management actions are written to the App Audit Log.

---

## Data Models

```
App {
  id           string (ULID)
  owner_type   enum (user, org)
  owner_id     string
  name         string
  description  string
  icon_url     string?
  created_at   timestamp
}

AppVersion {
  id            string
  app_id        string → App.id
  version       string (semver)
  manifest_json json          -- declares commands, required permissions, etc.
  published_at  timestamp
}

AppInstall {
  id              string
  app_id          string → App.id
  server_id       string → Server.id
  installed_by    string → User.id
  installed_at    timestamp
}

AppCommand {
  id          string
  app_id      string → App.id
  server_id   string → Server.id
  name        string            -- must start with "/"
  description string
  options     json              -- parameter definitions
  enabled     bool
}

AppSubscription {
  id              string
  app_install_id  string → AppInstall.id
  channel_id      string → Channel.id
  created_at      timestamp
}

AuditLogEvent {
  id          string
  server_id   string → Server.id
  actor_id    string → User.id
  action      string    -- e.g. APP_INSTALL, APP_COMMAND_DISABLED, CHANNEL_SUB_CHANGED
  target_id   string?
  changes     json      -- before/after for changed fields
  created_at  timestamp
}
```

---

## Organization-Owned Apps

Apps can be owned by an Organization rather than an individual user.

```
Organization {
  id          string
  name        string
  created_at  timestamp
}

OrgMember {
  org_id      string → Organization.id
  user_id     string → User.id
  role        enum (owner, admin, member)
  added_at    timestamp
}
```

Organization apps are useful for companies or communities that develop shared tooling and
need multiple people to manage the app (rotate tokens, update manifests, view audit logs).

---

## App Token Management

- Each App has one active token (`app_token`), used by the App Agent for App Gateway authentication.
- Tokens are long-lived but rotatable by the app owner at any time.
- Rotation: old token is revoked immediately; agent must reconnect with new token.
- Tokens are stored hashed in the database; displayed only once at creation.

---

## App Gateway Protocol (App Agent ↔ App Gateway)

### Connection
```
WSS wss://appgateway.twopointo.app/v1/agent
Authorization: Bearer <app_token>
```

On connect, the App Gateway responds with:
```json
{ "op": "HELLO", "app_id": "app_01HXZ...", "session_id": "ses_01HXZ..." }
```

### Event: INTERACTION_CREATE
```json
{
  "op": "INTERACTION_CREATE",
  "interaction_id": "int_01HXZ...",
  "type": "APPLICATION_COMMAND",
  "command_name": "/mycommand",
  "server_id": "srv_01HXZ...",
  "channel_id": "chn_01HXZ...",
  "user_id": "usr_01HXZ...",
  "options": [{ "name": "query", "value": "hello" }]
}
```

### Response: INTERACTION_RESPONSE
```json
{
  "op": "INTERACTION_RESPONSE",
  "interaction_id": "int_01HXZ...",
  "type": "CHANNEL_MESSAGE_WITH_SOURCE",
  "content": "Result: hello world",
  "ephemeral": false
}
```

### Event: CHANNEL_MESSAGE_CREATE (for subscribed channels)
```json
{
  "op": "CHANNEL_MESSAGE_CREATE",
  "message": { "id": "msg_01HXZ...", "content": "...", "author": { ... } }
}
```

### Heartbeat
Agent sends `{ "op": "HEARTBEAT" }` every 30s; gateway responds `{ "op": "HEARTBEAT_ACK" }`.
Missed heartbeat after 60s → gateway closes connection; agent reconnects.

---

## Slash Command Specification

### Command Name Rules
- The leading `/` is **part of the canonical command name**. It is stored, transmitted,
  and matched with the slash included.
- Command names: `/` followed by lowercase alphanumeric + hyphens, max 32 characters total
  (including the slash). Examples: `/roll`, `/help`, `/ping-server`.
- No prefix commands (`!help`, `%roll`) are supported or will be supported.
- Options: string, integer, boolean, user, channel, role types (subset of Discord interaction types).

### Name Consistency
The slash is present in the same form everywhere:

| Location | Value |
|---|---|
| `AppCommand.name` (stored in DB) | `"/roll"` |
| Manifest `commands[].name` | `"/roll"` |
| `INTERACTION_CREATE.command_name` (delivered to agent) | `"/roll"` |
| Client command picker display | `/roll` |
| Conflict resolution UI | `/help — MyBot` |

There is no "strip the slash" or "add the slash" transformation anywhere in the pipeline.

### Manifest Example
```json
{
  "commands": [
    {
      "name": "/roll",
      "description": "Roll a dice",
      "options": [
        { "name": "sides", "type": "integer", "description": "Number of sides", "required": false, "default": 6 }
      ]
    }
  ]
}
```

---

## Security Considerations

- All user input in slash command options is **untrusted**. App Agents must sanitize before
  passing to downstream services (especially LLMs — see SECURITY.md prompt injection section).
- App tokens must be kept secret; do not commit to version control.
- Channel subscriptions should follow the principle of least privilege: subscribe only to channels the app needs.
- App Agents should validate `server_id` and `channel_id` in INTERACTION_CREATE to prevent
  cross-server injection if the same agent handles multiple servers.
