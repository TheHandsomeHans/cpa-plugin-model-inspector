# CPA Model Inspector

A native CLIProxyAPI plugin for EasyCLIProxyAPI. It lists the models of every API-key and OAuth connection, compares them with vendor data (models.dev) and with the core's own model catalog, and writes corrected metadata into the core config after a preview you confirm.

**Status:** 0.3.0; in use on a real installation since 0.1.0. Write path, runtime effect and undo are verified against an isolated test core; see [TEST_REPORT.md](TEST_REPORT.md) for the open acceptance gaps.

## Features

- **Inventory** of host-reported credentials and model IDs, split by credential and, where the host says so, by OAuth or API key. Credential IDs are pseudonyms valid for the plugin's lifetime. Unknown data stays `unknown`.
- **Comparison view.** Pick a model from provider tabs (with counts) and a dropdown grouped by provider, with search, auth and match filters and prev/next buttons. Three cards fill the window side by side and share one row grid, so each field lines up; on narrow windows they stack:
  - **Current:** a settings form for the config entry, or "not set" with the core default; fields the core cannot store show the value that applies and why.
  - **Vendor:** models.dev, with its source, including reasoning levels or budget and capabilities.
  - **CLIProxyAPI catalog:** the core's model definitions (router-for-me `models.json`), which apply when the config sets no value.
- **Alias detection:** native ID, provider alias (`models[].alias`) or global OAuth alias (`oauth.model-alias`). For an alias, vendor and core values are looked up by the upstream name.
- **Live provider values** for API-key connections: the page asks the provider's own models endpoint through the core's `api-call` proxy (key stays in the core, configured headers plus `User-Agent: EasyCLIProxyAPI/1.0`). The plugin route `/live` returns only present, well-typed values. Silent and non-blocking; the Vendor card tags each value `live` or `models.dev`. OAuth connections are not queried.
- **Difference screening:** the page silently compares every model with the vendor proposals in the background and marks models with differences in the dropdown, tabs and header; a "With differences" filter lists them. The pending list is grouped by model, and a click jumps to the model.
- **View:** compact layout, text size A−/A+, System/Light/Dark, remembered in this browser. Exports use the browser's save dialog where available.
- **Automatic models.dev matching.** When the page opens, the public catalog is downloaded at most once per 24 hours (memory cache, no credentials sent).
  - A model counts as matched only if exactly one first-party provider (anthropic, openai, google, xai, mistral, …) lists the identical ID. The same ID up to letter case also counts, shown as its own rule.
  - Everything else (several first parties, prefix/suffix variants, third-party hosts) is a suggestion only.
- **Editing in place.** The core config schema decides what is writable:
  - OpenAI-compatible models: `display-name`, `max-context-length`, input/output modalities, `thinking.levels`, and the thinking budget (`thinking.min`, `thinking.max`, `zero-allowed`, `dynamic-allowed`).
  - Models listed in Claude, Codex, Gemini, xAI or Meta API-key groups (`api-keys.<family>[].models[]`): `display-name`, `max-context-length`, `thinking.levels` and the thinking budget. A model listed in several groups is not editable. A group without a `models` list serves the core default catalog; "Pin model list" gives it exactly today's default models (Claude, Gemini, xAI, Meta; not Codex, whose defaults depend on the plan), after which its models are editable. Later catalog additions are then not offered by that group until the list is removed.
  - OAuth channels: `oauth.settings.<channel>` `max-context-length` only.
  - If a model can be edited both in an API-key group and in OAuth settings, the card offers both.

  Modalities and reasoning levels are toggle chips limited to the values the core understands. Every edit is queued automatically. The old value appears struck through in red, and each field can be reverted. "Use all vendor values" and "Reset form" act on the whole model. Output limits and capabilities stay read-only because the core has no per-model field for them.
- **Reviewed writes:**
  1. The page reads the section with its ETag.
  2. The plugin route `/plan` builds the candidate and verifies that nothing but the chosen fields changes.
  3. A preview shows old → new.
  4. After your confirmation the page writes with `If-Match` and reads back.

  If the config changed in the meantime, the core rejects the write with 412. A session history offers undo and JSON export. Writing is blocked while Model Meta Sync is active and overwrites, or while its state cannot be checked. The plugin itself never reads or writes the config.
- **Config export and import** at the top of the page:
  - Export downloads `config.yaml`; it contains keys.
  - Import shows a summary of the top-level sections it adds or removes, downloads the current config first (optional, on by default), then replaces the file via `PUT /v8/management/config.yaml` with `If-Match`.

