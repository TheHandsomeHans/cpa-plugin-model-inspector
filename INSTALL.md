# Installation, first use and rollback

This guide adds the Model Inspector to an existing EasyCLIProxyAPI installation. The regular path is the **own plugin store**: the repository `TheHandsomeHans/cpa-plugin-model-inspector` provides releases and [store/registry.json](store/registry.json). Manual installation is the fallback in section 6. Every step can be undone. The commands use the path of an example installation (`C:\EasyCLIProxyAPI\cpa-core`); adjust `$core` if yours is elsewhere.

> **Risk:** native plugins run inside the core process, so a plugin fault can affect the core. Tests ran against an isolated test core and against a copy of the installed core executable with synthetic data (see [TEST_REPORT.md](TEST_REPORT.md)). Plan the first use for a time when a short proxy outage does not matter.

## What the plugin does and does not do

- **Reads:**
  - The inventory from the host registry.
  - The public models.dev catalog: downloaded when the page opens, at most every 24 hours, without credentials.
  - The core's own model catalog and the global OAuth aliases, via the management API.
  - No inference, no LLM cost.
- **Writes** only after your click and a preview:
  - The plugin page writes through the core's config API with `If-Match`.
  - The plugin itself never touches `config.yaml`.
- **What can be written:**
  - OpenAI-compatible providers: `display-name`, `max-context-length`, input/output modalities, `thinking.levels` and the thinking budget.
  - Models listed in Claude, Codex, Gemini, xAI or Meta API-key groups: `display-name`, `max-context-length`, `thinking.levels` and the thinking budget.
  - OAuth channels: `oauth.settings.<channel>` `max-context-length`.
  - Not output limits or capabilities; the core config has no per-model field for them.
  - A whole config file, through **Import config** (with a summary and confirmation first).
- **Side effect of every write:** the core replaces the whole `api-keys.openai-compatibility` list or `oauth.settings` map. **Comments inside are lost**, and keys are sorted alphabetically. The core reformats the rest of the file too.

## 1. Preparation

### 1.1 GitHub token (only for a private fork)

The repository is public since 28 November 2026, so this step is not needed. It applies only if you install from a private fork, which needs read access for `store/registry.json` and the release files.

1. Create a new token on GitHub under **Settings → Developer settings → Personal access tokens → Fine-grained tokens**:
   - **Repository access:** Only select repositories → `cpa-plugin-model-inspector`.
   - **Permissions:** Repository permissions → **Contents: Read-only**. Metadata: Read-only is set automatically.
   - **Expiry:** your choice. After it expires, only store requests fail; the installed plugin keeps running.
2. Store the token as a user environment variable. Paste it yourself when prompted, so it never lands in the config:

   ```powershell
   [Environment]::SetEnvironmentVariable('CPA_STORE_GITHUB_TOKEN', (Read-Host 'GitHub token' -MaskInput), 'User')
   ```

3. **Quit EasyCLIProxyAPI completely and start it again** so the core inherits the variable. If the store later reports `plugin store auth env CPA_STORE_GITHUB_TOKEN is empty`, sign out of Windows once and back in.

The desktop app's own plugin update check does not use this token. For a private repository it shows `Failed to fetch latest GitHub release (404 Not Found)`. Installing and updating through the core's store still works.

### 1.2 Check Model Meta Sync

Model Meta Sync writes the same model fields directly into the file. In its default mode `missing` it only fills missing fields and does not interfere. With `mode: always` (or `overwrite`/`refresh`) or with `overwrite_fields`, it would overwrite corrections at the next start. The inspector then blocks writing and shows a notice.

If you do not need Model Meta Sync, disable it in EasyCLIProxyAPI under **Plugins**. Alternatively, set `sync_on_start: false` and `interval_minutes: 0` in its settings.

### 1.3 Make a backup

This copy is **byte-exact** and your most important way back. It contains your API keys; keep it private.

```powershell
$core = 'C:\EasyCLIProxyAPI\cpa-core'
$backup = Join-Path $env:USERPROFILE ("cpa-backup-" + (Get-Date -Format 'yyyyMMdd-HHmmss'))
New-Item -ItemType Directory -Path $backup | Out-Null
Copy-Item "$core\config.yaml" $backup
Copy-Item "$core\plugins" $backup -Recurse
(Get-FileHash "$backup\config.yaml" -Algorithm SHA256).Hash | Set-Content "$backup\config.yaml.sha256"
"Backup: $backup"
```

## 2. Add the store and install

1. **Add the store source.** Add these entries under the existing `plugins:` section of `config.yaml`. Use EasyCLIProxyAPI's config editor, or a text editor while EasyCLIProxyAPI is closed. `store-auth` is only needed for a private fork; with the public repository, `store-sources` alone is enough:

   ```yaml
   plugins:
     # ... existing entries (enabled, dir, configs) stay unchanged ...
     store-sources:
       - https://raw.githubusercontent.com/TheHandsomeHans/cpa-plugin-model-inspector/main/store/registry.json
     store-auth:
       - match: https://raw.githubusercontent.com/TheHandsomeHans/cpa-plugin-model-inspector/
         apply-to: [registry]
         type: bearer
         token-env: CPA_STORE_GITHUB_TOKEN
       - match: https://api.github.com/repos/TheHandsomeHans/cpa-plugin-model-inspector/
         apply-to: [metadata, artifact]
         type: bearer
         token-env: CPA_STORE_GITHUB_TOKEN
   ```

   The token applies only to URLs of this one repository. The official store stays a source.

