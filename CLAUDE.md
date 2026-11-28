# CPA Model Inspector

Native Go plugin (CLIProxyAPI C ABI 1, `c-shared` DLL) for EasyCLIProxyAPI. Goal: inventory the models of all API-key and OAuth connections, compare them with vendor data (models.dev, vendor APIs, model cards) and the core's own catalog, and write correct metadata safely into the core config.

**Language:** talk to the user in German. Everything in the repository (code, identifiers, comments, docs, commit messages, UI text) is English.

## Hard rules

- **Never touch the production EasyCLIProxyAPI/core instance**: do not stop or restart processes, do not change configuration, auth files or plugins there, do not load the DLL there. Integration tests only through `scripts/test-isolated-core.ps1` with synthetic credentials.
- Never read, print or commit `managementkey.txt` or any other keys/tokens. No secrets in logs, UI, cache, tests or fixtures.
- No inference or paid LLM calls in regular plugin operation.
- No invented endpoints or model values. Unknown values stay `unknown`; provenance is always carried along.
- Config changes go exclusively through the core config API with `If-Match`, after a preview and confirmation in the browser. The plugin itself never reads or writes the config (no file access). Logic in `internal/configpatch`; flows and limits in `RECON.md` and `ARCHITECTURE.md`.
- Config sections contain API keys in plain text: never log, store or render them as UI text. In the browser, pass them through as raw text only (no `JSON.parse` before writing back).
- Native plugins run inside the core process: no panics across the ABI boundary, no uncontrolled goroutines, clean shutdown.
- Plugin rules: follow the official docs at help.router-for.me (plugin development, management API, host callbacks); conformance is tracked in `docs/plugin-conformance.md`.

## Layout

- `cmd/model-inspector/` – C ABI entry (`main.go`), Windows ABI tests
- `internal/hostplugin/` – plugin logic, management routes, embedded UI (`resource.html/js/css`, `icon.svg` = copy of the root `icon.svg`, a test keeps them identical), models.dev download (`reference.go`)
- Writable config: the core schema decides (see `RECON.md` capability matrix). A configured `thinking` object replaces the catalog profile in the core, never write partial thinking objects.
- `internal/catalog/` – normalized metadata model with provenance, comparison/recommendation
- `internal/reference/` – models.dev catalog parser
- `internal/transport/` – bounded, SSRF-safe HTTP fetch (headers/proxy)
- `internal/matching/` – inventory → models.dev (exact first-party ID, case-insensitive fallback, otherwise suggestions)
- `internal/configpatch/` – proposals, candidates and semantic check for config sections
- `internal/safepatch/` – older fail-closed framework, superseded by the core's own `If-Match` path, unused
- `patches/` – optional test-core patch (`auth_kind`); `*.pre-optin.patch` is historical, do not use
- `docs/` – requirements, plugin development notes, conformance checklist
- `build/` (gitignored, ~4 GB) – isolated core checkout, test core executable, caches. `build/go.mod` must stay, otherwise `go test ./...` picks these files up.

## Commands

```powershell
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
node internal/hostplugin/resource_test.js
pwsh -NoProfile -File scripts/build.ps1 -OutputDirectory 'dist/<new-folder>'   # tests + DLL; never overwrites existing output
```

Live test against models.dev only on request: `$env:INSPECTOR_LIVE_REFERENCE='1'` + `go test -count=1 -run '^TestLiveReferenceCatalog$' ./internal/hostplugin`.

Visual check with synthetic data: `INSPECTOR_VISUAL_INFO=<new file>` + `go test -count=1 -run '^TestVisualFixture$' ./internal/hostplugin`; the URL lands in that file, `/fixture-done` stops it.

The DLL must be named `model-inspector-v<version>.dll` (the core derives the plugin ID from it; the store writes the same name).

Release (own store, repository `TheHandsomeHans/cpa-plugin-model-inspector`):
1. `scripts/build.ps1`
2. `scripts/package.ps1`: store format `model-inspector_<version>_windows_amd64.zip` and `checksums.txt`.
3. `scripts/test-store-install.ps1`: offline with the core's store client.
4. `gh release create v<version>` with both assets, only after the user's explicit approval.

The version lives in `internal/hostplugin/plugin.go`, `scripts/build.ps1`, `scripts/package.ps1`, `scripts/test-store-install.ps1` and `store/registry.json`.

## Docs

Update `TEST_REPORT.md` (acceptance criteria A01–A20) and `CHANGELOG.md` on relevant changes. Record only proven results, briefly. Background: `RECON.md`, `ARCHITECTURE.md`, original brief in `docs/requirements.md`.
