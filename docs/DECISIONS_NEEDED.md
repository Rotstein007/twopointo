# D-01 2FA-Zugangsgate
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Die Specs verlangen verpflichtende 2FA, aber der exakte Auth-State ist nicht festgelegt. `POST /auth/login` zeigt einen `partial_token`, gleichzeitig ist unklar, ob ein Nutzer ohne abgeschlossene 2FA bereits einen normalen Access-Token bekommen darf. Ohne klare Gate-Regel bleibt die Pflicht "No account without 2FA" technisch unscharf.
- Entscheidung: Für Accounts ohne verifizierte 2FA werden ausschließlich Setup-/Verify-Flows erlaubt, kein normaler Access-Token für API/Gateway.
- Optionen:
  A) `partial_token`-only bis `POST /auth/2fa/verify` erfolgreich ist — Pros: entspricht bestehendem API-Flow; klare Durchsetzbarkeit am Edge / Cons: zusätzlicher Setup-Schritt direkt nach Registrierung.
  B) Voller Access-Token mit 2FA-Claim und Endpoint-Gating — Pros: weniger Spezialtoken; flexibel / Cons: deutlich komplexeres Authorizing, höhere Fehlergefahr.
  C) Weiches Policy-Gate (2FA erst vor sensitiven Aktionen erzwingen) — Pros: geringere Friktion / Cons: widerspricht Mandatory-2FA-Vorgabe.
- Empfehlung: A + Die bestehende `partial_token`-Logik ist bereits dokumentiert und am wenigsten riskant. Sie erzwingt 2FA deterministisch vor normaler Nutzung. Damit wird die harte Regel aus den Phase-0-Dokumenten technisch sauber erfüllt.
- Auswirkungen: Identity, Edge, Web Client.
- Referenzen: (`docs/FEATURE_CHECKLIST.md` + "Mandatory TOTP 2FA for all accounts"; `docs/PROTOCOL_AND_API.md` + "POST /auth/login", "POST /auth/2fa/verify")

# D-02 TOTP-Lockout-Parameter
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: `SECURITY.md` fordert Rate-Limits und Lockout bei 2FA-Bruteforce, aber konkrete Werte fehlen. Ohne feste Schwellwerte können API, UI und Abuse-Monitoring nicht konsistent implementiert werden. Das betrifft direkt den Login-Pfad im MVP.
- Entscheidung: Für `POST /auth/2fa/verify` werden feste Versuchslimits, Lockout-Dauer und Fehlercodes verbindlich spezifiziert.
- Optionen:
  A) Striktes Limit (z.B. 5 Fehlversuche / 10 Min, dann 15 Min Lock) — Pros: hoher Schutz gegen Brute Force; klare Semantik / Cons: höhere Support-Last bei legitimen Tippfehlern.
  B) Moderates Limit (z.B. 10 Fehlversuche / 10 Min, dann 5 Min Lock) — Pros: nutzerfreundlicher / Cons: schwächerer Schutz.
  C) Nur generische Edge-Rate-Limits ohne 2FA-spezifischen Lockout — Pros: einfach / Cons: erfüllt die Security-Anforderung nicht ausreichend.
- Empfehlung: A + 2FA ist eine harte Sicherheitsbarriere und sollte konservativ abgesichert werden. Die strengere Variante reduziert Angriffsfenster messbar. UX kann über klare Fehlermeldungen und Recovery-Codes abgefedert werden.
- Auswirkungen: Identity, Edge, Web Client.
- Referenzen: (`docs/SECURITY.md` + "Threat Model", "OWASP Top 10 Mapping"; `docs/PROTOCOL_AND_API.md` + "POST /auth/2fa/verify")

