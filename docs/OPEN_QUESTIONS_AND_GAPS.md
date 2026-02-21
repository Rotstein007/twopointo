# Open Questions & Gaps

Review-Pass über alle Phase-0-Dokumente. Keine neuen Features — nur explizite Lücken
in der bestehenden Spezifikation.

Jeder Punkt referenziert das betroffene Dokument. Einträge, die eine explizite
Entscheidung erfordern, sind in DECISIONS_NEEDED.md vertieft.

---

## 1. Identity & Auth

### 1.1 Identity Service Deployment (ARCHITECTURE_OVERVIEW.md)
Der Identity Service ist als separate Komponente in der Architektur dargestellt, aber
seine Deployment-Form ist nicht festgelegt. Ist es ein eigenständiger Microservice?
Teil des API-Servers? Wie schlägt sich das im Docker-Compose-Setup für Official-Hosted nieder?

### 1.2 Server-Registrierungsflow fehlt (PROTOCOL_AND_API.md, SELF_HOSTING_AND_COMPLIANCE.md)
`SELF_HOSTING_AND_COMPLIANCE.md` sagt "Gehe zu `admin.twopointo.app/self-host/register`",
aber es gibt keinen API-Endpunkt dafür in `PROTOCOL_AND_API.md`. Wie erhält ein Betreiber
`TWOPOINTO_SERVER_ID` und `TWOPOINTO_SERVER_TOKEN`? Welche Validierungen finden statt?
Gibt es eine Server-Liste-API für registrierte Server?

### 1.3 Password-Policy nicht spezifiziert (PROTOCOL_AND_API.md)
`POST /auth/register` nimmt ein `password`-Feld, aber es gibt keine Spezifikation für:
- Mindestlänge / Maximallänge
- Komplexitätsregeln (oder explizit keine)
- Hashing-Algorithmus (Argon2id erwähnt in SECURITY.md, aber Parameter unklar)

### 1.4 Username-Format nicht spezifiziert (PROTOCOL_AND_API.md)
Erlaubte Zeichen, minimale/maximale Länge, case-sensitivity,
Uniqueness-Scope (global oder pro Server?), reservierte Namen.

### 1.5 TOTP-Clockdrift-Toleranz fehlt (SECURITY.md)
Standard ist ±1 Fenster (±30s). Nicht dokumentiert. Relevant für Usability-Probleme
bei Geräten mit leicht falsch gestellter Uhr.

### 1.6 Recovery-Code-Spezifikation (PROTOCOL_AND_API.md)
`POST /auth/2fa/setup` gibt `recovery_codes` zurück, aber: Wie viele Codes? Welches Format?
Single-use? Wie werden sie gespeichert (hashed)? Wie regeneriert? → Entscheidung in DECISIONS_NEEDED.md.

### 1.7 Token-Refresh-Race bei mehreren Tabs
Wenn der Nutzer mehrere Browser-Tabs hat und der Access Token abläuft, senden alle Tabs
gleichzeitig einen `POST /auth/token/refresh`. Da Refresh-Tokens single-use rotieren,
schlägt der zweite Refresh-Request fehl. Kein Handling dafür dokumentiert.

---

## 2. Server, Channels, Messages

### 2.1 Message-Content-Längenlimit fehlt (PROTOCOL_AND_API.md)
`POST /channels/:id/messages` hat kein dokumentiertes Längenlimit für `content`.
Discord: 2000 Zeichen. Ohne Limit sind DoS-Angriffe und Rendering-Probleme möglich.
→ Entscheidung in DECISIONS_NEEDED.md.

### 2.2 Channel-Name-Constraints fehlen (PROTOCOL_AND_API.md)
Kein Längenlimit, keine Zeichen-Allowlist für Channel- und Server-Namen spezifiziert.

