| A18 | Teilweise | Registry-Refresh und automatischer Abgleich erzeugen keine Inference: Es gibt nur einen öffentlichen Katalogabruf ohne Credentials, höchstens alle 24 Stunden. Weitere Quellen wie Hersteller-APIs sind nicht angebunden. || A09 | Teilweise | Der automatische Abgleich führt nichts zusammen: Mehrere Erstanbieter mit derselben ID ergeben ambiguous ohne Auswahl, Präfix-, Suffix- und Drittanbieter-Treffer bleiben Vorschläge, getestet in `internal/matching`. Die Auflösung von Routing-Aliassen zum Upstream fehlt. || A08 | Teilweise | Context-, Input- und Output-Limit bleiben auch im automatischen Abgleich getrennt, fehlende Werte werden als unknown angezeigt. Reale lokale Defaults sind nicht angeschlossen. || A07 | Teilweise | Pro Modell zeigt die Detailansicht automatisch die models.dev-Werte des zugeordneten Erstanbieter-Eintrags mit Quelle, Abrufzeit, SHA-256 und Zuordnungsregel. Aufklappen per echtem Mausklick ist im Browser nachgewiesen. Die fünfsichtige Gegenüberstellung mit lokalen, Default- und Accountwerten fehlt weiterhin. |# Testbericht und Abnahmeabgleich

Stand: 27. November 2026. Dieses Dokument unterscheidet Tests isolierter Bausteine, native ABI-Tests mit Testhost und einen Browser-Fixturetest von einem Test mit dem echten Core. Ein grüner Unit-Test ersetzt keinen solchen End-to-End-Nachweis.

## Ausgeführt

