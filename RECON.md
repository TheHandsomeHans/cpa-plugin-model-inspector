# Reconnaissance

As of 26 November 2026, updated 28 November 2026.

## Local target installation

- Windows amd64; Go 1.27.0 and GCC 13.2.0 are available for builds.
- Desktop app: file version 0.3.120 at the first check. The app's update records later show app v0.3.121 and core v8.1.8.
- The installed core executable reported version 8.1.4 in its build metadata, with commit `38fe929502f19f7cce03c69c19aacddf30f1ef5e`, Go 1.26.10 and `vcs.modified=true`.
  - A version file next to it says 8.1.3.
  - The public commit is therefore a reference, not proof of the binary's exact source.
- Plugin folder: `cpa-quota`, `model-sort`, `model-meta-sync-v0.4.2` and `model-inspector`. After the update from 0.1.0 to 0.1.1, both versions sat side by side. The core loads the highest version and deletes the older file itself (`cleanupUnselectedPluginFiles`, core v8.1.8).
- The running instance, its configuration and credentials were not changed by development work. Native plugins run in the core process; development loads belong in a separate test core only.

## Interfaces verified in the public reference source

- [Plugin ABI](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/sdk/pluginabi/types.go): C ABI 1, RPC schema up to 10 (v8.1.8: 11); `plugin.register`, `management.register`, `management.handle`.
- [Auth callbacks](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/pluginhost/auth_callbacks.go): `host.auth.list` and `host.auth.models` return registered credential information and model IDs.
  - Such a registry inventory proves neither live upstream capability nor plan entitlements.
  - `host.auth.get` reads an auth file and is not needed for the inventory.