# D-03 Recovery-Code-Format
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Recovery-Codes sind als MUST markiert, aber Anzahl, Format und Lebenszyklus sind offen. Ohne feste Spezifikation sind Interoperabilität, sichere Speicherung und Nutzerkommunikation uneinheitlich. Der Endpoint liefert bereits `recovery_codes`, ist aber underspecified.
- Entscheidung: Recovery-Codes werden als einmalig nutzbare, gehashte Einmalcodes mit fester Anzahl und festem Format definiert.
- Optionen:
  A) 10 Codes, jeweils 8 Zeichen, gruppiert, single-use, gehasht gespeichert — Pros: guter Security/UX-Kompromiss; gut druckbar / Cons: Nutzer müssen Codes aktiv sichern.
  B) 8 Codes, jeweils 10 Zeichen, single-use — Pros: weniger UI-Platz / Cons: weniger Reserve im Account-Recovery-Fall.
  C) Nur ein Recovery-Code pro Nutzer — Pros: minimal / Cons: operational risk bei Verlust sehr hoch.
- Empfehlung: A + Das ist robust, gut kommunizierbar und passt zur bestehenden 2FA-Policy. Die Hash-Speicherung hält die Sicherheitslinie konsistent mit Token-Handling. Regeneration sollte alte Codes atomar invalidieren.
- Auswirkungen: Identity, Web Client.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "1.6 Recovery-Code-Spezifikation"; `docs/PROTOCOL_AND_API.md` + "POST /auth/2fa/setup"; `docs/FEATURE_CHECKLIST.md` + "2FA recovery codes")

# D-04 Message-Content-Limit
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Für `message.content` gibt es kein hartes Längenlimit. Das erzeugt DoS-Risiko, unklare Client-Erwartungen und potenzielle Render-Probleme in der Virtual List. Der MVP braucht hier eine verbindliche Grenze.
- Entscheidung: `message.content` erhält ein fixes serverseitig erzwungenes Zeichenlimit inklusive klarer Fehlerantwort.
- Optionen:
  A) 2000 Zeichen — Pros: Discord-kompatibel, migrationsfreundlich / Cons: für sehr lange Nachrichten knapp.
  B) 4000 Zeichen — Pros: mehr Flexibilität / Cons: höhere Last auf Render/Storage/Search.
  C) Kein Limit im MVP — Pros: kein kurzfristiger Spezifikationsaufwand / Cons: nicht tragbar für Betrieb und Abuse-Schutz.
- Empfehlung: A + Es ist kompatibel zur Discord-Erwartung und minimiert Migrationsfriktion. Für längere Inhalte bleibt Asset-Upload als bestehender Weg. Die Grenze muss in API und Client einheitlich validiert werden.
- Auswirkungen: Official Server, Self-Hosted Server, Web Client, Search.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "2.1 Message-Content-Längenlimit fehlt"; `docs/PROTOCOL_AND_API.md` + "POST /channels/:id/messages")

# D-05 Self-Host-Registrierungsvertrag
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Der Self-Host-Flow verweist auf das Admin-Portal, aber der API-Vertrag für Ausgabe und Lifecycle von `TWOPOINTO_SERVER_ID`/`TWOPOINTO_SERVER_TOKEN` fehlt. Ohne diese Spezifikation sind Auditierbarkeit, Rotation und Fehlerfälle unklar. Das blockiert einen reproduzierbaren Operator-Onboarding-Flow.
- Entscheidung: Registrierung, Token-Ausgabe, Token-Rotation und Validierungsfehler für Self-Hosted-Server werden als kanonischer API-Vertrag dokumentiert.
- Optionen:
  A) Explizite API-Spezifikation im Protokolldokument (inkl. Fehlercodes) — Pros: implementierbar und testbar; klare Ops-Story / Cons: mehr Spezifikationsaufwand jetzt.
  B) Nur UI-Flow dokumentieren, API implizit lassen — Pros: kurzfristig schnell / Cons: Integrationsdrift und fehlende Testbarkeit.
  C) Token rein manuell/offline vergeben — Pros: minimaler API-Scope / Cons: nicht skalierbar, operativ fehleranfällig.
- Empfehlung: A + Das ist nötig, um den bestehenden Portal-Flow belastbar zu machen. Der Vertrag kann schlank sein, muss aber Token-Lifecycle und Fehlercodes enthalten. So bleiben Edge-Tunnel-Auth und Operator-Setup konsistent.
- Auswirkungen: Identity, Edge, Self-Hosted Server, Admin UI.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "1.2 Server-Registrierungsflow fehlt"; `docs/SELF_HOSTING_AND_COMPLIANCE.md` + "Server Registration"; `docs/PROTOCOL_AND_API.md` + "Identity Endpoints")