### 2.3 Invite-Link-Format fehlt (PROTOCOL_AND_API.md, DIRECTORY_AND_KYC.md)
`POST /invites/:code/resolve` erwartet einen `code`, aber: Wie lang ist er? Welche Zeichen?
Wie wird er generiert? Wie wird Kollision behandelt? Ist der Code case-sensitive?

### 2.4 Channel-Kategorie fehlt als Datenmodell (PROTOCOL_AND_API.md)
`channel.category_id` referenziert eine Kategorie, aber das `Category`-Entity ist nicht
im Datenmodell definiert (kein CREATE TABLE, kein API-Endpunkt für Kategorien).

### 2.5 Webhook-System undokumentiert (PERMISSIONS.md)
`MANAGE_WEBHOOKS` ist ein vollständiger Permission-Bit, aber Webhooks sind in keinem
Dokument als Feature definiert. Gibt es Webhooks? Sind sie ein Future-Feature?
→ Entscheidung in DECISIONS_NEEDED.md.

### 2.6 Link-Previews / Embeds undokumentiert (FEATURE_CHECKLIST.md)
Weder in PROTOCOL_AND_API.md noch in WEB_CLIENT_STRATEGY.md ist dokumentiert, ob und wie
Link-Previews generiert werden. Server-seitig (SSRF-Risiko) vs. client-seitig (CORS).
→ Entscheidung in DECISIONS_NEEDED.md.

### 2.7 Audit-Log-Schema unvollständig (APPS_AND_COMMANDS.md)
`AuditLogEvent.changes_json` ist als JSON definiert, aber das Schema ist nicht festgelegt.
Was genau wird bei einem `MEMBER_KICK` oder `MESSAGE_DELETE` gespeichert? Wird der
Nachrichteninhalt bei Moderator-Löschung im Audit-Log aufbewahrt?

---

## 3. Direct Messages & E2EE

### 3.1 DM-Blocking nicht spezifiziert (E2EE_DMS.md, PROTOCOL_AND_API.md)
Kann ein User verhindern, dass Fremde ihm DMs senden? Kein Endpunkt, kein Datenmodell
dafür dokumentiert.
→ Entscheidung in DECISIONS_NEEDED.md.

### 3.2 Group-DM-Teilnehmerlimit fehlt (E2EE_DMS.md)
Sender Keys skalieren bis ca. 100–200 Teilnehmer gut; darüber wird Key-Distribution
problematisch. Kein Limit spezifiziert. Ohne Limit sind degenerate Fälle möglich.
→ Entscheidung in DECISIONS_NEEDED.md.

### 3.3 E2EE-Migrations-/Upgrade-Pfad fehlt (E2EE_DMS.md)
MLS ist als künftiger Upgrade-Pfad genannt, aber es gibt keine Spezifikation, wie
bestehende Signal-Protokoll-Sessions auf MLS migriert werden würden. Wie werden
Protokollversionen in der ciphertext-Nachricht getagt?

### 3.4 Key-Bundle-Endpoint fehlt in PROTOCOL_AND_API.md (E2EE_DMS.md)
`GET /users/:id/key-bundle` (zum Abholen von IK, SPK, OPK für X3DH) existiert nicht in
der API-Sketch. Dieser Endpoint ist fundamental für E2EE-Session-Etablierung.

---

## 4. Assets & Storage

### 4.1 Storage-Key-Format nicht spezifiziert (MEDIA_AND_STORAGE.md)
`storage_key` ist als "path in object storage" beschrieben, aber das Format fehlt.
Flache UUID? `{server_id}/{year}/{month}/{uuid}`? Per-User-Prefix?
Relevant für Bucket-Policy, CORS-Wildcards und Storage-Billing.

### 4.2 Asset-Upload Rate-Limit fehlt (PROTOCOL_AND_API.md)
Generische API-Rate-Limits (100 req/10s) sind definiert, aber kein spezifisches Limit
für Asset-Uploads (können deutlich größer/teurer sein als normale API-Calls).

