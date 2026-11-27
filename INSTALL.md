# Installation, erster Einsatz und Rückweg

Diese Anleitung bringt den Model Inspector in eine bestehende EasyCLIProxyAPI-Installation. Der reguläre Weg führt über den **eigenen Plugin-Store**: Das private Repository `TheHandsomeHans/cpa-plugin-model-inspector` stellt Releases und [store/registry.json](store/registry.json) bereit. Eine manuelle Installation ist in Abschnitt 6 als Notweg beschrieben. Jeder Schritt ist umkehrbar. Die Befehle verwenden den Pfad einer Beispielinstallation (`C:\EasyCLIProxyAPI\cpa-core`); passe `$core` an, falls deine Installation woanders liegt.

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

### 1.1 GitHub-Token für den privaten Store anlegen

Der Core braucht Lesezugriff auf das private Repository: für `store/registry.json` und für die Release-Dateien.

1. Lege auf GitHub unter **Settings → Developer settings → Personal access tokens → Fine-grained tokens** ein neues Token an:
   - **Repository access:** Only select repositories → `cpa-plugin-model-inspector`.
   - **Permissions:** Repository permissions → **Contents: Read-only**. Metadata: Read-only wird automatisch gesetzt.
   - **Ablaufdatum:** nach deinem Ermessen. Nach Ablauf schlagen nur Store-Abrufe fehl, das installierte Plugin läuft weiter.
2. Speichere das Token als Benutzer-Umgebungsvariable. Füge es beim Ausführen selbst ein; es landet so nicht in der Config:

   ```powershell
   [Environment]::SetEnvironmentVariable('CPA_STORE_GITHUB_TOKEN', (Read-Host 'GitHub-Token' -MaskInput), 'User')
   ```

3. Damit der Core die Variable erbt, **EasyCLIProxyAPI vollständig beenden und neu starten**. Meldet der Store später `plugin store auth env CPA_STORE_GITHUB_TOKEN is empty`, melde dich einmal von Windows ab und wieder an.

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

## 2. Eigenen Store eintragen und installieren

1. **Store-Quelle eintragen.** Ergänze in `config.yaml` unter dem vorhandenen Abschnitt `plugins:` diese beiden Einträge, entweder im Config-Editor von EasyCLIProxyAPI oder mit beendetem EasyCLIProxyAPI in einem Texteditor:

   ```yaml
   plugins:
     # ... vorhandene Einträge (enabled, dir, configs) bleiben unverändert ...
     store-sources:
       - https://raw.githubusercontent.com/TheHandsomeHans/cpa-plugin-model-inspector/main/store/registry.json
     store-auth:
       - match: https://raw.githubusercontent.com/TheHandsomeHans/cpa-plugin-model-inspector/
         apply-to: [registry]
         type: bearer
         token-env: CPA_STORE_GITHUB_TOKEN
       - match: https://api.github.com/repos/TheHandsomeHans/cpa-plugin-model-inspector/
         apply-to: [metadata, artifact]
         type: bearer
         token-env: CPA_STORE_GITHUB_TOKEN
   ```

   Das Token gilt nur für URLs dieses einen Repositorys. Der offizielle Store bleibt als Quelle erhalten.

2. **Installieren:** In EasyCLIProxyAPI unter **Plugins → Store** erscheint die zusätzliche Quelle mit **Model Inspector**. Klicke auf Installieren. Der Core
   - lädt das neueste Release (`model-inspector_<version>_windows_amd64.zip` und `checksums.txt`),
   - prüft die SHA-256-Prüfsumme und bricht bei einer Abweichung ab,
   - legt die DLL als `plugins\windows\amd64\model-inspector-v<version>.dll` ab,
   - aktiviert das Plugin in der Config (`plugins.configs.model-inspector`).

   Meldet der Store, dass ein Neustart nötig ist, starte EasyCLIProxyAPI neu.

   Ob die Store-Oberfläche von EasyCLIProxyAPI 0.3.120 zusätzliche Quellen anzeigt, ist nicht geprüft. Der Core stellt sie über `GET /v8/management/plugins/store` bereit. Fehlt der Eintrag in der Oberfläche, nutze den Notweg aus Abschnitt 6.

