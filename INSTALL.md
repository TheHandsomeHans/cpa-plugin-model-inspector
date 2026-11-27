# Installation, erster Einsatz und Rückweg

Diese Anleitung bringt den Model Inspector in eine bestehende EasyCLIProxyAPI-Installation. Jeder Schritt ist umkehrbar. Die Befehle verwenden den Pfad einer Beispielinstallation (`C:\EasyCLIProxyAPI\cpa-core`); passe `$core` an, falls deine Installation woanders liegt.

> **Risiko:** Native Plugins laufen im Core-Prozess. Ein Fehler im Plugin kann den Core beeinträchtigen. Getestet wurde gegen einen isolierten Test-Core und gegen eine Kopie der installierten Core-EXE (8.1.4) mit synthetischen Daten (siehe [TEST_REPORT.md](TEST_REPORT.md)), nicht gegen eine Installation mit echten Zugangsdaten und nicht im Desktop-WebView. Plane den ersten Einsatz zu einem Zeitpunkt, an dem ein kurzer Ausfall des Proxys nicht stört.

## Was das Plugin tut und was nicht

- **Lesen:**
  - Inventar aus der Host-Registry.
  - Abgleich mit dem öffentlichen models.dev-Katalog: Download beim Öffnen der Seite, höchstens alle 24 Stunden, ohne Zugangsdaten.
  - Keine Inference, keine LLM-Kosten.
- **Schreiben** nur auf deinen Klick, nach einer Vorschau:
  - Die Plugin-Seite schreibt über die Config-API des Cores mit `If-Match`.
  - Das Plugin selbst greift nie auf `config.yaml` zu.
- **Was geschrieben werden kann:**
  - OpenAI-kompatible Provider: `max-context-length`, `display-name`, `input-/output-modalities`, `thinking.levels`.
  - OAuth-Channels: `oauth.settings.<channel>` mit `max-context-length`.
  - Output-Limits nicht, weil die Core-Konfiguration kein Feld dafür hat.
- **Nebenwirkung jedes Schreibvorgangs:** Der Core ersetzt die ganze Liste `api-keys.openai-compatibility` bzw. die Map `oauth.settings`. **Kommentare darin gehen verloren** und die Schlüssel werden alphabetisch sortiert. Die übrige Datei formatiert der Core neu.

## 1. Vorbereitung

### 1.1 Paket prüfen

Das Paket `model-inspector-v0.1.0-windows-amd64.zip` enthält die DLL, `SHA256SUMS.txt`, diese Anleitung und die Lizenz. Prüfe die Prüfsumme:

```powershell
$pkg = 'C:\Pfad\zum\entpackten\Paket'
(Get-FileHash "$pkg\model-inspector-v0.1.0.dll" -Algorithm SHA256).Hash.ToLower()
Get-Content "$pkg\SHA256SUMS.txt"
```

Beide Werte müssen übereinstimmen.

### 1.2 Model Meta Sync prüfen

Model Meta Sync schreibt dieselben Modellfelder direkt in die Datei. Im Standardmodus `missing` füllt es nur fehlende Felder und stört nicht. Steht es auf `mode: always` (bzw. `overwrite`/`refresh`) oder hat es `overwrite_fields`, würde es Korrekturen beim nächsten Start überschreiben. Der Inspector sperrt dann das Schreiben und zeigt einen Hinweis.

Wenn du Model Meta Sync nicht brauchst, deaktiviere es in EasyCLIProxyAPI unter **Plugins**. Alternativ setzt du in seinen Einstellungen `sync_on_start: false` und `interval_minutes: 0`.

### 1.3 Sicherung anlegen

Diese Kopie ist **bytegenau** und dein wichtigster Rückweg. Die Sicherungsdatei enthält deine API-Keys, bewahre sie privat auf.

```powershell
$core = 'C:\EasyCLIProxyAPI\cpa-core'
$backup = Join-Path $env:USERPROFILE ("cpa-backup-" + (Get-Date -Format 'yyyyMMdd-HHmmss'))
New-Item -ItemType Directory -Path $backup | Out-Null
Copy-Item "$core\config.yaml" $backup
Copy-Item "$core\plugins" $backup -Recurse
(Get-FileHash "$backup\config.yaml" -Algorithm SHA256).Hash | Set-Content "$backup\config.yaml.sha256"
"Sicherung: $backup"
```

## 2. Installation

1. **EasyCLIProxyAPI beenden.** Das Programm beendet auch den Core. Prüfe, dass kein Core-Prozess mehr läuft:

   ```powershell
   Get-Process cli-proxy-api -ErrorAction SilentlyContinue
   ```

   Es darf keine Ausgabe erscheinen.