### 4.3 Avatar / Server-Icon Pipeline unklar (FEATURE_CHECKLIST.md)
Nutzer-Avatare und Server-Icons sind als v0.5-Feature gelistet, aber es gibt kein
Datenmodell und keinen API-Endpunkt. Werden sie über den Asset-Resolver geliefert
(ref-counted, revocable) oder über einen separaten Endpunkt?
→ Entscheidung in DECISIONS_NEEDED.md.

### 4.4 Image-Thumbnail-/Resize-Strategie fehlt (MEDIA_AND_STORAGE.md)
Bilder werden inline in Nachrichten angezeigt, aber es ist nicht spezifiziert, ob/wie
Thumbnails generiert werden. Client-seitig? Server-seitig (async worker)?
→ Entscheidung in DECISIONS_NEEDED.md.

---

## 5. Presence & Notifications

### 5.1 Presence-System nicht spezifiziert (FEATURE_CHECKLIST.md)
Presence ist als v0.5-Feature gelistet, aber es gibt kein Design-Dokument:
kein Heartbeat-Mechanismus, keine Datenhaltung (Redis TTL?), keine Privacy-Einstellungen
(wer sieht die Presence?), keine Realtime-Event-Semantik für Fan-out bei vielen Servern.

### 5.2 Push-Notification-Strategie fehlt (FEATURE_CHECKLIST.md)
Web Push (VAPID) für v0.5 geplant, aber: Wer hält die VAPID-Keys für self-hosted Server?
Alle Push-Notifications über twopointo-Gateway? Oder Operator-eigene Keys?
→ Entscheidung in DECISIONS_NEEDED.md.

---

## 6. Permissions & Roles

### 6.1 Role-Hoisting und Farbe fehlen im API (PERMISSIONS.md)
`Role.hoist` und `Role.color` sind im Datenmodell vorhanden, aber kein API-Endpunkt
für das Setzen dieser Felder ist dokumentiert.

### 6.2 @everyone-Role-ID Konvention nicht festgelegt (PERMISSIONS.md)
Die `@everyone`-Role hat eine ID. Wie ist diese ID strukturiert? `"everyone"` als String?
`server_id` als ID? Das muss vor der Implementierung festgelegt sein.

---

## 7. Apps & Bots

### 7.1 App-Agent-SDK nicht spezifiziert (APPS_AND_COMMANDS.md, ADR-0008)
ADR-0008 referenziert "twopointo SDK", das reconnect-Logic abstrahiert und stateless
Handlers ermöglicht. Dieses SDK existiert nur als Erwähnung. Kein Interface, keine
Sprachbindungen, keine Versionierung dokumentiert.

### 7.2 Slash-Command-Option-Typen unvollständig (APPS_AND_COMMANDS.md)
"Subset of Discord interaction types" — welcher Subset? Discord hat `STRING`, `INTEGER`,
`BOOLEAN`, `USER`, `CHANNEL`, `ROLE`, `MENTIONABLE`, `NUMBER`, `ATTACHMENT`.
Welche sind im MVP-Scope?

### 7.3 App-Manifest-Schema nicht definiert (APPS_AND_COMMANDS.md)
`AppVersion.manifest_json` ist referenced but unspecified. Welche Felder sind required?
(Name, description, commands array, required_permissions, min_version?) Kein JSON-Schema.

### 7.4 Deferred Interaction Response Timeout (APPS_AND_COMMANDS.md)
"15 Minuten" für deferred responses erwähnt, aber kein Heartbeat-Mechanismus für die
15-Minuten-Wartezeit spezifiziert. Wie hält der Agent die Verbindung offen?
Wie erfährt der Client, dass eine deferred response im Weg ist?

---

## 8. Self-Hosting

