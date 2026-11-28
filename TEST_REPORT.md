# Test report and acceptance status

As of 28 November 2026. This report separates unit tests, native ABI tests with a test host, browser fixture tests, tests with a separate core, and use in the real installation. A green unit test does not replace an end-to-end check.

## Executed

### Baseline (26–27 November 2026)
- `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...`: passed on Windows/amd64 with Go 1.27.0. This includes a native Windows ABI test with a test host and synthetic callback data.
- Opt-in live test `TestLiveReferenceCatalog`: passed. One public HTTPS request without credentials; all 12 first-party IDs exist in the catalog, and `claude`/`claude-opus-5-5` matches `anthropic` exactly.
- Builds with `scripts/build.ps1` passed. `build/go.mod` keeps the core checkout and caches out of `go test ./...`. Windows PowerShell 5.1 refused to run scripts under the existing execution policy; that policy was neither changed nor bypassed, and PowerShell 7 was used.
- **Copy of the installed core** (8.1.4, modified): the copy was verified byte-identical by SHA-256.
  - At first the DLL did not register because a required metadata field was missing; after the fix it registered. Status route: 200 authenticated, 401 unauthenticated.
  - Inventory: two synthetic Codex OAuth accounts (13 and 20 models) and one OpenAI-compatible connection. That core reports the latter as `unknown` instead of `api_key`, so the script needs `-AllowUnknownApiKeyKind`.
- **Test core with the `auth_kind` opt-in patch** (public commit `38fe929`): host tests, also with `-race`, show that responses without the opt-in are unchanged. `scripts/test-isolated-core.ps1` passed with Exit 0: two OAuth connections and one API-key connection classified correctly, no synthetic secrets in the output.
- **models.dev matching:**
  - Go tests cover `internal/matching` (exact, provider hint, ambiguous; prefix, suffix and third party only as suggestions; bounds) and `matches_test.go` (24-hour cache with a fake clock, no second download, forced reload, `stale` after an error, no secrets).
  - The isolated core passed: `/matches` returns 401 unauthenticated and 200 authenticated through the real core router.
- **Write path:**
  - `internal/configpatch` tests:
    - Only the chosen paths change; keys and unknown fields stay untouched.
    - Rejected: case collisions, duplicate models, OAuth alias precedence, invalid values and fields.
    - A second run is idempotent, undo restores exactly, and preconditions and size limits hold.
    - The semantic check detects changes to keys, models and fields not chosen.
  - `plan_test.go`: proposals come only from the plugin's own catalog on an exact match. No keys appear, not even in error responses. Large integers stay exact in the candidate string.
  - Browser fixture with real clicks: queue, preview, simulated foreign change → "not written", apply of 9 values in two sections, undo. This test found and fixed a bug: the second section failed with the old file-wide ETag.
  - **Isolated test core** (Exit 0):
    - Read → `/plan` → `PUT` with `If-Match` → 200 → read-back. The other group and the synthetic keys stay unchanged.
    - A stale ETag gives 412.
    - Runtime effect: `inputTokenLimit` 123456 in `/v1beta/models`; undo restores the original.
    - OAuth: `oauth.settings.codex` was created, its runtime effect (777777) was visible, and undo left empty settings.
    - Comments in the replaced list are lost, as verified.
  - The same write tests passed against a **copy of the installed core executable** (Exit 0), for API key and OAuth.
- **Own plugin store** (`scripts/test-store-install.ps1`): the core's store client ran offline against the release package.
  - Covered: registry, `releases/latest`, ZIP plus `checksums.txt`, checksum check, and `plugins/windows/amd64/model-inspector-v<version>.dll` byte-identical to the build.
  - Private access with a token through the documented `store-auth` rules works.
  - A missing token and a tampered checksum are rejected.
- **Real installation** (by the user): store install of 0.1.0 worked, and the page ran in the desktop app.
  - 0.1.1 fixed framing in the web UI (`frame-ancestors 'self'`) and added the key box.
  - The desktop app's own update check reports 404 for the private repository, because it does not use `store-auth`.

### 0.2.0 (28 November 2026)
- **Matching with letter case folded:**
  - The same ID up to letter case at exactly one first party is a match with the rule `exact_case_insensitive`. At several first parties it is ambiguous; third parties are not considered.
  - Tests are in `internal/matching`. The reference lookup uses the catalog ID with its correct letter case.