- `go test -count=1 ./...` – bestanden auf Windows/amd64 mit Go 1.27.0. Enthält einen separaten nativen Windows-ABI-Test mit Testhost und synthetischen Callback-Daten.
- `go test -race -count=1 ./...` – bestanden; `go vet ./...` – bestanden.
- `INSPECTOR_LIVE_REFERENCE=1 go test -count=1 -run '^TestLiveReferenceCatalog$' -v ./internal/hostplugin` – bestanden; ein öffentlicher HTTPS-Abruf ohne Zugangsdaten, exakte Zuordnung von `anthropic` / `claude-opus-5-5` und Quellenangabe geprüft. Der Test ist opt-in und abhängig vom aktuellen externen Katalog.
- `node internal/hostplugin/resource_test.js` – bestanden. Mit 505 synthetischen Modellen und simuliertem DOM betrug eine Messung 1,3 ms für initiales Anzeigen und 0,2 ms für eine Suche. Dies ist **keine** Browser- oder End-to-End-Lastmessung.
- Echter eingebetteter Browser gegen kurzlebige lokale Testserver mit synthetischen Daten: Oberfläche gerendert, Inventar aus einem OAuth- und einem API-Key-Fixture angezeigt, Suche geprüft. Bei 507 synthetischen Modellen zeigte die UI zunächst 100 Einträge und filterte korrekt auf einen Treffer; einmalig gemessen waren 185 ms für Navigation und DOM-Bereitschaft sowie 16 ms für den Suchaufruf einschließlich Browserautomation. Das sind keine reproduzierbaren Benchmarks. Beide Testserver wurden regulär beendet. Beim Referenzabruf liefen zwei reguläre Klickversuche im Browserwerkzeug in einen Timeout; danach löste ein programmatischer DOM-Klick den Handler im echten Browser aus und zeigte die synthetischen Referenzwerte samt Quelle an. Maus-/Tastaturbedienung dieses Ablaufs bleibt damit offen; der normale Klick ist nicht als erfolgreich nachgewiesen. Kein echter Core und keine echten Zugangsdaten beteiligt.
- `pwsh -NoProfile -File scripts/build.ps1 -OutputDirectory 'dist/core-test-optin'` – Tests und Windows-DLL-Build bestanden. Der erste Versuch schlug fehl, weil Testquellen und Caches unter `build/` von `go test ./...` erfasst wurden; `build/go.mod` grenzt sie nun als getrenntes Modul ab. Windows PowerShell 5.1 verweigerte die Skriptausführung durch die vorhandene Execution Policy; diese wurde nicht geändert oder umgangen. Der PowerShell-7-Lauf verwendet deren bestehende Richtlinie.
- `pwsh -NoProfile -File scripts/test-isolated-core.ps1 -CoreExecutable <Core-EXE> -PluginDll <Test-DLL>` – fehlgeschlagen (Exit 1) wegen der unten beschriebenen API-Key-Klassifikation. Der aus der installierten EXE kopierte Test-Core wurde per SHA-256 als bytegleich zur laufenden Core-Binärdatei überprüft. Er wurde in getrennten Arbeitsverzeichnissen mit synthetischen OAuth-/API-Key-Fixtures getestet; alle Testprozesse beendeten sich regulär. Zunächst wurde die DLL wegen fehlender verpflichtender Metadaten nicht registriert. Nach Korrektur registrierte der Core sie erfolgreich: Plugin-Status authentifiziert HTTP 200 und unauthentifiziert HTTP 401. Das Plugin inventarisierte zwei getrennte synthetische Codex-OAuth-Konten mit 13 beziehungsweise 20 Registry-Modellen sowie eine OpenAI-kompatible Verbindung mit zwei Modellen. Für Letztere wurden `synthetic-alias` und `fixture/synthetic-alias` angezeigt, sie wurde jedoch als `unknown`, nicht als `api_key` klassifiziert; der Integrationstest schlägt deshalb weiter fehl. Ein optionales zukünftiges `auth_kind` wird durch Plugin-Unit-Tests einschließlich Konflikt- und `apikey`-Normalisierung abgedeckt, aber vom aktuellen Core nicht geliefert. Die produktive Instanz blieb unverändert.
- Ein separat gebauter Test-Core auf dem öffentlichen Commit `38fe929502f19f7cce03c69c19aacddf30f1ef5e` wurde um die explizit per `include_auth_kind` angeforderte `auth_kind`-Auskunft erweitert. Host-Tests bestätigten, dass Antworten ohne Opt-in unverändert bleiben und Sammel- sowie Einzelabfragen mit Opt-in den Typ liefern; diese Tests und bestehende Callback-Tests liefen auch mit `-race` erfolgreich. `scripts/test-isolated-core.ps1` bestand: genau zwei OAuth- und eine API-Key-Verbindung wurden korrekt klassifiziert, die Modelllisten angezeigt, keine synthetischen Secrets ausgegeben und der Test-Core beendete sich regulär mit Exit 0. Die Test-Core-Änderung ist als [Patch](patches/cliproxyapi-auth-kind.patch) abgelegt und wurde nicht in der produktiven Installation angewendet. Der aktuelle installierte Core liefert das Feld weiterhin nicht; sein Test bleibt deshalb wie oben beschrieben rot.
- **Automatischer models.dev-Abgleich (27. November 2026):**
  - `go test -race -count=1 ./...` und `go vet ./...` bestanden. Neue Tests: `internal/matching` (exakt, Provider-Hinweis, mehrdeutig, Präfix/Suffix/Drittanbieter nur als Vorschlag, kein Case-Folding, Begrenzung) und `internal/hostplugin/matches_test.go` (24-Stunden-Cache mit gefälschter Uhr, kein zweiter Download, Force-Reload, `stale` bei Fehler mit erneutem Versuch, manuelle Abfrage nutzt den Cache, `/matches` ohne und mit Katalog, keine Secrets in der Antwort).
  - `node internal/hostplugin/resource_test.js` bestanden, einschließlich Abzeichen, Filter, begrenztem Polling (höchstens 20 Abfragen), Umgang mit 409/502 und Force-Reload.
  - Opt-in-Live-Test bestanden: Alle 12 Erstanbieter-IDs existieren im aktuellen Katalog, `claude`/`claude-opus-5-5` ergibt einen exakten Treffer bei `anthropic`.
  - Eingebauter Browser gegen den Fixture-Server: Inventar-, Referenz- und Abgleichsrouten liefen durch den echten Plugin-Code, mit synthetischen Host-Daten und dem synthetischen Katalog. Automatischer Katalogabruf, Zeilen per echtem Mausklick aufklappen, Match-Filter und Katalog neu laden funktionierten. Keine Konsolenfehler.
  - Build `dist/match-v1` und `scripts/test-isolated-core.ps1` mit dem Opt-in-Test-Core bestanden (Exit 0). `/matches` ist über den echten Core-Router unauthentifiziert abgelehnt und authentifiziert 200. Ohne Katalog sind alle 22 Paare `not_found`, und die Antwort enthält keine synthetischen Secrets. Der Abgleich gegen den echten Katalog wurde im Core nicht ausgeführt, weil der Test-Core keine Internetverbindung herstellen soll.
