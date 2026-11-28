# Changelog

## 0.2.0

- **Comparison view:** pick a model (one entry per provider and model) from a filtered dropdown with prev/next buttons. Three cards sit side by side in a horizontally scrollable strip: Current (config), Vendor (models.dev) and Core catalog (`routing/model-definitions/<channel>`, the values the core applies when the config sets none). The long model list is gone; the credentials list moved into a collapsible section.
- **Alias detection:** native ID, provider alias (`models[].alias`) or global OAuth alias (`oauth.model-alias`). For an alias, vendor and core values are looked up by the upstream name; `/plan` accepts `match_id` and reports `upstream`, `alias`, `match_id` and the full `reference_values`.
- **Editing in place:**
  - The Current card has inputs for every writable field. Modalities and thinking levels use checkboxes limited to the allowlists.
  - Every difference from the configured value is queued automatically. The old value appears struck through in red, with a per-field revert.
  - "Use vendor value" takes the models.dev value. Clearing a field queues its removal.
- **Config export and import** at the top of the page. Import:
  - shows a top-level summary first,
  - downloads the current config (optional, on by default),
  - then replaces the file via `PUT /v8/management/config.yaml` with `If-Match`.

  Core validation errors are shown.
- **Matching:** the same ID up to letter case counts as a match when exactly one first party lists it (rule `exact_case_insensitive`); several such hits stay ambiguous.
- **Repository in English:** docs translated. The original brief and the plugin development notes moved to `docs/`.
- **Conformance:** `docs/plugin-conformance.md` checks the plugin against the official plugin docs and core v8.1.8. Deviation: models.dev is still fetched with the plugin's own bounded transport instead of `host.http.*`.
- The integration test also covers config export/import and installs the DLL under its own file name.

## 0.1.1

- The plugin page works inside the web UI (CPA Manager Plus):
  - The page allows same-origin framing (`frame-ancestors 'self'`); API responses still forbid framing.
  - Without a host-provided key, the page asks for the management key and keeps it in memory only. A rejected key is dropped.
- Outdated "read only" wording removed.

## 0.1.0

- Native CLIProxyAPI ABI 1 plugin with a registry inventory UI.
- Automatic models.dev matching:
  - The catalog is cached in memory for 24 hours (stale after a failed refresh) and downloaded when the page opens.
  - Exact first-party IDs count as matches; prefix/suffix and third-party associations are suggestions only.
- Reviewed config corrections:
  - Scope: OpenAI-compatible models (`max-context-length`, `display-name`, modalities, `thinking.levels`) and OAuth `oauth.settings` context length.
  - Writes go through the core config API with `If-Match`, with ETags chained across sections and a read-back afterwards.
  - Session undo history, a Model Meta Sync guard and a config backup download.
- Distribution through an own plugin store (`store/registry.json`, release format from `scripts/package.ps1`, offline store test).
- Windows ABI, browser fixture and isolated-core tests.
