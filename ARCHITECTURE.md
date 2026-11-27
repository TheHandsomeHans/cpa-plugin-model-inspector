# Architektur und Sicherheitsgrenzen

Dies beschreibt den jeweils vorhandenen Entwicklungsstand; die Komponenten sind nur dann ein Plugin, wenn die native Anbindung erfolgreich gebaut und mit einem separaten Core getestet wurde.

## Datenfluss

Die Host-Registry kann pro Credential registrierte Modell-IDs liefern. Identität und Herkunft eines Zugangs sind von der Modell-ID allein getrennt zu behandeln; Accountdaten werden nicht als Beleg für Upstream-Berechtigungen ausgegeben. Ergänzende Referenzkataloge und Providerantworten müssen separat als solche gekennzeichnet werden. Keine Client- oder Registry-Vorgabe belegt automatisch eine Fähigkeit des tatsächlichen Accounts.

`internal/catalog` modelliert getrennte gespeicherte, effektive, Default-, Import-, Account-, Hersteller- und Referenzwerte samt Provenienz. Empfehlungen verwenden exakte Identität und konservative Evidenzregeln; Context-, Input- und Output-Limits sind getrennte Felder. Ein solches Modell ist keine Behauptung, dass alle Datenquellen bereits angebunden sind.

Der models.dev-Abruf läuft über ein festes HTTPS-Ziel. Er wird beim Öffnen der Plugin-Seite angestoßen, sofern kein höchstens 24 Stunden alter Katalog im Speicher liegt, oder über die manuellen Knöpfe. Modell-IDs und Credentials werden nicht versendet, der Abgleich erfolgt lokal. Den Status eines automatischen Abrufs fragt die Seite begrenzt ab (höchstens 20 Mal im Abstand von 1 Sekunde). Bei der manuellen Einzelabfrage bleibt die Statusabfrage eine Nutzeraktion. Der Download ist abbrechbar, die nachfolgende Verarbeitung des größenbegrenzten Dokuments ist synchron und nicht unterbrechbar. Ein blockierter nativer Host-Callback kann die sichere Beendigung weiterhin verzögern. Der öffentliche Windows-Referenzhost hält Go-DLLs beim logischen Unload resident; dies ist für den lokal modifizierten Build nicht nachgewiesen.

`internal/matching` ordnet Inventarmodelle ohne Netzwerkzugriff dem gecachten Katalog zu. CPA-Provider sind keine Hersteller (z. B. liefert `antigravity` Modelle mehrerer Hersteller), deshalb wird die exakte Modell-ID gegen eine fest verifizierte Liste von Erstanbieter-Providern gesucht. Der CPA-Provider entscheidet nur bei mehreren Erstanbietern mit identischer ID. Jede andere Zuordnung trägt ihre Regel (`strip_prefix`, `strip_suffix`, `non_first_party`) und bleibt ein Vorschlag. Der Katalog wird nur durch die Seite angestoßen (`refresh_catalog`), 24 Stunden im Speicher gehalten und bei einem Fehler als `stale` weiterverwendet. Die Route `/matches` lädt selbst nie etwas herunter.

`internal/transport` ruft nur eine von vertrauenswürdigem Code vorgegebene exakte Katalog-URL lesend ab. Configured Headers und Proxy werden berücksichtigt; Cross-Origin-Redirects und URL-Benutzerdaten im Provider-Endpunkt sind untersagt, HTTP-Ergebnisse und Größe begrenzt. Keine API darf aus Nutzereingaben einen beliebigen Request-Proxy machen. Katalogantworten sind untrusted und dürfen weder HTML ausführen noch neue Ziele für credentialführende Requests bestimmen.

**Schreibweg:** Das Plugin liest und schreibt die Core-Konfiguration nie selbst. Es gibt keinen `host.config.*`-Callback, und `host.http.do` würde Header protokollieren. Der Ablauf:

1. Die Plugin-Seite liest einen Abschnitt (`api-keys/openai-compatibility` oder `oauth/settings`) als **Rohtext** samt ETag. Würde sie ihn als JSON parsen, könnten große Ganzzahlen fremder Felder gerundet werden.
2. Sie schickt den Abschnitt an `POST /v0/management/model-inspector/plan`.
3. `internal/configpatch` löst das Ziel exakt auf, leitet Vorschläge nur aus dem Plugin-eigenen Katalog und exakten Treffern ab und berechnet den Kandidaten.
4. Eine semantische Gegenprüfung entfernt die gewählten Felder aus Original und Kandidat und verlangt anschließend Gleichheit.
5. Der Kandidat geht als exakter JSON-String (`section_json`) zurück.
6. Die Seite schreibt mit `PUT` und `If-Match`. Der ETag gilt für die ganze Datei, deshalb wird bei mehreren Abschnitten der ETag des vorigen Schreibvorgangs als `If-Match` des nächsten verwendet.
7. Anschließend liest die Seite gegen: Ein erneutes `/plan` mit denselben Werten muss einen leeren Diff ergeben.

Undo ist eine normale Änderung mit Vorbedingung. Das Plugin speichert und protokolliert keine Abschnitte. Keys erscheinen nur im Kandidaten-String an denselben authentifizierten Aufrufer.

`internal/safepatch` ist ein isoliertes Framework für einen zukünftigen, versionsspezifischen Änderungspfad. Es ist standardmäßig nicht benutzbar: Ein vertrauenswürdiger Codec muss ein gültiges Dokument und den vollständigen semantischen Diff nachweisen, ein Guard muss die Koordination aller Writer und private Backups einschließlich Windows-ACL garantieren. Ohne beides werden Vorschau und Apply nicht als produktionsfähig angeboten. Ein Hash-Check allein bietet keine atomare Compare-and-Swap-Operation gegen unkoordinierte externe Writer. Echte Reload-/Gesundheitsprüfung und persistente Rollback-Historie sind damit nicht implementiert.

## Vertrauensgrenzen

- Der native Plugin-Code läuft im Core-Prozess. Fehlende Speichersicherheit kann den gesamten Prozess gefährden; deshalb kein Test-Load in der produktiven Instanz.
- Host-Auth-Listen können persönliche Metadaten enthalten. Auf UI/API-Grenzen nur explizit freigegebene Felder ausgeben; keine OAuth-Auth-Dateien lesen oder schreiben, keine Rohantworten protokollieren.
- Statische Ressourcenrouten sind im untersuchten Core öffentlich. Sie enthalten ausschließlich generische Assets; sensitive Daten und sämtliche Zustandsänderungen brauchen die Managementauthentifizierung und ergänzenden CSRF-Schutz.
- Konfigurationspfade, Provider-URLs und Schreibregeln stammen aus vertrauenswürdiger Core-Konfiguration, niemals aus unbeschränkten Requests. Netzwerkfehler dürfen keine Konfiguration löschen.
- Produktions-Apply, Auto-Apply und Inference-/kostenpflichtige Tests sind ohne gesonderte explizite Freigabe nicht auszuführen.

Die jeweilige Implementierung und Testabdeckung stehen in `TEST_REPORT.md`; konkrete Versionsbefunde und offene Channel-Grenzen in `RECON.md`.