### 8.1 Update-Mechanismus nicht dokumentiert (SELF_HOSTING_AND_COMPLIANCE.md)
"Update" ist als Pflicht definiert (7-Tage-Frist), aber der Prozess fehlt:
`docker compose pull && docker compose up -d`? Watchtower? Manueller Download?
Admin-UI-Button? Kein konkreter Ablauf dokumentiert.

### 8.2 Initial-ComplianceState nicht spezifiziert (SELF_HOSTING_AND_COMPLIANCE.md)
Was ist der `ComplianceState` eines Servers direkt nach der Erstregistrierung?
Ist er sofort `compliant`, oder beginnt er mit einer Grace-Period?

### 8.3 Edge-Region-Strategie nicht festgelegt (ARCHITECTURE_OVERVIEW.md)
Einzelne Edge-Region oder multi-region? In MVP: wo ist der Edge physisch?
Globale Latenz für self-hosted Server, die weit vom Edge entfernt sind, ist nicht adressiert.

### 8.4 Self-Hosted Admin Panel Scope unklar (SELF_HOSTING_AND_COMPLIANCE.md)
Das Admin Panel wird erwähnt (Update-Notification, SFU-Health-Check), ist aber nie
als eigene UI-Sektion spezifiziert. Ist es Teil des Web Clients? Ein separates Tool?
Welche Einstellungen sind darüber erreichbar?

---

## 9. KYC & Discovery

### 9.1 KYC-Vendor-Auswahl offen (DIRECTORY_AND_KYC.md)
Persona und Onfido werden als Beispiele genannt, aber kein Vendor ist ausgewählt.
Die Vendor-Auswahl bestimmt: Pricing, GDPR-DPA-Prozess, API-Design,
Länder-Abdeckung und Fallback-Verhalten bei Vendor-Ausfall.

### 9.2 Server-Ownership-Transfer KYC-Reset unvollständig (DIRECTORY_AND_KYC.md)
"Re-verification required for new owner" ist als Policy erwähnt, aber der technische
Fluss fehlt: Welche API-Endpunkte, welcher State-Übergang, wer löst den Re-Verify-Flow aus?

### 9.3 Discovery-Delisting-Prozess fehlt (DIRECTORY_AND_KYC.md)
Wie wird ein Server aus Discovery entfernt? Wer initiiert das (Report → Review → Action)?
Welche Warnung erhält der Operator? Gibt es eine Widerspruchsmöglichkeit?
Kein API-Endpunkt oder Admin-Flow dafür dokumentiert.

---

## 10. Discord Sync

### 10.1 Message-Edit- und Delete-Sync (DISCORD_SYNC_APP.md)
Explizit als MVP-Cut dokumentiert — aber kein Hinweis, in welchem Milestone (v0.5? v1.0?)
diese Features kommen sollen. Die Komplexität (ID-Korrelation für Edits + Deletes)
ist nicht analysiert.

### 10.2 Mehrere Bridge-Instanzen (DISCORD_SYNC_APP.md)
Was passiert, wenn ein Operator versehentlich zwei Bridge-Container für dieselbe
Channel-Mapping-Config startet? Kein Lock-Mechanismus oder Singleton-Guard dokumentiert.

---

## 11. Web Client

### 11.1 OPFS-Fallback fehlt (WEB_CLIENT_STRATEGY.md, SEARCH.md)
OPFS (Origin Private File System) wird für den DM-Such-Index vorausgesetzt. Safari-Support
ist vorhanden, aber ältere Browser (Firefox < 111, Chrome < 86) unterstützen OPFS nicht.
Es gibt keinen dokumentierten Fallback. Kein "DM search unavailable" UX-Pfad außerhalb von SEARCH.md.

### 11.2 libsodium WASM Bundle-Größe (WEB_CLIENT_STRATEGY.md)
libsodium-wrappers WASM ist ~300KB. Nicht in den Performance-Targets erwähnt.
Lazy-loading-Strategie: Wird das WASM-Modul beim ersten DM-Öffnen geladen? Loading-State?

