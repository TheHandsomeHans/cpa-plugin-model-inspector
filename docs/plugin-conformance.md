# Plugin conformance

Reference: the CLIProxyAPI plugin docs at help.router-for.me (`plugin/development`, `plugin/management-api`, `plugin/host-callbacks`), checked on 2026-11-28. Where the docs are vague, the core source of tag v8.1.8 decides; that is the core version the installed EasyCLIProxyAPI reports. The desktop app's expectations come from strings in `EasyCLIProxyAPI.exe`, not from its source code.

Status: **met**, **deviation** (with the reason), **n/a**, or **not verifiable**.

## Build, ABI, lifecycle

| Rule | Status | Evidence |
|---|---|---|
| CGO c-shared library exporting `cliproxy_plugin_init` and the `call`/`free_buffer`/`shutdown` table | met | `cmd/model-inspector/main.go`, Windows ABI tests |
| JSON envelopes `{"ok":true,"result":…}` / `{"ok":false,"error":{code,message}}` | met | `internal/hostplugin/plugin.go` (`success`, `failure`) |
| `plugin.register` / `plugin.reconfigure` / `plugin.shutdown` handled | met | `Plugin.Handle` |
| Registration `schema_version` ≤ host version | met | sends 10; v8.1.8 accepts ≤ 11 and needs nothing newer for `management_api` (`internal/pluginhost/rpc_client.go`) |
| Metadata `Name`, `Version`, `Author`, `GitHubRepository`, `ConfigFields` | met | `Logo` is optional and not set |
| Declare only implemented capabilities | met | only `management_api` |
| Plugin-owned config stays backward compatible | met | the plugin has no own config |
| No panics across the ABI, no stray goroutines, clean shutdown | met | `recover` at the export boundary; reference jobs are cancelled on `plugin.quiesce`/`plugin.shutdown` |

## Files, IDs, versions

| Rule | Status | Evidence |
|---|---|---|
| Plugin ID matches `[A-Za-z0-9][A-Za-z0-9._-]{0,127}` | met | `model-inspector` |
| Library name | met | The doc shows `<pluginID>.dll`. The core's store client always writes `<id>-v<version>.dll` (`internal/pluginstore/install.go`, `versionedPluginFileName`) and derives the ID by stripping `-v<version>` (`internal/pluginhost/platform.go`). We ship `model-inspector-v<version>.dll`, which matches. |
| Several versions side by side | met (core behavior) | The host loads the highest version and then deletes unselected older files (`cleanupUnselectedPluginFiles`). A locked file is retried at the next load. |
| Release asset `<id>_<version>_<goos>_<goarch>.zip`, library at the zip root, `checksums.txt` | met | `scripts/package.ps1`; offline test with the core's store client: `scripts/test-store-install.ps1` |
| Registry `schema_version` 1 with `id`, `name`, `description`, `author`, `repository` (`https://github.com/{owner}/{repo}`) | met | `store/registry.json` |
| Version without a leading `v` in the registry; the tag may have one | met | `0.2.0` / tag `v0.2.0` |

## Management routes and the resource page

| Rule | Status | Evidence |
|---|---|---|
| Routes under `/v0/management/…`, management key required (enforced by the host) | met | `/v0/management/model-inspector/{status,inventory,reference,matches,plan}` |
| Resource under `/v0/resource/plugins/<id>/<Path>`, no whitespace, `:`, `*` or `..` in `Path` | met | `index` |
| No privileged action on the unauthenticated resource GET | met | The resource is static HTML; every action calls authenticated routes. |
| Scripts bundled locally, no third-party scripts | met | Inline script and style with CSP hashes, `default-src 'none'`, `connect-src 'self'` |
| No secrets, tokens or credential JSON rendered into HTML | met | Config text is only passed through. JS tests assert that sentinel keys never reach the DOM. |
| Missing management key handled (cross-origin or no stored state) | met | The key box keeps a typed key in memory only and drops it on 401/403. |
| Page reads the key from `localStorage['cli-proxy-auth'].state.managementKey` (the app injects it for same-origin pages) | met | `managementKey()` |
| `management.handle` body as base64 bytes, response `StatusCode`/`Headers`/`Body` | met | `managementRequest` / `managementResponse` |

## Host callbacks

| Rule | Status | Evidence |
|---|---|---|
| Never log secrets, tokens, raw credential JSON or sensitive bodies | met | The plugin does not log. Callbacks used: `host.auth.models`, `host.auth.list`. |
| Prefer `host.http.*` over plugin-owned HTTP | deviation | models.dev is fetched with `internal/transport`, which caps the body size, allows only one HTTPS host and sends no credentials. `host.http.do` would apply the core's proxy settings, but it buffers the whole response into the JSON envelope. Switching to `host.http.do_stream` with the same caps is possible later. Until then, a core-level proxy is not used for the models.dev download. |
| Live provider lookups | met | The browser uses the core's own `api-call` management proxy with the credential's `auth_index` (the key never leaves the core); the plugin's `/live` route only parses the answer with bounds. |
| Forward `host_callback_id` when calling `host.model.*` from `management.handle` | n/a | No model calls; no inference in the plugin. |

## EasyCLIProxyAPI desktop app

| Expectation | Status | Evidence |
|---|---|---|
| Page works in the app's own webview with the injected key | met | Reported by the user (0.1.1) |
| Page works in the web UI (same-origin iframe) | met | `frame-ancestors 'self'` on the resource only; JSON routes keep `'none'` |
| Bottom-right corner left free for the injected `<cpa-plugin-controls>` toolbar | met | `main` has extra bottom padding |
| Light/dark via `prefers-color-scheme` | met | `color-scheme: light dark`, system colors, `light-dark()` |
| Plugin update check of the app (`Failed to fetch latest GitHub release`) | met | The repository is public since 28 November 2026; anonymous requests for `store/registry.json` and `releases/latest` return 200. The app's own update check does not use `plugins.store-auth`, so a private repository showed 404. |