The page never shows auth files, e-mails or token values. The plugin performs no inference or LLM calls.

## Install and release

Install guide with backup, first use and rollback: [INSTALL.md](INSTALL.md). The own plugin store installs from the GitHub releases of this repository ([store/registry.json](store/registry.json)).

Release steps:
1. `scripts/build.ps1 -OutputDirectory dist/build-<version>` runs the tests and builds the DLL.
2. `scripts/package.ps1 -BuildDirectory dist/build-<version> -OutputDirectory dist/release-<version> -Version <version>` writes the store format: `model-inspector_<version>_windows_amd64.zip` (DLL at the root) and `checksums.txt`.
3. `scripts/test-store-install.ps1 -ReleaseDirectory dist/release-<version> -Version <version>` installs the package offline with the core's own store client (public and private). Tampered checksums and missing tokens must be rejected.
4. `gh release create v<version>` with both files as assets.

Native plugins run inside the core process; a faulty plugin can affect it. Integration tests run only against a separate test core (`scripts/test-isolated-core.ps1`) with synthetic credentials.

**Known limits of the write path**
- The core replaces the whole `api-keys.openai-compatibility` list or `oauth.settings` map. Comments inside are lost (verified on the test core), and keys are sorted.
- Every write re-encodes the whole file: YAML anchors are expanded, and a legacy layout is migrated.
- A config import replaces the whole file. The summary compares top-level sections only; the core validates the content.
- Reload is asynchronous. The page verifies saved values, not the runtime effect, which is verified only on the test core.
- Model Meta Sync is detected and blocked, not coordinated.
- The history lives only as long as the page session.
- The picker label shows the match of the exposed ID. For an alias, the card header shows the match of the upstream name.
- If both reasoning levels and a budget are set, the core uses the levels.

## Build and test

Requirements: Windows amd64, Go with CGO and a C compiler, and Node.js for the browser-script tests. PowerShell 7:

```powershell
pwsh -NoProfile -File scripts/build.ps1 -OutputDirectory 'dist/<new-folder>'
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
node internal/hostplugin/resource_test.js
```

`build.ps1` never overwrites existing output. The DLL must be named `model-inspector-v<version>.dll`; the core derives the plugin ID from it.

A test against the live models.dev catalog is opt-in: `$env:INSPECTOR_LIVE_REFERENCE = '1'`, then `go test -count=1 -run '^TestLiveReferenceCatalog$' ./internal/hostplugin`. It makes exactly one public request without credentials.

Visual check in a browser with synthetic data only: set `INSPECTOR_VISUAL_INFO` to a new file path and run `go test -count=1 -run '^TestVisualFixture$' ./internal/hostplugin`. The test writes the fixture URL into that file and serves the real plugin code with a simulated config API. Opening `/fixture-done` ends it.

The integration test copies a core executable into a new folder under `build/` and uses only generated test credentials:

```powershell
pwsh -NoProfile -File scripts/test-isolated-core.ps1 -CoreExecutable $env:CPA_TEST_CORE_BINARY
```

Against a copy of the installed core, pass `-AllowUnknownApiKeyKind`; that core does not report the auth kind of API-key connections. The optional [test-core patch](patches/cliproxyapi-auth-kind.patch) adds a secret-free `auth_kind` (opt-in via `include_auth_kind`). It applies to a separate checkout of core commit `38fe929502f19f7cce03c69c19aacddf30f1ef5e` only; `*.pre-optin.patch` is historical. The checkout lives in `build/isolated-core-source`, and its workspace and caches in `build/core-build-control`. `build/go.mod` keeps them out of `go test ./...` and must stay.

## Documentation

- [INSTALL.md](INSTALL.md): installation, first use, rollback.
- [RECON.md](RECON.md): versions, plugin ABI, sources and capability limits found locally.
- [ARCHITECTURE.md](ARCHITECTURE.md): trust boundaries, data flow, fail-closed writes.
- [TEST_REPORT.md](TEST_REPORT.md): executed tests and acceptance criteria A01–A20.
- [docs/plugin-conformance.md](docs/plugin-conformance.md): conformance with the CLIProxyAPI plugin docs and the desktop app.
- [docs/requirements.md](docs/requirements.md): the original requirements.
- [docs/plugin-development.md](docs/plugin-development.md): background notes on plugin development for EasyCLIProxyAPI.
- [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md): SDK and example attribution.

The metadata field `GitHubRepository` points to `https://github.com/TheHandsomeHans/cpa-plugin-model-inspector`. License: MIT ([LICENSE](LICENSE)). The plugin is not listed in the official store.