### 11.3 Cross-Tab State-Synchronisation fehlt (WEB_CLIENT_STRATEGY.md)
Bei mehreren Browser-Tabs im selben Browser teilen sie sich dasselbe JWT, aber
Zustand divergiert (Tab A sieht neue Nachrichten, Tab B nicht). Kein
BroadcastChannel / SharedWorker-Ansatz dokumentiert.

### 11.4 Offline-Message-Queue fehlt (WEB_CLIENT_STRATEGY.md)
Wenn Edge kurz nicht erreichbar ist und der Nutzer versucht, eine Nachricht zu senden,
wie verhält sich der Client? Optimistic failure? Queue + Auto-retry? Nicht dokumentiert.

---

## 12. Konsistenz-Lücken zwischen Docs

| Lücke | Betroffene Docs |
|---|---|
| `MANAGE_EMOJIS` (in EMOJIS.md) vs. `MANAGE_EMOJIS_AND_STICKERS` (in PERMISSIONS.md / permissions.json) — zwei Namen für dasselbe Bit | EMOJIS.md, PERMISSIONS.md |
| `CHANNEL_MESSAGE_CREATE` Event (in APPS) vs. `MESSAGE_CREATE` Event (in PROTOCOL_AND_API.md) — ist das dasselbe? | APPS_AND_COMMANDS.md, PROTOCOL_AND_API.md |
| `AppCommand.name` kommentar sagt "must start with /"  — jetzt nach Patch konsistent, aber Check ob ADR-0008 auch aktualisiert ist | ADR-0008, APPS_AND_COMMANDS.md |
| "Stickers" in permissions.json Bit 30 (`MANAGE_EMOJIS_AND_STICKERS`) — Sticker-Feature nicht in FEATURE_CHECKLIST erwähnt | permissions.json, FEATURE_CHECKLIST.md |

---

## [ADD] 13. Strukturierte Ergänzungen (nur fehlende Punkte, MVP-blocker zuerst)

### [ADD] Identity/2FA

#### [ADD] I2FA-01: 2FA-Pflicht ist nicht als harter Login-State spezifiziert
- (a) Konkrete Frage/Lücke: Wann genau wird ein Account ohne abgeschlossene 2FA technisch blockiert (direkt nach `POST /auth/register`? vor erstem Server-Join?) und welcher API-Fehlercode gilt?
- (b) Warum wichtig: "Mandatory 2FA" ist als MUST definiert; ohne klaren State-Flow ist die Pflicht nicht testbar und inkonsistent implementierbar.
- (c) Betroffene Datei + Abschnittstitel: `docs/FEATURE_CHECKLIST.md` ("Mandatory TOTP 2FA for all accounts"), `docs/PROTOCOL_AND_API.md` ("POST /auth/register", "POST /auth/login", "POST /auth/2fa/setup", "POST /auth/2fa/verify").
- (d) Impact: MVP-blocker.

#### [ADD] I2FA-02: TOTP-Bruteforce-Grenzen fehlen als konkrete API-Spezifikation
- (a) Konkrete Frage/Lücke: `SECURITY.md` fordert Rate-Limit/Lockout für 2FA, aber `PROTOCOL_AND_API.md` spezifiziert weder Schwellwerte noch Sperrdauer/Fehlerantworten für `POST /auth/2fa/verify`.
- (b) Warum wichtig: Ohne feste Parameter können Clients kein korrektes UX/Error-Handling bauen; Missbrauchsschutz bleibt uneinheitlich.
- (c) Betroffene Datei + Abschnittstitel: `docs/SECURITY.md` ("Threat Model", "OWASP Top 10 Mapping"), `docs/PROTOCOL_AND_API.md` ("POST /auth/2fa/verify").
- (d) Impact: MVP-blocker.

### [ADD] Edge

