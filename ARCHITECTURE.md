# Architektur und Sicherheitsgrenzen

Dies beschreibt den jeweils vorhandenen Entwicklungsstand; die Komponenten sind nur dann ein Plugin, wenn die native Anbindung erfolgreich gebaut und mit einem separaten Core getestet wurde.

## Datenfluss

Die Host-Registry kann pro Credential registrierte Modell-IDs liefern. Identität und Herkunft eines Zugangs sind von der Modell-ID allein getrennt zu behandeln; Accountdaten werden nicht als Beleg für Upstream-Berechtigungen ausgegeben. Ergänzende Referenzkataloge und Providerantworten müssen separat als solche gekennzeichnet werden. Keine Client- oder Registry-Vorgabe belegt automatisch eine Fähigkeit des tatsächlichen Accounts.

`internal/catalog` modelliert getrennte gespeicherte, effektive, Default-, Import-, Account-, Hersteller- und Referenzwerte samt Provenienz. Empfehlungen verwenden exakte Identität und konservative Evidenzregeln; Context-, Input- und Output-Limits sind getrennte Felder. Ein solches Modell ist keine Behauptung, dass alle Datenquellen bereits angebunden sind.

Der optionale models.dev-Abruf läuft nur auf explizite Nutzeraktion über ein festes HTTPS-Ziel; die eingegebenen IDs werden lokal abgeglichen und nicht mit dem Request versendet. Der Status wird auf Nutzeraktion abgefragt, nicht durch eine zeitgesteuerte Pollingschleife. Der Download ist abbrechbar, die nachfolgende Verarbeitung des größenbegrenzten Dokuments ist synchron und nicht unterbrechbar. Ein blockierter nativer Host-Callback kann die sichere Beendigung weiterhin verzögern. Der öffentliche Windows-Referenzhost hält Go-DLLs beim logischen Unload resident; dies ist für den lokal modifizierten Build nicht nachgewiesen.

`internal/transport` ruft nur eine von vertrauenswürdigem Code vorgegebene exakte Katalog-URL lesend ab. Configured Headers und Proxy werden berücksichtigt; Cross-Origin-Redirects und URL-Benutzerdaten im Provider-Endpunkt sind untersagt, HTTP-Ergebnisse und Größe begrenzt. Keine API darf aus Nutzereingaben einen beliebigen Request-Proxy machen. Katalogantworten sind untrusted und dürfen weder HTML ausführen noch neue Ziele für credentialführende Requests bestimmen.

`internal/safepatch` ist ein isoliertes Framework für einen zukünftigen, versionsspezifischen Änderungspfad. Es ist standardmäßig nicht benutzbar: Ein vertrauenswürdiger Codec muss ein gültiges Dokument und den vollständigen semantischen Diff nachweisen, ein Guard muss die Koordination aller Writer und private Backups einschließlich Windows-ACL garantieren. Ohne beides werden Vorschau und Apply nicht als produktionsfähig angeboten. Ein Hash-Check allein bietet keine atomare Compare-and-Swap-Operation gegen unkoordinierte externe Writer. Echte Reload-/Gesundheitsprüfung und persistente Rollback-Historie sind damit nicht implementiert.

## Vertrauensgrenzen

- Der native Plugin-Code läuft im Core-Prozess. Fehlende Speichersicherheit kann den gesamten Prozess gefährden; deshalb kein Test-Load in der produktiven Instanz.
- Host-Auth-Listen können persönliche Metadaten enthalten. Auf UI/API-Grenzen nur explizit freigegebene Felder ausgeben; keine OAuth-Auth-Dateien lesen oder schreiben, keine Rohantworten protokollieren.
- Statische Ressourcenrouten sind im untersuchten Core öffentlich. Sie enthalten ausschließlich generische Assets; sensitive Daten und sämtliche Zustandsänderungen brauchen die Managementauthentifizierung und ergänzenden CSRF-Schutz.
- Konfigurationspfade, Provider-URLs und Schreibregeln stammen aus vertrauenswürdiger Core-Konfiguration, niemals aus unbeschränkten Requests. Netzwerkfehler dürfen keine Konfiguration löschen.
- Produktions-Apply, Auto-Apply und Inference-/kostenpflichtige Tests sind ohne gesonderte explizite Freigabe nicht auszuführen.

Die jeweilige Implementierung und Testabdeckung stehen in `TEST_REPORT.md`; konkrete Versionsbefunde und offene Channel-Grenzen in `RECON.md`.
