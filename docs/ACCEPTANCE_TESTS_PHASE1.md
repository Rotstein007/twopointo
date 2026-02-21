# Acceptance Tests Phase 1

End-to-end Checkliste für den OFFIZIELL-only Web-Client MVP (Phase 1).  
Maximalumfang: 25 Tests.

## Preconditions
- Staging-Umgebung mit Official-hosted Backend + Edge.
- Web-Client Build für Test freigegeben.
- Testnutzer `user_a`, `user_b` verfügbar.

## A) Register + 2FA
- [ ] T-01 Registrierung `user_a` erfolgreich (`POST /auth/register`), Benutzerkonto wird erstellt.
- [ ] T-02 Erstlogin ohne abgeschlossene 2FA liefert `2fa_required` + `partial_token` (kein normaler Access-Token).
- [ ] T-03 `POST /auth/2fa/setup` liefert TOTP-Secret/otpauth-URI + Recovery-Codes.
- [ ] T-04 `POST /auth/2fa/verify` mit gültigem TOTP liefert `access_token` + `refresh_token`.
- [ ] T-05 Login mit falschem TOTP liefert erwarteten Fehlerpfad und keine Session.

## B) Login + Refresh
- [ ] T-06 Normaler Login nach aktivierter 2FA funktioniert für `user_a`.
- [ ] T-07 `POST /auth/token/refresh` liefert neuen gültigen Access-Token.
- [ ] T-08 Logout mit Refresh-Token invalidiert den Refresh-Token (erneute Nutzung schlägt fehl).

## C) Server + Channel + Messages (Paging)
- [ ] T-09 `user_a` erstellt Server erfolgreich (`POST /servers`).
- [ ] T-10 `user_a` erstellt Text-Channel im Server (`POST /servers/:id/channels`).
- [ ] T-11 `user_a` sendet 60 Textnachrichten in den Channel.
- [ ] T-12 `GET /channels/:id/messages?limit=50` liefert die neuesten 50 in korrekter Reihenfolge.
- [ ] T-13 Paging mit `before=<message_id>` liefert die älteren Nachrichten ohne Duplikate/Lücken.

## D) Assets (Upload/View/Delete inkl. Link-Copy)
- [ ] T-14 `POST /assets/upload` liefert `asset_id`, `token`, `upload_url`; direkter PUT zur Storage-URL funktioniert.
- [ ] T-15 Nachricht mit `asset_id` wird gesendet und Asset im Client korrekt gerendert.
- [ ] T-16 `GET /assets/:token` liefert 302 auf Presigned-URL; Asset ist abrufbar.
- [ ] T-17 Link-Copy-Semantik: vorhandener Asset-Link in neue Nachricht eingefügt, ohne neuen Upload.
- [ ] T-18 Bei zwei Nachrichten mit derselben Asset-Referenz bleibt Asset nach Löschen der ersten Nachricht weiterhin erreichbar.
- [ ] T-19 Nach Löschen der letzten referenzierenden Nachricht liefert Resolver (`/assets/:token`) 404.
- [ ] T-20 Bereits vor Delete ausgestellte Presigned-URL ist höchstens bis TTL nutzbar und danach ungültig.

## E) 1:1 E2EE DM senden/empfangen
- [ ] T-21 `user_a` erstellt 1:1 DM-Thread mit `user_b`.
- [ ] T-22 `user_a` sendet E2EE-DM, `user_b` empfängt und kann im Client entschlüsseln/lesen.
- [ ] T-23 `user_b` antwortet E2EE, `user_a` kann entschlüsseln/lesen.
- [ ] T-24 DM-API-Rohdaten enthalten Ciphertext-Feld (kein Klartext im Transport/Storage-API-Objekt).

## F) Edge-down Read-only Banner
- [ ] T-25 Bei Edge-Ausfall/Verbindungsverlust zeigt der Web-Client den Offline-Banner, hält bereits geladene Inhalte sichtbar und blockiert neue aktive Aktionen (z.B. senden/laden) bis Reconnect.
