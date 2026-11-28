# CPA Model Inspector
## Technical requirements for a coding agent

**Document version:** 1.0 · 25 Nov 2026 (translated to English on 28 Nov 2026)  
**Project name:** CPA Model Inspector  
**Proposed repository ID:** `cpa-plugin-model-inspector`  
**Target system:** EasyCLIProxyAPI and the CLIProxyAPI core  
**Status:** implementation brief, not an existing or tested plugin  
**Proposed license:** MIT (check license and attribution of reused parts before publishing)

---

## 1. Assignment

Build a standalone, natively integrated CLIProxyAPI plugin with an internal management UI. It must:
- inventory **all available models from every API-key and OAuth connection**;
- compare their effective configuration with the CPA defaults, with the capabilities of the actual upstream access, and with the original vendor specifications;
- allow traceable corrections.

The user opens a page under Plugins in EasyCLIProxyAPI, filters providers and models, selects a model and sees its parameters side by side. Wrong, incomplete, outdated or contradictory metadata must become visible. Single fields, one model or several models can be corrected safely after a change preview.

**Non-negotiable: OAuth is an equal MVP acceptance criterion, not an optional follow-up.** A plugin that only handles `openai-compatibility` providers does not fulfil the assignment.

Work as autonomously as possible.
- First check the actually installed GUI and core versions, the available SDK interfaces and the real config schemas.
- Use no invented endpoints, no unproven metadata and no destructive writes.
- Deliver a working, tested MVP with source, documentation, build guide and an installable artifact for the target platform, as far as the build environment allows.
- Document remaining limits explicitly.

## 2. Background and the problem already solved

The user runs EasyCLIProxyAPI with several upstream providers, among them Nous Research. With the GUI feature **Model Search**, Nous Research used to answer HTTP 403 with a Cloudflare HTML block page instead of JSON, across several IPv4/IPv6 addresses. These custom provider headers fixed it in the real installation:

```http
User-Agent: EasyCLIProxyAPI/1.0
Accept: application/json
```

The cause was narrowed down to the header level in practice; which of the two headers mattered was not isolated. Consequences:
- During API discovery, the plugin must respect existing provider-specific (and, if present, credential-specific) headers and proxy settings.
- It must not impersonate a browser or bypass security challenges or blocks.
- On a persistent 403 it shows a traceable error and does not retry aggressively.

Nous example:

```text
Base URL: https://inference-api.nousresearch.com/v1
Model endpoint: https://inference-api.nousresearch.com/v1/models
```

In the examined `main` branch of EasyCLIProxyAPI, model fetching runs through `fetchModels()` in `src/services/modelService.ts`. It delegates to the core via the management API (`/requests/api-call`, relative to the management base URL) and passes custom headers and the proxy URL. The normal import does not take over all model metadata, in particular not arbitrary context and reasoning fields. Repeating Model Search is therefore not enough for a full calibration.

An earlier Python sync script limited to Nous is only a conceptual predecessor. The new solution must be native, universal and OAuth-capable, with no extra Python runtime in regular plugin operation.

## 3. Existing projects and technical references

### 3.1 Repositories

