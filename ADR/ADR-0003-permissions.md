# ADR-0003: Permissions and Overwrites (Discord-Compatible, Full Bit Set)

| Field | Value |
|---|---|
| **Number** | ADR-0003 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo needs a permission model that:
1. Supports server-level roles and per-channel overrides.
2. Is familiar to Discord users and server admins (reduce migration friction).
3. Can be extended to threads and future features without redesign.
4. Has a single source of truth for permission bit definitions, ensuring backend (Go) and
   frontend (TypeScript) always agree.
5. Contains the **full Discord permission bit set** — not a subset. Partial sets cause
   confusion for migrating server admins and require future migrations.

---

## Decision

Use a **BigInt bitfield (string-serialized) permission system matching the full Discord
permission bit set** (all 41 bits as of Discord API v10). `permissions.json` is the single
source of truth. A code generator produces Go constants and TypeScript types at build time.
The resolution algorithm follows Discord's: ADMINISTRATOR shortcut → @everyone role →
role permissions → channel overwrites (deny before allow, role by position then member).

---

## Options Considered

### Option A: ACL Table (per permission per channel per user)
**Description:** Store individual permission grants/denies as rows in a table.

**Pros:**
- Fine-grained; easy to query "does user X have permission Y in channel Z".
- No bitfield parsing required.

**Cons:**
- Enormous table size for large servers (users × permissions × channels).
- Slow permission checks (multiple JOINs or subqueries).
- Not compatible with Discord mental model (migration friction).
- Roles require a separate join table; overwrites add more complexity.

---

### Option B: Partial RBAC Subset (custom simplified model)
**Description:** Implement only a subset of permissions (e.g., VIEW, WRITE, MODERATE).

**Pros:**
- Simple to implement.
- Easy for end users to understand.

**Cons:**
- Breaks Discord migration (server admins cannot reproduce their existing permission setup).
- Requires future migrations when more permissions are needed.
- Inconsistent with the Discord mental model that users already understand.
- Explicitly rejected by product requirements.

---

### Option C: Full Discord BigInt Bitfield (chosen)
**Description:** Each role has a `permissions_bitfield` (BigInt string). Channels have
`ChannelOverwrite` rows (allow_bits + deny_bits per role or member). Resolution algorithm
matches Discord's algorithm exactly.

**Pros:**
- Discord admins can reproduce their permission setup exactly.
- BigInt bitfield is compact: one string column per role, not N rows.
- Constant-time permission check: bitwise AND, no DB query at check time.
- `permissions.json` codegen ensures backend and frontend use identical bit values.
- Full bit set future-proofs the model: all Discord features (threads, stage, events) are covered.
- ADMINISTRATOR shortcut is simple and well-understood.

**Cons:**
- BigInt handling in JavaScript requires `BigInt` type (not regular number); TypeScript types needed.
- API serializes BigInt as string to avoid JSON integer overflow; slightly unusual.
- Full bit set includes bits for features not yet implemented (threads, stage, etc.) — acceptable: unused bits default to 0.

---

## permissions.json — Source of Truth

The file `permissions.json` at the repository root defines all permission bits.
See docs/PERMISSIONS.md for the full bit table.

The generator is a mandatory build step. CI pipeline runs:
```
go generate ./tools/gen-permissions/...
```
If generated files differ from source: build fails with diff output.

---

## Resolution Algorithm

1. If any role has ADMINISTRATOR bit set → return ALL_PERMISSIONS (all bits 1).
2. Compute base = `@everyone.permissions_bitfield`.
3. For each role the member has (ascending position): `base |= role.permissions_bitfield`.
4. Apply @everyone channel overwrite: `base = (base & ~deny) | allow`.
5. Apply role overwrites (ascending position): `base = (base & ~deny) | allow`.
6. Apply member-specific channel overwrite: `base = (base & ~deny) | allow`.
7. Return `base`.

---

## Consequences

**Positive:**
- Discord server admins can migrate configurations exactly.
- Permissions model will not need structural redesign when threads / stage channels land.
- Single source of truth (`permissions.json`) prevents backend/frontend drift.
- Code generator is an explicit build-time safety net.

**Negative / Trade-offs:**
- BigInt string serialization is slightly unusual but well-documented.
- Generated files in source control (Go and TypeScript) add minor friction to PRs touching `permissions.json`.

**Risks:**
- Discord could add new permission bits in the future; we add them to `permissions.json` and regenerate.
- Very large servers with many roles could have slow role list JOINs — mitigated by caching computed permissions in Redis per `(user_id, channel_id)`.

---

## References
- [Discord Permissions documentation](https://discord.com/developers/docs/topics/permissions)
- See also: docs/PERMISSIONS.md
