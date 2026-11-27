# CPA Model Inspector — Entwicklungsstand

**Noch kein vollständiger MVP und nicht für die produktive Installation freigegeben.** Der aktuelle Stand bietet ein natives Registry-Inventar mit Plugin-Oberfläche, automatischen models.dev-Abgleich und einen geprüften Schreibweg. Über ihn lassen sich Modell-Metadaten nach Vorschau und Bestätigung in die Core-Konfiguration übernehmen und wieder zurücknehmen, und zwar für OpenAI-kompatible Provider und OAuth-Channels. Getestet ist das gegen einen isolierten Test-Core, nicht gegen die produktive Installation. Vollständige Detailansicht, weitere API-Key-Providertypen und der Test im echten Desktop-WebView fehlen noch. Die genauen Abnahmelücken stehen in [TEST_REPORT.md](TEST_REPORT.md).

## Was bereits verfügbar ist

- Native CLIProxyAPI-C-ABI-Anbindung (ABI 1, untersuchtes RPC-Schema 10) mit Managementrouten, die nie selbst in die Core-Konfiguration schreiben (Schreiben erfolgt nur durch die Seite über die Core-Config-API mit `If-Match`).
- Inventar von vom Host gemeldeten Credentials und Modell-IDs, getrennt nach Credential und soweit vom Host belegt nach OAuth bzw. API-Key. Pseudonyme gelten nur für die jeweilige Plugin-Lebensdauer. Unbekannte Daten und Vollständigkeit sind entsprechend gekennzeichnet.
- Statische, in das Plugin eingebettete Oberfläche mit Suche, Provider-/Authentifizierungsfiltern und Credential-Varianten. In EasyCLIProxyAPI 0.3.120 kann sie den vom Host für denselben Ursprung bereitgestellten Management-Key für den authentifizierten lesenden Abruf verwenden. Kein Key wird durch das Plugin gespeichert oder angezeigt. Ein realer Host-WebView-Test steht aus.
- Automatischer models.dev-Abgleich: Beim Öffnen der Plugin-Seite wird der öffentliche Katalog geladen (höchstens alle 24 Stunden, nur im Speicher gecacht, ohne Zugangsdaten) und jedes Inventarmodell über seine exakte ID bei einem Erstanbieter (u. a. anthropic, openai, google, xai, mistral) gesucht. Nur ein eindeutiger exakter Erstanbieter-Treffer zählt als Treffer. Mehrdeutige IDs sowie IDs ohne Präfix bzw. Suffix oder nur bei Drittanbietern erscheinen als Vorschläge und werden nie automatisch übernommen. Die Modellansicht zeigt Abzeichen, einen Filter und die Referenzwerte samt Quelle.
- Optionaler, ausdrücklich gestarteter Abruf des öffentlichen models.dev-Katalogs über eine fest vorgegebene HTTPS-Adresse. Ein manuell eingegebenes Provider-/Modellpaar wird ausschließlich exakt zugeordnet; die Anzeige kennzeichnet die Quelle als ergänzende Referenz und fehlende Vergleichswerte als unbekannt. Status und Abbruch sind manuell bedienbar; Provider-Credentials und die eingegebenen IDs werden nicht an models.dev gesendet.
- **Config-Korrekturen** (Abschnitt „Config corrections“ und „Review config values“ im Modelldetail). Vorschläge entstehen nur aus exakten Erstanbieter-Treffern:
  - OpenAI-kompatibel: `max-context-length`, `display-name`, `input-/output-modalities`, `thinking.levels`.
  - OAuth: `oauth.settings.<channel>` `max-context-length`.
  - Fehlende Werte sind vorausgewählt, abweichende nur per Opt-in.
  - Das Output-Limit bleibt read-only, weil das Core-Schema kein Feld dafür hat.

  Ablauf:
  1. Die Seite liest den Config-Abschnitt samt ETag über `/v8/management/config/...`.
  2. Die Plugin-Route `/plan` berechnet den Kandidaten und prüft per semantischer Gegenprüfung, dass sich nichts außer den gewählten Feldern ändert.
  3. Die Vorschau zeigt alt → neu.
  4. Nach Bestätigung schreibt die Seite mit `If-Match` und liest gegen.

  Bei einer zwischenzeitlichen Änderung lehnt der Core mit 412 ab. Ein Verlauf mit Undo und JSON-Export sowie ein optionaler Download der Config-Sicht (enthält Keys) sind vorhanden. Das Schreiben ist gesperrt, solange Model Meta Sync aktiv ist und überschreibt, oder solange sein Zustand nicht geprüft werden kann. Das Plugin selbst liest und schreibt die Config nie.
