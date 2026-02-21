# R-01 Edge-Control-Plane-Ausfall
- Kategorie: Reliability
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Im MVP läuft die gesamte Control Plane über Edge; bei Edge-Ausfall sind API und Realtime global betroffen. Signed Mirrors helfen in diesem Fall nicht für laufende Chat-Operationen, weil sie nur Metadaten verteilen. Das Risiko bleibt auch bei korrekter Tunnel-Logik ein zentraler Betriebsfaktor.
- Mitigation:
  - Edge aktiv/aktiv mit mindestens zwei Instanzen und Health-Checks betreiben.
  - Harte SLOs für API- und Gateway-Verfügbarkeit definieren und alarmieren.
  - Clientseitig klaren Offline-Banner + deterministisches Reconnect-Backoff erzwingen.
  - Runbook für Edge-Outage inkl. Kommunikationspfad und Status-Page pflegen.
- Owner: Edge
- Frühwarnsignale:
  - Sprunghafter Anstieg von `503` auf Edge-Routen.
  - Gleichzeitige WS-Disconnect-Spikes über viele Server.
  - Stark steigende Tunnel-Reconnect-Raten.
- Referenzen: (`docs/CONNECTIVITY_AND_EDGE_PROXY.md` + "Edge Total Outage"; `ADR/ADR-0009-edge-proxy.md` + "Edge-Down Behavior"; `docs/ARCHITECTURE_OVERVIEW.md` + "Key Invariants")

# R-02 Asset-Deletion vs 60s Presigned-TTL
- Kategorie: Security
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Die Resolver-Token werden beim Delete sofort widerrufen, bereits ausgegebene Presigned-URLs bleiben aber bis zu 60 Sekunden gültig. Bei geleakten URLs existiert damit ein kurzes, aber reales Nachzugriffsfenster. Das ist explizit als Tradeoff dokumentiert und muss operativ überwacht werden.
- Mitigation:
  - Download-Presigned-TTL strikt auf 60s begrenzen (niemals höher).
  - Resolver-Antworten konsequent mit `Cache-Control: no-store` ausliefern.
  - Token-Revoke im selben Delete-Transaktionspfad erzwingen.
  - Security-Doku/Policy klar auf das 60s Worst-Case-Fenster ausrichten.
- Owner: Storage
- Frühwarnsignale:
  - Presigned-URLs mit TTL > 60s in Logs/Config.
  - Zugriffe auf gelöschte Assets innerhalb kurzer Zeit nach Delete.
  - Abweichungen zwischen `revoked_at` und Resolver-404-Verhalten.
- Referenzen: (`docs/MEDIA_AND_STORAGE.md` + "Design Decision: 302 Redirect vs. Proxy Stream", "Asset Resolver"; `ADR/ADR-0006-asset-links.md` + "Cache Invalidation", "Deletion Workflow Detail")

# R-03 Hard-Delete vs Backups/Retention
- Kategorie: Legal/KYC
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Die Produktaussage "hard delete" kann durch Backups/Snapshots operativ relativiert werden, wenn keine klare Retention- und Restore-Policy existiert. Das betrifft besonders Self-Hosted-Betreiber mit eigenen Backup-Strategien. Ohne klare Vorgaben drohen rechtliche und kommunikative Inkonsistenzen.
- Mitigation:
  - Data-Retention-Policy für Primärdaten und Backups explizit dokumentieren.
  - In Operator-Doku klarstellen, wie Delete-Anfragen mit Backups interagieren.
  - Periodische Reconciliation zwischen `deleted_at`, Storage-Objektzustand und Backup-Retention fahren.
  - Compliance-Text im Produkt präzise formulieren (kein falsches "sofort überall gelöscht").
- Owner: Ops
- Frühwarnsignale:
  - Support-Fälle "gelöschtes Asset nach Restore wieder sichtbar".
  - Fehlende/uneinheitliche Retention-Einstellungen bei Self-Hosted.
  - Audit-Abweichungen zwischen DB-Delete und Storage-Delete.
- Referenzen: (`docs/MEDIA_AND_STORAGE.md` + "Hard Deletion Workflow", "Backup Recommendations"; `docs/SELF_HOSTING_AND_COMPLIANCE.md` + "Backup Recommendations"; `docs/OPEN_QUESTIONS_AND_GAPS.md` + "4.1", "[ADD] ASSET-01")