2. **DLL kopieren.** Der Dateiname muss genau `model-inspector-v0.1.0.dll` sein, denn der Core leitet daraus die Plugin-ID ab. Der Befehl bricht ab, statt eine vorhandene Datei zu überschreiben:

   ```powershell
   $target = "$core\plugins\windows\amd64\model-inspector-v0.1.0.dll"
   if (Test-Path $target) { throw "Es gibt bereits $target - zuerst den Abschnitt Rückweg/Plugin entfernen befolgen." }
   Copy-Item "$pkg\model-inspector-v0.1.0.dll" $target
   ```

3. **EasyCLIProxyAPI starten** und unter **Plugins** den Eintrag `model-inspector` **aktivieren**.
   - Ein neu gefundenes Plugin ist zunächst nicht aktiviert.
   - Der Core führt die Aktivierung als `plugins.configs.model-inspector` mit `enabled: true` in der Config.
   - Erscheint der Eintrag nicht, starte EasyCLIProxyAPI noch einmal.

4. Im Plugin-Menü erscheint **Model Inspector**. Öffne ihn.

## 3. Erster Einsatz: erst lesen, dann eine einzelne Änderung

1. **Nur lesen:**
   - Prüfe, ob Inventar, Provider und Modelle plausibel aussehen.
   - Warte, bis oben „models.dev catalog retrieved … (current)“ steht.
   - Sieh dir Abzeichen und Werte einiger bekannter Modelle an. Sie sollten zu den Herstellerangaben passen.
2. **Eine einzelne Änderung:**
   1. Wähle bei einem OpenAI-kompatiblen Provider ein Modell mit Abzeichen „models.dev match“.
   2. Klicke **Review config values**, lass nur **Context length** angehakt und klicke **Queue selected**.
   3. Klicke **Download config backup** (zusätzlich zur Sicherung aus 1.3).
   4. Klicke **Preview pending changes** und prüfe die Zeile „alt → neu“ und die Hinweise.
   5. Klicke **Apply previewed changes**. Erwartet wird „Saved and read back“.
3. **Kontrolle außerhalb des Plugins:**
   - Prüfe im Provider-Editor von EasyCLIProxyAPI, dass der Wert beim Modell steht.
   - Schicke eine normale Anfrage über diesen Provider.
   - Prüfe, dass die übrigen Provider weiter funktionieren.
4. Erst danach weitere Werte übernehmen, zum Beispiel per **Queue missing values for listed models**.

## 4. Rückweg

Wähle den kleinsten passenden Schritt:

| Situation | Rückweg |
|---|---|
| Eine einzelne Änderung soll weg | In „Changes in this session“ **Queue undo** → Vorschau → Übernehmen. Der Verlauf gilt nur, solange die Seite offen ist. Vorher **Export history** nutzen, wenn du die Werte festhalten willst. |
| Mehrere Änderungen sollen weg oder die Seite ist schon geschlossen | Werte im Provider-Editor von EasyCLIProxyAPI zurücksetzen, oder die Config aus der Sicherung zurückspielen (nächste Zeile). |
| Config komplett auf den Stand vor der Installation | EasyCLIProxyAPI beenden, dann `Copy-Item "$backup\config.yaml" "$core\config.yaml" -Force`, EasyCLIProxyAPI starten. Danach sind auch spätere, nicht vom Plugin stammende Config-Änderungen weg. |
| Plugin abschalten | In EasyCLIProxyAPI unter **Plugins** `model-inspector` deaktivieren. Die Config-Werte bleiben, wie sie sind. |
| Plugin entfernen | Deaktivieren, EasyCLIProxyAPI beenden, `Remove-Item "$core\plugins\windows\amd64\model-inspector-v0.1.0.dll"`, starten. Eine Schattenkopie unter `.shadow` verwaltet der Core selbst. |
| Core startet nach der Installation nicht mehr | EasyCLIProxyAPI beenden, DLL wie oben entfernen, starten. Hilft das nicht, Config aus der Sicherung zurückspielen. |

## 5. Bekannte Grenzen

- Die Seite bestätigt gespeicherte Werte. Ob der Core sie nach dem asynchronen Reload anwendet, ist nur im Test-Core belegt.
- In installierten Cores ohne den optionalen [auth_kind-Patch](patches/cliproxyapi-auth-kind.patch) zeigt das Inventar API-Key-Verbindungen als „Unknown“. Korrekturen für OpenAI-kompatible Provider funktionieren trotzdem.
- Claude-, Codex- und Gemini-**API-Key**-Gruppen sind noch nicht unterstützt, nur OpenAI-kompatible Provider und OAuth.
- Keine Herstellerdaten ohne exakten models.dev-Treffer beim Erstanbieter. Mehrdeutige oder ähnliche IDs bleiben Vorschläge ohne Schreibmöglichkeit.