- Isolierte Komponenten für Feldprovenienz und konservative Empfehlungen. `internal/safepatch` ist durch den Core-eigenen `If-Match`-Schreibweg überholt und wird nicht verwendet.

![Inventaroberfläche mit synthetischen Testdaten](docs/inventory-fixture.png)

Der Screenshot zeigt einen früheren Stand der Inventaransicht mit ausschließlich synthetischen Daten im isolierten Testbrowser; der später ergänzte Referenzbereich ist nicht abgebildet.

Der installierte Core liefert für manche API-Key-Verbindungen keinen eindeutig zuordenbaren Auth-Typ; sie bleiben deshalb `unknown`. Ein [optionaler Patch für einen separaten Test-Core](patches/cliproxyapi-auth-kind.patch) ergänzt eine geheimnisfreie Typauskunft und wurde mit synthetischen Daten geprüft. Das Feld wird nur auf ausdrückliches `include_auth_kind`-Opt-in zurückgegeben; bestehende Abfragen bleiben unverändert. Es gibt die Core-Klassifikation wieder, die bei ungewöhnlichen oder widersprüchlichen Metadaten unzutreffend sein kann. Die Kompatibilität mit beliebigen Fremdplugins ist nicht vollständig geprüft. Der Patch ist nicht in der produktiven Installation angewendet und nicht als Update für deren modifizierten Core freigegeben.

Der Host kann einige Einträge ausblenden und eine Registry-Liste ist weder ein Account-Entitlement noch ein Live-Beweis. Frei vergebene Modell- und Providernamen können selbst sensible Informationen enthalten. Die Oberfläche zeigt absichtlich keine Auth-Dateien, E-Mails oder Tokenwerte an. Keine Inference und kein LLM-Aufruf gehören zum Inventarscan.

## Sicherheit und Testinstallation

Für den Einsatz in einer echten Installation gibt es eine Schritt-für-Schritt-Anleitung mit Sicherung, erstem Testlauf und Rückweg: [INSTALL.md](INSTALL.md). Regulär installiert der eigene Plugin-Store aus den GitHub-Releases dieses privaten Repositorys ([store/registry.json](store/registry.json)).

**Release bauen:**
1. `scripts/build.ps1 -OutputDirectory dist/build-<version>` baut die DLL.
2. `scripts/package.ps1 -BuildDirectory dist/build-<version> -OutputDirectory dist/release-<version> -Version <version>` erzeugt das Store-Format: `model-inspector_<version>_windows_amd64.zip` (DLL im Wurzelverzeichnis) und `checksums.txt`.
3. `scripts/test-store-install.ps1 -ReleaseDirectory dist/release-<version> -Version <version>` installiert das Paket offline mit dem Store-Client des Cores, öffentlich und privat mit Token. Manipulierte Prüfsummen und fehlende Tokens müssen dabei abgelehnt werden.
4. Release anlegen: `gh release create v<version>` mit beiden Dateien als Assets.

Native Plugins laufen im Core-Prozess. Ein fehlerhaftes Plugin kann den Prozess beeinträchtigen. **Nicht in der produktiven Installation laden oder aktivieren.** Die DLL wurde in einem separaten Test-Core-Abbild mit synthetischen Credentials geladen, aber nicht in der laufenden produktiven Core-/GUI-Installation. Ein experimenteller Integrationstest benötigt eine vollständig separate Core-Instanz mit eigenem Verzeichnis, eigenem freien Port, synthetischer Konfiguration und eigenen Test-Credentials. Die produktive Instanz und deren Konfiguration, Schlüssel und Plugins bleiben unverändert.