#### [ADD] EDGE-01: Unauthentifizierte Rate-Limits sind nicht definiert
- (a) Konkrete Frage/Lücke: Edge-Rate-Limits sind nur "per user/per server" definiert; Limits für public endpoints (z.B. Register/Login/Invite-Resolve/Asset-Token) fehlen.
- (b) Warum wichtig: Ohne anonyme/IP-basierte Limits bleiben zentrale Angriffspfade für Abuse und DoS unklar.
- (c) Betroffene Datei + Abschnittstitel: `docs/CONNECTIVITY_AND_EDGE_PROXY.md` ("Edge Enforcement"), `docs/PROTOCOL_AND_API.md` ("Identity Endpoints", "Directory Endpoints", "Asset Endpoints").
- (d) Impact: MVP-blocker.

#### [ADD] EDGE-02: Timeout-/Abort-Semantik für Tunnel-Requests fehlt
- (a) Konkrete Frage/Lücke: Es gibt `max in-flight requests` und Reconnect-Backoff, aber keinen klaren Request-Timeout pro `request_id` inkl. Client-Retry-Regel.
- (b) Warum wichtig: Ohne Timeout-Vertrag drohen hängende Requests, inkonsistente Retries und schwer reproduzierbare Edge-Fehlerbilder.
- (c) Betroffene Datei + Abschnittstitel: `docs/CONNECTIVITY_AND_EDGE_PROXY.md` ("Tunnel Protocol", "Failure Modes"), `ADR/ADR-0009-edge-proxy.md` ("Tunnel Protocol").
- (d) Impact: MVP-blocker.

### [ADD] Official Server

#### [ADD] OFFICIAL-01: Routing-Modell für official-hosted Server ist unklar
- (a) Konkrete Frage/Lücke: Für self-hosted ist `{server_id -> tunnel_session}` spezifiziert; für official-hosted fehlt das konkrete Routingziel/Service-Discovery-Modell hinter Edge.
- (b) Warum wichtig: Ohne eindeutiges Routing-Modell ist das Kernversprechen "identische API über Edge" operativ und testseitig unvollständig.
- (c) Betroffene Datei + Abschnittstitel: `docs/ARCHITECTURE_OVERVIEW.md` ("Edge Proxy", "Twopointo Server (official or self-hosted)"), `docs/CONNECTIVITY_AND_EDGE_PROXY.md` ("MVP Architecture", "Routing").
- (d) Impact: MVP-blocker.

### [ADD] Assets

#### [ADD] ASSET-01: Upload-Confirm Endpoint fehlt im API-Kanon
- (a) Konkrete Frage/Lücke: Der Flow referenziert `POST /assets/:asset_id/confirm`, aber dieser Endpoint fehlt in `PROTOCOL_AND_API.md`.
- (b) Warum wichtig: Ohne kanonischen Confirm-Endpoint ist der Upload-Lifecycle (`ref_count=0`, GC, Live-Schaltung) nicht implementierbar.
- (c) Betroffene Datei + Abschnittstitel: `docs/MEDIA_AND_STORAGE.md` ("Asset Upload Flow"), `docs/CONNECTIVITY_AND_EDGE_PROXY.md` ("Asset Plane"), `docs/PROTOCOL_AND_API.md` ("Asset Endpoints").
- (d) Impact: MVP-blocker.

### [ADD] E2EE DMs

#### [ADD] E2EE-01: Pre-Key Upload/Rotation Endpoints fehlen
- (a) Konkrete Frage/Lücke: E2EE spezifiziert OPK/SPK-Handling (Upload, Refill <20, Rotation), aber die zugehörigen Identity-API-Endpunkte sind nicht definiert.
- (b) Warum wichtig: Ohne diese Endpunkte kann Signal/X3DH im Betrieb nicht stabil laufen (insb. Multi-User/Multi-Device).
- (c) Betroffene Datei + Abschnittstitel: `docs/E2EE_DMS.md` ("Cryptographic Protocol", "Failure Modes"), `docs/PROTOCOL_AND_API.md` ("Identity Endpoints").
- (d) Impact: MVP-blocker.