# D-06 Unauth-Rate-Limits am Edge
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Edge-Limits sind für authentifizierte Nutzer und Server spezifiziert, aber nicht für öffentliche Endpunkte. Besonders Register/Login/Invite-Resolve und öffentliche Asset-Resolver brauchen Missbrauchsschutz. Ohne diese Limits entstehen klare Abuse- und DoS-Lücken.
- Entscheidung: Für alle öffentlichen Endpunkte werden verbindliche IP-/Origin-basierte Rate-Limits inklusive Antwortsemantik definiert.
- Optionen:
  A) Endpoint-spezifische Limits (z.B. streng für Register/Login, moderat für Invite Resolve) — Pros: präzise Steuerung; guter Schutz/UX-Balance / Cons: mehr Tuning-Aufwand.
  B) Ein globales Limit für alle Public Endpoints — Pros: einfach / Cons: overblocking in normalen Flows.
  C) Keine zusätzlichen Public-Limits — Pros: kein Aufwand / Cons: widerspricht Security-/Abuse-Zielen.
- Empfehlung: A + Die Last- und Abuse-Profile der Endpunkte sind unterschiedlich und sollten getrennt behandelt werden. Mit klaren `429`-Regeln bleibt das Verhalten für Clients deterministisch. Das ergänzt die bestehende Edge-Enforcement-Logik ohne Architekturbruch.
- Auswirkungen: Edge, Identity, Directory, Storage Resolver.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] EDGE-01"; `docs/CONNECTIVITY_AND_EDGE_PROXY.md` + "Edge Enforcement"; `docs/PROTOCOL_AND_API.md` + "Identity Endpoints", "Directory Endpoints", "Asset Endpoints")

# D-07 Tunnel-Timeout und Retry-Vertrag
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Tunnel-Aufbau und Reconnect sind spezifiziert, aber nicht der Timeout pro durchgeleitetem Request. Ohne definierten Abort-Pfad entstehen hängende Requests und uneinheitliche Client-Retrys. Das ist kritisch für die Stabilität des MVP-Control-Planes.
- Entscheidung: Jeder getunnelte Request erhält einen verbindlichen Edge-Timeout mit standardisierter Fehlerantwort und Retry-Hinweis.
- Optionen:
  A) Fester globaler Timeout für alle Tunnel-Requests — Pros: einfach, gut testbar / Cons: nicht optimal für langsame Endpunkte.
  B) Endpoint-Klassen mit unterschiedlichen Timeouts — Pros: präzisere Steuerung / Cons: höherer Komplexitätsgrad.
  C) Kein Edge-Timeout, nur Client-Timeouts — Pros: weniger Serverlogik / Cons: inkonsistente Fehlerbilder.
- Empfehlung: A + Für MVP ist ein globaler Timeout robuster und operativ einfacher. Eine spätere Verfeinerung kann auf echten Produktionsdaten basieren. Wichtig ist jetzt ein deterministischer Abort-Vertrag.
- Auswirkungen: Edge, Official Server, Self-Hosted Server, Web Client.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] EDGE-02"; `docs/CONNECTIVITY_AND_EDGE_PROXY.md` + "Tunnel Protocol", "Failure Modes"; `ADR/ADR-0009-edge-proxy.md` + "Tunnel Protocol")

# D-08 Routingmodell für Official-Hosted hinter Edge
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Für self-hosted ist das Routing per Tunnel klar beschrieben, für official-hosted fehlt die exakte Zielauflösung hinter Edge. Dadurch bleibt die Architektur asymmetrisch und schwer testbar. Das betrifft den Kernpfad aller API-/WS-Aufrufe.
- Entscheidung: Das Edge-Routing für official-hosted Server wird explizit mit Zielauflösung und Failure-Semantik spezifiziert.
- Optionen:
  A) Einheitliches Modell: official-hosted ebenfalls über registrierte Sessions/Tunnel — Pros: einheitliche Routinglogik / Cons: evtl. unnötiger Overhead intern.
  B) Service-Discovery-Routing zu offiziellen Backend-Instanzen — Pros: passt zu interner Infrastruktur / Cons: zweites Routingmodell.
  C) Hybridmodell je Deployment — Pros: flexibel / Cons: höchste Komplexität und Testaufwand.
