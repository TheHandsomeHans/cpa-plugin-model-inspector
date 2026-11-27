# CPA Model Inspector
## Technische Arbeitsanforderung für einen Coding Agent

**Dokumentversion:** 1.0 · 25.11.2026  
**Projektname:** CPA Model Inspector  
**Vorgeschlagene Repository-ID:** `cpa-plugin-model-inspector`  
**Zielsystem:** EasyCLIProxyAPI und CLIProxyAPI-Core  
**Status:** Implementierungsauftrag, kein bereits implementiertes oder getestet installierbares Plugin  
**Lizenzvorschlag:** MIT (Lizenz und Attribution übernommener Bestandteile vor Veröffentlichung prüfen)

---

## 1. Arbeitsauftrag

Entwickle ein eigenständiges, nativ integrierbares CLIProxyAPI-Plugin mit einer internen Verwaltungsoberfläche, das **alle verfügbaren Modelle aus sämtlichen API-Key- und OAuth-Verbindungen** inventarisiert, ihre effektive Konfiguration mit den CPA-Defaults, den Fähigkeiten des konkreten Upstream-Zugangs und den originalen Herstellerspezifikationen vergleicht und nachvollziehbare Korrekturen ermöglicht.

Der Nutzer soll in EasyCLIProxyAPI unter Plugins eine Seite öffnen, Provider und Modelle filtern, ein Modell auswählen und dessen Parameter nebeneinander sehen. Fehlerhafte, unvollständige, veraltete oder widersprüchliche Metadaten sollen sichtbar werden. Einzelne Felder, ein Modell oder mehrere Modelle sollen nach einer Änderungsvorschau sicher korrigiert werden können.

**Nicht verhandelbar: OAuth ist ein gleichwertiges MVP-Abnahmekriterium, kein optionales Folgefeature.** Ein Plugin, das nur `openai-compatibility`-Provider verarbeitet, erfüllt den Auftrag nicht.

Arbeite möglichst autonom. Prüfe zuerst die real installierten GUI-/Core-Versionen, die verfügbaren SDK-Schnittstellen und die tatsächlichen Konfigurationsschemas. Verwende keine erfundenen Endpunkte, keine unbelegten Metadaten und keine destruktiven Schreiboperationen. Liefere einen funktionierenden, getesteten MVP einschließlich Quellcode, Dokumentation, Build-Anleitung und installierbarem Artefakt für die Zielplattform, soweit die Build-Umgebung dies zulässt. Dokumentiere verbleibende Einschränkungen ausdrücklich.

## 2. Ausgangslage und bereits gelöstes Problem

Der Nutzer betreibt EasyCLIProxyAPI mit verschiedenen Upstream-Providern, unter anderem Nous Research. Beim GUI-Feature **Model Search** lieferte Nous Research zuvor HTTP 403 mit einer HTML-Cloudflare-Sperrseite statt JSON. Der Fehler trat über mehrere IPv4-/IPv6-Adressen auf. Folgende benutzerdefinierte Provider-Header haben das Problem in der realen Installation behoben:

```http
User-Agent: EasyCLIProxyAPI/1.0
Accept: application/json
```

Die Ursache wurde auf Header-Ebene praktisch eingegrenzt; welcher der beiden Header entscheidend war, wurde nicht isoliert verifiziert. Daraus folgt: Das Plugin muss bei API-Discovery vorhandene provider- und gegebenenfalls credential-spezifische Header sowie Proxy-Einstellungen respektieren. Es soll keine Browser-Impersonation, Sicherheits-Challenges oder Sperren umgehen. Bei anhaltendem 403 ist ein nachvollziehbarer Fehler anzuzeigen, nicht aggressiv zu retrien.

Nous-Beispiel:

```text
Base URL: https://inference-api.nousresearch.com/v1
Model endpoint: https://inference-api.nousresearch.com/v1/models
```

In EasyCLIProxyAPI läuft der Modellabruf im untersuchten `main`-Stand über `fetchModels()` in `src/services/modelService.ts` und delegiert via Management-API (`/requests/api-call`, relativ zur Management-Base-URL) an den Core. Custom Headers und Proxy-URL werden übergeben. Der normale Import übernimmt nicht sämtliche Modellmetadaten, insbesondere nicht beliebige Context- und Reasoning-Felder. Deshalb reicht ein wiederholter Model Search nicht für eine vollständige Kalibrierung.

Ein früheres, auf Nous beschränktes Python-Sync-Skript ist lediglich ein Konzeptvorläufer; die neue Lösung soll nativ, universell und OAuth-fähig sein. Keine zusätzliche Python-Laufzeit im regulären Plugin-Betrieb.

## 3. Vorhandene Projekte und technische Referenzen

### 3.1 Repositories