- **Geprüfter Schreibweg (27. November 2026):**
  - `go test -race -count=1 ./...` und `go vet ./...` bestanden.
  - Neue Tests in `internal/configpatch`:
    - Nur gewählte Pfade ändern sich, Keys und unbekannte Felder bleiben unverändert.
    - Abgelehnt werden: Ziele, die durch Groß-/Kleinschreibung kollidieren, doppelte Modelle, OAuth-Alias-Vorrang, ungültige Werte und Felder.
    - Ein zweiter Lauf ist idempotent, Undo stellt exakt wieder her, Vorbedingungen und Größenlimits greifen.
    - Die Gegenprüfung erkennt Änderungen an Keys, Modellen und nicht gewählten Feldern.
    - Vorschlagsregeln: missing/differs/equal/unavailable, Allowlists für Modalitäten und Level, keine Umrechnung von Budgets.
  - `internal/hostplugin/plan_test.go`: Vorschläge nur aus dem eigenen Katalog bei exaktem Treffer. Sie enthalten keine Keys, auch Fehlerantworten nicht. Große Ganzzahlen bleiben im Kandidaten-String exakt.
  - `node internal/hostplugin/resource_test.js` bestanden:
    - Meta-Sync-Sperre, auch wenn die Plugin-Liste nicht lesbar ist.
    - Die Vorschau schreibt nichts.
    - `If-Match` und ein bytegenauer Kandidat werden gesendet, danach wird gegengelesen.
    - Undo mit Vorbedingung; ein 412 bricht ab.
    - Zwei Abschnitte mit verkettetem ETag; abweichende Vorschau-ETags brechen ab.
    - Die Sammelvormerkung über beide Abschnittsarten funktioniert, und kein Key erscheint im DOM.
  - **Eingebauter Browser gegen den Fixture-Server** (echter Plugin-Code, simulierte Config-API mit ETag/412), alles per echten Klicks:
    - Prüfen, vormerken (fehlende Werte vorausgewählt, abweichender Anzeigename nur per Opt-in), Vorschau.
    - Simulierte fremde Änderung → „nicht geschrieben“.
    - Erneute Vorschau und Übernehmen von 9 Werten in zwei Abschnitten, alle „read back“.
    - Undo per Vorschau und Übernehmen.
    - Dabei wurde ein Fehler gefunden und behoben: Der zweite Abschnitt scheiterte mit dem alten, dateiweiten ETag.
  - **Isolierter Test-Core** (`dist/apply-v1`, `scripts/test-isolated-core.ps1`, Exit 0):
    - Abschnitt lesen → `/plan` → `PUT` mit `If-Match` → 200, Gegenlesen.
    - Die zweite Gruppe und beide synthetischen Keys bleiben unverändert, der ETag ändert sich.
    - Ein veralteter ETag ergibt 412.
    - Laufzeitwirkung: `inputTokenLimit` 123456 in `/v1beta/models`.
    - Undo: Der Abschnitt ist danach gleich dem Original.
    - OAuth: `oauth.settings.codex` neu angelegt, Laufzeitwirkung 777777 sichtbar, Undo ergibt leere Settings.
    - Belegt: Kommentare in der ersetzten Liste gehen verloren.
    - Nicht gegen die produktive Instanz ausgeführt.