# R-04 JWT-Revocation-Fenster bei Offline-Validierung
- Kategorie: Security
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Self-Hosted-Server validieren JWTs offline per JWKS; bei Revocation bleibt ein zeitliches Restfenster bis TTL/Update wirksam. Bei kompromittierten Sessions kann das zu verzögerter Sperrwirkung führen. Mirrors reduzieren nur teilweise, aber eliminieren das Risiko nicht.
- Mitigation:
  - Access-Token-TTL kurz halten und Rotation strikt erzwingen.
  - Revocation-/Deny-Artefakte mit kurzer TTL priorisieren.
  - Incident-Runbook für Account-Takeover mit sofortigen Zusatzmaßnahmen definieren.
  - JWKS/Revocation-Fetch-Fehler aktiv alarmieren.
- Owner: Identity
- Frühwarnsignale:
  - Revozierter `jti` wird weiterhin auf Self-Hosted akzeptiert.
  - Häufung von "logout but still active"-Meldungen.
  - Veraltete JWKS-/Revocation-Versionen über mehrere Fetch-Zyklen.
- Referenzen: (`docs/SECURITY.md` + "Token Revocation Strategy"; `docs/SIGNED_MIRRORS.md` + "Deny / Revocation List"; `docs/RISK_REGISTER.md` (alt) + "R-01")

# R-05 Massenregistrierung und Invite-Spam
- Kategorie: Abuse
- Wahrscheinlichkeit: H
- Impact: H
- Beschreibung: Register-/Invite-Flows sind zentrale Angriffsflächen für Bot-Erstellung und Spam-Wellen. Ohne harte Public-Rate-Limits und klare Abuse-Gates skaliert Missbrauch schneller als Moderation reagieren kann. Das gefährdet MVP-Onboarding und Community-Vertrauen.
- Mitigation:
  - Public-Rate-Limits für Register/Login/Invite-Resolve/Join endpoint-spezifisch festlegen.
  - Invite-Nutzungslimits und Missbrauchsmonitoring serverseitig durchsetzen.
  - Abuse-Telemetrie (IP, User-Agent, Fehlversuchsrate) standardisiert erfassen.
  - Moderations- und Report-Flows für schnelle Gegenmaßnahmen operationalisieren.
- Owner: Edge
- Frühwarnsignale:
  - Stark steigende `POST /auth/register`-Rate pro IP-Cluster.
  - Ungewöhnlich hohe Invite-Joins in kurzer Zeit.
  - Zunahme von Spam-Reports direkt nach Registrierungswellen.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] EDGE-01"; `docs/CONNECTIVITY_AND_EDGE_PROXY.md` + "Edge Enforcement"; `docs/PROTOCOL_AND_API.md` + "Identity Endpoints", "Directory Endpoints")

# R-06 Report-Flow-Inkonsistenz und Triage-Lücke
- Kategorie: Ops
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Unterschiedliche Reporting-Endpunkte in den Specs können zu fehlerhaften Clients, unvollständiger Datenerfassung und verzögerter Triage führen. In Abuse-/Legal-Fällen ist ein gebrochener Intake-Pfad hochkritisch. Das Risiko ist primär prozessual, aber mit direktem Sicherheitsbezug.
- Mitigation:
  - Einen kanonischen Reporting-Endpoint festlegen und die Alternative deprecaten.
  - End-to-End-Testfälle für server/message/user-Reports verbindlich machen.
  - Triage-SLA und Eskalationspfad für offene Reports dokumentieren.
  - Monitoring auf Report-Ingest-Fehler und Queue-Backlog aktivieren.
- Owner: Ops
- Frühwarnsignale:
  - Unterschiedliche Report-Volumes zwischen API und Trust-&-Safety-Tooling.
  - Hoher Anteil fehlerhafter Report-Requests (4xx/5xx).
  - Reports ohne zuordenbaren `target_type/target_id`.
- Referenzen: (`docs/DIRECTORY_AND_KYC.md` + "Report & Operator Contact Flow"; `docs/PROTOCOL_AND_API.md` + "Directory Endpoints"; `docs/DECISIONS_NEEDED.md` + "D-16 Reporting-Endpoint-Kanon")

