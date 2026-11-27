# Changelog

## Unreleased

- Added an experimental CLIProxyAPI ABI 1 read-only plugin and a registry inventory UI.
- Added an explicitly initiated, read-only models.dev reference lookup and separate source-aware comparison, bounded provider transport, and fail-closed configuration-patch building blocks.
- Added Windows native ABI and browser-fixture tests, Go checks, and a Windows build script.
- Added automatic models.dev matching: the catalog is cached in memory for 24 hours (stale on failed refresh), downloaded when the plugin page opens, and every inventory model is matched by exact ID against a verified first-party provider list (`internal/matching`, `GET /v0/management/model-inspector/matches`). Prefix/suffix and third-party-only associations are shown as suggestions, never as matches. The UI shows match badges, a match filter, reference values per model, and a forced catalog reload.
- Added reviewed config corrections:
  - Scope: OpenAI-compatible models (`max-context-length`, `display-name`, modalities, `thinking.levels`) and OAuth `oauth.settings` context length.
  - Proposals come only from exact first-party matches. `internal/configpatch` builds the candidate and checks it semantically; `POST /v0/management/model-inspector/plan` serves it.
  - The page writes through the core config API with `If-Match` and chains ETags across sections, then reads back.
  - Also included: undo history with JSON export, an optional config backup download, and a Model Meta Sync guard. The output limit stays read-only because the core has no field for it.
- The isolated core test covers writing, read-back, untouched keys and groups, stale-ETag 412, runtime effect via `/v1beta/models`, and undo for both kinds.
- Distribution through an own plugin store:
  - The plugin metadata now points to the private repository `TheHandsomeHans/cpa-plugin-model-inspector`.
  - Added `store/registry.json`, the store release format in `scripts/package.ps1`, and an offline test with the core's own store client (`scripts/test-store-install.ps1`) for public and private (token) access.
  - `INSTALL.md` now covers the store path; manual install is kept as a fallback.
- 0.1.1: The plugin page now works inside the web UI (CPA Manager Plus).
  - The page allows same-origin framing (`frame-ancestors 'self'`); API responses still forbid framing.
  - Without a host-provided key, the page asks for the management key and keeps it in memory only. A rejected key is dropped.
  - Outdated "read only" wording removed.
- Not yet implemented or verified: complete provider and OAuth inventory, full five-view detail comparison, other API-key provider types (Claude/Codex/Gemini keys), use against the real installed core and desktop WebView, and runtime-effect verification outside the isolated test core. See `TEST_REPORT.md`.
