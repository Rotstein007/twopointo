# ADR-0009: Edge Proxy + Reverse Tunnel Connectivity

| Field | Value |
|---|---|
| **Number** | ADR-0009 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

Self-hosted twopointo servers may run behind NAT (home routers, corporate firewalls).
The web client must be able to reach them. Additionally, the control plane must enforce:
- JWT authentication
- Rate limiting
- 7-day version compliance

These enforcement concerns are easier to centralize at a single point than to distribute.

MVP constraints:
- No direct browser-to-self-hosted connections.
- Self-hosted servers must not need a public IP or open inbound port.
- Web clients must use the same API URL regardless of whether the server is official or self-hosted.

---

## Decision

Self-hosted servers dial an **outbound TLS tunnel** to the **Twopointo Edge** on port 443.
Edge maintains a routing table `{ server_id → tunnel_session }`.
The web client speaks only to Edge; Edge routes requests to the correct tunnel.
**Edge is the single control-plane endpoint in MVP.**

**Edge-down = full control-plane outage. This is acknowledged and accepted for MVP.**

---

## Options Considered

### Option A: Direct Browser-to-Self-Hosted (no Edge involvement)
**Description:** Web client discovers self-hosted server's public URL and connects directly.

**Pros:**
- Edge not in the critical path.
- Lower latency (no extra hop).
- Edge outage doesn't affect self-hosted servers.

**Cons:**
- Self-hosted server must have a public HTTPS endpoint (public IP + TLS cert).
- Breaks for servers behind NAT (home routers, CGNat).
- Auth enforcement is distributed — each server must implement all checks correctly.
- Rate limiting is per-server (no global view).
- Version enforcement is harder (server could lie about its version).
- Browser CORS and mixed-content restrictions complicate implementation.
- **This is the future "direct mode" option but NOT MVP.**

---

### Option B: VPN-Only Access (self-hosted servers accessible via VPN)
**Description:** Users must join a VPN to access self-hosted servers.

**Pros:**
- Strong network-level isolation.

**Cons:**
- Terrible UX: users must install and configure VPN software.
- Not feasible for general consumer use.
- **Rejected.**

---

### Option C: Edge Proxy + Reverse Tunnel (chosen)
**Description:**
- Self-hosted server initiates outbound WS tunnel to `tunnel.edge.twopointo.app:443`.
- Edge registers `{ server_id → tunnel_session }`.
- Web client sends all requests to Edge (e.g., `https://edge.twopointo.app/`).
- Edge validates JWT, rate limit, version compliance; routes request through tunnel.

**Pros:**
- No inbound port or public IP required for self-hosted servers.
- All enforcement (auth, rate limit, version) in one place.
- Consistent API URL for clients regardless of self-hosted vs. official server.
- Tunnel model is well-understood (same pattern as Cloudflare Tunnel, ngrok, Tailscale).
- Media plane bypasses Edge (separate concern; operator-managed SFU + TURN).

**Cons:**
- Edge is a **single point of failure** for the control plane. Edge outage = full outage.
- Edge adds latency (~20–50ms roundtrip to tunnel and back).
- Edge must scale to handle all client traffic for all servers.
- Infrastructure cost: Edge must be globally distributed for acceptable latency.
- **Accepted trade-off for MVP. Direct mode planned for future.**

---

## Edge-Down Behavior (Explicit Acknowledgment)

Edge outage is a **hard outage** for the control plane. This is documented honestly:

| What happens | Detail |
|---|---|
| Web client cannot send new requests | All API calls fail; no message send, no channel load |
| Realtime WebSocket drops | No new events; no typing indicators, no presence |
| Self-hosted tunnels disconnect | Servers cannot receive new client requests |
| New logins blocked | JWT refresh also fails (goes through Edge) |
| **Read-only cached UI** | Web client shows last loaded messages from JS memory + offline banner |
| JWKS validation continues | Self-hosted servers can validate existing JWTs offline |
| Signed mirror artifacts | Still accessible; update clock continues (grace buffer applies) |

**Recovery:** When Edge comes back online:
1. Self-hosted servers reconnect their tunnels.
2. Web clients reconnect WebSocket.
3. Clients fetch missed messages for active channel.
4. Full state resync via READY event.

---

## Tunnel Protocol

- Transport: WebSocket over TLS, port 443 (looks like normal HTTPS to firewalls).
- Each tunnel is a multiplexed channel for HTTP-like request/response pairs.
- Requests include a unique `request_id`; responses are matched by `request_id`.
- Heartbeat: server pings Edge every 30s; Edge closes tunnel if no heartbeat for 60s.
- Reconnect: exponential backoff (1s base, 2x multiplier, 60s max, ±20% jitter).

## Tunnel Authentication

Server presents `TWOPOINTO_SERVER_TOKEN` on tunnel establishment (HTTP Upgrade headers).
Edge validates: token is valid + server_id matches + version is compliant.
If version is non-compliant: tunnel rejected; server receives `VERSION_TOO_OLD` error.

---

## Consequences

**Positive:**
- Self-hosting works behind NAT, home routers, corporate firewalls.
- Auth enforcement centralized at Edge (no per-server implementation needed).
- Consistent client URL: `edge.twopointo.app` for everything.

**Negative / Trade-offs:**
- Edge is single point of failure for MVP. This is a known, accepted risk.
  Mitigation: Edge deployed with high availability (multiple instances, health checks, automatic failover).
- Added latency (~20–50ms) for all requests vs. direct connection.
- Edge infrastructure cost (bandwidth + compute for all clients).

**Future Work:**
- Direct mode: self-hosted servers expose public HTTPS endpoint; clients connect directly with Edge as fallback.
- Multi-region Edge: reduce latency for international users.

---

## References
- [Cloudflare Tunnel architecture](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/)
- [Tailscale architecture (for comparison)](https://tailscale.com/blog/how-tailscale-works)
- See also: docs/CONNECTIVITY_AND_EDGE_PROXY.md, docs/SELF_HOSTING_AND_COMPLIANCE.md
