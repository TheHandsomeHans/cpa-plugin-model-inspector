# Changelog

## 0.5.2

- **Values for EasyCLIProxyAPI client dialogs:** below the cards, each model lists the values its client dialog in EasyCLIProxyAPI asks for (context window, max output tokens, reasoning levels with none shown as disabled, image/PDF/video input, structured output; web search and mid-conversation system messages are not stated by any source). Vendor values come first (live or models.dev), the CLIProxyAPI catalog fills gaps, and every value names its source. "Copy values" copies them as text. "Open in new window" passes the values in the URL fragment: the new window (the system browser when opened from EasyCLIProxyAPI) shows only these values, needs no key and makes no requests, so it can sit next to the dialog. A crafted or oversized fragment is ignored.

## 0.5.1

- **All differences visible:** rows where the effective value (config, else the CLIProxyAPI default) differs from the vendor value are marked in all three cards, including fields the core cannot store for that model ("Differs from vendor (not editable here)"). The dropdown, header and "With differences" filter count editable and other differences separately ("● N editable · M other", "◦" for other-only), so an OAuth model with only non-writable differences is no longer shown as unchanged.

## 0.5.0

- **Pin a model list:**
  - An API-key group (Claude, Gemini, xAI, Meta) without a `models` list serves the core's default catalog, so per-model settings cannot be stored there.
  - The Current card now offers "Pin model list": the group gets exactly today's default models from the CLIProxyAPI catalog, after which every field is editable. Preview, If-Match, read-back and undo apply.
  - Codex is excluded because its defaults depend on the account plan.
  - Trade-off, stated in the preview: later catalog additions are not offered by that group until the list is removed.
- **Background difference screening:** after the matches load, after each apply and every 10 minutes, the page compares every model's config with the vendor proposals, silently.
  - Models with differences are marked in the dropdown ("● … N differences"), in the provider tabs (dot) and in the model header.
  - A "With differences" filter shows only those models.
- **Pending list grouped by model:** a click on a model jumps to it in the picker.
- The read-back of a pinned or removed list is verified by its exact inverse.

## 0.4.0

- **Live provider values:**
  - For API-key connections (OpenAI-compatible, Claude, Gemini, xAI, Codex/Meta with a base URL), the page asks the provider's own models endpoint through the core's `api-call` proxy. The key stays in the core; the request carries only `$TOKEN$`.
  - The request uses the configured headers plus `User-Agent: EasyCLIProxyAPI/1.0`.
  - The new plugin route `/live` parses the answer with bounds and returns only present, well-typed values: display name, context, max output, modalities and reasoning.
  - Silent and non-blocking. The Vendor card prefers live values and tags each one `live` or `models.dev`. OAuth connections are not queried.
- **Vision row:** shows image input for vendor, CLIProxyAPI and config. A switch toggles it for OpenAI-compatible models (input type `image`).
- **Compact view** with text size controls (A−/A+), a System/Light/Dark switch, both remembered in this browser.
- **Export and backups** use the browser's save dialog where available, so you choose the folder; otherwise the browser's download folder is used. The status names the file. Web pages cannot open folders.
- "Core catalog" is now "CLIProxyAPI catalog".
- After apply, the status explains that CLIProxyAPI reloads within about a second, and that clients with their own model settings (for example zcode through EasyCLIProxyAPI) need their model dialog saved again in EasyCLIProxyAPI.

## 0.3.0

- **Visual overhaul:** dark-first, colorful theme taken from the new icon (inline, ids namespaced), light theme via tokens. The header has a toolbar; provider tabs show counts and colored dots. Status badges are colored, and so is the top edge of each card.
- **Fluid layout:** the page uses the full window width. The three cards fill it side by side and share one row grid (CSS subgrid), so each field lines up across Current, Vendor and Core catalog; on narrow windows the cards stack.
- **Dropdown grouped by provider** (`<optgroup>`). Each option names model, provider and match status, and the model header shows provider, auth kind and alias badges.
- **Full settings form** in the Current card, sectioned like a model editor (Basics, Input & output types, Reasoning, Capabilities):
  - display name and context window;
  - input/output types and reasoning levels as toggle chips;
  - thinking budget min/max with "can be turned off (0)" and "dynamic (-1)" switches;
  - "Use all vendor values" and "Reset form".
- **More writable config:**
  - Models in Claude, Codex, Gemini, xAI and Meta API-key groups (`api-keys.<family>[].models[]`): display name, context window, reasoning levels and thinking budget.
  - OpenAI-compatible models also get the thinking budget.
  - If a provider has API-key and OAuth credentials, the card switches between both config targets.
  - The core replaces the catalog thinking profile with a configured `thinking` object (no merge). The first thinking edit therefore also copies the remaining core catalog values. The plugin rejects a thinking object without levels and without a budget maximum above 0, and one whose minimum exceeds its maximum.
- **All values visible:** fields the core cannot store for a model (for example everything but the context window for OAuth) now show the core default that applies and the reason, instead of an empty dash. Vendor and core cards show reasoning levels and budgets, modalities and capabilities.
- A superseded model selection stops issuing requests.
- The integration test edits a Claude API-key group on a real core.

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