#### [ADD] E2EE-02: `DEVICE_KEY_ADDED` ist fachlich genannt, aber im Gateway-Eventkatalog nicht enthalten
- (a) Konkrete Frage/Lücke: Multi-Device setzt ein Realtime-Event `DEVICE_KEY_ADDED` voraus; der Event ist in der API-Eventliste nicht enthalten.
- (b) Warum wichtig: Ohne standardisierten Event kann Device-Onboarding nicht zuverlässig auf bestehende Clients propagiert werden.
- (c) Betroffene Datei + Abschnittstitel: `docs/E2EE_DMS.md` ("Multi-Device Support"), `docs/PROTOCOL_AND_API.md` ("Realtime Gateway (WebSocket) / Event Types").
- (d) Impact: MVP-blocker.

### [ADD] Search

#### [ADD] SEARCH-01: Query-Normalisierung und Limits für FTS fehlen
- (a) Konkrete Frage/Lücke: `to_tsquery`/FTS-MATCH wird gezeigt, aber erlaubte Query-Syntax, Escaping und maximale Query-Länge sind nicht spezifiziert.
- (b) Warum wichtig: Ohne klare Regeln drohen Syntaxfehler, inkonsistente Ergebnisse und potenziell teure Suchanfragen.
- (c) Betroffene Datei + Abschnittstitel: `docs/SEARCH.md` ("Search Endpoint", "Search Query"), `docs/PROTOCOL_AND_API.md` ("GET /channels/:id/messages/search").
- (d) Impact: MVP-blocker.

### [ADD] Apps

#### [ADD] APPS-01: Kanonische Slash-Namen vs. Interaction-Payload sind inkonsistent
- (a) Konkrete Frage/Lücke: Apps-Spec fordert führendes `/` als kanonisch, aber das Beispiel für `POST /interactions` verwendet `command_name: "mycommand"` ohne Slash.
- (b) Warum wichtig: Dieser Drift führt direkt zu Routing-/Matching-Fehlern zwischen Client, Edge, Gateway und Agent.
- (c) Betroffene Datei + Abschnittstitel: `docs/APPS_AND_COMMANDS.md` ("Command Name Rules", "Name Consistency"), `docs/PROTOCOL_AND_API.md` ("POST /interactions").
- (d) Impact: MVP-blocker.

### [ADD] Mirrors

#### [ADD] MIRROR-01: Bootstrap-Verhalten ohne Quorum und ohne Last-Known-Good ist offen
- (a) Konkrete Frage/Lücke: Für "kein Quorum" ist Fallback auf last-known-good definiert, aber nicht der Erststart-Fall ohne Cache.
- (b) Warum wichtig: Erstinstallation/Disaster-Recovery braucht deterministisches Verhalten pro Artefakt (JWKS/Manifest/Directory/Revocation).
- (c) Betroffene Datei + Abschnittstitel: `docs/SIGNED_MIRRORS.md` ("Quorum Requirement", "Failure Mode Summary"), `ADR/ADR-0010-signed-mirrors.md` ("Quorum Algorithm").
- (d) Impact: MVP-blocker.

#### [ADD] MIRROR-02: Signatur-Kanonisierung ist nicht interoperabel präzisiert
- (a) Konkrete Frage/Lücke: "canonicalized as UTF-8" ist genannt, aber es fehlt ein exakt normiertes JSON-Kanonisierungsverfahren (Feldreihenfolge, Whitespace, Zahlenformat, Unicode-Normalisierung).
- (b) Warum wichtig: Ohne exakte Kanonisierung können unterschiedliche Implementierungen dieselben Artefakte unterschiedlich signieren/verifizieren.
- (c) Betroffene Datei + Abschnittstitel: `docs/SIGNED_MIRRORS.md` ("Common Rules / Signatures").
- (d) Impact: MVP-blocker.