2. **Install.** In EasyCLIProxyAPI under **Plugins → Store**, the extra source shows **Model Inspector**. Click Install. The core then:
   - downloads the latest release (`model-inspector_<version>_windows_amd64.zip` and `checksums.txt`),
   - checks the SHA-256 checksum and aborts on a mismatch,
   - stores the DLL as `plugins\windows\amd64\model-inspector-v<version>.dll`,
   - enables the plugin in the config (`plugins.configs.model-inspector`).

   If the store says a restart is needed, restart EasyCLIProxyAPI.

3. **Model Inspector** appears in the plugin menu. Open it.

**Updates:** a new release shows up in the store as an update and installs the same way. The core loads the highest version. It deletes the older DLL itself; if the file is still locked, it does so at the next start.

## 3. First use: read first, then one single change

1. **Read only:**
   - Check that the inventory, providers and models look plausible.
   - Wait until the top shows "models.dev catalog retrieved … (current)".
   - Pick a few well-known models in the **Model** dropdown and compare the three cards: Current, Vendor, CLIProxyAPI catalog.
2. **One single change:**
   1. Pick an OpenAI-compatible model whose badge says "models.dev match".
   2. In the **Current** card, click **Use vendor value** under **Context window**. The old value now appears struck through in red, and the change is queued.
   3. Click **Export config** (in addition to the backup from 1.3).
   4. Click **Review & apply** and check the "old → new" line and the notes.
   5. Click **Apply previewed changes**. Expect "Saved and read back".
3. **Check outside the plugin:**
   - Check in EasyCLIProxyAPI's provider editor that the model has the value.
   - Send a normal request through that provider.
   - Check that the other providers still work.
4. Only then apply more values, for example with **Queue missing vendor values** (acts on the models in the current filter).

## 4. Rollback

Pick the smallest step that fits:

| Situation | Rollback |
|---|---|
| A queued change should not be written | **↺ Revert** at the field, **Remove** in the pending list, or **Discard all changes**. |
| One written change should go | In "Changes in this session", click **Queue undo**, then review and apply. The history lives only while the page is open; use **Export history** first if you want to keep the values. |
| Several changes should go, or the page is already closed | Reset the values in EasyCLIProxyAPI's provider editor, or restore the config (next rows). |
| Restore a config exported from the page | **Import config**, pick the file, check the summary, confirm. The current config is downloaded first unless you untick that. |
| Config back to the state before installation | Quit EasyCLIProxyAPI, run `Copy-Item "$backup\config.yaml" "$core\config.yaml" -Force`, start EasyCLIProxyAPI. Later config changes not made by the plugin are lost too. |
| Turn the plugin off | Disable `model-inspector` in EasyCLIProxyAPI under **Plugins**. Config values stay as they are. |
| Remove the plugin | Remove `model-inspector` under **Plugins**. Alternatively: disable it, quit EasyCLIProxyAPI, run `Remove-Item "$core\plugins\windows\amd64\model-inspector-v*.dll"`, start again. The core manages the shadow copy under `.shadow` itself. |
| Remove the own store | Delete the `store-sources` and `store-auth` entries from section 2, step 1. Remove the environment variable with `[Environment]::SetEnvironmentVariable('CPA_STORE_GITHUB_TOKEN', $null, 'User')` and revoke the token on GitHub. |
| The core no longer starts after installation | Quit EasyCLIProxyAPI, remove the DLL as above, start again. If that does not help, restore the config from the backup. |

## 5. Verified before release

- The core's store client (`sdk/pluginstore`, install type `github-release`) installed the release package offline (`scripts/test-store-install.ps1`). The test covers:
  - public access, and private access with a token through exactly the `store-auth` rules from section 2;
  - abort without a token and with a tampered checksum;
  - the installed DLL is byte-identical to the build.
- A real store install from GitHub was done by the user with 0.1.0. The plugin page worked in the desktop app, and from 0.1.1 also in the web UI.

## 6. Fallback: manual installation

Only if the store cannot be used. Download `model-inspector_<version>_windows_amd64.zip` and `checksums.txt` from the release and unpack the ZIP to `$pkg`.

```powershell
$pkg = 'C:\path\to\unpacked\package'
$version = '0.2.0'
# The ZIP hash must match checksums.txt:
(Get-FileHash "C:\path\to\model-inspector_${version}_windows_amd64.zip" -Algorithm SHA256).Hash.ToLower()
```

1. Quit EasyCLIProxyAPI and make sure no core is running: `Get-Process cli-proxy-api -ErrorAction SilentlyContinue` must print nothing.
2. Copy the DLL. The command stops instead of overwriting an existing file:

   ```powershell
   $target = "$core\plugins\windows\amd64\model-inspector-v$version.dll"
   if (Test-Path $target) { throw "$target already exists - follow section 4 (remove the plugin) first." }
   Copy-Item "$pkg\model-inspector-v$version.dll" $target
   ```

3. Start EasyCLIProxyAPI and enable `model-inspector` under **Plugins**. A newly found plugin starts disabled.

## 7. Known limits

- The page verifies saved values. That the core applies them after its asynchronous reload is verified on the test core only.
- Cores without the optional [auth_kind patch](patches/cliproxyapi-auth-kind.patch) show API-key connections as "Unknown". Editing OpenAI-compatible providers still works.
- A model listed in several API-key groups of the same provider is not editable. A group without a `models` list needs "Pin model list" first; this freezes the group at today's default models.
- Vendor values are used only for an exact models.dev match at a first party (letter case may differ). Ambiguous or similar IDs stay suggestions. You can still type values yourself.