# R-07 KYC-Datenminimierung vs Betreiberhaftung
- Kategorie: Legal/KYC
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Das Modell speichert minimal KYC-Daten, was Datenschutz reduziert, aber Haftungs- und Durchsetzungsfragen bei schweren Verstößen nicht vollständig löst. Bei Konfliktfällen können Nachweis- und Kontaktketten unzureichend sein. Das Risiko liegt in der Balance zwischen Minimierung und Rechtsdurchsetzung.
- Mitigation:
  - KYC-Vendor-Referenz, Verifikationsstatus und Kontaktkanal konsistent und auditierbar halten.
  - Verbindliche Prozesskette für Legal Requests und Operator-Kontakt definieren.
  - Discovery-ToS und Operator-Pflichten klar und versionsfest dokumentieren.
  - Regelmäßige Legal-Reviews für KYC-/Liability-Prozesse durchführen.
- Owner: Ops
- Frühwarnsignale:
  - Fälle mit fehlender/ungültiger Operator-Kontaktinformation.
  - Wiederholte Eskalationen ohne identifizierbaren Verantwortlichen.
  - Hohe Zahl manueller Ausnahmen im KYC-Prozess.
- Referenzen: (`docs/DIRECTORY_AND_KYC.md` + "KYC Flow", "Privacy Notes"; `ADR/ADR-0007-discovery-kyc.md` + "Decision", "Consequences"; `docs/OPEN_QUESTIONS_AND_GAPS.md` + "9.1", "9.3")

# R-08 Discovery De-Listing ohne belastbaren Due-Process
- Kategorie: Legal/KYC
- Wahrscheinlichkeit: M
- Impact: M
- Beschreibung: Wenn De-Listing-Kriterien und Einspruchswege nicht präzise sind, entstehen rechtliche und reputative Risiken. Betreiber können Entscheidungen als intransparent oder willkürlich angreifen. Das betrifft besonders Discovery als öffentliches Verzeichnis.
- Mitigation:
  - Klare De-Listing-Kriterien und Entscheidungsfristen dokumentieren.
  - Standardisierten Einspruchsprozess mit Nachverfolgung definieren.
  - Operator-Kommunikation (Warnung, Frist, Entscheidung) template-basiert vereinheitlichen.
  - Decision-Logs für Revisions- und Audit-Zwecke aufbewahren.
- Owner: Ops
- Frühwarnsignale:
  - Zunahme von Beschwerden gegen De-Listing-Entscheidungen.
  - Fehlende Frist-/Statusdaten in De-Listing-Fällen.
  - Uneinheitliche Entscheidungen bei vergleichbaren Fällen.
- Referenzen: (`docs/DIRECTORY_AND_KYC.md` + "Status Transitions", "Report & Operator Contact Flow"; `docs/OPEN_QUESTIONS_AND_GAPS.md` + "9.3 Discovery-Delisting-Prozess fehlt"; `docs/DECISIONS_NEEDED.md` + "D-16")

# R-09 Prompt-Injection in App-Agents
- Kategorie: Security
- Wahrscheinlichkeit: H
- Impact: H
- Beschreibung: LLM-basierte App-Agents können durch untrusted Slash-Input manipuliert werden. Plattformseitig ist dieses Risiko nicht vollständig eliminierbar, weil die Ausführung im Agent stattfindet. Bei breiten Channel-Subscriptions steigt der Schaden deutlich.
- Mitigation:
  - Prompt-Injection als Pflichtwarnung in Security- und App-Doku prominent halten.
  - App-SDK-Linters/Guardrails für unsichere Prompt-Verkettung empfehlen.
  - Least-Privilege über Channel-Subscriptions strikt operationalisieren.
  - Audit-Logs für App-Install, Subscriptions und Token-Rotation verpflichtend auswerten.
- Owner: App Gateway
- Frühwarnsignale:
  - Auffällige App-Antworten mit Policy-/Systemprompt-Leaks.
  - Stark ansteigende App-Fehler nach bestimmten User-Inputs.
  - Ungewöhnlich breite Subscriptions bei neu installierten Apps.
- Referenzen: (`docs/SECURITY.md` + "Prompt Injection Warning"; `docs/APPS_AND_COMMANDS.md` + "Security Considerations", "App Permissions Model"; `docs/RISK_REGISTER.md` (alt) + "R-03")

