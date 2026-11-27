# CPA Model Inspector

Natives Go-Plugin (CLIProxyAPI C-ABI 1, `c-shared` DLL) für EasyCLIProxyAPI. Ziel: Modelle aus allen API-Key- und OAuth-Verbindungen inventarisieren, mit Herstellerdaten (models.dev, Hersteller-APIs, Model Cards) abgleichen und korrekte Metadaten sicher in die Core-Konfiguration einpflegen.

Antworten und Doku auf Deutsch. Code, Bezeichner und Commit-Messages auf Englisch.

## Harte Regeln

- **Die produktive EasyCLIProxyAPI-/Core-Instanz niemals anfassen**: keine Prozesse beenden oder neu starten, keine Konfiguration, Auth-Dateien oder Plugins dort ändern, die DLL dort nicht laden. Integrationstests nur über `scripts/test-isolated-core.ps1` mit synthetischen Credentials.
- `managementkey.txt` und sonstige Schlüssel/Tokens nie lesen, ausgeben oder committen. Keine Secrets in Logs, UI, Cache, Tests oder Fixtures.
- Keine Inference-/kostenpflichtigen LLM-Aufrufe im regulären Plugin-Betrieb.
- Keine erfundenen Endpunkte oder Modellwerte. Unbekannte Werte bleiben `unknown`, Quellen (Provenienz) werden immer mitgeführt.
- Config-Änderungen laufen ausschließlich über die Core-Config-API mit `If-Match`, nach Vorschau und Bestätigung im Browser. Das Plugin selbst liest und schreibt die Config nie direkt (kein Dateizugriff). Logik in `internal/configpatch`, Abläufe und Grenzen in `RECON.md` und `ARCHITECTURE.md`.
- Config-Abschnitte enthalten API-Keys im Klartext: nie loggen, speichern oder in UI-Text ausgeben. Im Browser nur als Rohtext weiterreichen (kein `JSON.parse` vor dem Zurückschreiben).
- Native Plugins laufen im Core-Prozess: keine Panics über die ABI-Grenze, keine unkontrollierten Goroutines, sauberer Shutdown.

## Struktur

- `cmd/model-inspector/` – C-ABI-Einstieg (`main.go`), Windows-ABI-Tests
- `internal/hostplugin/` – Plugin-Logik, Management-Routen, eingebettete UI (`resource.html/js/css`), models.dev-Abruf (`reference.go`)
- `internal/catalog/` – normalisiertes Metadatenmodell mit Provenienz, Vergleich/Empfehlung
- `internal/reference/` – Parser für models.dev-Katalog
- `internal/transport/` – begrenzter, SSRF-sicherer HTTP-Abruf (Header/Proxy)
- `internal/matching/` – Zuordnung Inventar → models.dev (exakte Erstanbieter-ID, sonst Vorschläge)
- `internal/configpatch/` – Vorschläge, Kandidaten und semantische Gegenprüfung für Config-Abschnitte
- `internal/safepatch/` – älteres fail-closed Gerüst, durch den Core-eigenen `If-Match`-Weg überholt, ungenutzt
- `patches/` – optionaler Test-Core-Patch (`auth_kind`); `*.pre-optin.patch` ist historisch, nicht verwenden
- `build/` (gitignored, ~4 GB) – isolierter Core-Checkout, Test-Core-EXE, Caches. `build/go.mod` muss erhalten bleiben, sonst erfasst `go test ./...` diese Dateien.

## Befehle

```powershell
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
node internal/hostplugin/resource_test.js
pwsh -NoProfile -File scripts/build.ps1 -OutputDirectory 'dist/<neuer-ordner>'   # Tests + DLL; überschreibt keine vorhandenen Ausgaben
```

Live-Test gegen models.dev nur auf Wunsch: `$env:INSPECTOR_LIVE_REFERENCE='1'` + `go test -count=1 -run '^TestLiveReferenceCatalog$' ./internal/hostplugin`.

Die DLL muss `model-inspector-v<version>.dll` heißen (der Core leitet daraus die Plugin-ID ab).

Release (eigener Store, privates Repo `TheHandsomeHans/cpa-plugin-model-inspector`):
1. `scripts/build.ps1`
2. `scripts/package.ps1`: Store-Format `model-inspector_<version>_windows_amd64.zip` und `checksums.txt`.
3. `scripts/test-store-install.ps1`: offline mit dem Store-Client des Cores.
4. `gh release create v<version>` mit beiden Assets, aber nur nach ausdrücklicher Freigabe durch den Nutzer.

Version steht in `internal/hostplugin/plugin.go`, `scripts/build.ps1` und `store/registry.json`.

## Doku

`TEST_REPORT.md` (Abnahmekriterien A01–A20) und `CHANGELOG.md` bei relevanten Änderungen aktualisieren. Nur belegte Ergebnisse eintragen, knapp formulieren. Hintergrund: `RECON.md`, `ARCHITECTURE.md`, ursprünglicher Auftrag in `CPA_Model_Inspector_Arbeitsanforderung.md`.
