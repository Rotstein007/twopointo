# 2.0 (twopointo) – Projektregeln für Claude Code

## Arbeitsweise
- Phase 0 ist NUR Spezifikation: Docs + ADRs. Keine große Implementierung.
- One-way-door Entscheidungen immer als ADR mit Alternativen + Tradeoffs.
- Halte Konsistenz über alle Docs (Terminologie, IDs, Flows).
- Admin UX ist König: Self-host Setup muss copy-paste einfach sein.

## Quelle der Wahrheit
- Die vollständige Phase-0 Spezifikation steht in @prompts/twopointo_phase0.txt
- Befolge diese Datei strikt.

## Hard Constraints (Non-Negotiable)

| Thema | Constraint |
|---|---|
| Identity | Keine Federation. Nur offizielle twopointo-Accounts. Kein Matrix-Style. |
| 2FA | Mandatory für alle Accounts (TOTP minimum). |
| Self-Hosting | Docker-Compose Happy Path. Standard-Port 60420. 7-Tage-Update-Policy. |
| Connectivity | MVP: Edge Proxy als einziger Control-Plane-Endpunkt. Kein Direct-Browser-to-Self-Hosted. |
| Media | Self-Hosted: Operator stellt eigenen SFU + TURN bereit. Kein twopointo-managed Relay. |
| E2EE | Nur DMs sind E2EE. Server-Chats sind NICHT E2EE. |
| Assets | Harte Löschgarantie: Gelöschte Assets müssen 404 werden. Ref-Count + Token-Revocation. |
| Apps | App Agents bauen ausgehende Verbindung zum App Gateway auf (Port 443). Kein Inbound-Port nötig. |
| Slash Commands | Nur `/`-Commands. Keine Prefix-Commands. |
| Permissions | Vollständiger Discord-Permission-Bitset via `permissions.json`. Code-Generator ist Pflicht. |
| Folder | Docs referenzieren `/prompts/` (nicht `/promts/`). |
