# Self-Hosting & Compliance

## Goal

Self-hosting a twopointo server must be as simple as:
1. Copy `docker-compose.yml` and `.env.example`.
2. Fill in required variables.
3. Run `docker compose up -d`.

Nothing else should be required for a functional server. Voice/video (SFU + TURN) is
configured separately by the operator (see CONNECTIVITY_AND_EDGE_PROXY.md).

---

## Default Port

`60420` — the standard port for twopointo servers.

The self-hosted server dials out to the Edge on port **443** (standard HTTPS). No
inbound port is required to be open to the internet; the outbound tunnel handles routing.

---

## Docker Compose Setup

### Minimum Copy-Paste Setup

```yaml
# docker-compose.yml
version: "3.9"
services:
  twopointo:
    image: ghcr.io/twopointo/server:latest
    restart: unless-stopped
    ports:
      - "60420:60420"
    env_file: .env
    depends_on:
      - postgres
      - redis
      - nats
      - minio

  postgres:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: twopointo
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      POSTGRES_DB: twopointo
    volumes:
      - ./volumes/postgres:/var/lib/postgresql/data

  redis:
    image: redis:7-alpine
    restart: unless-stopped
    volumes:
      - ./volumes/redis:/data

  nats:
    image: nats:2-alpine
    restart: unless-stopped
    command: -js -sd /data
    volumes:
      - ./volumes/nats:/data

  minio:
    image: minio/minio:latest
    restart: unless-stopped
    command: server /data --console-address ":9001"
    environment:
      MINIO_ROOT_USER: twopointo
      MINIO_ROOT_PASSWORD: ${MINIO_PASSWORD}
    volumes:
      - ./volumes/minio:/data
    ports:
      - "9001:9001"   # MinIO console (optional, internal access only)
```

### .env.example

```dotenv
# Required
TWOPOINTO_SERVER_ID=           # Assigned by twopointo when you register your server
TWOPOINTO_SERVER_TOKEN=        # Auth token from twopointo admin portal
POSTGRES_PASSWORD=             # Choose a strong password
MINIO_PASSWORD=                # Choose a strong password

# Optional — defaults shown
TWOPOINTO_PORT=60420
TWOPOINTO_LOG_LEVEL=info
TWOPOINTO_MAX_FILE_SIZE_MB=100
STORAGE_ENDPOINT=http://minio:9000
STORAGE_BUCKET=twopointo
STORAGE_ACCESS_KEY=twopointo
STORAGE_SECRET_KEY=${MINIO_PASSWORD}

# Voice/Video (optional — configure if offering voice channels)
# SFU_ANNOUNCE_IP=            # Public IP of your SFU
# TURN_HOST=                  # Your coturn host
# TURN_PORT=3478
# TURN_SECRET=                # coturn static-auth-secret
```

---

## Server Registration

Before running a self-hosted server:
1. Create a twopointo account (official identity).
2. Go to `https://admin.twopointo.app/self-host/register`.
3. Choose a server name and confirm the Terms of Service.
4. Receive `TWOPOINTO_SERVER_ID` + `TWOPOINTO_SERVER_TOKEN`.
5. Copy these into `.env`.

The Edge will recognize your server ID and route traffic to it once the tunnel is established.

---

## 7-Day Update Policy

### Rule
Self-hosted servers must run the latest release within **7 calendar days** of it becoming
the `minimum_release` in the signed Release Manifest.

### Enforcement
When a server's release is older than `minimum_release`:
1. **Day 0–6 (grace period):** Admin UI shows a banner: "Update required by <deadline>."
2. **Day 7 (enforcement):**
   - Edge refuses to route traffic to the server tunnel.
   - The server is removed from Discovery (if listed).
3. **Reconnect:** Once updated, the server restarts, dials the tunnel, Edge validates the
   new version, and routing resumes automatically.

### ComplianceState Model
```sql
CREATE TABLE compliance_state (
  server_id      TEXT PRIMARY KEY REFERENCES servers(id),
  release_id     TEXT NOT NULL,           -- currently running release
  last_seen      TIMESTAMPTZ NOT NULL,    -- last time Edge confirmed this version
  grace_deadline TIMESTAMPTZ,            -- when enforcement kicks in (null if compliant)
  status         TEXT NOT NULL DEFAULT 'compliant'
                 CHECK (status IN ('compliant', 'grace_period', 'blocked'))
);
```

### Outage Grace

If the Release Manifest cannot be fetched (all mirrors down) during an outage:
- The server uses its **locally cached manifest** (last successfully fetched).
- An additional **48-hour grace buffer** is applied to the enforcement deadline.
- Servers do not get blocked solely due to mirror unavailability.
- Once mirrors are back, the grace buffer is cleared and normal policy resumes.

### Admin UI Update Notification

The server admin panel shows:

```
┌─────────────────────────────────────────────────────┐
│  ⚠️  Update Required                                │
│  A new version is available. You must update by     │
│  2026-02-26 to maintain service.                    │
│  Current: v1.2.3  →  Required: v1.3.0               │
│  [View Release Notes]  [Update Now]                 │
└─────────────────────────────────────────────────────┘
```

---

## Feature Parity Requirement

Self-hosted servers must support the same features as officially-hosted servers,
including (when available):
- Voice channels (requires operator to deploy SFU + TURN — see CONNECTIVITY_AND_EDGE_PROXY.md)
- Screen share / live streams
- All text channel features
- Custom emojis
- Apps / slash commands (via App Gateway)

Feature parity is a hard requirement. If a feature ships on official servers, the
self-hosted server image must support it at the same release.

---

## Self-Hosted Server in Discovery

Self-hosted servers can appear in Discovery just like official-hosted servers.
Requirements:
- KYC verification (same process as official-hosted — see DIRECTORY_AND_KYC.md).
- Version compliance (7-day policy).
- Operator contact channel configured.

The Discovery UI does not visually distinguish self-hosted from official-hosted servers.
This is by design: self-hosted servers are first-class.

---

## Operator Responsibilities

By running a self-hosted twopointo server, the operator accepts:

1. **Moderation responsibility.** The operator is responsible for content on their server,
   regardless of whether twopointo manages the infrastructure.
2. **Compliance with local laws.** The operator must comply with applicable data protection
   and communications laws in their jurisdiction.
3. **Update compliance.** The operator must keep the server up to date within 7 days.
4. **Contact channel.** If Discovery-listed, the operator must maintain a working contact
   channel for user reports.

These obligations are defined in the Self-Hosting Terms of Service, accepted during
server registration.

---

## Backup Recommendations

Operators should back up:
- PostgreSQL: `pg_dump` on a schedule (daily recommended).
- MinIO / object storage: bucket sync to another provider or local backup.
- `.env` file: store securely (not in git).

twopointo does not provide managed backups for self-hosted servers.