- Empfehlung: B + Es hält die MVP-Regel "Edge als einzige Control Plane" intakt und erlaubt intern effizientes Routing. Wichtig ist die explizite Spezifikation von Lookup, Timeout und Fehlercodes analog zum Tunnelpfad. So bleibt das Verhalten clientseitig identisch.
- Auswirkungen: Edge, Official Server, Web Client.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] OFFICIAL-01"; `docs/ARCHITECTURE_OVERVIEW.md` + "Edge Proxy", "Twopointo Server (official or self-hosted)"; `docs/CONNECTIVITY_AND_EDGE_PROXY.md` + "MVP Architecture", "Routing")

# D-09 Asset-Upload-Confirm-Vertrag
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Der Storage-Flow nutzt einen Confirm-Schritt, aber der Endpoint fehlt im API-Kanon. Gleichzeitig erwähnt die Storage-Spec "confirm oder implizit beim ersten Ref". Ohne klare Entscheidung drohen inkonsistente Upload-Lifecycles und fehlerhafte Garbage-Collection.
- Entscheidung: Der Asset-Flow bekommt einen kanonischen Confirm-Pfad mit eindeutigem Verhalten für "explizit" vs. "implizit".
- Optionen:
  A) Expliziter Confirm-Endpoint als Pflicht vor Message-Referenz — Pros: sauberer Zustandstransfer; gute Observability / Cons: ein zusätzlicher Roundtrip.
  B) Nur impliziter Confirm bei erster Message-Referenz — Pros: weniger API-Aufrufe / Cons: mehr implizite Logik, schwieriger zu debuggen.
  C) Beides erlauben mit klarer Priorität und idempotentem Verhalten — Pros: flexible Clients; migrationsfreundlich / Cons: höhere Spezifikationskomplexität.
- Empfehlung: C + Die Specs enthalten bereits beide Muster; ein klarer idempotenter Vertrag verhindert Drift. Dadurch bleiben unterschiedliche Clients kompatibel, ohne die Asset-Deletion-Semantik zu verletzen. Die Resolver-/TTL-Regeln bleiben unverändert.
- Auswirkungen: Official Server, Self-Hosted Server, Storage, Web Client.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] ASSET-01"; `docs/MEDIA_AND_STORAGE.md` + "Asset Upload Flow"; `docs/PROTOCOL_AND_API.md` + "Asset Endpoints")

# D-10 E2EE-Key-Endpoints (Bundle/PreKey/SPK)
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: E2EE beschreibt X3DH/PreKey-Lifecycle, aber die notwendigen Identity-Endpunkte fehlen im API-Kanon. Das betrifft Key-Bundle-Fetch, PreKey-Upload/Refill und SPK-Rotation. Ohne diesen Vertrag ist die E2EE-DM-Implementierung nicht vollständig.
- Entscheidung: Der minimale Satz an E2EE-Key-Endpoints und deren Zuständigkeit (Identity Service) wird verbindlich dokumentiert.
- Optionen:
  A) Vollständiger Endpoint-Satz für Bundle-Fetch, OPK-Upload/Refill, SPK-Rotation — Pros: implementierbar und testbar / Cons: mehr Spezifikationsarbeit.
  B) Nur Bundle-Fetch im MVP, Rest implizit/offline — Pros: kleiner Scope / Cons: OPK-Exhaustion und Rotation bleiben ungelöst.
  C) Key-Lifecycle über Realtime statt REST definieren — Pros: potenziell weniger Requests / Cons: zusätzlicher Protokollaufwand, nicht durch aktuelle Docs gedeckt.
