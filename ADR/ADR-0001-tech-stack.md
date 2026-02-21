# ADR-0001: Tech Stack

| Field | Value |
|---|---|
| **Number** | ADR-0001 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo must be self-hostable with a copy-paste Docker Compose setup. This requires
choosing technologies that can run as single binaries or well-supported Docker images,
with minimal operational complexity. The stack must also be stable over 5+ years (no
trendy-but-risky projects).

Key constraints:
- Go or Rust preferred for backend (performance, single binary).
- PostgreSQL strongly preferred (mature, excellent self-host story).
- No proprietary cloud dependencies.
- Permission constants generated from `permissions.json` — tooling must support codegen.

---

## Decision

**Go** (stdlib + pgx) for the API server and gateway; **PostgreSQL 16** for the database;
**NATS JetStream** for messaging; **Redis 7** for caching; **React + TypeScript + Vite** for
the web client; **libsodium WASM** for E2EE crypto; **wa-sqlite WASM** in OPFS for local DM
search; **Docker Compose** as the self-host delivery format.

---

## Options Considered

### Option A: Node.js (TypeScript) Backend
**Description:** Use Node.js with TypeScript for both backend and frontend; share types.

**Pros:**
- Shared types between frontend and backend.
- Large npm ecosystem.
- Developer familiarity.

**Cons:**
- No single binary; requires Node.js runtime on self-hosted servers.
- Performance issues at high concurrency (event loop blocking).
- GC pressure from V8 on long-running processes.
- Deployment complexity (runtime version management).

---

### Option B: Rust Backend
**Description:** Axum or Actix-web framework; tokio async runtime.

**Pros:**
- Maximum performance, no GC pauses.
- Single binary.
- Memory safety without GC.

**Cons:**
- Steep learning curve; smaller talent pool.
- Longer development time.
- Ecosystem less mature for some areas (ORMs, migration tools).
- Overkill for API-bound workload.

---

### Option C: Go Backend (chosen)
**Description:** Go stdlib net/http + pgx; goroutines for concurrency.

**Pros:**
- Single binary deployment (critical for self-hosting UX).
- Excellent concurrency model (goroutines + channels).
- Fast compilation.
- Large, stable standard library.
- Strong tooling (go build, go test, go vet).
- pgx is the best-in-class PostgreSQL driver.
- Good ecosystem for codegen (permissions.json generator straightforward).

**Cons:**
- GC exists (but well-tuned for server workloads).
- Slightly lower peak performance than Rust.
- Generics are relatively new (1.18+), some patterns still evolving.

---

### Database Options

| Database | Decision |
|---|---|
| PostgreSQL 16 (chosen) | Mature, FTS, JSONB, self-hostable, excellent pgx support |
| MySQL 8 | No JSONB; weaker FTS; fewer features |
| CockroachDB | Horizontal scale at cost of operational complexity; overkill for MVP |
| SQLite | Not suitable for multi-process server; great for local search (wa-sqlite) |

---

### Message Queue Options

| Queue | Decision |
|---|---|
| NATS JetStream (chosen) | Single Go binary; durable streams; no ZooKeeper; lightweight |
| Kafka | Operationally heavy; ZooKeeper/KRaft; overkill for MVP |
| RabbitMQ | Good but more complex; Erlang dependency |
| Redis Streams | Already using Redis; but NATS is better for durable delivery |

---

## Consequences

**Positive:**
- Self-host story is excellent: `docker compose up` with a single Go binary image.
- PostgreSQL covers FTS (server search), JSONB (audit log, app manifests), and relational data.
- NATS JetStream is embeddable; can run as a sidecar container without Kafka overhead.
- Go codegen is straightforward for `permissions.json` → constants.

**Negative / Trade-offs:**
- Two languages (Go + TypeScript) — no shared types between backend and frontend.
- Solution: OpenAPI spec generated from Go types → TypeScript client types.
- NATS JetStream is less battle-tested than Kafka at massive scale, but sufficient for expected load.

**Risks:**
- Go major version upgrade may introduce breaking changes (mitigated by pinning `go.mod`).
- NATS ecosystem smaller than Kafka; fewer managed cloud offerings (acceptable: self-hosted NATS is a container).

---

## References
- [Go stdlib net/http](https://pkg.go.dev/net/http)
- [pgx v5 documentation](https://github.com/jackc/pgx)
- [NATS JetStream documentation](https://docs.nats.io/nats-concepts/jetstream)
- [wa-sqlite](https://github.com/rhashimoto/wa-sqlite)
- See also: docs/TECH_STACK.md