**Bekannte Grenzen des Schreibwegs:**
- Der Core ersetzt beim Schreiben die gesamte Liste `api-keys.openai-compatibility` bzw. die Map `oauth.settings`. Kommentare darin gehen verloren (im Test-Core belegt), und die Schlüssel werden alphabetisch sortiert.
- Jeder Schreibvorgang normalisiert die ganze Datei: YAML-Anker werden aufgelöst, ein altes Layout wird migriert.
- Die Sicherung ist die vom Core projizierte `config.yaml`-Sicht, keine bytegenaue Kopie der Datei. Rückgängig gemacht wird semantisch über den Verlauf.
- Der Reload läuft asynchron. Die Seite bestätigt gespeicherte Werte, nicht die Laufzeitwirkung. Die Laufzeitwirkung ist nur im isolierten Test-Core belegt.
- Model Meta Sync wird erkannt und blockiert, aber nicht koordiniert.
- Der Verlauf gilt nur für die Sitzung der Seite.

## Bauen und testen

Voraussetzungen: Windows amd64, Go mit CGO und ein kompatibler C-Compiler; für die JavaScript-Verhaltenstests Node.js. Die lokal verwendeten Versionen und Ergebnisse: [TEST_REPORT.md](TEST_REPORT.md). PowerShell 7 wurde erfolgreich verwendet:

```powershell
pwsh -NoProfile -File scripts/build.ps1
```

Das Skript prüft erst die Tests und erstellt eine DLL samt SHA-256-Datei unter `dist/`. Der aktuelle Entwicklungsbuild unter `dist/core-test-optin/` verwendet den für die Plugin-ID notwendigen Namen `model-inspector-v0.1.0.dll` und wurde in einem getrennten Core-Abbild geladen. Ältere Builds unter `dist/` und `dist/with-reference/` haben einen anderen Namen; der Core leitet daraus eine andere Plugin-ID ab. Bereits vorhandene gleichnamige Ausgabedateien werden nicht überschrieben. Für einen weiteren Build kann ein neues Projekt-Unterverzeichnis gewählt werden:

```powershell
pwsh -NoProfile -File scripts/build.ps1 -OutputDirectory 'dist/another-build'
```

Unter Windows PowerShell 5.1 kann die konfigurierte Execution Policy die Ausführung von Skripten untersagen. Keine Richtlinie oder Sicherheitsfunktion dafür deaktivieren. Alternativ Go-Build und Tests in einer freigegebenen Umgebung nach denselben Argumenten aus `scripts/build.ps1` ausführen.

Die Prüfung des tatsächlichen öffentlichen Katalogs ist standardmäßig deaktiviert. Sie kann separat mit `$env:INSPECTOR_LIVE_REFERENCE = '1'` und `go test -count=1 -run '^TestLiveReferenceCatalog$' ./internal/hostplugin` angefordert werden; danach die Umgebungsvariable in der Test-Shell wieder entfernen. Es wird genau ein öffentlicher Abruf ohne Provider-Credentials ausgeführt.

Der optionale Integrationstest benötigt den Pfad zu einer Core-EXE; er kopiert sie in ein neues Verzeichnis unter `build/`, verwendet dort ausschließlich generierte Test-Credentials und lädt nur die angegebene Test-DLL. Der Test-Core beendet sich regulär über seinen eigenen Inaktivitätsmechanismus. Er wird nicht gewaltsam beendet. Gegen eine Kopie des aktuell installierten Cores schlägt der vollständige Test wegen der nicht auflösbaren API-Key-Klassifikation erwartungsgemäß fehl; mit dem eigens erweiterten Test-Core ist er bestanden:

```powershell
pwsh -NoProfile -File scripts/test-isolated-core.ps1 -CoreExecutable $env:CPA_TEST_CORE_BINARY
```

Die Testdaten und EXE-Kopien bleiben zur Nachprüfung unter `build/` liegen. Die Proxy-Einstellungen leiten bekannte Hintergrundabrufe an einen lokalen Test-Sink; für eine modifizierte Core-Binärdatei ist vollständige Netzwerkisolation dadurch nicht bewiesen. Ein Test mit echten Credentials oder auf der produktiven Instanz ist nicht vorgesehen.

### Optionalen Test-Core nachbauen