- **Kopie der installierten Core-EXE (27. November 2026):** `scripts/test-isolated-core.ps1 -CoreExecutable C:\EasyCLIProxyAPI\cpa-core\cli-proxy-api.exe -PluginDll dist/apply-v1/model-inspector-v0.1.0.dll -AllowUnknownApiKeyKind` bestanden (Exit 0).
  - Das Skript kopiert die EXE in ein eigenes Verzeichnis unter `build/` und startet die Kopie mit synthetischer Config. Die laufende Instanz und ihre Dateien wurden nur gelesen.
  - Erwartete Warnung: Ohne `auth_kind`-Patch meldet dieser Core die API-Key-Verbindungen als `unknown`.
  - Schreibweg vollständig bestanden: Schreiben, Gegenlesen, Keys und zweite Gruppe unverändert, 412, Laufzeitwirkung über `/v1beta/models`, Undo, jeweils für API-Key und OAuth.
  - Release-Paket `dist/release/model-inspector-v0.1.0-windows-amd64.zip`: DLL, `SHA256SUMS.txt`, `INSTALL.md`, `LICENSE`, `THIRD_PARTY_NOTICES.md`. Die Prüfsumme der DLL wurde beim Packen verifiziert.
  - Installation in die produktive Instanz: nicht durchgeführt (Entscheidung des Nutzers, Anleitung in [INSTALL.md](INSTALL.md)).
- **Eigener Plugin-Store (27. November 2026):** `scripts/test-store-install.ps1` bestanden.
  - Der Store-Client des Cores (`sdk/pluginstore`, Quellstand 38fe929, Install-Typ `github-release`) lief offline gegen das Release-Paket; GitHub wurde durch lokale Antworten ersetzt.
  - Ablauf: Registry gelesen und validiert, `releases/latest` abgefragt, ZIP und `checksums.txt` geladen, Prüfsumme geprüft, DLL als `plugins/windows/amd64/model-inspector-v0.1.0.dll` abgelegt. Die DLL ist bytegleich mit dem Build.
  - Privater Abruf mit Token über die dokumentierten `store-auth`-Regeln: alle Requests mit `Authorization`, Assets über die API-URL.
  - Abgelehnt: fehlendes Token und manipulierte Prüfsumme.
  - Die neue DLL mit der echten Repo-URL bestand außerdem den Test mit der Kopie des installierten Cores.
  - Der echte Abruf von GitHub und die Store-Oberfläche der Desktop-GUI sind nicht geprüft.
- **0.1.1, Web-Oberfläche (28. November 2026):**
  - Befund in der produktiven Web-Oberfläche: Die Plugin-Seite wurde wegen `frame-ancestors 'none'` nicht eingebettet. Die Web-Oberfläche gibt eingebetteten Plugins keinen Key weiter, sie speichert ihn verschleiert (`enc::v2::`).
  - JS-Tests bestanden: Eingabefeld bei fehlendem oder verschleiertem Key, eingegebener Key als `Authorization`, Feld danach geleert, nach 401 verworfen und nicht wiederverwendet, kein Key im DOM-Text.
  - Eingebauter Browser: Fixture-Seite mit gleichursprünglichem iframe ohne gespeicherten Key. Die Seite wird angezeigt; nach Eingabe des synthetischen Keys und Enter laden Inventar, Katalog und Abgleich.
  - Store-Test und Test mit der Kopie des installierten Cores für 0.1.1 bestanden.
- Seit 27. November 2026 ist das Projekt ein Git-Repository. Davor gab es im Projektwurzelverzeichnis kein Git-Repository und daher kein `git diff --check`. Für den separaten Core-Quellbaum war `git diff --check` erfolgreich. Die CI-Konfiguration wurde nicht auf einem CI-Server ausgeführt.

## Abnahmekriterien A01–A20

