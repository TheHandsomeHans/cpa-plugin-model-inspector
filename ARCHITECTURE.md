# Architecture and security boundaries

## Data flow

The host registry can return the model IDs registered per credential. A credential's identity and origin are kept apart from the model ID itself. Account data is never presented as proof of upstream entitlement. Supplementary reference catalogs and provider responses are labeled as such. No client or registry default proves a capability of the actual account.

`internal/catalog` models stored, effective, default, import, account, vendor and reference values separately, with provenance. Recommendations use exact identity and conservative evidence rules. Context, input and output limits are separate fields. The model does not claim that all these sources are already connected.

**models.dev download**
- The catalog comes from one fixed HTTPS URL.
- When the page opens, it is downloaded unless a catalog younger than 24 hours is in memory. The manual buttons can trigger it too.
- Model IDs and credentials are never sent; matching runs locally.
- The page polls the status of an automatic download at most 20 times, once per second. For a manual lookup, polling stays a user action.
- The download can be cancelled; parsing the size-capped document afterwards is synchronous.
- A blocked native host callback can still delay a clean shutdown.

**Matching** (`internal/matching`) assigns inventory models to the cached catalog without network access.
- CPA providers are not vendors (`antigravity`, for example, serves models of several vendors). The exact model ID is therefore looked up at a fixed, verified list of first-party providers.
- If that fails, the same ID up to letter case counts when exactly one first party lists it (rule `exact_case_insensitive`).
- The CPA provider only breaks a tie between first parties with the identical ID.
- Every other association carries its rule (`strip_prefix`, `strip_suffix`, `non_first_party`) and stays a suggestion.
- The catalog is refreshed only on request from the page (`refresh_catalog`), kept in memory for 24 hours, and reused as `stale` after a failed refresh. `/matches` never downloads anything.

`internal/transport` fetches only an exact catalog URL given by trusted code. Configured headers and proxy apply. Cross-origin redirects and URL user info are rejected, and status and size are capped. No API turns user input into an arbitrary request proxy. Catalog responses are untrusted: they never execute HTML and never choose targets for requests that carry credentials.

**Comparison view.** For the selected provider and model, the page combines four sources:
- The plugin's `/matches` and `/plan` routes: vendor values and current config values.
- `GET /v8/management/config/oauth/model-alias`: global OAuth aliases. The registry does not expose an alias's origin, so the page rebuilds alias → upstream name from the config.
- `GET /v8/management/routing/model-definitions/<channel>`: the core's own catalog, cached per page load.

For an alias, the page passes the upstream name as `match_id` to `/plan`, so vendor values are matched by the upstream ID. A provider alias (`models[].alias`) is resolved inside `/plan` itself.