- Empfehlung: A + Es ist der kleinste vollständige Satz für robustes X3DH im MVP. Damit bleiben die bereits dokumentierten Failure-Modes konsistent. Ohne diese Präzisierung bleibt E2EE nur teilweise spezifiziert.
- Auswirkungen: Identity, Web Client (Worker), Realtime Gateway.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "3.4 Key-Bundle-Endpoint fehlt", "[ADD] E2EE-01"; `docs/E2EE_DMS.md` + "Cryptographic Protocol", "Failure Modes"; `docs/PROTOCOL_AND_API.md` + "Identity Endpoints")

# D-11 Realtime-Event für Device-Key-Änderungen
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Multi-Device fordert Benachrichtigung bestehender Geräte bei neuem Device-Key (`DEVICE_KEY_ADDED`). Dieses Event fehlt in der Gateway-Eventliste. Ohne Event entsteht Inkonsistenz bei Empfänger-Keysets.
- Entscheidung: Device-Key-Änderungen werden als dedizierte Realtime-Events im Gateway-Vertrag aufgenommen.
- Optionen:
  A) Neues Event (`DEVICE_KEY_ADDED`/optional `DEVICE_KEY_REMOVED`) — Pros: geringe Latenz, klare Semantik / Cons: zusätzlicher Eventtyp.
  B) Kein Event, nur Polling beim Thread-Open — Pros: einfacher Gateway / Cons: Verzögerungen und Race-Conditions.
  C) Nur Aktualisierung über `READY` nach Reconnect — Pros: kein neuer Live-Event / Cons: verpasst laufende Sessions.
- Empfehlung: A + Der Multi-Device-Flow wird damit konsistent mit der E2EE-Spezifikation. Event-basierte Aktualisierung reduziert Schlüsselinkonsistenzen und Fehlverschlüsselungen. Die Erweiterung ist klein und klar isoliert.
- Auswirkungen: Realtime Gateway, Identity, Web Client (E2EE Worker).
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] E2EE-02"; `docs/E2EE_DMS.md` + "Multi-Device Support"; `docs/PROTOCOL_AND_API.md` + "Event Types")

# D-12 Search-Query-Grammatik und Limits
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Server-Suche zeigt SQL-Beispiele, aber Query-Grammatik, Normalisierung und harte Limits fehlen. Dadurch drohen uneinheitliche Treffer, Fehlermeldungen und Lastspitzen. Für MVP ist ein deterministischer Suchvertrag erforderlich.
- Entscheidung: Such-API bekommt eine definierte Query-Normalisierung inkl. maximaler Query-Länge und Fehlerverhalten.
- Optionen:
  A) Strikte erlaubte Syntax + harte Längenlimits + 400 bei Verstoß — Pros: planbar, robust / Cons: etwas weniger flexibel.
  B) Immer in einfache Token-Suche normalisieren — Pros: nutzerfreundlich, weniger Fehler / Cons: weniger präzise Advanced-Suche.
  C) Raw-`tsquery` unverändert akzeptieren — Pros: maximale Ausdrucksstärke / Cons: fragil und schwer absicherbar.
- Empfehlung: A + Die Suche bleibt damit reproduzierbar und betriebssicher. Es passt zur bestehenden Cursor- und Permission-Semantik. Erweiterte Syntax kann später kontrolliert ergänzt werden.
- Auswirkungen: Official Server, Self-Hosted Server, Web Client.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] SEARCH-01"; `docs/SEARCH.md` + "Search Endpoint", "Search Query"; `docs/PROTOCOL_AND_API.md` + "GET /channels/:id/messages/search")

# D-13 Slash-Name im Interaction-Payload
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Die App-Spec definiert den führenden Slash als kanonisch und ohne Transformation. Ein API-Beispiel zeigt `command_name` jedoch ohne Slash. Das erzeugt Inkonsistenz zwischen Client, Edge, App Gateway und Agent.
- Entscheidung: `command_name` ist im gesamten Pfad kanonisch mit führendem `/` und wird nirgendwo transformiert.
- Optionen:
  A) Slash immer speichern/senden/matchen — Pros: entspricht Hard Rule; keine Transformationsfehler / Cons: bestehende Beispiele müssen korrigiert werden.
  B) Slash intern entfernen und nur UI-seitig anzeigen — Pros: kompakte interne Strings / Cons: widerspricht festgelegter Canonical-Rule.
  C) Beides akzeptieren und normalisieren — Pros: tolerant / Cons: erhöht Mehrdeutigkeit und Drift-Risiko.
