# Connectivity & Edge Proxy

## MVP Architecture

In MVP, the **Twopointo Edge** is the single control-plane endpoint for all web client traffic.

```
Web Client  ──────── HTTPS/WSS ────────►  Edge Proxy
                                              │
                              ┌───────────────┘
                              │ (routes by server_id)
                              │
                    ┌─────────▼──────────────────────┐
                    │  Outbound tunnel registry       │
                    │  { server_id → tunnel_session } │
                    └─────────┬──────────────────────┘
                              │ (multiplexed over existing tunnel)
                              ▼
               Self-hosted Server (dials outbound)
               ──────── TLS tunnel (port 443) ────────► Edge
```

The self-hosted server initiates and maintains an outbound TLS connection to Edge.
The web client **never connects directly** to a self-hosted server in MVP.

---

## Three Planes

| Plane | Who Handles It | Goes Through Edge? | Operator Requirement |
|---|---|---|---|
| **Control plane** (API, realtime WS) | Edge → server tunnel | **Yes** | Outbound tunnel to Edge on port 443 |
| **Media plane** (voice, video, screen share) | Client ↔ SFU directly | **No** | Deploy SFU (mediasoup/Pion) + coturn with public IP |
| **Asset plane** (file upload, file download) | Client ↔ Object Storage directly | **No** | Expose S3-compatible endpoint reachable by clients (TLS + CORS) |

### Control Plane
All API calls and realtime WebSocket traffic flows through Edge. Edge validates auth,
enforces rate limits, and routes to the correct server tunnel.

### Media Plane
Voice/video traffic flows directly between clients and the operator's SFU. Edge never
touches media packets. See "NAT Traversal for Media" section below.

### Asset Plane
File uploads (PUT) and file downloads (302 redirect from resolver → storage GET) flow
directly between the client browser and the object storage endpoint. Edge is **not**
involved in either direction.

**Self-hosted operators must provide a client-reachable object storage endpoint:**
- **TLS required.** Browsers block mixed-content (HTTPS page → HTTP storage URL). The
  storage endpoint must be accessible over HTTPS. MinIO can terminate TLS directly or be
  placed behind a reverse proxy (nginx, Caddy) with a valid certificate.
- **CORS required.** The browser performs a CORS preflight before direct PUT uploads.
  The storage bucket must allow `PUT` and `GET` from the twopointo web client origin.
  For MinIO, configure `mc anonymous set-json <cors-policy.json> myminio/twopointo`.
  Minimum required CORS policy:
  ```json
  {
    "CORSRules": [{
      "AllowedOrigins": ["https://app.twopointo.app"],
      "AllowedMethods": ["GET", "PUT"],
      "AllowedHeaders": ["Content-Type", "Content-Length"],
      "ExposeHeaders": ["ETag"],
      "MaxAgeSeconds": 3600
    }]
  }
  ```
  For self-hosted web clients, replace the origin with the server's own domain.
- **Public reachability.** The storage endpoint must be accessible from client IP addresses
  on the internet (or from the intranet, for private deployments). It does not need to be
  on the same machine as the twopointo server; it only needs to be reachable by browsers.

**The asset upload flow bypasses Edge entirely:**
```
1. Client → Edge → API server: POST /assets/upload      (control plane, via tunnel)
2. API server returns presigned PUT URL for the storage endpoint
3. Client → Storage endpoint directly: PUT <presigned-url>   (asset plane, no Edge)
4. Client → Edge → API server: POST /assets/:id/confirm  (control plane, via tunnel)
```

**The asset download flow also bypasses Edge entirely:**
```
1. Client → Edge → resolver: GET /assets/:token           (control plane, via tunnel)
2. Resolver returns 302 → presigned storage GET URL
3. Client → Storage endpoint directly: GET <presigned-url>   (asset plane, no Edge)
```

---

## Self-Hosted Server Tunnel

### Establishment
1. Server starts up, reads `TWOPOINTO_SERVER_ID` and `TWOPOINTO_SERVER_TOKEN` from env.
2. Server dials outbound TLS connection to `tunnel.edge.twopointo.app:443`.
3. Server presents `TWOPOINTO_SERVER_TOKEN` for authentication (HTTP Upgrade → WebSocket or custom framing).
4. Edge validates the token + `server_id`.
5. Edge performs version check: compares reported release against `minimum_release` in cached manifest.
   - If version is compliant: tunnel registered in routing table → server is reachable.
   - If version is non-compliant: tunnel rejected with `VERSION_TOO_OLD` error; server logs the required update.
6. Edge registers `{ server_id → tunnel_session }`.

### Routing
When a client request arrives for `server_id`:
1. Edge looks up tunnel session for `server_id`.
2. If tunnel exists: forward request (multiplexed over tunnel).
3. If no tunnel (server offline): return `503 Server Unavailable` to client.