- **`/plan` propose** now also returns:
  - `upstream`/`alias` of a provider alias,
  - `match_id` (the ID matched against models.dev),
  - the full `reference_values`.

  A provider alias is matched by its upstream name; an explicit `match_id` wins (`TestPlanProposeMatchesUpstreamNameOfAlias`).
- `node internal/hostplugin/resource_test.js` passed, with new checks:
  - Picker: one entry per provider and model, prev/next, filters; the credentials list kept its filters.
  - Three cards. The core card comes from `routing/model-definitions/<channel>`, cached per page load.
  - Global alias from `oauth.model-alias`: badge, `match_id` = upstream name, core default shown in the Current card. OAuth offers only the context field.
  - Editing: the change is queued, the old value appears struck through (`del.old`), and revert unqueues it. An invalid number is refused. Setting the configured value again unqueues; an empty field queues a removal. "Use vendor value" and the modality checkboxes queue with preconditions.
  - Preview, Meta Sync block, `If-Match`, read-back, undo and two sections with chained ETags work as before.
  - Import:
    - The summary appears before any write, and the backup download contains the current config.
    - Then `PUT config.yaml` with `If-Match`, `Content-Type: application/yaml` and the exact file text, and the page reloads.
    - 412 and 422 (with the core message) are reported.
    - Empty, too large and non-YAML files are refused.
    - Without download support, the import stops until the backup option is unticked.
    - No config secret appears in the DOM.