- Empfehlung: A + Die Regel ist bereits als Kernpatch festgelegt und muss durchgängig gelten. Damit wird die Command-Pipeline deterministisch und testbar. Dokumentdrift wird durch ein einziges kanonisches Format vermieden.
- Auswirkungen: Web Client, Edge, App Gateway, App Agent SDK.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] APPS-01"; `docs/APPS_AND_COMMANDS.md` + "Command Name Rules", "Name Consistency"; `docs/PROTOCOL_AND_API.md` + "POST /interactions")

# D-14 Mirror-Bootstrap ohne Cache/Quorum
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Mirror-Fallback ist für Last-Known-Good beschrieben, aber nicht für Erststart ohne lokale Artefakte. Dieser Bootstrapping-Fall ist für frische Deployments kritisch. Ohne klare Regeln sind Startverhalten und Sicherheitsniveau unklar.
- Entscheidung: Für Erststart ohne Cache wird pro Artefakt ein deterministisches Verhalten bei fehlendem Quorum definiert.
- Optionen:
  A) Fail-safe je Artefakt (z.B. JWKS: fail closed; Directory: unavailable) — Pros: sicher und vorhersagbar / Cons: eingeschränkte Startfähigkeit bei Störungen.
  B) Trust-on-first-mirror ohne Quorum — Pros: hohe Verfügbarkeit beim Erststart / Cons: schwächeres Sicherheitsmodell.
  C) Mirror-Bootstrap überspringen und nur Edge nutzen — Pros: einfach / Cons: widerspricht Mirror-Resilienz-Ziel bei Edge-Problemen.
- Empfehlung: A + Es bleibt konsistent mit der bestehenden Sicherheitslogik und verhindert stilles Downgrade. Die Startrestriktionen sind transparent kommunizierbar. Für Discovery darf "temporarily unavailable" angezeigt werden statt unsicherer Daten.
- Auswirkungen: Signed Mirrors, Identity, Edge, Self-Hosted Server, Web Client.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] MIRROR-01"; `docs/SIGNED_MIRRORS.md` + "Quorum Requirement", "Failure Mode Summary"; `ADR/ADR-0010-signed-mirrors.md` + "Quorum Algorithm")

# D-15 Mirror-Signaturkanonisierung
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Artefakte sind signiert, aber die JSON-Kanonisierung ist nicht normiert. Unterschiedliche Serializer können sonst trotz gleicher Daten unterschiedliche Signaturbytes erzeugen. Das ist ein Interoperabilitäts- und Sicherheitsrisiko.
- Entscheidung: Die Signaturbasis wird durch ein eindeutig normiertes JSON-Kanonisierungsverfahren festgelegt.
- Optionen:
  A) Standardverfahren (z.B. RFC-8785-kompatibel) — Pros: etabliert, interoperabel / Cons: etwas formaler Mehraufwand.
  B) Eigenes Kanonisierungsprofil dokumentieren — Pros: volle Kontrolle / Cons: höheres Fehlerrisiko.
  C) Rohbytes signieren wie ausgeliefert — Pros: technisch simpel / Cons: fragil bei jeder Serialisierungsänderung.
- Empfehlung: A + Ein Standard reduziert Implementierungsrisiko über Clients/Server hinweg. Es passt zum Ziel tamper-evident mirrors mit quorum. Die Spezifikation bleibt damit prüfbar und auditierbar.
- Auswirkungen: Signed Mirrors, Identity, Edge, Self-Hosted Server.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] MIRROR-02"; `docs/SIGNED_MIRRORS.md` + "Common Rules (Signatures)")