# R-10 App-Agent Supply-Chain und Token-Kompromittierung
- Kategorie: Security
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: App-Agents laufen auf Betreiberhardware mit eigenen Images/Dependencies. Kompromittierte Images oder geleakte `app_token` können zu dauerhafter Fremdsteuerung eines Agents führen. Durch system-level App-Rechte in subscribed Channels ist der Blast Radius relevant.
- Mitigation:
  - Token-Rotation und sofortige Revocation als Standard-Runbook etablieren.
  - Signierte/vertrauenswürdige Build-Pipeline für Agent-Container empfehlen.
  - Secrets-Handling (kein Git, minimaler Scope, getrennte Umgebungen) verbindlich dokumentieren.
  - Verbindungsanomalien pro `app_id` (neue IP/Region/Fingerprint) überwachen.
- Owner: App Gateway
- Frühwarnsignale:
  - Unerwartete Reconnects eines Apps aus neuen Netzbereichen.
  - Nicht autorisierte Command-Antworten oder Message-Reads.
  - Häufige Token-Rotation wegen Sicherheitsvorfällen.
- Referenzen: (`docs/APPS_AND_COMMANDS.md` + "App Token Management", "App Gateway Protocol"; `ADR/ADR-0008-apps-bots.md` + "Consequences"; `docs/DECISIONS_NEEDED.md` + "D-13")

# R-11 Discord MESSAGE_CONTENT Intent-Verlust
- Kategorie: Discord Sync
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Die Bridge ist für Discord→twopointo auf den privilegierten `MESSAGE_CONTENT`-Intent angewiesen. Bei Entzug oder geänderten Discord-Anforderungen bricht der Kernpfad der Migration still oder teilweise weg. Das Risiko liegt außerhalb direkter twopointo-Kontrolle.
- Mitigation:
  - Intent-Status als expliziten Health-Check in der Bridge sichtbar machen.
  - Betreiberdoku mit klaren Voraussetzungen und Re-Verification-Schritten pflegen.
  - Alerting auf ausbleibende Discord-Inbound-Events einrichten.
  - Fallback-Kommunikation im Admin-UI für degradierte Sync-Richtung bereitstellen.
- Owner: Discord Sync
- Frühwarnsignale:
  - Inbound-Message-Rate fällt bei aktivem Traffic auf nahezu null.
  - Discord-API-Antworten mit Intent-/Permission-Fehlern.
  - Häufung von Operator-Tickets "Discord→twopointo sync stopped".
- Referenzen: (`docs/DISCORD_SYNC_APP.md` + "Discord API Constraints", "Limitations & Known Issues"; `ADR/ADR-0011-discord-sync.md` + "Discord API Risk Assessment"; `docs/OPEN_QUESTIONS_AND_GAPS.md` + "10.1")

# R-12 Discord-Ratelimits und Queue-Stau
- Kategorie: Discord Sync
- Wahrscheinlichkeit: H
- Impact: M
- Beschreibung: Global- und Channel-Ratelimits können bei Lastspitzen zu wachsender Retry-Queue und verspäteter Zustellung führen. Ohne sauberes Backoff und Dead-Letter-Handling entsteht inkonsistente Migrationserfahrung. Das Risiko betrifft vorrangig Zuverlässigkeit und UX.
- Mitigation:
  - `Retry-After` strikt auswerten und Richtung-spezifische Throttles anwenden.
  - Queue-Limits und Dead-Letter-Policies mit Operator-Sichtbarkeit erzwingen.
  - Pro Channel Mapping Durchsatz- und Lag-Metriken erfassen.
  - Klaren Manual-Retry-Prozess für Dead-Letter-Einträge dokumentieren.
- Owner: Discord Sync
- Frühwarnsignale:
  - Anhaltend wachsender `retry_queue`-Backlog.
  - Häufige `429`-Antworten von Discord.
  - Zunehmende Latenz zwischen Quell- und Zielnachricht.
- Referenzen: (`docs/DISCORD_SYNC_APP.md` + "Discord API Constraints", "Backoff & Retry"; `ADR/ADR-0011-discord-sync.md` + "Decision")

