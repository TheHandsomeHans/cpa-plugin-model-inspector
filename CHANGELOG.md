# Changelog

## Unreleased

- Added an experimental CLIProxyAPI ABI 1 read-only plugin and a registry inventory UI.
- Added an explicitly initiated, read-only models.dev reference lookup and separate source-aware comparison, bounded provider transport, and fail-closed configuration-patch building blocks.
- Added Windows native ABI and browser-fixture tests, Go checks, and a Windows build script.
- Added automatic models.dev matching: the catalog is cached in memory for 24 hours (stale on failed refresh), downloaded when the plugin page opens, and every inventory model is matched by exact ID against a verified first-party provider list (`internal/matching`, `GET /v0/management/model-inspector/matches`). Prefix/suffix and third-party-only associations are shown as suggestions, never as matches. The UI shows match badges, a match filter, reference values per model, and a forced catalog reload.
- Not yet implemented or verified: complete provider and OAuth inventory, full detail comparison, production-safe apply, reload verification, rollback, and real Core/desktop integration. See `TEST_REPORT.md`.