### Tunnel Protocol
- Transport: WebSocket over TLS (port 443).
- Framing: binary frames carrying HTTP-like request/response pairs over the tunnel.
- Each in-flight request has a unique `request_id`; responses are matched by `request_id`.
- Maximum concurrent in-flight requests per tunnel: 256 (configurable).

---

## Edge Enforcement

All requests passing through Edge are subject to:

| Check | Behavior on Failure |
|---|---|
| JWT authentication | 401 Unauthorized |
| Token in deny-list | 401 Unauthorized |
| Rate limit (per user) | 429 Too Many Requests |
| Rate limit (per server) | 429 Too Many Requests |
| Version compliance | 503 (tunnel rejected at connect time) |
| Server tunnel exists | 503 Server Unavailable |

Rate limits (defaults, tunable):
- Per user: 100 API requests / 10 seconds.
- Per server: 1000 API requests / 10 seconds.
- WebSocket connections: 5 per user.

---

## Failure Modes

### Tunnel Drop (server-side disconnect)
- Server detects TCP disconnect or heartbeat timeout.
- Server initiates reconnect with exponential backoff:
  ```
  base = 1s, multiplier = 2x, max = 60s, jitter = ±20%
  attempts: 1s, 2s, 4s, 8s, 16s, 32s, 60s, 60s, ...
  ```
- During reconnect window: Edge has no tunnel for this `server_id` → returns 503 to clients.
- In-flight requests that were mid-tunnel at disconnect: Edge returns 503; client should retry.
- On successful reconnect: Edge re-validates version, re-registers tunnel, routing resumes.

### Edge Total Outage
**Honest assessment:** Edge down = full service outage for control plane.

- **Web clients cannot send new requests.** All API calls fail.
- **No new realtime events.** WebSocket connections drop.
- **UI behavior:** Web client detects connection loss, shows banner:
  > "Connection lost – showing cached content. Reconnecting…"
- **Read-only mode:** Last loaded messages visible from in-memory JS state. User cannot send messages, cannot load older history.
- **Self-hosted servers:** tunnel disconnected; no new requests routed.
- **What still works:**
  - Cached JWKS: self-hosted servers can still validate existing JWTs offline.
  - Signed mirror manifests: update policy clock still ticks (grace buffers apply).
  - DM reading: messages already loaded in client memory are readable.
- **What does NOT work:**
  - Any new API call (message send, channel load, member list, etc.)
  - Any new realtime event
  - Any new authentication (login, token refresh)
  - Any new server join
- **Recovery:** When Edge comes back, clients auto-reconnect WebSocket; full state resync.

### Edge Overload (partial degradation)
- Edge applies circuit breakers per `server_id`.
- If a server's tunnel is consistently slow: Edge returns 503 for that server; other servers unaffected.
- Shed load with 503 + `Retry-After` header.
- Clients implement backoff on 503 (do not hammer the Edge).

### 7-Day Update Enforcement During Edge Outage
- Servers do not get blocked for version compliance solely because mirrors are unavailable.
- Cached manifest + 48h grace buffer applies.
- Edge does not block servers during its own outage (it's down, so no enforcement is possible).
- After Edge recovery: version check happens at tunnel reconnect; non-compliant servers are rejected then.

---

## Direct Mode (Future, Not MVP)

Direct mode allows the web client to connect directly to a self-hosted server's endpoint,
bypassing Edge for API and realtime traffic.

**This is explicitly NOT part of MVP.**

Reasons deferred:
- Requires self-hosted server to expose a public endpoint (HTTPS with valid cert).
- Complicates auth enforcement (no single point).
- NAT traversal complexity for servers behind home routers.
- Browser security constraints (CORS, mixed content).

When implemented, direct mode would be opt-in per server, with Edge as fallback.

---

## NAT Traversal for Media (Voice/Video)

Self-hosted operators must handle NAT traversal for their media plane.

### Required Operator Deployment
1. **SFU** (mediasoup or Pion): handles WebRTC signaling + media relay.
   - SFU must have a public IP address or be reachable from the internet.
2. **coturn** (TURN/STUN server): for clients behind symmetric NAT who cannot reach SFU directly.
   - Standard STUN/TURN protocol (RFC 5766).
   - `TURN_HOST`, `TURN_PORT` (default 3478/5349), `TURN_SECRET` configured in server env.

### Client Flow for Voice Channel Join
```
1. Client → Edge → server: GET /channels/:id/voice-info
2. Server returns: { sfu_url, ice_servers: [{ url, credential }] }
3. Client establishes WebRTC peer connection directly with SFU.
4. STUN/TURN used for ICE candidate gathering.
5. Voice/video flows directly: client ↔ SFU (never through Edge).
```

### No Twopointo-Managed TURN for Self-Hosted
twopointo does NOT provide TURN or media relay services for self-hosted servers.
This is a hard architectural constraint (see ADR-0004). Operators must manage their own.

### Official-Hosted Servers
Official twopointo servers use twopointo-managed SFU and TURN infrastructure.
This does not apply to self-hosted deployments.
