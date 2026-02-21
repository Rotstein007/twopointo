# Scope MVP Phase 1

## Ziel
Phase 1 ist ein **OFFIZIELL-hosted, Web-Client-only** MVP-Subset.  
Es ist bewusst enger als der gesamte MVP in `docs/MILESTONES.md` und priorisiert die Kernpfade für Text-Kommunikation, Assets und 1:1 E2EE DMs.

## Leitplanken
- Kein Federation-Modell; nur offizielle Accounts.
- 2FA bleibt Pflicht.
- Edge bleibt die einzige Control Plane im MVP.
- E2EE nur in DMs (hier: 1:1).
- Asset-Deletion-Semantik bleibt: Token-Revoke sofort, bereits ausgegebene Presigned-URL max. 60s Restgültigkeit.
- `permissions.json` bleibt Single Source of Truth.

## In Scope (Phase 1)
- Official-hosted Betrieb über Edge (kein Self-hosting-Pfad in dieser Phase).
- Web-Client (Desktop-in-Browser) als einziger Client.
- Identity/Auth:
  - Registrierung
  - Login mit verpflichtender TOTP-2FA
  - Token-Refresh/Logout
- Server/Channels/Messages:
  - Server erstellen
  - Text-Channel erstellen/listen
  - Nachrichten senden und paginiert laden
- Assets:
  - Upload via Presigned PUT
  - Anzeige via Resolver (`/assets/:token`)
  - Delete-Verhalten inkl. Link-Copy-Referenzsemantik
- DMs:
  - 1:1 E2EE DM senden/empfangen (Signal-basierter Pfad)
  - E2EE-Banner sichtbar
- Resilienz/UX:
  - Edge-down Verhalten mit read-only Offline-Banner im Web-Client

## Out of Scope (Phase 1)
- Self-hosting inkl. Registrierung, Tunnel-Betrieb für Betreiber, 7-Tage-Compliance-Enforcement.
- Voice/Video/Streams/WebRTC (Media Plane).
- Discovery/KYC-Listing, Promoted Discovery, KYC-Operator-Prozesse.
- Discord Sync Bridge.
- Org-owned Apps/Organizations und App-Directory.
- Presence, Push Notifications, Avatare/Custom Status.
- Group DMs, MLS-Upgrade-Themen, Multi-Device-Feinschliff.
- Signed Mirrors Rollout (JWKS/Manifest/Directory/Revocation Mirrors).

## Konsistenz zu Milestones
- `docs/MILESTONES.md` beschreibt den Gesamt-MVP breiter (inkl. Self-hosting und Discord Sync).
- Dieses Dokument definiert **Phase 1** als kontrollierten MVP-Teilumfang vor diesen erweiterten MVP-Punkten.

## Entscheidungs-Gates aus DECISIONS_NEEDED (für Phase 1)
Für Phase-1-Go-Live müssen mindestens diese Entscheidungen geklärt sein:
- D-01, D-02, D-03 (2FA-Gating/Lockout/Recovery)
- D-04 (Message-Content-Limit)
- D-06 (Unauth-Rate-Limits am Edge)
- D-07 (Tunnel-Timeout/Retry-Vertrag)
- D-09 (Asset-Upload-Confirm-Vertrag)
- D-10 (E2EE-Key-Endpoints)
- D-12 (Search-Query-Limits, falls Server-Suche in Phase 1 aktiviert)
- D-18 (CSP für Asset-Plane)
- D-19 (WebSocket-Auth-Kanon)

## Phase-1 Exit-Kriterium
Phase 1 ist abgeschlossen, wenn alle In-Scope-Features in `docs/ACCEPTANCE_TESTS_PHASE1.md` grün sind.