3. Im Plugin-Menü erscheint **Model Inspector**. Öffne ihn.

**Updates:** Ein neues Release im Repository zeigt der Store als Update an. Die Installation läuft genauso. Ist das alte Plugin geladen, verlangt der Core einen Neustart.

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
| Plugin entfernen | Unter **Plugins** `model-inspector` entfernen. Alternativ: deaktivieren, EasyCLIProxyAPI beenden, `Remove-Item "$core\plugins\windows\amd64\model-inspector-v0.1.0.dll"`, starten. Eine Schattenkopie unter `.shadow` verwaltet der Core selbst. |
| Eigenen Store wieder entfernen | `store-sources`- und `store-auth`-Einträge aus Abschnitt 2, Schritt 1 löschen, dann die Umgebungsvariable entfernen: `[Environment]::SetEnvironmentVariable('CPA_STORE_GITHUB_TOKEN', $null, 'User')`. Das Token auf GitHub widerrufen. |
| Core startet nach der Installation nicht mehr | EasyCLIProxyAPI beenden, DLL wie oben entfernen, starten. Hilft das nicht, Config aus der Sicherung zurückspielen. |

## 5. Geprüft vor dem Release

- Der Store-Client des Cores (`sdk/pluginstore`, Install-Typ `github-release`) hat das Release-Paket offline installiert (`scripts/test-store-install.ps1`). Geprüft wurden:
  - öffentlicher Abruf und privater Abruf mit Token über genau die `store-auth`-Regeln aus Abschnitt 2;
  - Abbruch ohne Token und bei manipulierter Prüfsumme;
  - die installierte DLL ist bytegleich mit dem Build.
- Der echte Abruf von GitHub mit deinem Token ist erst bei deiner Installation belegt.

## 6. Notweg: manuelle Installation

Nur wenn der Store nicht nutzbar ist. Lade aus dem Release `model-inspector_<version>_windows_amd64.zip` und `checksums.txt` herunter und entpacke das ZIP nach `$pkg`.

```powershell
$pkg = 'C:\Pfad\zum\entpackten\Paket'
# Prüfsumme des ZIP muss mit checksums.txt übereinstimmen:
(Get-FileHash 'C:\Pfad\zu\model-inspector_0.1.0_windows_amd64.zip' -Algorithm SHA256).Hash.ToLower()
```

1. EasyCLIProxyAPI beenden und prüfen, dass kein Core läuft: `Get-Process cli-proxy-api -ErrorAction SilentlyContinue` darf nichts ausgeben.
2. DLL kopieren. Der Befehl bricht ab, statt eine vorhandene Datei zu überschreiben:

   ```powershell
   $target = "$core\plugins\windows\amd64\model-inspector-v0.1.0.dll"
   if (Test-Path $target) { throw "Es gibt bereits $target - zuerst Abschnitt 4 (Plugin entfernen) befolgen." }
   Copy-Item "$pkg\model-inspector-v0.1.0.dll" $target
   ```

3. EasyCLIProxyAPI starten und unter **Plugins** `model-inspector` aktivieren. Ein neu gefundenes Plugin ist zunächst nicht aktiviert.

## 7. Bekannte Grenzen

- Die Seite bestätigt gespeicherte Werte. Ob der Core sie nach dem asynchronen Reload anwendet, ist nur im Test-Core belegt.
- In installierten Cores ohne den optionalen [auth_kind-Patch](patches/cliproxyapi-auth-kind.patch) zeigt das Inventar API-Key-Verbindungen als „Unknown“. Korrekturen für OpenAI-kompatible Provider funktionieren trotzdem.
- Claude-, Codex- und Gemini-**API-Key**-Gruppen sind noch nicht unterstützt, nur OpenAI-kompatible Provider und OAuth.
- Keine Herstellerdaten ohne exakten models.dev-Treffer beim Erstanbieter. Mehrdeutige oder ähnliche IDs bleiben Vorschläge ohne Schreibmöglichkeit.