**Live provider values.** For an API-key group with an `auth_index`, `/plan` returns a `live_request` (URL from the group base URL or the vendor default, configured headers, `# Architecture and security boundaries

## Data flow

The host registry can return the model IDs registered per credential. A credential's identity and origin are kept apart from the model ID itself. Account data is never presented as proof of upstream entitlement. Supplementary reference catalogs and provider responses are labeled as such. No client or registry default proves a capability of the actual account.

`internal/catalog` models stored, effective, default, import, account, vendor and reference values separately, with provenance. Recommendations use exact identity and conservative evidence rules. Context, input and output limits are separate fields. The model does not claim that all these sources are already connected.

**models.dev download**
- The catalog comes from one fixed HTTPS URL.
- When the page opens, it is downloaded unless a catalog younger than 24 hours is in memory. The manual buttons can trigger it too.
- Model IDs and credentials are never sent; matching runs locally.
- The page polls the status of an automatic download at most 20 times, once per second. For a manual lookup, polling stays a user action.
- The download can be cancelled; parsing the size-capped document afterwards is synchronous.
- A blocked native host callback can still delay a clean shutdown.

**Matching** (`internal/matching`) assigns inventory models to the cached catalog without network access.
- CPA providers are not vendors (`antigravity`, for example, serves models of several vendors). The exact model ID is therefore looked up at a fixed, verified list of first-party providers.
- If that fails, the same ID up to letter case counts when exactly one first party lists it (rule `exact_case_insensitive`).
- The CPA provider only breaks a tie between first parties with the identical ID.
- Every other association carries its rule (`strip_prefix`, `strip_suffix`, `non_first_party`) and stays a suggestion.
- The catalog is refreshed only on request from the page (`refresh_catalog`), kept in memory for 24 hours, and reused as `stale` after a failed refresh. `/matches` never downloads anything.

`internal/transport` fetches only an exact catalog URL given by trusted code. Configured headers and proxy apply. Cross-origin redirects and URL user info are rejected, and status and size are capped. No API turns user input into an arbitrary request proxy. Catalog responses are untrusted: they never execute HTML and never choose targets for requests that carry credentials.

**Comparison view.** For the selected provider and model, the page combines four sources:
- The plugin's `/matches` and `/plan` routes: vendor values and current config values.
- `GET /v8/management/config/oauth/model-alias`: global OAuth aliases. The registry does not expose an alias's origin, so the page rebuilds alias → upstream name from the config.
- `GET /v8/management/routing/model-definitions/<channel>`: the core's own catalog, cached per page load.

For an alias, the page passes the upstream name as `match_id` to `/plan`, so vendor values are matched by the upstream ID. A provider alias (`models[].alias`) is resolved inside `/plan` itself.

 as key placeholder, `User-Agent: EasyCLIProxyAPI/1.0`). The page sends it to the core's `POST /v8/management/requests/api-call`, which injects the credential, and hands the raw answer to `POST /v0/management/model-inspector/live`. That route parses it with size and type bounds and returns only present values; the answer is never stored, echoed or rendered. Every failure is silent. OAuth sections never produce a live request.

**Write path.** The plugin never reads or writes the core config itself. There is no `host.config.*` callback.
1. The page reads a section (`api-keys/openai-compatibility`, `api-keys/<family>` for Claude, Codex, Gemini, xAI and Meta API-key groups, or `oauth/settings`) as **raw text** with its ETag. A model whose provider has both API-key and OAuth credentials can be edited in either section; the page asks the plugin for both and prefers the one that holds the model. Parsing it as JSON could round large integers in unrelated fields.
2. It posts the section to `POST /v0/management/model-inspector/plan`.
3. `internal/configpatch` resolves the target exactly, derives proposals only from the plugin's own catalog and exact matches, and builds the candidate. Values typed by the user are checked against the same allowlists in the UI; the plugin checks their shape and ranges, and rejects a thinking budget whose minimum exceeds its maximum. For API-key groups, the target must be listed in exactly one group; the plugin never adds model entries, because a new entry changes routing.
4. A semantic check removes the chosen fields from original and candidate and then requires both to be equal.
5. The candidate comes back as an exact JSON string (`section_json`).
6. The page writes with `PUT` and `If-Match`. The ETag covers the whole file, so with several sections the ETag of the previous write is the `If-Match` of the next.
7. The page then reads back: running `/plan` again with the same values must produce an empty diff.

Undo is a normal change with a precondition. The plugin neither stores nor logs sections. Keys appear only in the candidate string returned to the same authenticated caller.

**Config import** replaces the whole file through `PUT /v8/management/config.yaml` with `If-Match`. The page reads the file as text, never parses it for writing, and shows only top-level section names and sizes. The core validates the file (400/422) and reloads asynchronously.

`internal/safepatch` is an isolated framework for a version-specific write path. The core's own `If-Match` write path has superseded it, and it is unused.

## Trust boundaries

- Native plugin code runs inside the core process; a memory-safety fault can take the whole process down. Development builds are never loaded into the production instance.
- Host auth lists can contain personal metadata. Only explicitly allowed fields cross the UI/API boundary. The plugin never reads or writes OAuth auth files and never logs raw responses.
- Static resource routes are public in the core. They hold only generic assets. Sensitive data and every state change need management authentication.
- Config paths, provider URLs and write rules come from trusted core configuration, never from unrestricted requests. Network errors never delete configuration.
- Production apply, auto-apply and inference or paid tests need separate explicit approval.

Implementation and test coverage: `TEST_REPORT.md`. Version findings and open channel limits: `RECON.md`. Plugin conformance: `docs/plugin-conformance.md`.