# D-16 Reporting-Endpoint-Kanon
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Reporting ist in zwei Varianten dokumentiert (`/directory/servers/:id/report` vs. `/reports`). Das verursacht API-Drift in einem sicherheits- und compliance-relevanten Flow. Für MVP braucht der Abuse-Pfad einen einzigen Vertrag.
- Entscheidung: Es wird genau ein kanonischer Reporting-Endpoint für alle Target-Typen festgelegt und der andere als nicht-kanonisch entfernt.
- Optionen:
  A) `POST /reports` als generischer Endpoint — Pros: deckt server/message/user einheitlich ab / Cons: bestehende Directory-Beispiele müssen angepasst werden.
  B) `POST /directory/servers/:id/report` als Primärpfad — Pros: simpel für Server-Reports / Cons: ungeeignet für Message/User-Reports.
  C) Beide dauerhaft parallel unterstützen — Pros: rückwärtsfreundlich / Cons: dauerhafte Doppelpflege.
- Empfehlung: A + Die Datenmodelle und Flows sind bereits target-typ-basiert. Ein generischer Endpoint vermeidet künftige Fragmentierung. Für Kompatibilität kann eine kurze Deprecation-Phase dokumentiert werden.
- Auswirkungen: Official Server, Edge, Web Client, Trust & Safety Tooling.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] DISC-01"; `docs/DIRECTORY_AND_KYC.md` + "Report & Operator Contact Flow"; `docs/PROTOCOL_AND_API.md` + "Directory Endpoints")

# D-17 Permission-Overwrite-Parität
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: ADR-0003 verspricht Discord-Äquivalenz, aber die formulierte Step-3-Logik kann davon abweichen. Schon kleine Unterschiede ändern effektive Rechte in moderationskritischen Pfaden. Das widerspricht dem SSoT-Anspruch (`permissions.json`) und Migrationsziel.
- Entscheidung: Die Overwrite-Berechnung wird normativ auf Discord-äquivalente Semantik festgelegt und mit Testvektoren abgesichert.
- Optionen:
  A) Aktuelle sequentielle Beschreibung unverändert lassen — Pros: kein Rewrite / Cons: Paritätsrisiko bleibt.
  B) Normative Discord-äquivalente Aggregationsregel definieren — Pros: konsistent mit ADR-Ziel / Cons: Spezifikation muss präziser werden.
  C) Bewusste Abweichung zu Discord dokumentieren — Pros: evtl. einfacher intern / Cons: hohe Migrations- und Erwartungsbrüche.
- Empfehlung: B + Das erfüllt den dokumentierten Anspruch auf Discord-Kompatibilität. Dazu gehören klarer Algorithmus und reproduzierbare Testfälle. So bleibt `permissions.json` tatsächlich Single Source of Truth für Verhalten und Bits.
- Auswirkungen: Official Server, Self-Hosted Server, Web Client, Permissions Generator.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] PERM-01"; `docs/PERMISSIONS.md` + "Resolution Algorithm"; `ADR/ADR-0003-permissions.md` + "Decision", "Resolution Algorithm")

# D-18 CSP für Asset-Plane
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Architektur verlangt direkte Browser-Uploads/Downloads gegen Storage-Origin. Die dokumentierte CSP ist dafür zu restriktiv und erlaubt nur Edge-/Assets-Pfade. Damit droht ein Widerspruch zwischen Sicherheitsheader und Kernfunktion.
- Entscheidung: CSP wird so festgelegt, dass direkte Storage-Origin-Zugriffe der Asset-Plane explizit erlaubt sind.
- Optionen:
  A) Storage-Origin(s) in `connect-src`/`img-src`/`media-src` explizit whitelisten — Pros: konsistent mit Three-Planes-Modell / Cons: sorgfältige Origin-Verwaltung nötig.
  B) Asset-Bytes über Edge proxyen — Pros: einfache CSP / Cons: verletzt Asset-Plane-Entscheidung und erhöht Edge-Last.
  C) Same-Origin-Storage erzwingen — Pros: enge CSP / Cons: unpraktisch für viele Self-Hosted-Setups.