### [ADD] Discovery/KYC

#### [ADD] DISC-01: Reporting-Endpoint ist zwischen Docs widersprüchlich
- (a) Konkrete Frage/Lücke: Ein Dokument nutzt `POST /directory/servers/:id/report`, das andere `POST /reports`.
- (b) Warum wichtig: API-Drift in Abuse-Flows blockiert Client- und Backend-Implementierung sowie Monitoring.
- (c) Betroffene Datei + Abschnittstitel: `docs/PROTOCOL_AND_API.md` ("Directory Endpoints"), `docs/DIRECTORY_AND_KYC.md` ("Report & Operator Contact Flow / In-App Reporting").
- (d) Impact: MVP-blocker.

### [ADD] Discord Sync

#### [ADD] SYNC-01: Twopointo-Token-Typ ist im Bridge-Setup uneindeutig benannt
- (a) Konkrete Frage/Lücke: `.env` verwendet `TWOPOINTO_BOT_TOKEN`, während die Setup-Schritte ein twopointo App-Token beschreiben.
- (b) Warum wichtig: Falscher Token-Typ führt zu Auth-Fehlern und widerspricht dem dokumentierten Apps-Modell.
- (c) Betroffene Datei + Abschnittstitel: `docs/DISCORD_SYNC_APP.md` ("Admin Setup / .env", "Setup Steps"), `docs/APPS_AND_COMMANDS.md` ("App Token Management").
- (d) Impact: MVP-blocker.

### [ADD] Permissions

#### [ADD] PERM-01: Overwrite-Algorithmus ist potenziell nicht Discord-äquivalent beschrieben
- (a) Konkrete Frage/Lücke: `PERMISSIONS.md` wendet Role-Overwrites sequenziell nach Position an; ADR-0003 claimt Discord-Äquivalenz. Die exakte Discord-Regel (aggregierte role allows/denies) ist nicht eindeutig festgezogen.
- (b) Warum wichtig: Schon kleine Abweichungen ändern effektive Rechte und führen zu Sicherheits-/Moderationsfehlern.
- (c) Betroffene Datei + Abschnittstitel: `docs/PERMISSIONS.md` ("Resolution Algorithm / Step 3"), `ADR/ADR-0003-permissions.md` ("Decision", "Resolution Algorithm").
- (d) Impact: MVP-blocker.

### [ADD] Web Client

#### [ADD] WEB-01: CSP widerspricht direktem Asset-Plane-Zugriff
- (a) Konkrete Frage/Lücke: CSP erlaubt `connect-src`/`img-src` nur für Edge/`/assets`, während Upload/Download laut Architektur direkt gegen Storage-Origin laufen.
- (b) Warum wichtig: Mit der aktuellen CSP können Browser direkte Storage-Requests blocken (Upload/Asset-Render bricht).
- (c) Betroffene Datei + Abschnittstitel: `docs/WEB_CLIENT_STRATEGY.md` ("Content Security Policy"), `docs/CONNECTIVITY_AND_EDGE_PROXY.md` ("Three Planes / Asset Plane"), `docs/MEDIA_AND_STORAGE.md` ("Asset Plane").
- (d) Impact: MVP-blocker.

#### [ADD] WEB-02: WebSocket-Auth-Mechanismus ist uneinheitlich dokumentiert
- (a) Konkrete Frage/Lücke: Einmal wird `Authorization`-Header genannt, einmal "query param oder initial handshake message".
- (b) Warum wichtig: Uneinheitliche Auth-Pfade erschweren sichere Implementierung, insbesondere bei Proxies/Logs und Reconnect.
- (c) Betroffene Datei + Abschnittstitel: `docs/PROTOCOL_AND_API.md` ("Realtime Gateway / Connection"), `docs/WEB_CLIENT_STRATEGY.md` ("Realtime WebSocket / Connection lifecycle").
- (d) Impact: MVP-blocker.
