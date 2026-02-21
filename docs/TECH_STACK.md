# Tech Stack

> All choices must satisfy: **stability** (not abandoned in 3 years), **self-host friendliness**
> (single binary or Docker Compose), and **open standards** (no proprietary lock-in).

See also: ADR-0001 for the decision rationale.

---

## Decision Matrix

| Layer | Choice | Alternatives Considered | Rationale |
|---|---|---|---|
| API server | **Go** (stdlib net/http + pgx) | Node.js, Rust, Java | Single binary deployment, excellent concurrency, stable stdlib, minimal self-host deps |
| Realtime gateway | **Go + WebSocket** (nhooyr.io/websocket or gorilla/websocket) | SSE, HTTP/2 push, raw TCP | Bidirectional, standard, same Go process or sidecar |
| App Gateway | **Go + WebSocket** | gRPC, AMQP | Consistent with realtime; app agents use same WS protocol |
| Database | **PostgreSQL 16** | MySQL 8, CockroachDB, SQLite | Mature FTS, JSONB, row-level security, excellent self-host story, pgx driver |
| Message queue / events | **NATS JetStream** | Kafka, RabbitMQ, Redis Streams | Lightweight, single binary embeddable, durable streams, no ZooKeeper |
| Cache / session store | **Redis 7** | Valkey, Memcached, in-proc | Widely known, rate limiting, pub/sub, TTL, session storage |
| Object storage | **S3-compatible** (MinIO for self-host, AWS S3 / Cloudflare R2 for hosted) | Local disk only, GCS | Standard interface; abstracted behind `storage.Provider` interface |
| Web client | **React 18 + TypeScript + Vite** | Vue, Svelte, SolidJS | Largest ecosystem, stable, good tooling |
| State management | **Zustand** | Redux, MobX, Jotai | Lightweight, no boilerplate |
| E2EE crypto | **libsodium** (via libsodium-wrappers WASM) | WebCrypto only, tweetnacl | Audited, covers X3DH + Double Ratchet primitives, WASM portable |
| Local DM search | **SQLite WASM** (wa-sqlite) in **OPFS** | IndexedDB, in-memory | Standards-based, persistent, FTS5 support, no server needed |
| Voice/Video SFU | **mediasoup** or **Pion** (operator-deployed) | Jitsi, Livekit | Self-hostable, WebRTC native, no vendor dependency |
| TURN server | **coturn** (operator-deployed) | Pion TURN, cloud TURN | Industry standard, widely documented, open source |
| Container | **Docker Compose** | Kubernetes, Nomad | Copy-paste self-host UX; Kubernetes optional for large deployments |
| Auth tokens | **JWT RS256 + JWKS** | PASETO, opaque tokens | Offline validation by self-hosted servers via cached JWKS |
| Permission constants | **Generated from `permissions.json`** | Hardcoded, ORM enum | Single source of truth; generator outputs Go constants + TypeScript types |
| Mirror signatures | **Ed25519** (via libsodium or Go crypto/ed25519) | RSA, ECDSA | Fast, compact signatures, modern standard |

---

## Stability Criteria

A technology is acceptable if:
1. The project is at least 5 years old OR backed by a major organization.
2. It has a stable release with a documented upgrade path.
3. It can be self-hosted without proprietary dependencies.
4. Breaking changes are rare and announced well in advance.

Technologies explicitly rejected for stability concerns:
- **Bun** (runtime too new, unstable ABI)
- **Deno** (ecosystem fragmentation)
- **TiDB** (operational complexity)
- **Livekit managed SFU** (vendor dependency; operator-deployed Livekit is acceptable as alternative to mediasoup)

---

## Self-Host Deployment Stack

```
twopointo-server/
  docker-compose.yml     # Copy-paste entry point
  .env.example           # All config vars documented
  volumes/
    postgres/            # DB data
    minio/               # Object storage
    nats/                # Message queue
```

Minimum resource requirements (self-hosted, small community):
- CPU: 2 vCPU
- RAM: 2 GB
- Storage: 20 GB (+ object storage for assets)
- Open ports: 60420 (twopointo), 443 (Edge tunnel outbound — no inbound required)

---

## Permission Constant Generator

`permissions.json` is the authoritative source for all permission bits. The build process runs:

```
tools/gen-permissions/main.go  →  internal/permissions/constants.go
                               →  web/src/permissions/constants.ts
```

This ensures Go backend and TypeScript frontend are always in sync with the same bit values.
The generator is a mandatory build step. CI fails if generated files are out of date.

---

## Future Considerations

| Option | When to revisit |
|---|---|
| MLS (Messaging Layer Security) for E2EE | When group DM scale requires it (> 50 members) |
| Rust for hot paths | If Go GC latency becomes measurable in production |
| CockroachDB | If horizontal DB sharding becomes necessary |
| WebTransport | When browser support is universal and WS latency becomes bottleneck |
| Native mobile (Flutter / React Native) | v1.0 milestone |