| Quelle | Zweck |
|---|---|
| [EasyCLIProxyAPI](https://github.com/router-for-me/EasyCLIProxyAPI) | Desktop-GUI, Provider-Editor, Plugin-Integration |
| [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) | Core, Management-API, Model Registry, Routing, OAuth, Plugin SDK |
| [CLIProxyAPI Plugins Store](https://github.com/router-for-me/CLIProxyAPI-Plugins-Store) | Plugin-Registrierung, Packaging, Beispiele |
| [CPA Model Meta Sync](https://github.com/LIEGU0317/cpa-plugin-model-meta-sync) | Potenziell wiederverwendbare API-Katalog-Synchronisierung, Diff, Backup, Konfliktprüfung; laut README MIT |
| [Models.dev](https://models.dev/) | Ergänzende strukturierte Modellreferenzdaten |
| [Models.dev JSON](https://models.dev/api.json) | Maschinenlesbarer Modellkatalog; Verfügbarkeit/Schema zur Laufzeit prüfen |
| [Hugging Face](https://huggingface.co/models) | Offizielle Model Cards, sofern Hersteller/Repository eindeutig identifizierbar |
| [Nous Models API](https://inference-api.nousresearch.com/v1/models) | Beispiel für Upstream-Discovery |

### 3.2 Relevante Quellcode-Stellen

Die vorangegangene Untersuchung bezog sich auf folgende GitHub-Stände (keine Aussage über die installierte Version): GUI `29567ead8164a00724dfdc2087f02a23895636ee`, Core `38fe929502f19f7cce03c69c19aacddf30f1ef5e`. Vor Umsetzung anhand der tatsächlich ausgecheckten Revision erneut verifizieren.

- GUI [src/services/modelService.ts](https://github.com/router-for-me/EasyCLIProxyAPI/blob/29567ead8164a00724dfdc2087f02a23895636ee/src/services/modelService.ts): `fetchModels`, `modelEndpointCandidates`, `normalizeModelList`, `mergeModelOptions`, `reconcileModelSelection`.
- GUI [src/pages/ApiAccessPage.tsx](https://github.com/router-for-me/EasyCLIProxyAPI/blob/29567ead8164a00724dfdc2087f02a23895636ee/src/pages/ApiAccessPage.tsx): Provider-Drafts, Gruppen/Keys, `providerDraftConnection`, `fetchModels`-Aufrufe, Advanced Settings und Headers.
- GUI [src/services/providerModels.ts](https://github.com/router-for-me/EasyCLIProxyAPI/blob/29567ead8164a00724dfdc2087f02a23895636ee/src/services/providerModels.ts): Normalisierung von `thinking`.
- Core [config.example.yaml](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/config.example.yaml): dokumentierte Felder, native Provider-Gruppen, OAuth-Settings.
- Core [internal/config/config_types.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/config/config_types.go): `OpenAICompatibilityModel`, OAuth-Settings, weitere typisierte Provider-Schemas.
- Core [internal/config/config.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/config/config.go): Konfigurationsstruktur und OAuth-Aliase.
- Core [internal/registry/model_registry.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/registry/model_registry.go): Modellinformationen, Fähigkeiten, ThinkingSupport.
- Core [sdk/cliproxy/auth/api_key_model_capabilities.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/sdk/cliproxy/auth/api_key_model_capabilities.go): effektive Modellfähigkeiten, credential-spezifisches Routing, Codex-OAuth-Planauflösung.
- Core [internal/api/handlers/management/model_definitions.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/api/handlers/management/model_definitions.go): statische Definitionen und Refresh.
- Core [internal/api/server_management_v8.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/api/server_management_v8.go): tatsächliche v8-Management-Routen.
- Core [docs/management-api-v8.md](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/docs/management-api-v8.md): Management-API-Dokumentation.
- Core [internal/api/server_routes.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/api/server_routes.go): öffentliche Modellrouten.
- Core [sdk/pluginapi](https://github.com/router-for-me/CLIProxyAPI/tree/main/sdk/pluginapi): Plugin-ABI und Typen; prüfen, welche UI-, Route-, Config- und Lifecycle-Hooks tatsächlich verfügbar sind.

Zusätzliche Hinweise: [CLIProxyAPI Issue #7570](https://github.com/router-for-me/CLIProxyAPI/issues/7570) beschreibt als Nebenbeobachtung einen anderen Cloudflare-Fehler bei Kimi; kein Nachweis eines identischen Bugs. [EasyCLIProxyAPI Issue #266](https://github.com/router-for-me/EasyCLIProxyAPI/issues/266) beschreibt einen Batch-Bedarf im Codex-Modellkatalog; nicht mit generellem Provider-Metadatensync gleichsetzen.

### 3.3 Bestehendes Plugin Model Meta Sync

Das README des untersuchten Standes beschreibt CPA v8, Plugin ABI 1, Schema 8, Go/CGO (`c-shared`) und Windows/Linux/macOS-Artefakte. Es nennt Release 0.4.2, enthält aber ältere 0.3.1-Beispiele. Versionsnummern und tatsächliche Store-Verfügbarkeit separat verifizieren.

Vorhandene Funktionen laut README:

- Sync aller aktivierten OpenAI-kompatiblen Provider aus deren `/v1/models`.
- Mapping von Display Name, Context Length, Input-/Output-Modalitäten und Thinking Levels.
- Preview/Dry Run, missing-only und opt-in overwrite, periodische Aktualisierung.
- Timestamped Backup, semantische Diff-Prüfung, SHA-256-Konflikterkennung, Wiederherstellung und Hot Reload.
- Provider-spezifische Fehlerbehandlung, Modellmatching und Ambiguitätsprüfung.
- Keine eigene UI laut README; kein gleichwertiger OAuth-Sync.
- Laut README keine allgemeine Konfigurations-Lese-/Schreibschnittstelle in dessen verwendeter Plugin-ABI; es schreibt deshalb die YAML-Datei direkt. Für die aktuelle ABI erneut prüfen.

**Empfehlung:** Repository und Lizenz prüfen. Sichere, getestete Komponenten übernehmen oder MIT-konform forken, falls dies tatsächlich schneller und robuster als eine Neuentwicklung ist. Kein blindes Forking, keine ungeprüften Fremdbinaries. Bestehende lockere Namensheuristiken nicht für automatische Herstellerzuordnung übernehmen. Keine automatische Parallel-Schreibkonkurrenz mit dem Originalplugin: aktive Installation erkennen und gegebenenfalls Sync-Modus koordinieren oder blockieren.

## 4. Zielarchitektur

Bevorzugt: natives Go-Plugin nach dem tatsächlichen CPA-SDK, mit eingebetteten HTML/CSS/JavaScript-Assets, lokaler authentifizierter Verwaltungsroute und einem Eintrag in der EasyCLIProxyAPI-Plugin-Navigation (sofern vom installierten SDK unterstützt). Kein zusätzlicher Port, externer Webserver oder Cloud-Dienst als reguläre Voraussetzung. Falls eine native UI in der Zielversion nicht möglich ist, dokumentiere den konkreten ABI-Blocker und implementiere die bestmögliche lokale authentifizierte UI über nachweislich unterstützte Routen; kein stiller Wechsel zu einem GUI-Fork.

```mermaid
flowchart TD
    UI[EasyCLIProxyAPI: Model Inspector UI] --> API[Lokale authentifizierte Plugin-API]
    API --> INV[Provider und Credential Inventory]
    API --> CMP[Vergleich und Validierung]
    INV --> AD[API-Key und OAuth Adapter]
    AD --> REG[CPA Registry / Management / Runtime]
    AD --> UP[Upstream-Kataloge]
    CMP --> REF[Hersteller- und Referenzkataloge]
    CMP --> CACHE[Lokaler Cache mit Provenienz]
    CMP --> DIFF[Patch- und Diff-Engine]
    DIFF --> SAFE[Validierung, Backup, Konfliktprüfung]
    SAFE --> CONF[Konfiguration und Hot Reload]
    SAFE --> AUDIT[Audit-Historie und Rollback]
```

Vorgeschlagene interne Module (an reale SDK-Struktur anpassen):

```text
plugin/
  main.go                  # ABI, Lifecycle, Plugin-Metadaten
  inventory/               # alle Provider, Accounts, Aliase, Modelle
  adapters/                # native/API/OAuth/Referenzadapter
  catalog/                 # normalisierte Metadaten + Provenienz
  matching/                # exaktes Modellmatching, Ambiguitäten
  compare/                 # SOLL/IST/Defaults, Konflikte, Empfehlungen
  config/                  # Schema, Schreibbarkeit, Patch, Backup, Rollback
  transport/               # Header, Proxy, Auth, Limits, SSRF-Schutz
  health/                  # optionale, kostenpflichtige Live-Tests
  storage/                 # Cache und Audit
  web/                     # eingebettete UI, authentifizierte Routen
  tests/                   # Fixtures und Integration
```

## 5. Inventarisierung: API und OAuth gleichwertig

### 5.1 Grundprinzip

Die Abdeckung darf nicht auf statischen Providernamen beruhen. Inventar aus Core-Konfiguration, registrierten Modell- und Auth-Channels, Management-API, Runtime-Registry und dem tatsächlich exponierten Modellkatalog aufbauen. Native Provider-Gruppen, legacy-Konfigurationspfade, generische OpenAI-kompatible Provider, OAuth/file-backed Channels und pluginbasierte Provider berücksichtigen, soweit sichtbar.

Mindestens folgende Integrationen als Test-/Abdeckungsziele prüfen, nicht als Garantie ihrer Existenz in jeder Version: OpenAI/Codex, Anthropic/Claude Code, Google/Gemini CLI, Antigravity, GitHub Copilot, Qwen, Kimi, DeepSeek, Meta/Muse, OpenRouter, Nous Research, benutzerdefinierte und künftig ergänzte Channels. Die tatsächlich verfügbare Auth-Art dynamisch erkennen. Nicht unterstützte native Channels trotzdem inventarisieren und mit einem präzisen Grund als eingeschränkt anzeigen.

Identität eines Modellzugangs:

```text
(provider/channel, auth_kind, credential_stable_id, upstream_model_id, route_alias, protocol)
```

Credential-ID nur als nicht sensitives, stabiles Pseudonym; niemals Tokens als ID. Gruppierte Ansicht pro Modell/Provider und aufklappbare Account-spezifische Varianten. Keine globale Deduplizierung allein anhand des Modellnamens. Identische Aliase können über verschiedene Provider zu unterschiedlichen Modellen oder Fähigkeiten routen. Prefixes, Aliase, Forks, Pools, Exclusions, deaktivierte Provider/Accounts und dynamische Modelllisten abbilden.

### 5.2 API-Key-Verbindungen

- Alle aktivierten und optional deaktivierten Verbindungen erfassen; gruppierte Keys und per-Key-Abweichungen beachten.
- Standardmäßig authentifizierter, read-only Modellkatalogabruf über dokumentierte Provider-API. Base-URL sauber normalisieren und versionsabhängige Pfade korrekt bilden. Kein blindes Anhängen von `/v1` an beliebige URLs.
- Configured Headers, Proxy-URL und Key-Bindung respektieren; `Accept: application/json` und ehrliche Client-Kennung als geeignete Fallbacks, ohne bestehende Werte zu überschreiben.
- Credential nur an seinen ausdrücklich konfigurierten Upstream senden. Redirects auf andere Origins mit Credentials unterbinden. Referenzkataloge grundsätzlich ohne Provider-Keys abrufen.
- Native Provider mit abweichendem Format über Adapter normalisieren. Keine Annahme, dass alle APIs dasselbe JSON-Schema besitzen.

### 5.3 OAuth-Verbindungen (P0)

OAuth ist nicht bloß ein weiterer API-Key-Provider. Der Coding Agent muss die tatsächliche Core-Implementierung für jeden installierten Channel analysieren und ausweisen:

1. Welche Accounts und ggf. Tarife/Berechtigungen verfügbar sind.
2. Welche Modelle CPA diesem Account zuordnet bzw. aktuell exponiert.
3. Wo statische oder dynamische native Modellmetadaten stammen.
4. Welche Fähigkeiten account-/plan-/region-/protokollabhängig sind.
5. Welche Modell-Alias- und Setting-Overrides der Core unterstützt und wie sie priorisiert werden.
6. Welche Felder lediglich Anzeige-/Client-Metadaten sind und welche tatsächliches Routing/Thinking-Verhalten verändern.

Bei OAuth niemals Refresh-/Access-Tokens aus Auth-Dateien extrahieren, exportieren, in UI/Cache speichern oder verändern. Bevorzugt Core-eigene, autorisierte Registry-/Discovery-Funktionen und Management-Abfragen verwenden. Kein selbst implementierter OAuth-Login, kein externer Token-Refresh und kein unautorisierter Zugriff auf private Endpunkte. Ist ein Account-spezifischer Nachweis nicht möglich, `unknown` mit Begründung ausgeben; nicht heimlich den allgemeinen Registry-Wert als Account-Limit darstellen.

Unterscheide mindestens: native Registry, registrierte Runtime-Modelle, Account-/Tarif-Entitlements, lokale Overrides, Client-Aliase und tatsächliches Routing. Ein globaler `/v1/models`-Abruf reicht nicht, weil er die Account-Zuordnung und Routing-Alternativen nicht vollständig darstellt.

Beispiele zu prüfen:

- Codex OAuth: unterschiedliche Model Registry je nach erkanntem Plan; tatsächlich zugewiesene Modelle je Credential; gleiche ID über verschiedene Accounts; native Thinking-Effort-Level; Client-Katalog vs. Upstream.
- Claude Code / Gemini CLI / Antigravity / Copilot / weitere installierte Channels: statische vs. dynamische Kataloge, Einschränkungen und mögliche OAuth-Overrides pro Channel.
- OAuth-Modell ohne Schreibschnittstelle: read-only Vergleich, konkrete Warnung, exportierbarer manueller Vorschlag nur für tatsächlich belegte Konfigurationsmöglichkeiten.

**Wichtig:** Nicht alle OAuth-Settings sind in jeder Core-Version änderbar. Read-only-Felder müssen dennoch angezeigt werden. Das Plugin darf nicht per Binary-Patch, Änderung interner Registry-Dateien oder Auth-Dateien scheinbare Schreibbarkeit herstellen. Erstelle eine Capability-Matrix pro installiertem Channel und Core-Version (inventarisierbar, accountauflösbar, Metadatenquelle, editierbare Felder, Apply-Methode, verbleibende Lücken).

### 5.4 Management-Schnittstellen als Ausgangspunkt

Im untersuchten Core-v8-Stand existieren folgende Routen relativ zu `/v8/management`:

```http
GET  /routing/model-definitions/:channel
POST /routing/model-definitions/refresh
```

Zusätzlich wurden öffentliche Modellrouten im Core gefunden:

```http
GET /v1/models
GET /v1/models/{model}
```

Dies sind Recherchebefunde, keine Garantie für jede Version. Tatsächliche Parameter, URL-Encoding für IDs mit `/`, Auth, Response-Schema und Scope prüfen. `model-definitions` kann statische Katalogdaten liefern und darf nicht als Nachweis von Account-Entitlements missverstanden werden. Auth-Inventory, registrierte Account-Modelle, Plugin-Routen und Config-CRUD anhand des installierten Core-Codes ermitteln. V7/legacy nur bei nachgewiesener Unterstützung anbieten, sonst klare Versionsmeldung.

## 6. Metadatenmodell und Vergleichslogik

### 6.1 Felder

| Parameter | Priorität | Bemerkung |
|---|---|---|
| Upstream-ID, Modellversion, Provider, Alias, Prefix, Routing-Ziel | P0 | Identität und tatsächliche Zuordnung |
| Context Window, Max Input Tokens, Max Output Tokens | P0 | Getrennt erfassen; niemals synonym behandeln |
| Reasoning/Thinking verfügbar, Effort Levels, Default, Budget min/max, zero/dynamic allowed | P0 | Native Semantik und zulässige Werte bewahren |
| Input-/Output-Modalitäten (Text, Bild, Audio, Video usw.) | P0 | Vision ist nicht dasselbe wie Bildgenerierung |
| Tool Calling, Parallel Tool Calling, Structured Output/JSON Schema | P0 | Capability und tatsächliche Protokollunterstützung trennen |
| Unterstützte API-Protokolle und Endpoints | P0 | Chat Completions, Responses, Messages usw. |
| Streaming, Prompt Caching, Modellstatus/Deprecated | P1 | Nur belegte Angaben |
| Preis Input/Output/Cache, Währung, Abrechnungseinheit, Tarif | P1 | Informativ, keine erfundene Abrechnung |
| Temperature, Top-P, Max-Token-Parameter, unterstützte Request-Parameter | P1 | Verfügbarkeit, Bereich und Default auseinanderhalten |
| Display Name, Hersteller, Release-/Versionsdatum | P1 | Nachvollziehbarkeit |
| Lokale Konfiguration, Registry-Default, effektiver Wert, Schreibbarkeit | P0 | Pro Feld und je Zielversion |

### 6.2 Fünf getrennte Sichtweisen

1. **IST:** explizit lokal gespeicherter Wert; zusätzlich effektiven Runtime-Wert zeigen, wenn er ermittelbar ist. Fehlende Einstellung bedeutet nicht zwingend fehlende Fähigkeit.
2. **CPA Default/Import:** Wert, den die installierte Version bei fehlendem Override oder beim Model Search erzeugt. Beide unterscheiden, falls Import und Runtime-Default auseinanderfallen. Aus realem Code/Registry ableiten, keine fiktiven Defaults.
3. **Provider/Account:** belegte Fähigkeiten des tatsächlichen API-Key-/OAuth-Zugangs, inklusive plan-/endpointabhängiger Begrenzungen.
4. **Hersteller:** ursprüngliche Modellversion und offizielle Spezifikation, unabhängig von der Bereitstellung des Gateways.
5. **Empfehlung:** deterministisch abgeleiteter, sicher anwendbarer Wert mit Begründung und Unsicherheitsangabe.

### 6.3 Quellen und Belegqualität

Priorität abhängig vom betrachteten Feld: nachgewiesene Capability des konkreten Zugangs > offizielle Dokumentation des konkreten Providers und Tarifs > offizielle Spezifikation des exakt identifizierten Herstellermodells > ergänzende strukturierte Referenzdaten. CPA-Default und lokale Konfiguration sind Vergleichswerte, kein unabhängiger Beleg der Upstream-Fähigkeit. Ein erfolgreicher kleiner Live-Test beweist nur die getestete Funktion, nicht ein maximal mögliches Kontextfenster.

Datenquellen:

- Lokale CPA-Registry, Konfiguration, Management-API und effektive Client-Kataloge.
- Provider-eigene, dokumentierte Modellkataloge (API und zulässige OAuth-Discovery).
- Herstellerdokumentation, offizielle Model Cards, gegebenenfalls veröffentlichte Versionsspezifikationen.
- Models.dev und offizielle Hugging-Face-Repositories als strukturierte Referenzquellen; Herkunft und Aktualität sichtbar halten.
- Manuelle verifizierte Referenzwerte mit Quellen-URL, Datum und Kommentar.

Keine LLM-Abhängigkeit und kein LLM-Tokenverbrauch für den Standardbetrieb. Automatische Webscraping-Quellen nur bei zulässigem, stabilem und dokumentiertem Zugriff; für nicht maschinenlesbare Herstellerdokumente manuelle Referenzadapter bzw. gepflegte Mapping-Dateien vorsehen. Unbekannt bleibt unbekannt.

Für jeden normalisierten Wert mindestens speichern: `value`, `state`, `source_kind`, `source_url_or_local_origin`, `retrieved_at`, `model_identity`, `scope`, `confidence`, `normalization_rule`, ggf. `raw_field_path`, `expires_at`. `state` mindestens `known`, `unknown`, `unsupported`, `not_applicable`, `conflict`, `stale`, `read_only`. Boolean `false` und numerische `0` sind nicht gleich fehlend. Rohdaten vor Speicherung von Secrets und sensitiven Accountinformationen bereinigen. Keine Zugangsdaten in Provenienz-URLs.

### 6.4 Matching

- Vorrangig exakte Upstream-ID und eindeutig dokumentierte Hersteller-ID einschließlich Version.
- Case-insensitive Matching nur dort, wo IDs nachweislich nicht case-sensitiv sind oder zur Vorschlagsbildung.
- Modell-Alias ist kein verlässlicher Beleg der Modellidentität. Aliase nur mit verifizierter Zuordnung auflösen.
- Keine automatische Gleichsetzung von `latest`, `preview`, `free`, distillierten, quantisierten, reasoning-/non-reasoning-Varianten oder unterschiedlichen Releases.
- Fuzzy-Matching ausschließlich als manueller Auswahlvorschlag; keine automatische Schreibfreigabe.
- Mehrdeutigkeit oder fehlende Identität: anzeigen, keine automatische Korrektur.

### 6.5 Deterministische Empfehlung

- Ein providerseitig belegtes niedrigeres Context-Limit hat für diesen Zugang Vorrang vor einem höheren Herstellerlimit. Nur vergleichbare semantische Größen gegeneinander begrenzen (Gesamtkontext vs. Input-Limit vs. Output-Limit).
- Ein höherer Gateway-Wert als offiziell dokumentiert ist ein Konflikt, kein Anlass zu blindem Upgrade. Abweichende Versionen/Implementierungen prüfen.
- Thinking Levels nur mit expliziter Capability und belegter Zuordnung zwischen nativer und CPA-Semantik übernehmen. Ein einzelner Default-Effort ist keine Liste zulässiger Efforts. Budget-basierte Modelle nicht willkürlich in Effort-Level umrechnen.
- Nicht alle Modelle unterstützen Reasoning. Der Core kann bei fehlender Thinking-Konfiguration Default-Level anbieten; dies muss als CPA-Default markiert werden. Prüfe für nicht-reasoningfähige Modelle die tatsächlich unterstützte explizite Negativdarstellung der jeweiligen Core-Version, statt eine leere Liste oder `none` mit unklarer Wirkung zu schreiben.
- Input- und Output-Modalitäten sowie Vision/Bildgenerierung getrennt ausweisen. Nur explizit bestätigte Modalitäten in das Ziel-Schema schreiben.
- Unbekannte, veraltete, widersprüchliche oder nicht exakt zugeordnete Metadaten niemals automatisch überschreiben. Manuelle Overrides mit Sperrflag erhalten.
- Belegte Reduktionen des Kontextfensters oder der Reasoning-Fähigkeiten können bestehende Agent-Workflows beeinträchtigen und sind vor Apply als potenziell inkompatible Änderungen hervorzuheben.

## 7. Konfigurationsschema und Schreibbarkeit

### 7.1 API-Key-Modelle

Im untersuchten v8-Schema bietet `OpenAICompatibilityModel` u. a. folgende Felder (keine pauschale Gültigkeit für alle Provider):

```yaml
# Nur Schema-Beispiel, keine realen Modellwerte.
models:
  - name: vendor/model-version
    alias: existing-alias
    display-name: Example Model
    max-context-length: 131072
    input-modalities: [text, image]
    output-modalities: [text]
    thinking:
      levels: [low, medium, high]
```

Weitere dokumentierte Felder sind z. B. `force-mapping`, `image`, `is-compat`, `use-max-completion-tokens`. Diese beeinflussen möglicherweise Routing oder Protokollübersetzung und dürfen nicht blind aus Marketing-Spezifikationen abgeleitet werden. `image` bezieht sich im Core auf Bildgenerierungs-/Edit-Endpunkte, nicht auf Bildeingabe in Chat.

Thinking kann je nach Provider auch budgetbasiert sein (`min`, `max`, `zero-allowed`, `dynamic-allowed`); zulässige Kombinationen prüfen. Die Upstream-Feldnamen können beispielsweise `context_length`, `context_window`, `modalities.input`, `modalities.output`, `supported_reasoning_levels` oder `reasoning_supported_efforts` lauten. Nur per verifizierten Adapter mappen, nicht anhand bloßer Namensähnlichkeit.

Der geprüfte `OpenAICompatibilityModel`-Typ besitzt kein allgemeines eigenes Feld für `max_output_tokens`, Preise, Temperature oder Top-P. Solche Werte anzeigen, aber keine unbekannten YAML-Keys erfinden. Neuere Versionen erneut prüfen. `max-context-length` ist insbesondere eine Metadatenüberschreibung für Clients; es erweitert nicht automatisch das echte Upstream-Kontextlimit.

### 7.2 OAuth und native Provider

Im untersuchten v8-Konfigurationsbeispiel existieren OAuth Model Settings mit Channel-, Name- und teilweise Alias-bezogenem `max-context-length`-Override. Die genaue Nesting-Struktur, erlaubte Parameter und Vorrangregeln aus dem tatsächlichen Schema ableiten. Ein Name-Override kann mehrere Aliase/Accounts betreffen; die Vorschau muss alle betroffenen Routen auflisten. Keine Schreiboperation auf OAuth-Auth-Dateien. Prüfe, ob weitere Felder über offiziell unterstützte Model Settings, native Konfigurationsgruppen oder Management-API änderbar sind. Für nicht änderbare Felder read-only plus Begründung.

### 7.3 Sicherer Schreibpfad

1. Bevorzugt offizielle Management- oder SDK-CRUD-Schnittstellen mit geeigneter Validierung verwenden.
2. Wenn die ABI keine solche Schnittstelle bietet: lokale YAML nur über versionierten, eng begrenzten Patch-Mechanismus verändern. Nicht den vollständigen Config-Text aus UI entgegennehmen. Konfigurationspfad aus vertrauenswürdiger Core-Konfiguration ermitteln, niemals aus unkontrolliertem Request.
3. Vor Änderung einen Feld-Diff, betroffene Routen, Warnungen und einen Hash/Revisionstoken ausgeben. Preview muss absolut schreibfrei sein.
4. Apply erfordert explizite Bestätigung und unveränderten Basis-Hash; bei paralleler Änderung abbrechen und neu previewen.
5. Timestamped Backup mit restriktiven Dateirechten; staged write, Parser-/Schema-Validierung und semantische Diff-Prüfung; Kommentare und unbekannte Felder soweit möglich erhalten. YAML-Anker und Mehrdokumentdateien bei nicht nachweislich sicherer Behandlung ablehnen.
6. Mit dem realen Config-Watcher kompatible Commit-Methode wählen; keine pauschale Annahme, dass atomarer Replace oder In-place-Write auf jeder Plattform Hot Reload auslöst. Concurrent writer und Unterbrechung berücksichtigen.
7. Hot Reload bzw. erforderlichen Restart klar anzeigen, anschließend effektive Werte und Core-Gesundheit verifizieren. Fehler melden, abgesicherten Rollback anbieten. Bei Rollback ebenfalls Revisionskonflikte prüfen; keine fremden Änderungen überschreiben.
8. Niemals API-Keys, OAuth-Token, Header-Werte, Provider-Basis-URLs, Auth-Dateien, Routing-Aliase, Prefixes, andere Provider oder Modell-Exclusions unbeauftragt ändern. Standardmäßig keine Modelle hinzufügen oder löschen. Optionales Modell-Hinzufügen später als separat bestätigte Funktion.
9. Backup-Retention konfigurierbar (Vorschlag 10), Backup-Dateien wegen enthaltenen Zugangsdaten nicht öffentlich verfügbar machen. Keine Secrets in Logs, UI, Export, Diff oder Audit.

## 8. UI-Anforderungen

Native interne Seite, vorzugsweise in der Plugins-Navigation. Responsive, Dark/Light Theme des Hosts, klare Tabellen, schnelle Filter und einfache Bedienung. Englisch und Deutsch sind wünschenswert; UI-Bezeichnungen können zunächst Englisch sein. Keine externen CDN-Abhängigkeiten.

### 8.1 Dashboard

- KPIs: Provider, OAuth-/API-Accounts, eindeutige Modellzugänge, geprüfte Felder, Abweichungen, unbekannte Werte, nicht schreibbare Abweichungen, letzte Aktualisierung.
- Filter: All / OAuth / API Key, Provider, Account/Tarif, Modellname/ID, Status (korrekt, abweichend, unbekannt, veraltet, Konflikt, read-only), aktiv/deaktiviert.
- Providerübersicht mit Anzahl der Modelle und abweichenden Felder, Quelle und Scanstatus.
- Search, Sortierung, Pagination bzw. Virtualisierung für große Kataloge; Modell- und Credential-Varianten aufklappbar.
- Statusfarben sparsam verwenden: korrekt grün, Abweichung gelb, belegter kritischer Konflikt rot, unbekannt/grau. Zusätzlich Text/Icon, nicht Farbe allein.

### 8.2 Modelldetail (zentrale Anforderung)

Beispiel mit vollständig simulierten Werten:

| Parameter | IST (gespeichert / effektiv) | CPA Default / Import | Provider / Account | Originalhersteller | Empfehlung |
|---|---|---|---|---|---|
| Context Window | 65.536 / 65.536 | unbekannt | 131.072 | 262.144 | 131.072 (Provider-Limit) |
| Thinking Levels | low, medium, high | low, medium, high | low, high | low, high | low, high (nur bei belegter Semantik) |
| Vision | unbekannt | unbekannt | ja | ja | Input-Modality image |
| Max Output Tokens | nicht konfigurierbar | — | 16.384 | 32.768 | read-only |
| Tool Calling | unbekannt | unbekannt | nicht verifiziert | ja | keine Änderung |

Die Tabelle soll pro Feld Quelle, Datum, Begründung, Konfidenz und Schreibbarkeit anzeigen bzw. per Klick aufklappen. Der Nutzer kann einzelne Felder auswählen und eine Empfehlung oder einen validierten manuellen Wert übernehmen. Originalherstellerwerte nicht automatisch bevorzugen, wenn der tatsächliche Zugang enger begrenzt ist. UI zeigt deutlich, ob ein Wert lokal konfiguriert, geerbt oder effektiv beobachtet wurde.

### 8.3 Interaktionen

- `Refresh inventory`: lokale Provider/Accounts/Modelle neu erfassen.
- `Refresh metadata`: externe Quellen aktualisieren; Status pro Provider und Abbruchmöglichkeit.
- `Compare`: aktuelle Werte gegen Referenzen auswerten.
- `Preview selected` / `Preview all`: Diff ohne Schreiboperation, nach Provider/Account gruppiert; nur schreibbare, belegte Änderungen vorauswählen.
- `Apply selected`: explizite Bestätigung; riskante Änderungen einzeln kenntlich machen.
- `Rollback`: auswählbare Historie mit Diff und Konfliktprüfung.
- `Export report`: CSV/JSON ohne Secrets, inklusive Quellen und Status. Optional Markdown-Report.
- `Manual override`: Wert, Quelle, Kommentar und Lock gegen Auto-Sync.
- `Auto Scan`: optionales Intervall (z. B. 24 h), standardmäßig deaktiviert oder rein lesend; Auto-Apply nur gesondert opt-in, niemals P0-Voraussetzung.
- Optional `Health Check`: einzelne explizit autorisierte Inference-Tests, mögliche Kosten/Quota vor Ausführung transparent machen. Kein automatisches Senden von Prompts bei Refresh oder Start.

## 9. Plugin-API (Vorschlag, tatsächlichen SDK-Routenpräfix verwenden)

Alle Routen müssen über die native Management-Authentifizierung oder eine nachweislich gleichwertige lokale Authentifizierung geschützt sein. Keine öffentliche Konfigurations- oder Secret-API. Die folgenden Namen sind Designvorschläge, keine Behauptung vorhandener Host-Endpunkte.

| Methode | Relative Plugin-Route | Zweck |
|---|---|---|
| GET | `/inspector/status` | Versions-, Feature-, Cache- und Scanstatus |
| GET | `/inspector/providers` | Inventar ohne Secrets |
| GET | `/inspector/models` | Filterbare/paginierte Modellzugänge |
| GET | `/inspector/models/{opaque_id}` | Feldvergleich und Provenienz |
| POST | `/inspector/refresh` | Lesender Refresh für ausgewählten Scope |
| POST | `/inspector/preview` | Patch berechnen, Revisions-ID liefern |
| POST | `/inspector/apply` | Ausgewählte verifizierte Änderungen mit Preview-ID |
| GET | `/inspector/history` | Sanitized Audit-Historie |
| POST | `/inspector/rollback` | Geprüfte Rücknahme |
| GET | `/inspector/export` | Sanitized Report |
| POST | `/inspector/health-check` | Optionale kostenrelevante Tests (P1) |

Kein beliebiger HTTP-Request-Proxy, kein offener Datei-Lese-/Schreibendpunkt. Backend validiert sämtliche Eingaben; UI ist keine Sicherheitsgrenze. Schutz vor CSRF bei schreibenden Requests, XSS durch untrusted Model Cards/Provider-Strings, SSRF und Redirect-/Credential-Leaks; sichere Content Security Policy entsprechend Host-Integration. Zugriffe ausschließlich auf konfigurierten Provider-Ursprung und explizit zugelassene Referenzquellen. Beabsichtigte lokale/LAN-Upstreams müssen konfigurierbar bleiben, aber nicht aus untrusted Katalogdaten neu adressierbar sein.

## 10. Caching, Robustheit und Betrieb

- Lokaler Cache ohne Credentials, optional SQLite oder einfache versionierte JSON-Dateien; Entscheidung nach SDK-/CGO-Abhängigkeiten und Zielplattform. Cache-Schema migrierbar.
- Vorschlag: TTL 24 h, konfigurierbar; letzte valide Daten bei Ausfall beibehalten, als stale markieren. Fehler pro Provider/Account isolieren. Keine leere/fehlerhafte Antwort als Anlass zum Löschen bestehender Daten verwenden.
- Netzwerk-Time-outs, beschränkte Parallelität, Response-Größenlimits, Rate Limits und begrenzte Backoffs bei 429/5xx; `Retry-After` beachten. 401/403 nicht endlos retrien. Auth-/Proxy-/Header-Fehler präzise unterscheiden; HTML-Fehler nicht als JSON verarbeiten.
- Initialer Scan nur nach Nutzeraktion oder konfigurierbarem read-only Startup; keine Auto-Apply-Überraschungen. Alle Tasks auf Shutdown/Plugin-Unload sauber beenden; keine unkontrollierten Hintergrundgoroutines.
- Bei Provider-/Core-Konfigurationsänderungen Cache und Preview-IDs entsprechend invalidieren.
- Diagnose ohne Secrets (Providername, Fehlerklasse, Statuscode, ggf. Ray-ID, Zeitstempel). Kein vollständiger HTML-Fehlerdump in der UI nötig.

## 11. Implementierungsphasen

### Phase 0 – Recon und Machbarkeitsnachweis

- Installierte EasyCLIProxyAPI-/Core-Version, Betriebssystem, Architektur, ABI, tatsächliches Config-Layout, Plugin-UI-Mechanismus ermitteln. Nutzer ist wahrscheinlich Windows-Anwender; Windows amd64 als erste Zielplattform, sofern Umgebung bestätigt. Keine Versionsnummern erfinden.
- Beispielplugin mit eigener UI/Management-Route aus dem Store untersuchen; minimalen Plugin-Load und authentifizierten UI-Zugriff nachweisen.
- Realen OAuth-Inventar- und Setting-Support pro Channel dokumentieren, einschließlich Account-/Planauflösung und read-only Grenzen. API-Provider-Gruppen, Legacy-Layout und v8 unterscheiden.
- Bestehendes Model Meta Sync prüfen, Wiederverwendungsentscheidung inklusive Lizenz und konkreten Komponenten dokumentieren.
- Ergebnis: `RECON.md` mit Versionen, geprüften APIs, Capability-Matrix, offenen Punkten und Architekturentscheidung. Keine stillschweigende Beschränkung auf API-Key-Provider.

### Phase 1 – Read-only MVP

- Inventar für alle konfigurierten API- und OAuth-Provider; Modellidentitäten, Accountvarianten, Aliase, effektive Routen.
- Adapter für CPA-Registry, generische OpenAI-kompatible Kataloge und installierte native OAuth-Channels.
- Models.dev / Hersteller-Referenzadapter und manuelle Quellenwerte.
- Normalisierung, exaktes Matching, Quellenstatus, deterministischer Vergleich.
- Native UI: Dashboard, Filter, Modellliste, Modellvergleich, Refresh, Export.
- Test gegen Fixtures und einen realen Core mit mindestens je einem API-Key- und OAuth-Channel (falls keine echten Credentials zugänglich: zusätzlich realen Core mit simulierten Daten und klarer Resttestliste; nicht als vollständigen Live-Nachweis ausgeben).

### Phase 2 – Safe Apply MVP

- Schreibbarkeitsmatrix aus Version/Schema; API- und OAuth-Patches für nachweislich unterstützte Felder.
- Dry Run, Diff, bestätigtes Apply, Backup, Konflikterkennung, Validierung, Hot Reload, Rollback, Audit.
- Mehrfachauswahl und Batch-Änderung; keine automatischen Änderungen unsicherer Felder.
- Nachweis, dass Accounts, Auth-Dateien, Aliase und andere Provider unverändert bleiben.

### Phase 3 – Härtung und Packaging

- Fehlerfälle, Security-Tests, OAuth-Varianten, große Kataloge, parallele Konfigurationsänderungen, Restart/Unload.
- Windows amd64 DLL, Store-kompatibles ZIP und SHA-256-Prüfsummen; Linux amd64/arm64 und macOS arm64 nach realer Build-/Load-Verifikation. macOS Intel nicht versprechen, solange bekannte Host/CGO-Kompatibilitätsprobleme nicht überprüft und gelöst sind.
- CI für Formatierung, Tests, Build und nach Möglichkeit realen Core-Smoke-Test. Releaseversion und ABI-Kompatibilität dokumentieren; keine Veröffentlichung ohne Nutzerauftrag.

### P1 / nach MVP

Periodischer Read-only Scan, optionaler Safe Auto-Apply, erweiterte Health Checks, Konfigurationshistorie mit Trends, weitere Herstelleradapter und zusätzliche Sprachen. Einfache Core- und Provider-Updates dürfen keine manuelle Neupflege sämtlicher Modellparameter erfordern.

## 12. Testplan und verbindliche Abnahmekriterien

| ID | Test / Abnahmekriterium |
|---|---|
| A01 | Das Plugin lädt im angegebenen realen Core/OS/ABI und die interne UI ist aus EasyCLIProxyAPI erreichbar oder die konkret unterstützte lokale Alternative ist dokumentiert und getestet. |
| A02 | Alle im Test-Core konfigurierten Provider/Channels erscheinen, darunter API-Key und OAuth; unbekannte oder nicht unterstützte Channels werden nicht still übersprungen. |
| A03 | Mehrere Accounts desselben OAuth-Providers werden getrennt dargestellt; unterschiedliche Tarife und nicht nachweisbare Account-Capabilities bleiben unterscheidbar. |
| A04 | Ein Modell mit Alias/Prefix und mehreren Routing-Zielen kann pro Ziel aufgelöst werden; keine Vermischung gleichnamiger Modelle. |
| A05 | Nous-Discovery respektiert die funktionierenden Custom Headers sowie konfigurierte Proxy-Einstellungen; ein Mock-Server prüft diese explizit. |
| A06 | Fehlende, fehlerhafte, HTML-, 401-, 403-, 429-, 5xx- und Timeout-Antworten ändern keine Konfiguration und blockieren nicht alle anderen Provider. |
| A07 | Detailansicht zeigt IST, CPA Default/Import, Upstream/Account, Hersteller, Empfehlung sowie Quelle, Datum, Konflikte und Schreibbarkeit pro Feld. |
| A08 | Kontext-, Input- und Output-Limit werden nicht verwechselt; unbekannte Werte und Thinking-Defaults werden nicht erfunden. |
| A09 | Gleichnamige, mehrdeutige oder unterschiedliche Modellversionen werden nicht automatisch zusammengeführt. |
| A10 | API-Key-Konfigurationsänderung für mindestens ein dokumentiertes Feld wird nach Preview/Bestätigung sicher geschrieben und der effektive Wert nach Reload geprüft. |
| A11 | OAuth-Konfigurationsänderung für mindestens ein vom installierten Core tatsächlich unterstütztes Feld wird nach Preview/Bestätigung geschrieben und verifiziert. Nicht überschreibbare Felder sind read-only mit Grund. |
| A12 | Einzel- und Batch-Preview verändern keine Bytes der Originalkonfiguration; Apply berücksichtigt nur explizit ausgewählte, zulässige Felder. |
| A13 | Backup, Revisionskonflikt, semantische Diff-Prüfung, Validierung und Rollback sind automatisiert getestet. |
| A14 | Auth-Dateien und Credentials bleiben unverändert, keine Secrets erscheinen in API, Logs, Browser, Cache, Export oder Audit. |
| A15 | Unauthentifizierte Zugriffe, XSS-Fixtures, CSRF, unerlaubte Cross-Origin-Redirects und SSRF-Versuche werden abgewehrt. |
| A16 | Wiederholter Refresh/Apply gleicher Metadaten ist idempotent; bestehende manuelle Locks bleiben erhalten. |
| A17 | Mindestens 500 Modellzugänge sind mit Filter und Suche sinnvoll bedienbar; Performance messen und dokumentieren. |
| A18 | Regulärer Refresh erzeugt keine Inference-Aufrufe und benötigt keine kostenpflichtigen LLM-Tokens. |
| A19 | Installierbares Zielplattform-Artefakt, Prüfsumme, Build-/Install-/Uninstall-/Rollback-Anleitung sowie Testergebnisse liegen vor. |
| A20 | Read-only Grenzen pro Core-Version und Channel sind ausdrücklich dokumentiert; vollständiger OAuth-Support darf nicht behauptet werden, wenn Accounts, Routing oder unterstützte Overrides nicht nachgewiesen wurden. |

Empfohlene Fixtures: Nous/OpenAI-kompatibler Katalog mit reichhaltigen Metadaten; spärlicher OpenAI-Katalog; nicht-reasoningfähiges Modell; budgetbasiertes Reasoning; widersprüchliche Hersteller-/Gateway-Limits; gleicher Alias über mehrere Provider; OAuth-Codex mit zwei unterschiedlichen Plänen; weiterer OAuth-Channel mit statischer oder dynamischer Registry; disabled credential; fehlerhafte Antwort; konkurrierende YAML-Änderung; YAML-Anker; nicht unterstützte Schema-Version.

## 13. Erwartete Deliverables

- Vollständiges Repository mit sauber strukturiertem, kommentiertem Quellcode und reproduzierbaren Builds.
- `README.md`: Funktionen, unterstützte Versionen, Screenshots, Installation, Konfiguration, Update, Deinstallation, Problembehandlung.
- `RECON.md`: konkrete technische Erkenntnisse, tatsächliche Versionsstände, ABI, Management-API, Channel- und Feld-Capability-Matrix.
- `ARCHITECTURE.md`: Datenfluss, Provenienz, Matching, Mapping, Security und Schreibpfad.
- `TEST_REPORT.md`: Testbefehle, reproduzierbare Ergebnisse, Live- vs. Mock-Tests, bekannte Einschränkungen, offene Abnahmekriterien.
- `CHANGELOG.md`, Lizenz, Fremdcode-Attribution, CI-Konfiguration und Build-Skripte.
- Installierbares Plugin-Artefakt für bestätigte Zielplattform; Store-Paket und SHA-256-Checksum, falls technisch möglich. Keine Platzhalter-Binaries und keine behaupteten erfolgreichen Builds ohne Testnachweis.
- Beispielkonfiguration ohne Secrets, Test-Fixtures und eine Anleitung zum sicheren ersten Dry Run.

## 14. Entscheidungen und offene Punkte

- Tatsächlich installierte GUI-/Core-Version, Ziel-OS/Architektur und Config-Pfad wurden im Gespräch nicht angegeben. Phase 0 muss dies ermitteln. Der untersuchte Repository-Stand dient nur als Ausgangspunkt.
- Go/CGO, eingebettetes Web-Frontend, kein zusätzlicher Port, MIT und Windows-amd64-first sind Architekturvorschläge, keine bereits bestätigten Implementierungsentscheidungen.
- Die genaue Möglichkeit einer nativen Plugin-Seite muss gegen die reale GUI/Core-ABI verifiziert werden. Keine Annahme, dass jedes Plugin automatisch eine eigene Sidebar-Seite registrieren kann.
- Vollständige automatische Herstellerdaten für jedes beliebige Modell sind nicht garantiert. Fehlende Quellen sind als unbekannt auszuweisen. Keine KI-generierten Ersatzwerte.
- Vollständige Inventarisierung ist Pflicht. Vollständige Schreibbarkeit aller Felder ist wegen Core-Schema und OAuth-Provider-Grenzen nicht garantiert. Die UI muss diese Unterscheidung transparent machen.
- Entscheide über Fork vs. Eigenentwicklung nach Quellcode- und Lizenzprüfung. Vermeide eine parallele zweite, unkoordinierte Konfigurations-Synchronisierung.
- Kein direkter produktiver Config-Apply durch den Coding Agent ohne explizite Freigabe des Nutzers; Entwicklung und Tests auf Kopien/Sandbox durchführen. Keine Secrets ins Repository committen.

## 15. Definition of Done

Ein Nutzer kann die interne Model-Inspector-Seite öffnen, zwischen API-Key- und OAuth-Providern wechseln, einen konkreten Modellzugang auswählen, IST, CPA-Defaults, Provider-/Account-Werte und originalen Hersteller nebeneinander vergleichen, die begründete Empfehlung nachvollziehen und nach einer sicheren Vorschau einzelne oder mehrere tatsächlich schreibbare Parameter korrigieren. Änderungen sind verifiziert, reversibel und ohne Beschädigung bestehender Zugänge oder anderer Provider. Unbekannte, nicht verifizierte oder nicht editierbare Werte werden ehrlich angezeigt. Das Plugin funktioniert ohne zusätzliche LLM-Tokens im normalen Betrieb.

**Coding Agent: Beginne mit Phase 0 und arbeite bis zu einem nachweislich funktionsfähigen MVP. Gib nicht nur eine Architektur oder eine UI-Demo ab. OAuth-Abdeckung, sichere Konfigurationsänderungen und ein überprüfbarer Build sind Kernbestandteile des Auftrags.**
