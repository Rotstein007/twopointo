# ADR-0004: Media SFU/TURN Strategy (Self-Hosted)

| Field | Value |
|---|---|
| **Number** | ADR-0004 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo must support voice chat and screen sharing, including on self-hosted servers.
Self-hosting is a core feature, not an afterthought.

Key constraints:
- Self-hosted feature parity with official servers is required.
- Media traffic must NOT go through the Edge (different plane from control traffic).
- twopointo should not be in the critical path for voice/video on self-hosted servers (privacy + scaling).
- Self-hosted operators are technically capable of running Docker containers.

---

## Decision

Self-hosted operators **deploy and manage their own SFU and TURN server**.
twopointo provides no managed TURN or media relay for self-hosted deployments.
twopointo provides reference configuration and documentation.

Recommended stack for operators:
- **SFU:** mediasoup (Node.js, recommended) or Pion (Go, alternative)
- **TURN/STUN:** coturn

Media traffic flows directly between clients and the operator's SFU. Edge never touches media packets.

---

## Options Considered

### Option A: twopointo-Managed TURN/Relay for Self-Hosted
**Description:** twopointo operates TURN servers that self-hosted servers can use.

**Pros:**
- Easier for operators (no additional infrastructure to deploy).
- Reliable fallback for NAT traversal.

**Cons:**
- twopointo in the critical path for all self-hosted voice traffic.
- Significant bandwidth cost at scale.
- Privacy concern: media passes through twopointo infrastructure even for "self-hosted" servers.
- Contradicts self-hosting philosophy.
- Operational burden: TURN infrastructure globally distributed.

---

### Option B: Embedded SFU in Server Binary
**Description:** Include a basic SFU in the twopointo server Docker image.

**Pros:**
- Zero additional configuration for operators.
- Single container handles everything.

**Cons:**
- SFU is complex software; embedding significantly increases binary size and attack surface.
- Mediasoup uses Node.js (different runtime from Go server); embedding impractical.
- Pion could be embedded but media + API in one process is operationally risky.
- Public IP exposure still required for WebRTC.

---

### Option C: Operator-Deployed SFU + TURN (chosen)
**Description:** Operators follow documentation to deploy mediasoup or Pion + coturn
as separate Docker containers. twopointo provides example Docker Compose snippets.

**Pros:**
- Operators own their media plane completely (privacy).
- twopointo has zero operational dependency on self-hosted voice traffic.
- mediasoup and coturn are mature, well-documented, widely deployed.
- Separating concerns: voice infrastructure scales independently of control plane.
- Simpler twopointo server codebase (no embedded media logic).

**Cons:**
- Operators must deploy and manage additional containers.
- NAT traversal can be tricky; requires public IP or proper TURN setup.
- Support burden: operators may struggle with coturn configuration.
- Mitigated by: detailed documentation + tested Docker Compose examples.

---

## Reference Docker Compose (Operator Guide)

```yaml
# Optional: add to your docker-compose.yml for voice support
mediasoup:
  image: ghcr.io/twopointo/mediasoup-worker:latest
  restart: unless-stopped
  environment:
    MEDIASOUP_ANNOUNCED_IP: ${PUBLIC_IP}
    MEDIASOUP_MIN_PORT: 40000
    MEDIASOUP_MAX_PORT: 49999
  ports:
    - "40000-49999:40000-49999/udp"
    - "3000:3000"   # signaling port (internal)
  network_mode: host   # required for WebRTC NAT

coturn:
  image: coturn/coturn:latest
  restart: unless-stopped
  ports:
    - "3478:3478/udp"
    - "3478:3478/tcp"
    - "5349:5349/udp"   # TLS TURN
  volumes:
    - ./coturn.conf:/etc/coturn/turnserver.conf:ro
```

`coturn.conf` minimal example:
```
listening-port=3478
tls-listening-port=5349
realm=twopointo
static-auth-secret=${TURN_SECRET}
log-file=/dev/stdout
```

---

## Client Discovery of SFU/TURN

The twopointo server (self-hosted) reads SFU and TURN configuration from env vars:
```
SFU_SIGNALING_URL=http://mediasoup:3000
TURN_HOST=turn.example.com
TURN_PORT=3478
TURN_SECRET=<shared-secret>
```

When a client joins a voice channel, the server provides ICE servers:
```json
{
  "ice_servers": [
    { "urls": "stun:turn.example.com:3478" },
    { "urls": "turn:turn.example.com:3478", "username": "<generated>", "credential": "<hmac>" }
  ],
  "sfu_url": "wss://sfu.example.com:3000/signaling"
}
```

TURN credentials are generated per-session using HMAC with the shared TURN secret (standard coturn time-limited credentials mechanism).

---

## Consequences

**Positive:**
- Complete media privacy for self-hosted operators.
- twopointo scales without media infrastructure costs.
- mediasoup and coturn are proven, widely documented.

**Negative / Trade-offs:**
- Operators with home server setups (residential NAT) may struggle to expose a public IP for coturn.
- Operator documentation must be thorough and tested.
- Feature launch of voice is tied to operators completing their setup.

**Risks:**
- Poorly configured coturn → voice doesn't work → negative user experience on self-hosted.
  Mitigation: admin UI shows SFU/TURN connectivity health check; warns if not configured.

---

## References
- [mediasoup documentation](https://mediasoup.org/documentation/)
- [Pion WebRTC (Go)](https://github.com/pion/webrtc)
- [coturn documentation](https://github.com/coturn/coturn/wiki)
- [RFC 5766 — TURN](https://datatracker.ietf.org/doc/html/rfc5766)
- See also: docs/CONNECTIVITY_AND_EDGE_PROXY.md, docs/SELF_HOSTING_AND_COMPLIANCE.md