Der [Opt-in-Patch](patches/cliproxyapi-auth-kind.patch) ist ausschließlich für einen **neuen, separaten Checkout** des öffentlichen Core-Commits `38fe929502f19f7cce03c69c19aacddf30f1ef5e` bestimmt. `cliproxyapi-auth-kind.pre-optin.patch` ist lediglich ein historischer Zwischenstand und soll nicht angewendet werden. Vor dem Anwenden in diesem Checkout `git status --short` und `git apply --check` ausführen; niemals einen vorhandenen oder produktiven Core-Quellbaum überschreiben. Die getestete lokale Quellkopie liegt unter `build/isolated-core-source`, der separate Go-Workspace und die Build-Caches unter `build/core-build-control`. Das Go-Kommando wurde vom Projektverzeichnis aus mit `GOWORK` auf den getrennten Workspace ausgeführt, nicht aus dem heruntergeladenen Quellverzeichnis. `build/go.mod` grenzt die dortigen Testquellen und Caches bei `go test ./...` vom Plugin-Modul ab; solange diese Artefakte vorhanden sind, muss diese Datei erhalten bleiben. Go/CGO lädt dabei die im Core festgelegten Go-Module und prüft deren Summen.

Mit dem hier noch vorhandenen getrennten Checkout und Workspace lässt sich der gezielte Hosttest in einer eigenen PowerShell-Sitzung wiederholen; die Modul- und Build-Caches bleiben dabei unter `build/`:

```powershell
$env:GOWORK = (Resolve-Path 'build/core-build-control/go.work').Path
$env:GOMODCACHE = (Resolve-Path 'build/core-build-control/modcache').Path
$env:GOCACHE = (Resolve-Path 'build/core-build-control/gocache').Path
$env:GOTOOLCHAIN = 'local'
$env:GOPROXY = 'off'
go test -race -p 4 -count=1 -run '^TestIsolatedHostAuthModelsIncludesOnlyNonsecretAuthKind$' github.com/router-for-me/CLIProxyAPI/v8/internal/pluginhost
if ($LASTEXITCODE -ne 0) { throw 'Host test failed' }
```

Die bereits hier gebaute Test-EXE kann mit dem vorhandenen Testskript erneut geprüft werden:

```powershell
pwsh -NoProfile -File scripts/test-isolated-core.ps1 `
  -CoreExecutable 'build/core-build-control/cli-proxy-api-optin.exe' `
  -PluginDll 'dist/core-test-optin/model-inspector-v0.1.0.dll'
```

Diese EXE ist ein separates Forschungsartefakt aus dem öffentlichen Quellstand, **kein Ersatz für den installierten modifizierten Core**. Die tatsächlich getesteten Befehle und Grenzen stehen in `TEST_REPORT.md`.

Weitere Prüfungen:

```powershell
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
node internal/hostplugin/resource_test.js
```

## Architektur und Quellen

- [INSTALL.md](INSTALL.md): Installation in EasyCLIProxyAPI, erster Einsatz, Rückweg und Deinstallation.
- [RECON.md](RECON.md): lokal festgestellte Versionen, Plugin-ABI, Quellen und Capability-Grenzen.
- [ARCHITECTURE.md](ARCHITECTURE.md): Vertrauensgrenzen, Datenfluss und Grund für fail-closed Apply.
- [TEST_REPORT.md](TEST_REPORT.md): ausgeführte Tests und A01–A20-Abnahmeabgleich.
- [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md): SDK- und Beispielattribution.
- [CPA_Model_Inspector_Arbeitsanforderung.md](CPA_Model_Inspector_Arbeitsanforderung.md): ursprünglicher Arbeitsauftrag.

Das vom Core geforderte Metadatum `GitHubRepository` zeigt auf das private Repository `https://github.com/TheHandsomeHans/cpa-plugin-model-inspector`. Aus dessen Releases installiert der eigene Plugin-Store ([store/registry.json](store/registry.json), Anleitung in [INSTALL.md](INSTALL.md)). Lizenz: MIT ([LICENSE](LICENSE)), Attribution für CLIProxyAPI in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Eine Veröffentlichung im offiziellen Store ist nicht erfolgt.
