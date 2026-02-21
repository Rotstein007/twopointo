# ADR-0008: Apps/Bots Model (Outbound App Gateway)

| Field | Value |
|---|---|
| **Number** | ADR-0008 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo needs a bot/integration system. The design must differ from Discord's in two
important ways based on product requirements:

1. **No role assignment to bots.** Apps always have all permissions; no role management.
2. **No inbound port requirement for app operators.** App agents must be able to run behind
   NAT, on home servers, in Docker without public IP — matching the self-hosting philosophy.

Additional constraints:
- Slash commands only (`/cmd`). No custom prefix commands.
- Admin controls channel subscriptions (which channels an app reads).
- Apps can be owned by a user account or an organization.

---

## Decision

Apps run as **App Agents** that dial outbound WebSocket connections to a
**Twopointo App Gateway** (port 443). No inbound ports, TLS certificates, or public
domains are required for app operators.

Invocation flow: `Client → Edge → App Gateway → App Agent → Response → App Gateway → Edge → Client`

Apps always have all permissions; no role assignment is possible or allowed.
Slash commands only; conflict resolution via client-side selection UI.

---

## Options Considered

### Option A: Discord-Style Webhooks (inbound HTTP)
**Description:** App agents expose an HTTPS endpoint. twopointo sends interactions as HTTP POST.

**Pros:**
- Simple, stateless on the app side.
- Easy to implement for cloud-hosted apps.
- Industry-standard model (Discord, Slack, GitHub webhooks).

**Cons:**
- **Requires app operator to have a public HTTPS endpoint.**
  - App behind NAT: impossible without ngrok-style tunnel.
  - Home server: requires port forwarding + TLS cert.
  - Completely breaks the self-hosting philosophy (operator shouldn't need a public IP just for a bot).
- TLS certificate management required.
- High latency if app is behind a slow connection (response must come over inbound HTTP).
- **Rejected** as the primary model for this reason.

---

### Option B: Discord-Style Persistent Bot User with Role Assignment
**Description:** Bots join as users, get assigned roles, receive events via WebSocket.

**Pros:**
- Familiar model for Discord bot developers.
- Flexible permission control via roles.

**Cons:**
- Bot roles complicate the permission model (bots in role hierarchy = unexpected behaviors).
- Product requirement explicitly rejects role assignment to bots.
- Bots-as-users blurs the distinction between humans and automation.
- **Rejected** by product requirements.

---

### Option C: Custom Prefix Commands
**Description:** Allow bots to respond to messages starting with a custom prefix (e.g., `!command`).

**Pros:**
- Familiar to older Discord bot ecosystem.

**Cons:**
- Every message must be scanned for prefixes → performance overhead.
- Multiple bots with same prefix cause collisions.
- UX regression vs. slash commands (no autocomplete, no validation).
- Product requirement explicitly mandates slash commands only.
- **Rejected.**

---

### Option D: Outbound App Gateway (chosen)
**Description:**
- App agent dials outbound WSS to `appgateway.twopointo.app:443`.
- App Gateway maintains persistent WebSocket connections to all connected agents.
- When a slash command is invoked: Edge routes to App Gateway → App Gateway delivers event to agent → agent responds in-band → response routed back.

**Pros:**
- **No inbound port required for app operators.** Works behind NAT, home routers, corporate firewalls.
- Same model as the self-hosted server tunnel (consistent architecture).
- Persistent connection means low-latency event delivery (no HTTP roundtrip overhead).
- App Gateway is the single integration point; Edge doesn't need to know about app topology.
- Channel subscriptions limit blast radius: admins control what channels an app sees.
- Authentication: App Token required for App Gateway connection (no role needed).

**Cons:**
- App Gateway is additional infrastructure (beyond Edge and API server).
- Persistent connections at scale → App Gateway must be horizontally scalable.
- Agent must maintain connection and handle reconnects (but this is the same pattern self-hosted servers use).
- Slightly more complex than webhooks for simple stateless bots (cloud-hosted).
  Mitigation: twopointo SDK handles reconnect logic automatically.

---

## Permission Model for Apps

Apps **always have all permissions** within channels they are subscribed to.
This is by design, not a limitation. The rationale:

1. Bot role assignment creates unpredictable permission interactions.
2. Admin controls access via channel subscriptions (which channels the app can read/write).
3. Simpler reasoning: either an app has access to a channel (subscribed) or it doesn't.

**Role assignment to apps is not permitted.** There is no API endpoint for it.
Attempts to assign a role to an app account are rejected with 400.

---

## Slash Command Design

- All commands must start with `/`. No exceptions.
- Command names: lowercase, alphanumeric + hyphens, max 32 chars.
- Multiple apps may register the same command name (e.g., `/help`).
- **Conflict resolution:** client shows a selection UI listing all apps that have registered that command. User selects which app's command to invoke.
- No global command namespace: commands are per-server.
- App must be installed on a server for its commands to be available there.

---

## App Gateway Protocol

See docs/APPS_AND_COMMANDS.md for the full WebSocket protocol specification.

Summary:
- Connection: `WSS wss://appgateway.twopointo.app/v1/agent`
- Auth: `Authorization: Bearer <app_token>` in HTTP headers at connection time
- Events: `INTERACTION_CREATE`, `CHANNEL_MESSAGE_CREATE` (for subscribed channels)
- Responses: `INTERACTION_RESPONSE` sent in-band on same connection
- Heartbeat: 30s interval

---

## Consequences

**Positive:**
- Self-hosting friendly: app operators need only a machine with outbound internet access.
- Consistent architecture: app agents and self-hosted servers both use outbound WS tunnels.
- Permission model is simple: subscription = access; no-subscription = no access.
- Slash-only commands reduce spam and improve UX (autocomplete, type validation).

**Negative / Trade-offs:**
- Cloud-hosted app developers may prefer webhooks (simpler for stateless functions).
  Mitigation: twopointo SDK will provide a thin wrapper that makes the persistent WS feel
  like stateless handler functions.
- App Gateway is an additional system to operate and scale.
- App agents must implement reconnect logic (or use the SDK which handles it).

**Risks:**
- App Gateway becomes a bottleneck for all slash command interactions.
  Mitigation: stateless design; horizontally scalable; agent connections distributed across multiple gateway instances via consistent hashing on `app_id`.

---

## References
- See also: docs/APPS_AND_COMMANDS.md
- [Discord Interactions documentation](https://discord.com/developers/docs/interactions/receiving-and-responding) (for comparison)
- [Slack App Gateway / Socket Mode](https://api.slack.com/apis/socket-mode) (similar pattern; Slack calls it "Socket Mode")