| ID | Stand | Evidenz / verbleibende Lücke |
|---|---|---|
| A01 | Teilweise | DLL lädt und registriert sich im separat gestarteten Core-Abbild; geschützte API ist erreichbar. Ein echter EasyCLIProxyAPI-WebView-Test fehlt. |
| A02 | Offen | Im erweiterten Test-Core werden zwei OAuth-Credentials und eine API-Key-Verbindung korrekt klassifiziert; der unveränderte installierte Core meldet die Letztere weiterhin als `unknown`. Vollständige Provider/Channels und deaktivierte Gruppen sind nicht nachgewiesen. |
| A03 | Teilweise | Zwei synthetische Codex-OAuth-Fixtures erscheinen im getrennten Core mit 13 beziehungsweise 20 Modellen und separaten Pseudonymen. Echte Tarif-/Account-Entitlements und Live-OAuth sind nicht nachgewiesen; Pseudonyme gelten nur für eine Plugin-Lebensdauer. |
| A04 | Teilweise | Im isolierten Core erscheinen `synthetic-alias` und `fixture/synthetic-alias` getrennt. Die Auflösung zum Upstream und mehrerer Routingziele fehlt. |
| A05 | Teilweise | Transport-Fixture prüft konfigurierte Header und Proxy; Nous-Live-Discovery und Anbindung des Transports ans Plugin fehlen. |
| A06 | Teilweise | Transporttests prüfen HTML, 401, 403, 429, 5xx, ungültiges JSON und Abbruch; kein voll integrierter Mehrproviderlauf. |
| A07 | Teilweise | Pro Modell zeigt die Detailansicht automatisch die models.dev-Werte des zugeordneten Erstanbieter-Eintrags mit Quelle, Abrufzeit, SHA-256 und Zuordnungsregel. Aufklappen per echtem Mausklick ist im Browser nachgewiesen. Die fünfsichtige Gegenüberstellung mit lokalen, Default- und Accountwerten fehlt weiterhin. |
| A08 | Teilweise | Context-, Input- und Output-Limit bleiben auch im automatischen Abgleich getrennt, fehlende Werte werden als unknown angezeigt. Reale lokale Defaults sind nicht angeschlossen. |
| A09 | Teilweise | Der automatische Abgleich führt nichts zusammen: Mehrere Erstanbieter mit derselben ID ergeben ambiguous ohne Auswahl, Präfix-, Suffix- und Drittanbieter-Treffer bleiben Vorschläge, getestet in `internal/matching`. Die Auflösung von Routing-Aliassen zum Upstream fehlt. |
| A10 | Erfüllt im Test-Core | OpenAI-kompatibles `max-context-length` wird nach Vorschau und Bestätigung mit `If-Match` geschrieben, gegengelesen und nach dem Reload in `/v1beta/models` als wirksam beobachtet. In der produktiven Installation nicht ausgeführt. Dort prüft die Seite nur gespeicherte Werte. |
| A11 | Erfüllt im Test-Core | `oauth.settings.<channel>` `max-context-length` wird geschrieben, gegengelesen und als wirksam beobachtet. Andere OAuth-Felder bietet das Core-Schema nicht an. Das Output-Limit ist mit Begründung read-only. |
| A12 | Erfüllt | Vorschläge und Vorschau schreiben nichts. Übernommen werden nur ausgewählte, zulässige Felder. Die semantische Gegenprüfung lehnt jede andere Änderung ab (Go- und JS-Tests, Klicktest). |
| A13 | Teilweise | Konfliktprüfung (412), semantischer Diff, Validierung und Undo sind automatisiert getestet, auch im Test-Core. Ein bytegenaues Backup gibt es über die API nicht. Angeboten wird der Download der projizierten `config.yaml`-Sicht. `internal/safepatch` ist überholt. |
| A14 | Teilweise | Tests prüfen Secret-Sentinel, erlaubte Callback-Felder und statische Ressource; kein vollständiger Live-Nachweis sämtlicher Datenpfade. Freie Modell-/Providernamen können selbst vertrauliche Informationen enthalten. |
| A15 | Teilweise | CSP, Text-Rendering, Redirect- und SSRF-Grenzen sind isoliert getestet; die Statusroute lieferte im Test-Core unauthentifiziert 401 und authentifiziert 200. CSRF und realer Desktop-WebView sind nicht end-to-end nachgewiesen. |
| A16 | Teilweise | Ein wiederholtes Apply gleicher Werte ergibt einen leeren Diff (getestet, wird auch zum Gegenlesen genutzt). Abweichende manuelle Werte werden nur per Opt-in überschrieben. Es gibt keine Persistenz des Verlaufs und keine expliziten Locks. |
| A17 | Teilweise | 507 synthetische Modellnamen im Browser angezeigt und durchsuchbar; grobe Einzelmessung oben. Kein Lasttest mit 500 realen, getrennten Modellzugängen oder echtem Core. |
| A18 | Teilweise | Registry-Refresh und automatischer Abgleich erzeugen keine Inference: Es gibt nur einen öffentlichen Katalogabruf ohne Credentials, höchstens alle 24 Stunden. Weitere Quellen wie Hersteller-APIs sind nicht angebunden. |
| A19 | Teilweise | Windows-DLL, ZIP-Paket mit Prüfsummen sowie eine Install-, Uninstall- und Rückweg-Anleitung ([INSTALL.md](INSTALL.md)) liegen vor. Laden und Schreibweg sind auch mit einer Kopie der installierten Core-EXE nachgewiesen. Ein Store-kompatibles Paket und ein Installationstest in der Desktop-GUI fehlen. |
| A20 | Teilweise | `RECON.md` dokumentiert bekannte Grenzen des untersuchten Core-Stands; nicht jeder installierte Channel ist individuell live verifiziert. |