- **Built-in browser against the fixture server** (real plugin code; simulated config API with `config.yaml`, `oauth/model-alias` and `model-definitions`), with real clicks:
  - Picking a global alias showed the badge "global alias oauth.model-alias/claude: chat-mini → my-alias", vendor values of the upstream name, and the core default 150000.
  - A typed context length showed the old value struck through in red and a revert button. The preview showed `oauth.settings.claude[name=my-alias]`; apply ended with "Saved and read back".
  - The import summary named the added section. The replace ran without the backup download (ticked off in the test, to avoid writing a file to the user's Downloads) and ended with "Config replaced".
  - The page was set as a file through the browser's file API, because the file dialog cannot be automated.
  - The sticky toolbar covered content on small screens, so it was removed.
- Final visual pass: light/dark and 375 px width without horizontal page scroll (the file input wrapped only after a CSS fix); the next card peeks at the edge of the strip.
- Build `dist/build-0.2.0` (DLL SHA-256 `589df04f8056aa5bb7dcb7fbbc67cecabfe3f6118996bf1872094b421d4d3f03`), package `dist/release-0.2.0` (ZIP SHA-256 `e605023a3a8459d8dcb09f4955f95ea07e170ae743098cc82bf673224f90cc8b`), and `scripts/test-store-install.ps1`: passed. `go test -race`, `go vet`, gofmt and JS tests: passed.
- `scripts/test-isolated-core.ps1` (Exit 0) passed on both the copy of the installed core (`-AllowUnknownApiKeyKind`) and the opt-in test core. It now also covers config export/import:
  - Export returns 200 with an ETag.
  - Invalid YAML is rejected with 400, and a stale ETag with 412. A rejected import leaves the file unchanged (same ETag).
  - Re-importing the export returns 200 and leaves the API-key section unchanged.
  - The script now installs the DLL under its own file name.
- Core source v8.1.8 confirms the following:
  - `oauth.settings` entries match the exposed model ID, so `name=<alias>` works for global aliases.
  - The store writes versioned DLL names, and the host deletes older versions after loading the newest.
  - Registration with schema 10 is accepted (the host supports up to 11).

  See [docs/plugin-conformance.md](docs/plugin-conformance.md).

### 0.5.2 (28 November 2026)
- JS tests:
  - Panel values with sources: live or models.dev, CLIProxyAPI catalog as fallback, none shown as disabled, not stated values.
  - "Copy values" text.
  - "Open in new window" uses `_blank` and `noopener` and a fragment URL.
  - The fragment view renders without any request; a crafted, wrongly typed or oversized fragment loads the normal page.
- Browser fixture: the panel showed live values (context 500,000, max output 128,000) and models.dev values. The generated URL (about 720 characters) opened as a values-only page (`ecpa-only`, only the panel visible).
- Build `dist/build-0.5.2` (DLL SHA-256 `8ec7a2e9a29d2a64e096c84006855287bc363911f90da1aa1c3700713bc09737`), ZIP SHA-256 `9359f7adce57646ca28bdde51e89d65bfd95ad0a97216995a981e58e00627a8a`. Race tests, store test and `test-isolated-core.ps1` on the installed-core copy passed (Exit 0).
- Not verified: that EasyCLIProxyAPI opens the new window in the system browser (taken from its source, `on_new_window`).

### 0.5.1 (28 November 2026)
- Reported by the user: `gpt-6-luna` (Codex OAuth) differed from the vendor in input types, reasoning levels and display name, but showed no difference, because only writable fields were counted.
- JS tests: four OAuth models cover other-only differences ("◦ … 3 other differences", rows marked, "not editable here"), equal values in another order and case (no mark), editable-only differences, and both kinds together; filter and group count.
- Browser fixture: the Claude pair showed "4 editable · 3 other differences", with the same rows marked in all three cards.
- Build `dist/build-0.5.1` (DLL SHA-256 `b707012e8672accdfcc3ccb183e6965b3a96973829d4c184fb002d9162e1d578`), ZIP SHA-256 `b62eda79148b359ac4ec2811909dc3e6f4aefd067da0f93eba838996816eebfc`. Race tests, store test and `test-isolated-core.ps1` on the installed-core copy passed (Exit 0).
- Known gap: background screening looks up the catalog by the exposed ID, so a global OAuth alias shows its other differences only once it is selected.

### 0.5.0 (28 November 2026)
- **Go tests (configpatch, plan):**
  - Pin a Claude group without models: only `models` is added and the sentinel key is unchanged.
  - Pin plus an edit of the pinned model in one batch.
  - Pin refused: when a list exists (precondition), for codex/openai/oauth, with a wrong provider, with bad values, or twice per group.
  - Undo restores the original exactly; undo is refused once the list was edited.
  - `/plan` returns `pin_groups` for an unlisted model and never echoes keys.
- **JS tests:**
  - Pending list grouped by model; a header click selects the model, widens the filters and opens the list.
  - Background screening: marks, counts, the "With differences" filter, the tab dot and the header badge. A failing plan stays silent; the 10-minute timer chain is superseded by a reload.
  - Pin box with group select; missing or unreachable catalog; history undo queues a delete with the pinned IDs.
- **Browser** (fixture with real plugin code and a Claude group without models):
  - The dropdown marked models with differences ("● … N differences").
  - "Pin model list" for `opus-z` → preview `api-keys.claude[1].models` → apply → "Saved and read back". The group got the three catalog IDs and kept its key, and `opus-z` was editable in all fields.
  - This click test found a bug: the read-back re-applied the pin, which is refused by design, so every pin was reported as unconfirmed. It is fixed by checking the exact inverse change.
- **Build:** `dist/build-0.5.0` (DLL SHA-256 `71b4e5cd06dfa3668e4f7c143a9fa8dee086abcb41d559e90d52abfedb3f2d4a`), ZIP SHA-256 `319dd271d92ea37f5b508e9e58978d6c3072c724d29f1ffdcf17d6cf5e59a786`. Race tests, vet and the store test passed. `test-isolated-core.ps1` on the installed-core copy passed, Exit 0.
- **Not verified:** pinning against a real core, including whether the core then serves the pinned list.

### 0.4.0 (28 November 2026)
- **Process:** analysis by two Sonnet agents (core source v8.1.8; EasyCLIProxyAPI source). Implementation by two Haiku executors (backend, frontend). Review and fixes by the lead.
- **Go tests:**
  - `LiveRequestFor`: every family; existing User-Agent and Authorization are kept; no live request without an auth index, for OAuth, for codex without a base URL, or for a non-http scheme.
  - `/live`: OpenRouter-like, Anthropic and Gemini samples; case-insensitive fallback; ambiguous IDs, not found, malformed input, oversized and unknown-field requests; a sentinel in the upstream body never appears in the response.
  - `/plan` returns `live_request` only for API-key targets.
- **JS tests:**
  - View: zoom bounds, persistence of the one allowed storage key, theme cycle, storage that throws.
  - Save: dialog success, cancel and failure with download fallback; history export; import backup cancel.
  - Vision switch.
  - Live: values tagged `live`; `$TOKEN$` is sent but never rendered; one api-call per provider; a failure keeps the models.dev values.
- **Browser** (fixture with a simulated api-call):
  - The Vendor card showed the provider values (context 262,144, max output 65,536, input types including image, vision ✓, reasoning ✓) tagged `live`.
  - A− and A+ changed the base size 13.5 → 16.2 → 12.15 px; Light, Dark and System switched; the setting was stored.
- **Build:** `dist/build-0.4.0` (DLL SHA-256 `17006a6100193076ae52da18841ca10803aaa2b356ba3ddee4734ed625a531b6`), package ZIP SHA-256 `7ffe8dd97e80cbe9bbd0615b4defc418e5e53ab48f532285cec18f63264abaeb`. Race tests, vet, JS tests and the store test passed. `test-isolated-core.ps1` on the installed-core copy passed, Exit 0, plugin 0.4.0 registered.
- **Not verified:** a live lookup against a real provider. The isolated core has no internet access by design, so the real `api-call` path was not exercised end to end.

### 0.3.0 (28 November 2026)
- **Backend:**
  - New kinds `claude|codex|gemini|xai|meta-api-key` and fields `thinking.min|max|zero-allowed|dynamic-allowed`, with Go tests:
    - resolve: single, prefix, not found, ambiguous across or within groups, wrong provider;
    - apply touches only the selected fields; sentinel keys and unknown fields are kept;
    - undo removes an empty thinking object; a changed key is detected; modalities are rejected for families;
    - int/bool validation; min > max is rejected;
    - budget proposal only from exactly one models.dev budget option.
  - `/plan` with `claude-api-key` echoes the key only inside `section_json`.
- **JS tests:**
  - Optgroup picker and provider tabs with counts.
  - Core defaults and reasons appear for non-writable fields (OAuth); section titles are present.
  - A Claude pair with API-key and OAuth credentials: both sections are proposed, the API-key group is preferred, and the switch to OAuth leaves only the context editable.
  - Budget range check, the dynamic switch removes a configured `true`, "Use all vendor values" queues 6 fields, and "Reset form" clears them.
  - A superseded selection issues no further requests.
  - No sentinel keys in the DOM.
- **Built-in browser** against the fixture (real plugin code, simulated config API including `api-keys/claude`):
  - 1440 px: three columns, all rows at identical heights in the three cards.
  - 375 px, light theme: no horizontal page scroll.
  - Real clicks: thinking budget max 48000, reasoning level "high", dynamic switch off; then preview (`api-keys.claude[0]…`), apply, "Saved and read back". The written section kept its key.
- **Copy of the installed core** (`test-isolated-core.ps1 -AllowUnknownApiKeyKind`, Exit 0):
  - The test creates a Claude group through the config API.
  - `/plan` applies 5 changes: display name, context 222222, thinking min 1024 / max 24000, zero-allowed. The core accepts the `PUT`; values are read back, the key is unchanged and the OpenAI-compatible section is untouched.
  - The runtime context for `claude-synthetic-alias` is observed via `/v1beta/models`.
  - A first run failed on a PowerShell precedence bug in the test's own change list (the comma binds tighter than `+`); it was fixed in the script.
- Final build `dist/build-0.3.0` (DLL SHA-256 `9b26d8f88c29b09681efb4b7ddf7694fa696674183464b6ebe26c46c25865094`), package `dist/release-0.3.0` (ZIP SHA-256 `84257e6e413fafdf2a98cdd8fb2d9475026db3e14373e8e96e4906508538f644`). `go test -race`, `go vet`, gofmt, JS tests and `test-store-install.ps1` passed. `test-isolated-core.ps1` passed on both the installed-core copy and the opt-in test core, each Exit 0 and each including the Claude group edit.
- **Reviews:**
  - An independent security review found no serious issue. Its two low findings were fixed: the min ≤ max check and namespaced icon ids.
  - An independent code review found one high-severity issue, confirmed in core v8.1.8 `modelconfig.ResolveModelInfo`: a configured `thinking` object replaces the catalog profile instead of merging with it. Writing a single thinking field would therefore drop the model's other thinking values. Fixes:
    - The first thinking edit (or "Use all vendor values") also queues the remaining core catalog values, labelled "copied from core catalog".
    - The plugin rejects a resulting thinking object without levels and without a budget maximum above 0, and one with min > max. Go and JS tests cover both, and a click test wrote `{min 1024, max 40000, zero-allowed}` for a model without prior thinking config.
    - Further fixes from that review: vendor budgets use the models.dev kind `budget_tokens` (previously shown as "—"); a section chosen while loading is no longer overridden; an explicit `false` is shown as configured.
    - Accepted as is: "Queue missing vendor values" queues the context window for both API-key and OAuth sections of a mixed pair; the preview lists both sections.

## Acceptance criteria A01–A20

| ID | Status | Evidence / remaining gap |
|---|---|---|
| A01 | Met | Loaded via the store in the real installation and usable in the desktop app and the web UI (user reports). |
| A02 | Partial | The test core with the patch classifies OAuth and API key correctly; the installed core reports API key as `unknown`. Disabled groups are not verified. |
| A03 | Partial | Separate OAuth accounts with their own pseudonyms are verified with synthetic data. Real plan entitlements are not verified. |
| A04 | Partial | Global OAuth aliases (`oauth.model-alias`) and provider aliases are detected and resolved to the upstream name (JS tests, browser fixture). Several routing targets (round-robin pool) are shown but not matched. |
| A05 | Partial | The transport fixture checks configured headers and proxy. Live provider discovery is not connected. |
| A06 | Partial | Transport tests cover HTML, 401, 403, 429, 5xx, invalid JSON and cancellation. No integrated multi-provider run. |
| A07 | Partial | Side-by-side comparison of current config, vendor (models.dev) and core catalog per model. Account values and live provider values are not connected. |
| A08 | Partial | Context, input and output limits stay separate. The core catalog supplies the default the core applies. |
| A09 | Partial | Nothing is merged automatically. Case-insensitive matching counts only for exactly one first party, and aliases are matched by upstream name. |
| A10 | Met on test core | OpenAI-compatible `max-context-length` is written with `If-Match`, read back, and seen in effect in `/v1beta/models`. In the real installation, the page verifies stored values only. |
| A11 | Met on test core | `oauth.settings.<channel>` `max-context-length` is written, read back and seen in effect. The output limit is read-only with its reason. |
| A12 | Met | Preview writes nothing, only chosen fields are written, and the semantic check rejects anything else (Go and JS tests, click test). |
| A13 | Partial | 412 check, semantic diff, validation and undo are tested. Full config export and an import with `If-Match` are available; the API offers no byte-exact backup. |
| A14 | Partial | Tests use secret sentinels for config sections, imports and keys. Freely chosen model or provider names can themselves contain confidential information. |
| A15 | Partial | CSP, text-only rendering, redirect and SSRF limits are tested. Framing is allowed for the resource only. CSRF in the real webview is not verified end to end. |
| A16 | Partial | Applying the same values again gives an empty diff. Differing values are changed only by an explicit edit. The history is not persisted. |
| A17 | Partial | 505 synthetic models in the picker, searchable (simulated DOM). No load test with 500 real connections. |
| A18 | Partial | No inference. One public catalog download per 24 hours plus local core endpoints. |
| A19 | Met | Store package, checksums, store install test and install/rollback guide; installed by the user through the store. |
| A20 | Partial | `RECON.md` and `docs/plugin-conformance.md` document the limits; not every channel is verified live. |

## Security status

The plugin never writes the config itself. Only the authenticated plugin page can write: through the core config API, after a preview and confirmation, with `If-Match`. Writing is blocked while Model Meta Sync is active and overwrites, or while its state cannot be checked. Config text and keys never reach the DOM. Nothing in this report authorizes changes to the production core instance by development tooling; integration tests run against a separate test core with synthetic credentials.

## Handover notes

- Never stop, restart or modify the running EasyCLIProxyAPI/core process, its config or its plugins from development tooling. Start test processes only as `scripts/test-isolated-core.ps1` does.
- The [opt-in test-core patch](patches/cliproxyapi-auth-kind.patch) is not part of the installed core. `patches/cliproxyapi-auth-kind.pre-optin.patch` is historical; do not use it.
- `build/isolated-core-source` is deliberately modified. `build/go.mod` must stay as long as the artifacts under `build/` exist.