- [Callback dispatcher](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/pluginhost/host_callbacks.go): no general `host.config.get`. `config_yaml` is the plugin's own config, not the core config.
- [Management routing](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/pluginhost/management.go): plugin management APIs live under `/v0/management/...`. Static plugin resources under `/v0/resource/plugins/...` are not management-authenticated and hold no sensitive data.
- [Management API v8](https://help.router-for.me/management/apiv8):
  - Credentials, credential models, channel definitions and configuration are separate sources.
  - Config writes can trigger migrations and a reload.
  - The config API supports `ETag` and `If-Match`. Lists are always replaced as a whole.
- OAuth schema ([config_types.go](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/config/config_types.go)): `oauth.settings.<channel>` has a `max-context-length` override with a name and an optional alias.
  - The core matches entries case-insensitively against the model's exposed ID and its source names (`ResolveOAuthModelSetting`); an alias match wins.
  - For a global alias (`oauth.model-alias`), the exposed ID is the alias, so `name=<alias>` takes effect.
- Global aliases: `oauth.model-alias.<channel>[] {name, alias, fork, display-name, force-mapping}`, for OAuth/file-backed channels only. The registry keeps the alias origin internally (`json:"-"`), so it is rebuilt from the config.
- Core model catalog: `router-for-me/models` (`models.json`, refreshed every 3 hours, embedded fallback). Readable per channel via `GET /v8/management/routing/model-definitions/:channel`. Channels: claude, gemini, vertex, aistudio, codex, kimi, antigravity, xai, copilot, devin, meta. No entries exist for openai-compatible providers.
- Full config: `GET/PUT /v8/management/config.yaml` with a strong ETag, `If-Match` → 412, and validation (400/422) before a compare-and-swap write.
- [Windows plugin loader](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/pluginhost/loader_windows.go): a stopped plugin is not unloaded with `FreeLibrary`; Go DLL runtimes stay resident.
- EasyCLIProxyAPI desktop app (from exe strings):
  - Plugin pages open in their own webview.
  - For same-origin pages, the app writes the management key into `localStorage['cli-proxy-auth']` and injects a draggable `<cpa-plugin-controls>` toolbar.
  - The app's own capability catalogs are models.dev and LiteLLM.
  - Its own plugin update check does not use the core's `store-auth`.

- Core `POST /v8/management/requests/api-call` (`api_tools.go`, v8.1.8): body `{auth_index, method, url, header, data}`; only the literal `$TOKEN$` in header values and `data` is replaced with the credential's key. Configured group headers and base URL are not applied by the core. Timeout 60 s, no URL allowlist, unbounded body. Answer `{status_code, header, body}`. API-key entries carry `auth_index` in `GET /v8/management/config/api-keys/...` reads.
- Core reload after a config write: asynchronous; the file watcher debounces 150 ms and rebuilds clients. There is no event stream for config or model changes. `POST /v8/management/models/refresh` refreshes the remote catalogs only.
- Default models of API-key groups (`sdk/cliproxy/service_models.go`, v8.1.8): a group without a non-empty `models` list serves the static catalog (`registry.GetClaudeModels`, `GetGeminiModels`, `GetXAIModels`, `GetMetaModels`; Codex by account plan), minus `excluded-models`. With a list it serves exactly the listed entries. Pinning therefore copies the channel's catalog IDs from `routing/model-definitions/<channel>`. A model then listed in two groups is ambiguous for per-model editing.
- Per-model output limits, capabilities and request parameter mappings exist in the core only as `payload` rules (`default`/`override`/`filter`/`replace` with model patterns). They rewrite every request for that model; the plugin does not write them (user decision, 28 November 2026).
- EasyCLIProxyAPI client configs (source `router-for-me/EasyCLIProxyAPI`): zcode reads `~/.zcode/v2/provider_config.json`, which ECPA writes only when the user saves its ZCode model dialog. It holds context window, max output tokens, input types, capability flags and the reasoning mapping. Plugin pages have no IPC bridge to trigger that save. Client sync stays with ECPA (user decision).

## Capability matrix

| Source / channel | Inventory | Account/plan limit | Write path |
|---|---|---|---|
| Host registry, API key and OAuth | Model IDs per registered credential via `host.auth.models`, as far as the host returns them | The reference host filters API-key entries without a file path from `host.auth.list`; their auth kind is not reliably known. No statement about disabled credentials, live upstream or plan limits | Not through this callback |
| Core model catalog per channel | `routing/model-definitions/:channel` | Not account-specific | Read-only; applies when the config sets no value |
| `api-keys.openai-compatibility` | `GET /v8/management/config/api-keys/openai-compatibility` (JSON, keys in plain text, ETag = SHA-256 of the raw file) | — | `PUT` with `If-Match`; the list is replaced whole. Per model: `max-context-length`, `display-name`, input/output modalities, `thinking.levels`; no output-limit field. Verified on the test core: write, read-back, 412 on a stale ETag, runtime effect via `/v1beta/models`, undo |
| `api-keys.{claude,codex,gemini,xai,meta}` (v8 groups) | `GET /v8/management/config/api-keys/<family>` (JSON list of groups with `keys` and `models`, 404 if absent) | — | `PUT` with `If-Match`; the list is replaced whole. Per model entry (`ClaudeModel`/`CodexModel`/`GeminiModel` in core v8.1.8): `display-name`, `max-context-length`, `thinking.{levels,min,max,zero-allowed,dynamic-allowed}`; no modality or output-limit field. Only models already listed in exactly one group are edited. Verified on a copy of the installed core: group created through the config API, five fields written through `/plan`, read back, key unchanged, runtime context via `/v1beta/models` |
| `oauth.settings.<channel>` | `GET /v8/management/config/oauth/settings` (404 if absent) | Override per channel and exposed model ID. An existing alias entry takes precedence and blocks automatic editing | `PUT` of the whole map with `If-Match`; `max-context-length` only. Verified on the test core, including runtime effect and undo |
| Vendor/provider references | Only for an unambiguously matched model | Gateway and account limits are not automatically identical | A reference is no permission to write |

A separate copy of the installed core executable loaded and registered the DLL. Synthetic Codex OAuth fixtures appeared separately; the synthetic OpenAI-compatible API-key connection appeared with its models but with `auth_kind: unknown`. Not verified: complete API-key config groups and their classification, disabled accounts, real plan-dependent OAuth entitlements, and Windows backup ACLs.

The optional `auth_kind` in `HostAuthModels` comes from `auth.AuthKind()` of the same auth snapshot. It was implemented and tested in a separate test core on the reference commit, with synthetic credentials.
- It is returned only after the opt-in `include_auth_kind: true`.
- The plugin normalizes `apikey` to `api_key` and reports a contradiction as a conflict.
- The [test-core patch](patches/cliproxyapi-auth-kind.patch) is not applied to the production installation. Older hosts stay at `unknown`.
- The value is the core's classification, not proof of working access.

## Write path and remaining limits (27 November 2026)

- **Writer coordination:**
  - v8 config routes write with compare-and-swap. `WriteConfigFileCAS` re-checks identity and bytes under an exclusive lock (`internal/config/config_file.go:63-83`). With `If-Match`, a mismatch returns 412, even if another writer such as Model Meta Sync wrote in between.
  - The [Windows file lock](https://github.com/router-for-me/CLIProxyAPI/blob/38fe929502f19f7cce03c69c19aacddf30f1ef5e/internal/config/config_file_windows.go) is advisory only, so another writer is detected, not blocked.
  - [Model Meta Sync v0.4.2](https://github.com/LIEGU0317/cpa-plugin-model-meta-sync/blob/v0.4.2/plugin/sync.go) writes directly to the file. In the modes `always`/`overwrite`/`refresh` or with `overwrite_fields`, it would overwrite corrections at the next start.
  - The inspector blocks writing in that case and whenever the plugin list cannot be read. In its default mode `missing`, Meta Sync fills only missing fields.
- **Backup:** `GET` returns a projected view, not a byte-exact backup. Undo is therefore semantic: it restores the old value with the precondition "current value == written value" and writes with `If-Match` again. On the test core the section was equal to the original afterwards.
- **Semantic diff:** `internal/configpatch` removes the chosen fields from original and candidate and requires equality. Any other change (keys, other models or groups, unknown fields) is rejected.
- **Reload** is asynchronous and gives no feedback (`handler.go:304-320`).
  - `/v1/models` filters out `context_length`. In the Gemini format of `/v1beta/models`, the value appears as `inputTokenLimit` unless the model has its own `InputTokenLimit`.
  - On the test core this verifies the runtime effect for API-key and OAuth overrides. The page itself verifies stored values only, because it has no client API key.
- **Normalization:** every v8 write re-encodes the file. Anchors are expanded, a legacy layout is migrated, and unknown sections are commented out (`config_v8.go:597-668`). Comments in the replaced list are lost, as verified on the test core. The preview says so.
- **Test client note:** a rejected PUT with an unread body ends in a TCP reset on Windows. The test script checks 412 with an empty body.