## Sicherheitsstatus

Das Plugin schreibt die Konfiguration nie selbst. Schreiben kann nur die authentifizierte Plugin-Seite über die Core-Config-API, nach Vorschau und Bestätigung und mit `If-Match`. Solange Model Meta Sync aktiv ist und überschreibt oder sein Zustand nicht prüfbar ist, ist das Schreiben gesperrt. Keine Aussage dieses Berichts autorisiert die Installation in oder Veränderung der produktiven Core-Instanz. Ein ausreichend isolierter Test-Core mit eigener Konfiguration und synthetischen Credentials ist für weitere Integrationstests erforderlich.

## Übergabe / verbleibende Arbeit

- Laufenden EasyCLIProxyAPI-/Core-Prozess niemals beenden, neu starten oder seine Konfiguration und Plugins verändern. Testprozesse nur wie in `scripts/test-isolated-core.ps1` getrennt starten und regulär selbst auslaufen lassen.
- Der [Opt-in-Test-Core-Patch](patches/cliproxyapi-auth-kind.patch) ist nicht im installierten Core enthalten. Der unveränderte Core zeigt die synthetische API-Key-Verbindung weiterhin als `unknown`; deshalb scheitert der vollständige Integrationstest dort bewusst mit Exit 1. Der isoliert erweiterte Referenz-Core besteht denselben Test. `AuthKind()` bleibt eine Core-Klassifikation und kann bei widersprüchlichen Metadaten irreführend sein.
- Vollständiges Inventar, echte Account-/Routingauflösung und fünfsichtiger Vergleich fehlen weiterhin. Sicheren Apply/Backup/Rollback nicht einschalten, bevor Writer-Koordination, private Windows-ACLs, Revisionsbindung und effektiver Reload nachgewiesen sind; die konkreten Blocker stehen in `RECON.md`.
- Aktuelles Test-DLL-Artefakt: `dist/core-test-optin/model-inspector-v0.1.0.dll`. Test-Core: `build/core-build-control/cli-proxy-api-optin.exe`; Checkout `build/isolated-core-source` ist absichtlich geändert. `build/go.mod` grenzt die dortigen Quell- und Cachedateien von `go test ./...` ab und muss erhalten bleiben, solange diese Artefakte vorhanden sind. Der vor Opt-in erzeugte Patch `patches/cliproxyapi-auth-kind.pre-optin.patch` ist historisch und nicht verwenden.