| Source | Purpose |
|---|---|
| [EasyCLIProxyAPI](https://github.com/router-for-me/EasyCLIProxyAPI) | Desktop GUI, provider editor, plugin integration |
| [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) | Core, management API, model registry, routing, OAuth, plugin SDK |
| [CLIProxyAPI Plugins Store](https://github.com/router-for-me/CLIProxyAPI-Plugins-Store) | Plugin registration, packaging, examples |
| [CPA Model Meta Sync](https://github.com/LIEGU0317/cpa-plugin-model-meta-sync) | Possibly reusable API catalog sync, diff, backup, conflict check; MIT per README |
| [Models.dev](https://models.dev/) | Supplementary structured model reference data |
| [Models.dev JSON](https://models.dev/api.json) | Machine-readable model catalog; check availability and schema at runtime |
| [Hugging Face](https://huggingface.co/models) | Official model cards, if vendor and repository are clearly identifiable |
| [Nous Models API](https://inference-api.nousresearch.com/v1/models) | Example of upstream discovery |

### 3.2 Relevant source locations

The earlier analysis used these GitHub revisions (no statement about the installed version): GUI `29567ead8164a00724dfdc2087f02a23895636ee`, core `38fe929502f19f7cce03c69c19aacddf30f1ef5e`. Re-verify against the revision actually checked out.

- GUI [src/services/modelService.ts](https://github.com/router-for-me/EasyCLIProxyAPI/blob/29567ead8164a00724dfdc2087f02a23895636ee/src/services/modelService.ts): `fetchModels`, `modelEndpointCandidates`, `normalizeModelList`, `mergeModelOptions`, `reconcileModelSelection`.
- GUI [src/pages/ApiAccessPage.tsx](https://github.com/router-for-me/EasyCLIProxyAPI/blob/29567ead8164a00724dfdc2087f02a23895636ee/src/pages/ApiAccessPage.tsx): provider drafts, groups/keys, `providerDraftConnection`, `fetchModels` calls, advanced settings and headers.
- GUI [src/services/providerModels.ts](https://github.com/router-for-me/EasyCLIProxyAPI/blob/29567ead8164a00724dfdc2087f02a23895636ee/src/services/providerModels.ts): normalization of `thinking`.
- Core [config.example.yaml](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/config.example.yaml): documented fields, native provider groups, OAuth settings.
- Core [internal/config/config_types.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/config/config_types.go): `OpenAICompatibilityModel`, OAuth settings, other typed provider schemas.
- Core [internal/config/config.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/config/config.go): config structure and OAuth aliases.
- Core [internal/registry/model_registry.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/registry/model_registry.go): model info, capabilities, ThinkingSupport.
- Core [sdk/cliproxy/auth/api_key_model_capabilities.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/sdk/cliproxy/auth/api_key_model_capabilities.go): effective model capabilities, credential-specific routing, Codex OAuth plan resolution.
- Core [internal/api/handlers/management/model_definitions.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/api/handlers/management/model_definitions.go): static definitions and refresh.
- Core [internal/api/server_management_v8.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/api/server_management_v8.go): actual v8 management routes.
- Core [docs/management-api-v8.md](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/docs/management-api-v8.md): management API docs.
- Core [internal/api/server_routes.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/api/server_routes.go): public model routes.
- Core [sdk/pluginapi](https://github.com/router-for-me/CLIProxyAPI/tree/main/sdk/pluginapi): plugin ABI and types; check which UI, route, config and lifecycle hooks really exist.

Further notes:
- [CLIProxyAPI issue #7570](https://github.com/router-for-me/CLIProxyAPI/issues/7570) mentions a different Cloudflare error with Kimi in passing; it does not prove an identical bug.
- [EasyCLIProxyAPI issue #266](https://github.com/router-for-me/EasyCLIProxyAPI/issues/266) describes a batch need in the Codex model catalog; do not equate it with general provider metadata sync.

### 3.3 Existing plugin Model Meta Sync

The README of the examined revision describes CPA v8, plugin ABI 1, schema 8, Go/CGO (`c-shared`) and Windows/Linux/macOS artifacts. It names release 0.4.2 but contains older 0.3.1 examples. Verify version numbers and store availability separately.

Features according to its README:

- Sync of all enabled OpenAI-compatible providers from their `/v1/models`.
- Mapping of display name, context length, input/output modalities and thinking levels.
- Preview/dry run, missing-only and opt-in overwrite, periodic refresh.
- Timestamped backup, semantic diff check, SHA-256 conflict detection, restore and hot reload.
- Provider-specific error handling, model matching and ambiguity checks.
- No own UI per README; no equivalent OAuth sync.
- Per README, its plugin ABI has no general config read/write interface, so it writes the YAML file directly. Re-check for the current ABI.

**Recommendation:**
- Check repository and license. Reuse safe, tested components or fork in an MIT-compliant way, if that is actually faster and more robust than new development.
- Do not fork blindly, and use no unchecked third-party binaries.
- Do not reuse loose name heuristics for automatic vendor matching.
- Avoid concurrent automatic writes with the original plugin: detect an active installation and coordinate or block its sync mode.

## 4. Target architecture

Preferred: a native Go plugin following the real CPA SDK, with embedded HTML/CSS/JavaScript assets, a local authenticated management route, and an entry in the EasyCLIProxyAPI plugin navigation (if the installed SDK supports it). No extra port, external web server or cloud service as a regular requirement. If a native UI is impossible in the target version, document the concrete ABI blocker and build the best possible local authenticated UI over routes proven to be supported. Do not silently switch to a GUI fork.

```mermaid
flowchart TD
    UI[EasyCLIProxyAPI: Model Inspector UI] --> API[Local authenticated plugin API]
    API --> INV[Provider and credential inventory]
    API --> CMP[Comparison and validation]
    INV --> AD[API-key and OAuth adapters]
    AD --> REG[CPA registry / management / runtime]
    AD --> UP[Upstream catalogs]
    CMP --> REF[Vendor and reference catalogs]
    CMP --> CACHE[Local cache with provenance]
    CMP --> DIFF[Patch and diff engine]
    DIFF --> SAFE[Validation, backup, conflict check]
    SAFE --> CONF[Configuration and hot reload]
    SAFE --> AUDIT[Audit history and rollback]
```

Proposed internal modules (adapt to the real SDK structure):

```text
plugin/
  main.go                  # ABI, lifecycle, plugin metadata
  inventory/               # all providers, accounts, aliases, models
  adapters/                # native/API/OAuth/reference adapters
  catalog/                 # normalized metadata + provenance
  matching/                # exact model matching, ambiguities
  compare/                 # target/actual/defaults, conflicts, recommendations
  config/                  # schema, writability, patch, backup, rollback
  transport/               # headers, proxy, auth, limits, SSRF protection
  health/                  # optional, paid live tests
  storage/                 # cache and audit
  web/                     # embedded UI, authenticated routes
  tests/                   # fixtures and integration
```

## 5. Inventory: API and OAuth on equal footing

### 5.1 Principle

Coverage must not rely on static provider names. Build the inventory from the core config, registered model and auth channels, the management API, the runtime registry and the actually exposed model catalog. Cover native provider groups, legacy config paths, generic OpenAI-compatible providers, OAuth/file-backed channels and plugin-based providers, as far as they are visible.

At least these integrations are test and coverage targets, not a guarantee that they exist in every version: OpenAI/Codex, Anthropic/Claude Code, Google/Gemini CLI, Antigravity, GitHub Copilot, Qwen, Kimi, DeepSeek, Meta/Muse, OpenRouter, Nous Research, and custom or future channels. Detect the available auth kind dynamically. Unsupported native channels are still inventoried and shown as limited, with a precise reason.

Identity of a model access:

```text
(provider/channel, auth_kind, credential_stable_id, upstream_model_id, route_alias, protocol)
```

- Use a credential ID only as a non-sensitive, stable pseudonym; never a token.
- Group the view per model/provider, with expandable account-specific variants.
- Never deduplicate globally by model name alone. Identical aliases can route to different models or capabilities across providers.
- Represent prefixes, aliases, forks, pools, exclusions, disabled providers/accounts and dynamic model lists.

### 5.2 API-key connections

- Cover all enabled and optionally disabled connections; respect grouped keys and per-key deviations.
- By default, fetch the model catalog read-only and authenticated through the documented provider API. Normalize the base URL cleanly and build version-dependent paths correctly. Never blindly append `/v1`.
- Respect configured headers, proxy URL and key binding. `Accept: application/json` and an honest client identifier are fallbacks; never overwrite existing values.
- Send a credential only to its explicitly configured upstream. Block redirects to other origins while credentials are attached. Fetch reference catalogs without provider keys.
- Normalize native providers with different formats through adapters. Do not assume one JSON schema for all APIs.

### 5.3 OAuth connections (P0)

OAuth is not just another API-key provider. For every installed channel, analyze and report the actual core implementation:

1. Which accounts, and possibly plans or entitlements, are available.
2. Which models CPA assigns to the account or currently exposes.
3. Where static or dynamic native model metadata comes from.
4. Which capabilities depend on account, plan, region or protocol.
5. Which model alias and setting overrides the core supports, and how they are prioritized.
6. Which fields are display/client metadata only, and which change actual routing or thinking behavior.

For OAuth:
- Never extract, export, cache, display or change refresh or access tokens from auth files.
- Prefer the core's own authorized registry and discovery functions and management queries.
- No own OAuth login, no external token refresh, and no unauthorized access to private endpoints.
- If an account-specific proof is impossible, report `unknown` with a reason. Never silently present the general registry value as an account limit.

Distinguish at least: native registry, registered runtime models, account/plan entitlements, local overrides, client aliases and actual routing. A global `/v1/models` call is not enough, because it does not fully show account assignment and routing alternatives.

Examples to check:

- Codex OAuth: a different model registry depending on the detected plan; models actually assigned per credential; the same ID across accounts; native thinking effort levels; client catalog vs. upstream.
- Claude Code / Gemini CLI / Antigravity / Copilot / other installed channels: static vs. dynamic catalogs, limits and possible OAuth overrides per channel.
- An OAuth model without a write interface: read-only comparison, a concrete warning, and an exportable manual suggestion only for config options that are proven to exist.

**Important:** not every OAuth setting is writable in every core version. Read-only fields must still be shown.
- The plugin must not fake writability by binary patches or by changing internal registry files or auth files.
- Create a capability matrix per installed channel and core version: inventoriable, account-resolvable, metadata source, editable fields, apply method, remaining gaps.

### 5.4 Management interfaces as a starting point

In the examined core v8, these routes exist relative to `/v8/management`:

```http
GET  /routing/model-definitions/:channel
POST /routing/model-definitions/refresh
```

Public model routes in the core:

```http
GET /v1/models
GET /v1/models/{model}
```

These are research findings, not guarantees for every version.
- Check the real parameters, URL encoding for IDs containing `/`, auth, response schema and scope.
- `model-definitions` can return static catalog data; it is no proof of account entitlements.
- Determine the auth inventory, registered account models, plugin routes and config CRUD from the installed core code.
- Offer v7/legacy only where support is proven; otherwise show a clear version message.

## 6. Metadata model and comparison logic

### 6.1 Fields

| Parameter | Priority | Note |
|---|---|---|
| Upstream ID, model version, provider, alias, prefix, routing target | P0 | Identity and actual assignment |
| Context window, max input tokens, max output tokens | P0 | Record separately; never treat as synonyms |
| Reasoning/thinking available, effort levels, default, budget min/max, zero/dynamic allowed | P0 | Keep native semantics and allowed values |
| Input/output modalities (text, image, audio, video, …) | P0 | Vision is not image generation |
| Tool calling, parallel tool calling, structured output/JSON schema | P0 | Separate capability from actual protocol support |
| Supported API protocols and endpoints | P0 | Chat Completions, Responses, Messages, … |
| Streaming, prompt caching, model status/deprecation | P1 | Only proven statements |
| Price input/output/cache, currency, billing unit, plan | P1 | Informational; no invented billing |
| Temperature, top-p, max-token parameters, supported request parameters | P1 | Keep availability, range and default apart |
| Display name, vendor, release/version date | P1 | Traceability |
| Local configuration, registry default, effective value, writability | P0 | Per field and target version |

### 6.2 Five separate views

1. **Current:** the value stored locally; also show the effective runtime value if it can be determined. A missing setting does not necessarily mean a missing capability.
2. **CPA default/import:** the value the installed version produces without an override or during Model Search. Distinguish both if import and runtime default differ. Derive from real code or registry; no invented defaults.
3. **Provider/account:** proven capabilities of the actual API-key or OAuth access, including plan- or endpoint-dependent limits.
4. **Vendor:** the original model version and official specification, independent of the gateway.
5. **Recommendation:** a deterministically derived, safely applicable value with reasoning and an uncertainty statement.

### 6.3 Sources and quality of evidence

Priority depends on the field: proven capability of the concrete access > official documentation of the concrete provider and plan > official specification of the exactly identified vendor model > supplementary structured reference data. CPA defaults and local configuration are comparison values, not independent proof of upstream capability. A successful small live test proves only the tested function, not a maximum context window.

Data sources:

- Local CPA registry, configuration, management API and effective client catalogs.
- Provider-owned, documented model catalogs (API and permitted OAuth discovery).
- Vendor documentation, official model cards, published version specifications.
- Models.dev and official Hugging Face repositories as structured references; keep origin and freshness visible.
- Manually verified reference values with source URL, date and comment.

No LLM dependency and no LLM token use in standard operation. Automatic web scraping only with permitted, stable and documented access. For vendor documents that are not machine-readable, plan manual reference adapters or maintained mapping files. Unknown stays unknown.

For every normalized value, store at least:
- `value`, `state`, `source_kind`, `source_url_or_local_origin`, `retrieved_at`, `model_identity`, `scope`, `confidence`, `normalization_rule`, and where applicable `raw_field_path` and `expires_at`.
- `state` takes at least: `known`, `unknown`, `unsupported`, `not_applicable`, `conflict`, `stale`, `read_only`.

Rules:
- Boolean `false` and numeric `0` are not the same as missing.
- Strip secrets and sensitive account information from raw data before storing it.
- No credentials in provenance URLs.

### 6.4 Matching

- Prefer the exact upstream ID and an unambiguously documented vendor ID, including version.
- Case-insensitive matching only where IDs are proven not to be case-sensitive, or for building suggestions.
- A model alias is no reliable proof of model identity. Resolve aliases only with a verified mapping.
- Never automatically equate `latest`, `preview`, `free`, distilled, quantized, reasoning/non-reasoning variants or different releases.
- Fuzzy matching only as a manual suggestion; never an automatic write permission.
- Ambiguity or missing identity: show it, no automatic correction.

### 6.5 Deterministic recommendation

- A lower context limit proven by the provider takes precedence for that access over a higher vendor limit. Only compare semantically equal quantities (total context vs. input limit vs. output limit).
- A gateway value higher than officially documented is a conflict, not a reason for a blind upgrade. Check for different versions or implementations.
- Adopt thinking levels only with an explicit capability and a proven mapping between native and CPA semantics. A single default effort is not a list of allowed efforts. Do not convert budget-based models into effort levels arbitrarily.
- Not all models support reasoning. The core may offer default levels when thinking is not configured; mark these as CPA defaults. For non-reasoning models, check the explicit negative representation the core version actually supports instead of writing an empty list or `none` with unclear effect.
- Report input and output modalities, vision and image generation separately. Write only explicitly confirmed modalities into the target schema.
- Never overwrite unknown, outdated, contradictory or inexactly matched metadata automatically. Keep manual overrides with a lock flag.
- Proven reductions of the context window or reasoning capabilities can break existing agent workflows; highlight them as potentially incompatible before apply.

## 7. Config schema and writability

### 7.1 API-key models

In the examined v8 schema, `OpenAICompatibilityModel` has, among others, these fields (not valid for all providers):

```yaml
# Schema example only, no real model values.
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

Other documented fields include `force-mapping`, `image`, `is-compat` and `use-max-completion-tokens`. They may affect routing or protocol translation and must not be derived blindly from marketing specifications. In the core, `image` refers to image generation/edit endpoints, not to image input in chat.

Thinking can also be budget-based depending on the provider (`min`, `max`, `zero-allowed`, `dynamic-allowed`); check the allowed combinations. Upstream field names can be, for example, `context_length`, `context_window`, `modalities.input`, `modalities.output`, `supported_reasoning_levels` or `reasoning_supported_efforts`. Map only through verified adapters, never by name similarity.

The examined `OpenAICompatibilityModel` type has no general field of its own for `max_output_tokens`, prices, temperature or top-p. Show such values, but invent no unknown YAML keys; re-check in newer versions. `max-context-length` is a metadata override for clients; it does not extend the real upstream context limit.

### 7.2 OAuth and native providers

The examined v8 config example has OAuth model settings with a `max-context-length` override per channel, name and in part alias.
- Derive the exact nesting, allowed parameters and precedence rules from the actual schema.
- A name override can affect several aliases and accounts; the preview must list all affected routes.
- Never write to OAuth auth files.
- Check whether further fields can be changed through officially supported model settings, native config groups or the management API. Unwritable fields are read-only with a reason.

### 7.3 Safe write path

1. Prefer official management or SDK CRUD interfaces with suitable validation.
2. If the ABI offers no such interface, change the local YAML only through a versioned, narrowly scoped patch mechanism. Do not accept the full config text from the UI. Determine the config path from trusted core configuration, never from an uncontrolled request.
3. Before a change, output a field diff, affected routes, warnings and a hash or revision token. The preview must not write anything.
4. Apply needs explicit confirmation and an unchanged base hash; on a concurrent change, abort and preview again.
5. Make a timestamped backup with restrictive file permissions.
   - Write in stages, validate with parser and schema, and check the semantic diff.
   - Keep comments and unknown fields where possible.
   - Reject YAML anchors and multi-document files unless their handling is proven safe.
6. Pick a commit method compatible with the real config watcher. Do not assume that atomic replace or in-place writes trigger hot reload on every platform. Consider concurrent writers and interruptions.
7. Show hot reload or the required restart clearly, then verify effective values and core health. Report errors and offer a safe rollback. A rollback also checks for revision conflicts and never overwrites foreign changes.
8. Never change API keys, OAuth tokens, header values, provider base URLs, auth files, routing aliases, prefixes, other providers or model exclusions unasked. By default, add or delete no models; adding models can come later as a separately confirmed feature.
9. Make backup retention configurable (suggested: 10). Never expose backup files, because they contain credentials. No secrets in logs, UI, export, diff or audit.

## 8. UI requirements

A native internal page, preferably in the Plugins navigation. Responsive, using the host's dark/light theme, with clear tables, fast filters and simple operation. English and German are desirable; labels can start in English. No external CDN dependencies.

### 8.1 Dashboard

- **KPIs:** providers, OAuth/API accounts, unique model accesses, checked fields, deviations, unknown values, unwritable deviations, last update.
- **Filters:** All / OAuth / API key, provider, account/plan, model name/ID, status (correct, deviating, unknown, stale, conflict, read-only), active/disabled.
- **Provider overview:** number of models and deviating fields, source and scan status.
- **Navigation:** search, sorting, pagination or virtualization for large catalogs; model and credential variants expandable.
- **Status colors** sparingly: correct green, deviation yellow, proven critical conflict red, unknown grey. Always add text or an icon, never color alone.

### 8.2 Model detail (core requirement)

Example with fully simulated values:

| Parameter | Current (stored / effective) | CPA default / import | Provider / account | Original vendor | Recommendation |
|---|---|---|---|---|---|
| Context window | 65,536 / 65,536 | unknown | 131,072 | 262,144 | 131,072 (provider limit) |
| Thinking levels | low, medium, high | low, medium, high | low, high | low, high | low, high (only with proven semantics) |
| Vision | unknown | unknown | yes | yes | input modality image |
| Max output tokens | not configurable | — | 16,384 | 32,768 | read-only |
| Tool calling | unknown | unknown | not verified | yes | no change |

The table shows source, date, reasoning, confidence and writability per field, or expands them on click. The user can select single fields and apply a recommendation or a validated manual value. Do not prefer original vendor values automatically when the actual access is more limited. The UI clearly shows whether a value is configured locally, inherited or observed as effective.

### 8.3 Interactions

- `Refresh inventory`: re-read local providers, accounts and models.
- `Refresh metadata`: update external sources; status per provider and a cancel option.
- `Compare`: evaluate current values against references.
- `Preview selected` / `Preview all`: diff without writing, grouped by provider/account; preselect only writable, proven changes.
- `Apply selected`: explicit confirmation; mark risky changes individually.
- `Rollback`: selectable history with diff and conflict check.
- `Export report`: CSV/JSON without secrets, including sources and status; optionally Markdown.
- `Manual override`: value, source, comment and a lock against auto-sync.
- `Auto Scan`: optional interval (e.g. 24 h), disabled or read-only by default. Auto-apply only as a separate opt-in, never a P0 requirement.
- Optional `Health Check`: single, explicitly authorized inference tests; show possible cost and quota first. Never send prompts automatically on refresh or start.

## 9. Plugin API (proposal; use the real SDK route prefix)

All routes are protected by the native management authentication or a proven equivalent local authentication. No public config or secret API. These names are design proposals, not claims about existing host endpoints.

| Method | Relative plugin route | Purpose |
|---|---|---|
| GET | `/inspector/status` | Version, feature, cache and scan status |
| GET | `/inspector/providers` | Inventory without secrets |
| GET | `/inspector/models` | Filterable/paginated model accesses |
| GET | `/inspector/models/{opaque_id}` | Field comparison and provenance |
| POST | `/inspector/refresh` | Read-only refresh for a chosen scope |
| POST | `/inspector/preview` | Compute a patch, return a revision ID |
| POST | `/inspector/apply` | Apply chosen verified changes with a preview ID |
| GET | `/inspector/history` | Sanitized audit history |
| POST | `/inspector/rollback` | Checked rollback |
| GET | `/inspector/export` | Sanitized report |
| POST | `/inspector/health-check` | Optional cost-relevant tests (P1) |

- No arbitrary HTTP request proxy and no open file read/write endpoint.
- The backend validates all input; the UI is not a security boundary.
- Protect against:
  - CSRF on writing requests,
  - XSS through untrusted model cards or provider strings,
  - SSRF, and redirect or credential leaks.
- Use a secure Content Security Policy that fits the host integration.
- Access only the configured provider origin and explicitly allowed reference sources. Intended local/LAN upstreams stay configurable but must not be re-addressable through untrusted catalog data.

## 10. Caching, robustness and operation

- Local cache without credentials, optionally SQLite or simple versioned JSON files; decide based on SDK/CGO dependencies and target platform. The cache schema must be migratable.
- Suggested TTL 24 h, configurable.
  - Keep the last valid data on failure and mark it stale.
  - Isolate errors per provider/account.
  - Never treat an empty or faulty response as a reason to delete existing data.
- Network handling:
  - Timeouts, bounded parallelism, response size limits and rate limits.
  - Bounded backoff on 429/5xx, honoring `Retry-After`. Do not retry 401/403 endlessly.
  - Distinguish auth, proxy and header errors precisely. Never parse HTML errors as JSON.
- Initial scan only after a user action or a configurable read-only startup; no auto-apply surprises. Stop all tasks cleanly on shutdown or plugin unload; no uncontrolled background goroutines.
- Invalidate cache and preview IDs when provider or core configuration changes.
- Diagnostics without secrets (provider name, error class, status code, possibly Ray ID, timestamp). No full HTML error dumps in the UI.

## 11. Implementation phases

### Phase 0 – Recon and feasibility

- Determine the installed EasyCLIProxyAPI/core version, OS, architecture, ABI, actual config layout and plugin UI mechanism. The user is probably on Windows; Windows amd64 is the first target if confirmed. Do not invent version numbers.
- Examine a store example plugin with its own UI/management route; prove a minimal plugin load and authenticated UI access.
- Document real OAuth inventory and setting support per channel, including account/plan resolution and read-only limits. Distinguish API provider groups, legacy layout and v8.
- Check the existing Model Meta Sync and document the reuse decision, including license and concrete components.
- Result: `RECON.md` with versions, checked APIs, capability matrix, open points and the architecture decision. No silent restriction to API-key providers.

### Phase 1 – Read-only MVP

- Inventory for all configured API and OAuth providers; model identities, account variants, aliases, effective routes.
- Adapters for the CPA registry, generic OpenAI-compatible catalogs and installed native OAuth channels.
- Models.dev/vendor reference adapters and manual source values.
- Normalization, exact matching, source status, deterministic comparison.
- Native UI: dashboard, filters, model list, model comparison, refresh, export.
- Test against fixtures and a real core with at least one API-key and one OAuth channel each. Without real credentials, also test a real core with simulated data and a clear list of remaining tests; do not present that as a full live proof.

### Phase 2 – Safe apply MVP

- Writability matrix from version and schema; API and OAuth patches for proven supported fields.
- Dry run, diff, confirmed apply, backup, conflict detection, validation, hot reload, rollback, audit.
- Multi-select and batch changes; no automatic changes to unsafe fields.
- Proof that accounts, auth files, aliases and other providers stay unchanged.

### Phase 3 – Hardening and packaging

- Error cases, security tests, OAuth variants, large catalogs, concurrent config changes, restart/unload.
- Windows amd64 DLL, store-compatible ZIP and SHA-256 checksums. Linux amd64/arm64 and macOS arm64 after a real build/load verification. Do not promise macOS Intel while known host/CGO compatibility problems are unchecked and unsolved.
- CI for formatting, tests, build and, if possible, a real core smoke test. Document the release version and ABI compatibility; no publication without the user's order.

### P1 / after the MVP

Periodic read-only scan, optional safe auto-apply, extended health checks, config history with trends, more vendor adapters and more languages. Simple core and provider updates must not require re-entering all model parameters by hand.

## 12. Test plan and binding acceptance criteria

| ID | Test / acceptance criterion |
|---|---|
| A01 | The plugin loads in the given real core/OS/ABI and the internal UI is reachable from EasyCLIProxyAPI, or the supported local alternative is documented and tested. |
| A02 | All providers/channels configured in the test core appear, including API key and OAuth; unknown or unsupported channels are not skipped silently. |
| A03 | Several accounts of the same OAuth provider are shown separately; different plans and unprovable account capabilities stay distinguishable. |
| A04 | A model with alias/prefix and several routing targets can be resolved per target; same-named models are not mixed up. |
| A05 | Nous discovery respects the working custom headers and configured proxy settings; a mock server checks this explicitly. |
| A06 | Missing, faulty, HTML, 401, 403, 429, 5xx and timeout responses change no configuration and do not block all other providers. |
| A07 | The detail view shows current, CPA default/import, upstream/account, vendor and recommendation, plus source, date, conflicts and writability per field. |
| A08 | Context, input and output limits are not confused; unknown values and thinking defaults are not invented. |
| A09 | Same-named, ambiguous or different model versions are not merged automatically. |
| A10 | An API-key config change for at least one documented field is written safely after preview/confirmation, and the effective value is checked after reload. |
| A11 | An OAuth config change for at least one field the installed core actually supports is written after preview/confirmation and verified. Unwritable fields are read-only with a reason. |
| A12 | Single and batch previews change no bytes of the original config; apply takes only explicitly chosen, permitted fields. |
| A13 | Backup, revision conflict, semantic diff check, validation and rollback are tested automatically. |
| A14 | Auth files and credentials stay unchanged; no secrets appear in API, logs, browser, cache, export or audit. |
| A15 | Unauthenticated access, XSS fixtures, CSRF, disallowed cross-origin redirects and SSRF attempts are blocked. |
| A16 | Repeated refresh/apply of the same metadata is idempotent; existing manual locks are kept. |
| A17 | At least 500 model accesses are usable with filter and search; measure and document performance. |
| A18 | Regular refresh makes no inference calls and needs no paid LLM tokens. |
| A19 | An installable target-platform artifact, checksum, build/install/uninstall/rollback guide and test results exist. |
| A20 | Read-only limits per core version and channel are documented explicitly; full OAuth support must not be claimed while accounts, routing or supported overrides are unproven. |

Recommended fixtures:
- A Nous/OpenAI-compatible catalog with rich metadata, and a sparse OpenAI catalog.
- A non-reasoning model, and budget-based reasoning.
- Contradictory vendor and gateway limits.
- The same alias across several providers.
- OAuth Codex with two different plans, and another OAuth channel with a static or dynamic registry.
- A disabled credential and a faulty response.
- A concurrent YAML change, YAML anchors, and an unsupported schema version.

## 13. Expected deliverables

- A complete repository with cleanly structured, commented source code and reproducible builds.
- `README.md`: features, supported versions, screenshots, installation, configuration, update, uninstall, troubleshooting.
- `RECON.md`: concrete technical findings, actual versions, ABI, management API, channel and field capability matrix.
- `ARCHITECTURE.md`: data flow, provenance, matching, mapping, security and write path.
- `TEST_REPORT.md`: test commands, reproducible results, live vs. mock tests, known limits, open acceptance criteria.
- `CHANGELOG.md`, license, third-party attribution, CI configuration and build scripts.
- An installable plugin artifact for the confirmed target platform, with a store package and SHA-256 checksum if technically possible. No placeholder binaries and no claimed builds without test evidence.
- An example configuration without secrets, test fixtures and a guide to a safe first dry run.

## 14. Decisions and open points

- The installed GUI/core version, target OS/architecture and config path were not given in the conversation. Phase 0 must determine them. The examined repository revision is only a starting point.
- Go/CGO, an embedded web frontend, no extra port, MIT and Windows-amd64-first are architecture proposals, not confirmed decisions.
- Whether a native plugin page is possible must be verified against the real GUI/core ABI. Do not assume every plugin can register its own sidebar page.
- Complete automatic vendor data for every model is not guaranteed. Missing sources are reported as unknown. No AI-generated substitute values.
- Complete inventory is mandatory. Complete writability of all fields is not guaranteed because of the core schema and OAuth provider limits. The UI must make this distinction transparent.
- Decide between fork and own development after reviewing source and license. Avoid a second, uncoordinated config sync running in parallel.
- No direct production config apply by the coding agent without the user's explicit approval; develop and test on copies or a sandbox. Never commit secrets.

## 15. Definition of done

A user can:
1. open the internal Model Inspector page and switch between API-key and OAuth providers;
2. select a concrete model access and compare current values, CPA defaults, provider/account values and the original vendor side by side;
3. follow the reasoned recommendation;
4. after a safe preview, correct one or several actually writable parameters.

Changes are verified, reversible, and do not damage existing accesses or other providers. Unknown, unverified or uneditable values are shown honestly. The plugin needs no extra LLM tokens in normal operation.

**Coding agent: start with phase 0 and work until you have a demonstrably working MVP. Do not deliver only an architecture or a UI demo. OAuth coverage, safe config changes and a verifiable build are core parts of the assignment.**