- Empfehlung: A + Es hält die harte Architekturentscheidung (Asset-Plane direkt) intakt. Die zusätzlichen Origins sind kontrollierbar über klar definierte Config-Felder. So bleiben Funktionalität und Sicherheit vereinbar.
- Auswirkungen: Web Client, Storage, Edge, Self-Hosted Deployment.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] WEB-01"; `docs/WEB_CLIENT_STRATEGY.md` + "Content Security Policy"; `docs/CONNECTIVITY_AND_EDGE_PROXY.md` + "Three Planes / Asset Plane"; `docs/MEDIA_AND_STORAGE.md` + "Asset Plane")

# D-19 WebSocket-Auth-Kanon
- Status: PROPOSED
- Priority: MVP-blocker
- Kontext: Die WebSocket-Auth ist in den Docs widersprüchlich beschrieben (Header vs. Query/Handshake). Das erschwert sichere Implementierung, Logging-Schutz und reproduzierbare Reconnects. Für den MVP-Control-Plane muss es einen eindeutigen Web-Client-Pfad geben.
- Entscheidung: Für den Web Client wird ein einziger kanonischer WebSocket-Auth-Mechanismus festgelegt und an allen Stellen identisch dokumentiert.
- Optionen:
  A) Query-Parameter als Web-Client-Kanon, mit strikten Token-Lebensdauerregeln — Pros: browserpraktisch; klar / Cons: erhöhte Vorsicht bei URL-Logging nötig.
  B) Initiale Auth-Nachricht nach WS-Connect als Kanon — Pros: kein Token in URL / Cons: zusätzlicher Protokollzustand.
  C) Mehrere gleichberechtigte Methoden dauerhaft zulassen — Pros: flexibel / Cons: höhere Angriffs- und Testmatrix.
- Empfehlung: B + Es vermeidet Token-Leakage über URLs und bleibt browserkompatibel. Gleichzeitig kann der Server den Verbindungszustand klar steuern. Wichtig ist, dass alle Docs denselben Ablauf widerspruchsfrei verwenden.
- Auswirkungen: Web Client, Edge, Realtime Gateway.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] WEB-02"; `docs/PROTOCOL_AND_API.md` + "Realtime Gateway (WebSocket) / Connection"; `docs/WEB_CLIENT_STRATEGY.md` + "Realtime WebSocket / Connection lifecycle")

# D-20 Discord-Sync-Tokenbezeichnung
- Status: PROPOSED
- Priority: MVP-important
- Kontext: Die Bridge-Doku nutzt `TWOPOINTO_BOT_TOKEN`, während das Apps-Modell konsistent von App-Token spricht. Das ist kein Architekturbruch, aber ein klarer Operabilitätsfehler im Setup. Falsch benannte Tokens verursachen unnötige Auth-Fehler bei Operators.
- Entscheidung: Die Discord-Sync-Spezifikation verwendet eine eindeutige, app-konsistente Tokenbezeichnung für twopointo-Auth.
- Optionen:
  A) Umbenennung auf `TWOPOINTO_APP_TOKEN` (kanonisch) — Pros: konsistent zum App-Gateway-Modell / Cons: bestehende Beispiele müssen angepasst werden.
  B) `TWOPOINTO_BOT_TOKEN` beibehalten, aber explizit als App-Token definieren — Pros: minimale Änderung / Cons: semantisch weiter missverständlich.
  C) Beide Variablen dauerhaft erlauben — Pros: migrationsfreundlich / Cons: dauerhafte Dokumentationsschuld.
- Empfehlung: A + Es beseitigt die Verwechslungsquelle sauber und passt zur bestehenden Terminologie in den App-Dokumenten. Die Änderung ist klein und rein dokumentativ. Für MVP reicht ein klarer Name.
- Auswirkungen: Discord Sync Bridge, App Gateway, Operator Setup Docs.
- Referenzen: (`docs/OPEN_QUESTIONS_AND_GAPS.md` + "[ADD] SYNC-01"; `docs/DISCORD_SYNC_APP.md` + "Admin Setup / .env", "Setup Steps"; `docs/APPS_AND_COMMANDS.md` + "App Token Management")
