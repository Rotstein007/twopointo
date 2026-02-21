# ADR-0007: Discovery + KYC + Data Minimization

| Field | Value |
|---|---|
| **Number** | ADR-0007 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo has a public Discovery directory where users can find servers. The directory
must be safe (no scam/spam servers listed without accountability), but joining via invite
link must always be possible regardless of verification status.

Key constraints:
- Invite links must always work (no KYC required to join).
- Discovery listing requires KYC to create accountability for publicly visible servers.
- Data minimization is required: we must not hold raw government ID documents.
- Self-hosted servers should be able to appear in Discovery just like official-hosted.

---

## Decision

**Invites always work.** KYC is required only for Discovery listing. Store only the
verification result (status + vendor reference ID), not raw ID documents. Contact channel
is mandatory for Discovery-listed servers. Operators accept moderation responsibility for
their servers regardless of hosting type.

---

## Options Considered

### Option A: No KYC — Anyone Can List
**Description:** Any server can appear in Discovery without verification.

**Pros:**
- Lowest friction for server operators.
- No identity vendor dependency.

**Cons:**
- Discovery becomes a spam and scam vector.
- No operator accountability for listed servers.
- Harmful content servers can list publicly.
- twopointo liable for promoted content without any vetting.
- **Rejected** as the primary discovery model.

---

### Option B: Full KYC with ID Document Storage
**Description:** Store government ID scans server-side to verify operator identity.

**Pros:**
- Maximum accountability.
- Can be used in legal proceedings.

**Cons:**
- Massive GDPR / privacy liability (storing sensitive PII).
- Data breach risk: ID documents are extremely sensitive.
- Exceeds what is needed: verification result is sufficient for accountability.
- **Rejected** on data minimization and liability grounds.

---

### Option C: KYC via Third-Party Vendor + Minimal Data Storage (chosen)
**Description:**
- Operator submits government ID to a third-party KYC vendor (e.g., Persona, Onfido).
- KYC vendor verifies identity and returns a verification result.
- twopointo stores only: `verification_status` (enum), `operator_id` (vendor's reference ID), `verified_at`, and `contact_channel`.
- Raw ID documents never stored by twopointo.

**Pros:**
- Accountability: operator is a verified real person/org.
- Data minimization: minimal PII held by twopointo.
- Regulatory compliance: KYC vendor handles GDPR compliance for ID documents.
- Vendor can be changed if needed (interface abstraction).

**Cons:**
- Dependency on third-party KYC vendor (cost, API availability).
- Manual fallback required for edge cases / vendor downtime.
- Vendor fraud (fake IDs) is possible; mitigated by vendor quality + review.

---

## Invite Link Semantics

Invite links **always work** regardless of Discovery status:
- A server without Discovery listing: joinable via invite.
- A server pending KYC: joinable via invite.
- A server rejected from KYC: joinable via invite.
- A server removed from Discovery for violations: joinable via invite (unless explicitly banned by twopointo).

Discovery listing is a *privilege*, not a prerequisite for operation. This preserves the
ability for small, private, or self-hosted communities to exist without bureaucratic overhead.

---

## Data Model

```sql
CREATE TABLE server_operators (
  id                  TEXT PRIMARY KEY,
  server_id           TEXT NOT NULL UNIQUE,
  verification_status TEXT NOT NULL DEFAULT 'none',
  operator_id         TEXT,        -- KYC vendor's opaque reference (no PII, just an ID)
  verified_at         TIMESTAMPTZ,
  kyc_vendor          TEXT         -- Which vendor performed verification (auditable)
);
```

What we do NOT store:
- Name, address, date of birth
- Government ID number
- ID document images
- Facial recognition data

What the KYC vendor stores (their responsibility, GDPR-compliant):
- All of the above, per their privacy policy

---

## Consequences

**Positive:**
- Discovery is a curated, accountable directory.
- Operators accept real responsibility for their listed servers.
- Data minimization reduces twopointo's liability and breach risk.
- Invite-always-works ensures private/self-hosted communities are unaffected.

**Negative / Trade-offs:**
- KYC is a barrier for Discovery listing → operators must invest time in verification.
- Third-party KYC vendor cost per verification.
- Small operators with legitimate servers may find KYC off-putting.
  Mitigation: clear documentation, fast turnaround, non-invasive process (no video, just ID scan).

**Risks:**
- KYC vendor downtime → Discovery applications paused. Mitigation: manual fallback process.
- Verified operator transfers server to another person → re-verification required.
  Policy: server ownership transfer requires new KYC for the new owner.

---

## References
- [GDPR Article 5 — Data minimization](https://gdpr.eu/article-5-how-to-process-personal-data/)
- [Persona KYC platform](https://withpersona.com/)
- [Onfido documentation](https://documentation.onfido.com/)
- See also: docs/DIRECTORY_AND_KYC.md, docs/SECURITY.md