# R-13 Echo-Loop durch doppelte Bridge-Instanzen
- Kategorie: Discord Sync
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Mehrere Bridge-Instanzen mit gleicher Mapping-Konfiguration können trotz Dedup zu Echo-Loops führen. Das erzeugt Nachrichtenfluten, Rate-Limit-Probleme und schlechte Operator-Control. Das Risiko ist als offene Lücke dokumentiert.
- Mitigation:
  - Singleton-Guard auf Prozess-/DB-Ebene verbindlich festlegen.
  - Bridge-Start mit klarer Fehlermeldung bei aktivem Lock abbrechen.
  - Zusätzliche Loop-Protection über Correlation-Checks und Send-Rate-Caps aktivieren.
  - Monitoring auf ungewöhnliche Ping-Pong-Muster zwischen Kanalpaaren aufsetzen.
- Owner: Discord Sync
- Frühwarnsignale:
  - Exponentieller Message-Anstieg in gemappten Channels.
  - Häufige identische Inhalte in kurzer Folge.
  - Mehr als eine aktive Bridge-Session pro Mapping.
- Referenzen: (`docs/DISCORD_SYNC_APP.md` + "Echo Loop Prevention"; `docs/OPEN_QUESTIONS_AND_GAPS.md` + "10.2 Mehrere Bridge-Instanzen"; `docs/DECISIONS_NEEDED.md` + "D-20")

# R-14 Self-Host-Compliance-Rollout (später)
- Kategorie: Self-host
- Wahrscheinlichkeit: M
- Impact: H
- Beschreibung: Die 7-Tage-Updatepflicht ist ein harter Governance-Mechanismus, aber laut Vorgaben nicht in Phase 1 umzusetzen. Beim späteren Rollout drohen Kommunikations-, Enforcement- und Fairnessprobleme für bestehende Operatoren. Fehlende klare Übergangsregeln können zu ungeplanten Ausfällen führen.
- Mitigation:
  - Rollout-Plan mit Vorwarnzeit, Grace-Definition und klaren Cutover-Daten vorbereiten.
  - ComplianceState-Übergänge und Blockierungsgründe eindeutig in UI/Logs ausweisen.
  - Betreiberkommunikation (Mail + Admin-UI) vor Enforcement verpflichtend machen.
  - Outage-Grace mit Mirror-Abhängigkeiten testbar dokumentieren.
- Owner: Ops
- Frühwarnsignale:
  - Hoher Anteil veralteter Server kurz vor Enforce-Datum.
  - Support-Spitzen zu "unexpected blocked" nach Policy-Änderungen.
  - Inkonsistente `compliance_state`-Status über ähnliche Fälle.
- Referenzen: (`docs/SELF_HOSTING_AND_COMPLIANCE.md` + "7-Day Update Policy", "ComplianceState Model"; `docs/OPEN_QUESTIONS_AND_GAPS.md` + "8.1", "8.2"; `docs/DECISIONS_NEEDED.md` + "D-05")

# R-15 WebRTC-Media-Plane-Betriebsrisiko (später)
- Kategorie: Self-host
- Wahrscheinlichkeit: M
- Impact: M
- Beschreibung: Voice/Video liegt außerhalb der Edge-Control-Plane und hängt bei Self-Hosted von korrekt betriebenem SFU/TURN ab. Bei späterem breitem Rollout können NAT/TURN-Misconfigs zu hoher Fehlerquote trotz funktionierendem Chat führen. Das Risiko ist bewusst getrennt vom MVP-Chatpfad, aber operativ relevant.
- Mitigation:
  - Voice-Enablement an explizite SFU/TURN-Health-Checks koppeln.
  - Operator-Checkliste für öffentliche Erreichbarkeit, TLS und TURN-Secret standardisieren.
  - Failure-Telemetrie für ICE-Failures und Join-Abbrüche erfassen.
  - Klare UX bei Media-Plane-Fehlern (nicht als Edge/Chat-Fehler anzeigen).
- Owner: Ops
- Frühwarnsignale:
  - Hohe ICE-Failure-Rate bei Voice-Join.
  - Häufung von "connected to chat, cannot join voice"-Tickets.
  - Ungewöhnlich lange Join-Zeiten in Voice-Channels.
- Referenzen: (`docs/CONNECTIVITY_AND_EDGE_PROXY.md` + "Three Planes", "NAT Traversal for Media"; `docs/SELF_HOSTING_AND_COMPLIANCE.md` + ".env.example (Voice/Video)"; `ADR/ADR-0004-media-sfu-turn.md`)
