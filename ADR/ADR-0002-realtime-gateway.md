# ADR-0002: Realtime Gateway / Event Model

| Field | Value |
|---|---|
| **Number** | ADR-0002 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo needs a realtime channel for pushing events from server to client: new messages,
presence updates, typing indicators, member changes, etc.

Constraints:
- Web client connects to Edge, not directly to self-hosted servers (MVP).
- Events must be multiplexed: one connection covers all servers the user is in.
- Must work in all modern browsers without plugins.
- Must support server-push at high frequency (typing indicators every 1s).

---

## Decision

**WebSocket** (long-lived, per client session) multiplexed over a single connection to Edge.
Edge forwards events to the correct client based on `user_id`. Self-hosted servers publish
events to NATS; Edge subscribes and fans out to connected clients.

---

## Options Considered

### Option A: Server-Sent Events (SSE)
**Description:** HTTP/1.1 or HTTP/2 event streams; client-to-server still via REST.

**Pros:**
- Simpler than WebSocket: standard HTTP; no upgrade dance.
- Automatic reconnect built into browser EventSource API.
- Works through HTTP/2 multiplexing.

**Cons:**
- Unidirectional (server → client only).
- Client must use separate REST calls for heartbeats, command responses.
- Not great for typing indicators (polling-like for client actions).
- Lower browser support consistency.

---

### Option B: HTTP/2 Push / gRPC-Web
**Description:** Use gRPC-Web or HTTP/2 push for realtime.

**Pros:**
- Strongly typed (protobuf).
- HTTP/2 multiplexing native.

**Cons:**
- gRPC-Web has limited browser support; requires proxy layer.
- HTTP/2 push deprecated in Chrome.
- High complexity for bidirectional communication.
- Not self-host friendly (requires HTTP/2 aware proxy).

---

### Option C: WebSocket (chosen)
**Description:** Single WSS connection per client; bidirectional; multiplexed at application layer.

**Pros:**
- Fully bidirectional: heartbeats, slash command interactions, typing indicators all over the same connection.
- Universal browser support.
- Low overhead per message (no HTTP headers per frame).
- Simple implementation in Go (nhooyr.io/websocket or gorilla/websocket).
- Edge can manage WebSocket lifecycle (auth, rate limit, routing) cleanly.

**Cons:**
- Requires careful connection lifecycle management (reconnect, heartbeat).
- Single connection per client must handle all subscribed servers → careful fan-out design needed.

---

## Event Delivery Model

```
Self-hosted server (or official server)
  → publishes event to NATS subject: events.{server_id}.{channel_id}

Edge
  → subscribes to NATS subjects for all servers with active tunnel sessions
  → fans out to connected clients who have VIEW_CHANNEL permission in that channel

Client
  → maintains single WebSocket connection to Edge
  → receives events for all servers they are in
```

### Fan-out on Edge
Edge maintains a map: `{ user_id → [ws_connection] }` (for multi-tab / multi-device).
On receiving a NATS event for server_id:
1. Fetch list of members with VIEW_CHANNEL permission in the affected channel.
2. Look up their active WebSocket connections.
3. Deliver event to each.

Permission check at fan-out: Edge checks computed permissions (cached in Redis, invalidated on role change) before delivering channel events. This prevents leaking events to users who lost VIEW_CHANNEL access.

---

## WebSocket Protocol

### Opcodes
| opcode | Direction | Description |
|---|---|---|
| `HELLO` | Server → Client | Sent on connect; includes heartbeat interval |
| `HEARTBEAT` | Client → Server | Keep-alive; client sends every 30s |
| `HEARTBEAT_ACK` | Server → Client | Acknowledgment |
| `READY` | Server → Client | Initial state (server list, DM list, presence) |
| `IDENTIFY` | Client → Server | Auth (if not in initial WS URL) |
| `EVENT` | Server → Client | Wrapped event payload |
| `RESUME` | Client → Server | Reconnect with session token to replay missed events |

### Session Resumption
- On connect, Edge issues a `session_token` in the `HELLO` event.
- If client reconnects within 60s: send `RESUME { session_token, last_event_seq }`.
- Edge replays missed events up to 60s lookback (from NATS JetStream consumer replay).
- If reconnect after > 60s or session expired: full `READY` re-sent.

---

## Consequences

**Positive:**
- Single connection multiplexes all server events: efficient for browsers.
- Bidirectional enables typing indicators and interaction responses without extra REST calls.
- NATS JetStream replay handles reconnect state elegantly.

**Negative / Trade-offs:**
- WebSocket connection lifecycle must be managed carefully (heartbeat timeouts, reconnect backoff).
- Edge must maintain connection state per user (memory-bound; scale by sharding).
- Fan-out permission checks add CPU on Edge; mitigated by caching.

**Risks:**
- Large servers (10k+ members in one channel) → Edge fan-out could be expensive.
  Mitigation: presence and typing events rate-limited; channel event subscriptions lazily evaluated.

---

## References
- [nhooyr.io/websocket](https://github.com/nhooyr/websocket)
- [NATS JetStream consumers](https://docs.nats.io/nats-concepts/jetstream/consumers)
- See also: docs/ARCHITECTURE_OVERVIEW.md, docs/CONNECTIVITY_AND_EDGE_PROXY.md
