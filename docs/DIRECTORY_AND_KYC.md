# Directory & KYC

## Discovery Philosophy

Two things are intentionally decoupled:

1. **Joining a server** — always possible via invite link. No KYC, no verification required.
2. **Being listed in Discovery** — requires operator KYC verification.

A server can exist, be fully functional, and have thousands of members via invite links
without ever going through KYC. KYC is only a prerequisite for public Discovery listing.

---

## Server Types

| Type | Icon in Discovery | Description |
|---|---|---|
| **Normal Server** | ✓ Verified checkmark | General-purpose community |
| **Community Server** | 🏠 House icon | Community-focused, Discovery-eligible with additional moderation features |

The distinction between Normal and Community is self-declared by the operator when applying
for Discovery listing. Both types require KYC for Discovery.

---

## KYC Flow

### 1. Operator Applies for Discovery Listing

Operator navigates to: Server Settings → Discovery → Apply for Listing.

Required before applying:
- Operator contact channel configured (email or support URL).
- Server type selected (Normal or Community).
- Server has at least 50 members (anti-spam minimum).

### 2. KYC Submission

Operator submits:
- Legal name (individual) or organization name + registration number.
- Country of residence/operation.
- Government ID type (e.g., passport, national ID) → verified by third-party KYC vendor.
- Agreement to Discovery Terms of Service and moderation obligations.

**Data minimization:** twopointo stores:
- `verification_status` (enum: none / pending / verified / rejected)
- `operator_id` (internal reference to the verification vendor's record)
- `verified_at` timestamp
- Contact channel (email or URL, required for Discovery-listed servers)

Raw ID documents are **not stored by twopointo**. They are processed by the KYC vendor
and only a verification result is returned.

### 3. Review & Decision

- **Automated:** KYC vendor returns pass/fail within minutes.
- **Manual fallback:** twopointo trust & safety team reviews edge cases within 3 business days.
- Operator is notified via email of the outcome.

### 4. Status Transitions

```
none → pending     (operator submits application)
pending → verified (KYC passed; server appears in Discovery)
pending → rejected (KYC failed or ToS violation found)
verified → rejected (later violation; removed from Discovery; not banned from existing)
```

---

## Data Models

```sql
CREATE TABLE server_operators (
  id                       TEXT PRIMARY KEY,
  server_id                TEXT NOT NULL UNIQUE REFERENCES servers(id),
  verification_status      TEXT NOT NULL DEFAULT 'none'
                           CHECK (verification_status IN ('none','pending','verified','rejected')),
  operator_id              TEXT,               -- KYC vendor's opaque reference ID (no PII)
  verified_at              TIMESTAMPTZ,
  contact_channel_required BOOL NOT NULL DEFAULT FALSE,
  created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE operator_contact_channels (
  server_id      TEXT PRIMARY KEY REFERENCES servers(id),
  contact_type   TEXT NOT NULL CHECK (contact_type IN ('email', 'url')),
  contact_value  TEXT NOT NULL
);

CREATE TABLE reports (
  id            TEXT PRIMARY KEY,
  reporter_id   TEXT NOT NULL REFERENCES users(id),
  target_type   TEXT NOT NULL CHECK (target_type IN ('server', 'message', 'user')),
  target_id     TEXT NOT NULL,
  reason        TEXT NOT NULL,
  details       TEXT,
  status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'reviewed', 'actioned', 'dismissed')),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  reviewed_at   TIMESTAMPTZ,
  reviewer_id   TEXT REFERENCES users(id)
);
```

---

## Discovery API

### GET /directory/servers
```
Query: ?q=<search>&type=normal|community&verified=true&page=1&limit=20
```

Only servers with `verification_status = 'verified'` are returned.

```json
{
  "servers": [
    {
      "id": "srv_01HXZ...",
      "name": "Gaming Hub",
      "type": "normal",
      "verified": true,
      "member_count": 1500,
      "description": "For gamers.",
      "icon_url": "/assets/tkn_01HXZ...",
      "tags": ["gaming", "english"]
    }
  ],
  "next_cursor": "eyJ..."
}
```

### GET /directory/servers/:id
Returns full public profile of a Discovery-listed server.

### GET /servers/:id/contact
Returns the operator contact channel. Only available for Discovery-listed servers.
```json
{
  "contact_type": "email",
  "contact_value": "admin@example.com"
}
```

---

## Report & Operator Contact Flow

### In-App Reporting

User selects "Report Server" from the server context menu or "Report Message" from a message.

```
POST /reports
{
  "target_type": "server",
  "target_id": "srv_01HXZ...",
  "reason": "illegal_content",
  "details": "Server hosts channels with..."
}
→ 201 { "report_id": "rpt_01HXZ..." }
```

### Routing
1. Report stored in `reports` table.
2. If server is Discovery-listed:
   - Notification sent to operator's contact channel (templated email or webhook).
   - Operator has 48h to respond / take action before twopointo trust & safety escalates.
3. twopointo trust & safety reviews all reports against Discovery-listed servers.
4. For self-hosted non-Discovery servers: reports stored but not auto-escalated (operator self-responsible).

### Anti-Abuse
- Rate limit: 10 reports per user per 24h.
- Duplicate detection: reports for the same target by the same user within 24h are deduplicated.
- False report abuse: repeated bad-faith reports result in report capability being restricted.

---

## Signed Directory Snapshot (Future: v0.5+)

The Directory snapshot served by signed mirrors is a periodic export of the Discovery listing.

Format:
```json
{
  "version_mono": 42,
  "generated_at": "2026-02-19T12:00:00Z",
  "servers": [
    {
      "id": "srv_01HXZ...",
      "name": "Gaming Hub",
      "type": "normal",
      "verified": true,
      "member_count": 1500
    }
  ],
  "sig_ed25519": "base64..."
}
```

Cache TTL: 1h. Grace period: 24h on mirror outage. After grace: show "Discovery unavailable"
banner rather than stale data. See SIGNED_MIRRORS.md for full specification.

---

## Privacy Notes

- Discovery listing is opt-in. Servers not listed are invisible to Discovery search.
- Member counts shown in Discovery are approximate (rounded to nearest 50) to prevent
  enumeration attacks.
- Server invite links work regardless of Discovery listing status.
- KYC data (verification status + operator_id) is not exposed via public API.
- Contact channel is only returned for Discovery-listed servers.
