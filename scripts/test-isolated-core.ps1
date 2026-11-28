# Requires PowerShell 7 on Windows. This test never signals or terminates a process.
param(
    [Parameter(Mandatory = $true)] [string] $CoreExecutable,
    [string] $PluginDll = (Join-Path (Split-Path -Parent $PSScriptRoot) 'dist/build-0.3.0/model-inspector-v0.3.0.dll'),
    # Cores without the optional auth_kind patch report API-key connections as
    # unknown. This switch reports that known gap as a warning instead of
    # failing, so the write-path checks still run against such a core.
    [switch] $AllowUnknownApiKeyKind
)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows -or $PSVersionTable.PSVersion.Major -lt 7) { throw 'Windows and PowerShell 7 are required.' }
foreach ($command in @('Get-NetTCPConnection', 'Get-Process')) {
    if (-not (Get-Command $command -ErrorAction SilentlyContinue)) { throw "Required command is unavailable: $command" }
}
$project = Split-Path -Parent $PSScriptRoot
$coreSource = (Resolve-Path -LiteralPath $CoreExecutable).Path
$pluginSource = (Resolve-Path -LiteralPath $PluginDll).Path
$buildRoot = Join-Path $project 'build'
if (Test-Path -LiteralPath $buildRoot) {
    $item = Get-Item -LiteralPath $buildRoot -Force
    if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Build directory must not be a reparse point.' }
} else { [void][IO.Directory]::CreateDirectory($buildRoot) }
$root = Join-Path $buildRoot ('core-fixture-' + [Guid]::NewGuid().ToString('N'))
$auth = Join-Path $root 'auth'
$pluginDir = Join-Path $root 'plugins'
$pluginPlatform = Join-Path $pluginDir 'windows/amd64'
$profile = Join-Path $root 'profile'
foreach ($dir in @($root, $auth, $pluginPlatform, $profile, (Join-Path $root 'tmp'), (Join-Path $root 'static'))) {
    [void][IO.Directory]::CreateDirectory($dir)
}
$core = Join-Path $root 'isolated-core.exe'
[IO.File]::Copy($coreSource, $core, $false)
[IO.File]::Copy($pluginSource, (Join-Path $pluginPlatform ([IO.Path]::GetFileName($pluginSource))), $false)

$random = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(24)).ToLowerInvariant()
$password = 'test-only-' + $random
$syntheticApiKey = 'synthetic-api-key-' + $random
$syntheticApiKey2 = 'synthetic-api-key-two-' + $random
$syntheticOAuthA = 'synthetic-oauth-access-a-' + $random
$syntheticOAuthB = 'synthetic-oauth-access-b-' + $random
$utf8 = [Text.UTF8Encoding]::new($false)
foreach ($account in @(@('a', $syntheticOAuthA, 'free'), @('b', $syntheticOAuthB, 'plus'))) {
    $data = @{ type = 'codex'; access_token = $account[1]; expired = '2099-01-01T00:00:00Z'; email = ('fixture-' + $account[0] + '@example.invalid'); plan_type = $account[2]; disabled = $false }
    [IO.File]::WriteAllText((Join-Path $auth ('fixture-' + $account[0] + '.json')), ($data | ConvertTo-Json -Compress), $utf8)
}
# Reserve a separate local sink so no synthetic request can reach another service.
$denyListener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
$denyListener.Start()
$denyPort = ([Net.IPEndPoint]$denyListener.LocalEndpoint).Port
# Close every sink connection at once, so background fetches of the core fail
# immediately instead of waiting for their timeouts (which stalls config reloads).
$denyJob = Start-ThreadJob -ArgumentList $denyListener -ScriptBlock {
    param($sink)
    try { while ($true) { $client = $sink.AcceptTcpClient(); $client.Client.LingerState = [Net.Sockets.LingerOption]::new($true, 0); $client.Close() } } catch { }
}
$denyUrl = 'http://127.0.0.1:' + $denyPort
$listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
try { $listener.Start(); $port = ([Net.IPEndPoint]$listener.LocalEndpoint).Port } finally { $listener.Stop() }
if (@(Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue).Count -ne 0) { throw 'Selected test port became occupied.' }
function YamlPath([string] $path) { return "'" + $path.Replace('\', '/').Replace("'", "''") + "'" }
$config = @"
config-version: 8
server:
  host: '127.0.0.1'
  port: $port
  discovery:
    enabled: false
  kv-store:
    disabled: true
management:
  allow-remote: false
  secret-key: '$password'
  disable-control-panel: true
  disable-auto-update-panel: true
access:
  api-keys:
    - 'synthetic-client-$random'
requests:
  proxy-url: '$denyUrl'
oauth:
  auth-dir: $(YamlPath $auth)
plugins:
  enabled: true
  dir: $(YamlPath $pluginDir)
  configs:
    model-inspector:
      enabled: true
api-keys:
  openai-compatibility:
    - name: 'fixture-provider'
      prefix: 'fixture'
      base-url: '$denyUrl/v1'
      keys:
        - api-key: '$syntheticApiKey'
      models:
        - name: 'synthetic-model'
          alias: 'synthetic-alias'
    # Second group: must stay unchanged by every write.
    - name: 'untouched-provider'
      base-url: '$denyUrl/v1'
      keys:
        - api-key: '$syntheticApiKey2'
      models:
        - name: 'untouched-model'
          max-context-length: 4242
"@
$configPath = Join-Path $root 'config.yaml'
[IO.File]::WriteAllText($configPath, $config, $utf8)

function Read-AsciiLine([IO.Stream] $stream) {
    $bytes = [Collections.Generic.List[byte]]::new()
    while ($bytes.Count -lt 16384) {
        $b = $stream.ReadByte()
        if ($b -lt 0) { throw 'Unexpected end of HTTP headers.' }
        if ($b -eq 10) { return [Text.Encoding]::ASCII.GetString($bytes.ToArray()).TrimEnd("`r") }
        $bytes.Add([byte]$b)
    }
    throw 'HTTP header exceeds limit.'
}
function Invoke-FixtureGet([int] $listenPort, [int] $pidOwner, [string] $path, [string] $key) {
    return Invoke-FixtureRequest $listenPort $pidOwner 'GET' $path $key $null @{}
}
function Invoke-FixtureRequest([int] $listenPort, [int] $pidOwner, [string] $method, [string] $path, [string] $key, [string] $requestBody, [hashtable] $extraHeaders) {
    $tcp = [Net.Sockets.TcpClient]::new()
    try {
        $connect = $tcp.ConnectAsync([Net.IPAddress]::Loopback, $listenPort)
        if (-not $connect.Wait(3000)) { throw 'Test connection timed out.' }
        $owners = @(Get-NetTCPConnection -State Listen -LocalPort $listenPort -ErrorAction SilentlyContinue)
        if ($owners.Count -ne 1 -or $owners[0].OwningProcess -ne $pidOwner -or $owners[0].LocalAddress -ne '127.0.0.1') {
            throw 'Listener does not belong exclusively to the isolated test process.'
        }
        $tcp.ReceiveTimeout = 5000; $tcp.SendTimeout = 5000
        $stream = $tcp.GetStream()
        $header = if ($key) { "Authorization: Bearer $key`r`n" } else { '' }
        foreach ($name in $extraHeaders.Keys) { $header += "${name}: $($extraHeaders[$name])`r`n" }
        $payload = if ($null -ne $requestBody) { [Text.Encoding]::UTF8.GetBytes($requestBody) } else { [byte[]]::new(0) }
        if ($null -ne $requestBody) { $header += "Content-Length: $($payload.Length)`r`n" }
        $wire = [Text.Encoding]::ASCII.GetBytes("$method $path HTTP/1.0`r`nHost: 127.0.0.1`r`n${header}Connection: close`r`n`r`n")
        $stream.Write($wire, 0, $wire.Length)
        if ($payload.Length -gt 0) { $stream.Write($payload, 0, $payload.Length) }
        $status = Read-AsciiLine $stream
        if ($status -notmatch '^HTTP/1\.[01] (\d{3})') { throw 'Invalid test HTTP response.' }
        $code = [int]$Matches[1]
        $responseHeaders = @{}
        while (($line = Read-AsciiLine $stream) -ne '') {
            $sep = $line.IndexOf(':')
            if ($sep -gt 0) { $responseHeaders[$line.Substring(0, $sep).Trim().ToLowerInvariant()] = $line.Substring($sep + 1).Trim() }
        }
        $body = [IO.MemoryStream]::new()
        try {
            $buffer = [byte[]]::new(8192)
            while (($n = $stream.Read($buffer, 0, $buffer.Length)) -gt 0) {
                if ($body.Length + $n -gt 16777216) { throw 'Test response exceeds limit.' }
                $body.Write($buffer, 0, $n)
            }
            return [PSCustomObject]@{ Status = $code; Headers = $responseHeaders; Body = [Text.Encoding]::UTF8.GetString($body.ToArray()) }
        } finally { $body.Dispose() }
    } finally { $tcp.Dispose() }
}

$psi = [Diagnostics.ProcessStartInfo]::new()
$psi.FileName = $core; $psi.WorkingDirectory = $root; $psi.UseShellExecute = $false
$psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true; $psi.CreateNoWindow = $true
foreach ($arg in @('-config', $configPath, '-password', $password, '-local-model')) { $psi.ArgumentList.Add($arg) }
$psi.Environment.Clear()
$psi.Environment['SystemRoot'] = $env:SystemRoot
$psi.Environment['WINDIR'] = $env:SystemRoot
$psi.Environment['PATH'] = Join-Path $env:SystemRoot 'System32'
$psi.Environment['USERPROFILE'] = $profile
$psi.Environment['HOME'] = $profile
$psi.Environment['APPDATA'] = Join-Path $profile 'AppData/Roaming'
$psi.Environment['LOCALAPPDATA'] = Join-Path $profile 'AppData/Local'
$psi.Environment['TEMP'] = Join-Path $root 'tmp'
$psi.Environment['TMP'] = Join-Path $root 'tmp'
$psi.Environment['MANAGEMENT_STATIC_PATH'] = Join-Path $root 'static'
$psi.Environment['HTTP_PROXY'] = $denyUrl
$psi.Environment['HTTPS_PROXY'] = $denyUrl
$psi.Environment['NO_PROXY'] = '127.0.0.1,localhost'
$process = [Diagnostics.Process]::new(); $process.StartInfo = $psi
$outId = 'fixture-stdout-' + [Guid]::NewGuid().ToString('N')
$errId = 'fixture-stderr-' + [Guid]::NewGuid().ToString('N')
$outSub = Register-ObjectEvent -InputObject $process -EventName OutputDataReceived -SourceIdentifier $outId
$errSub = Register-ObjectEvent -InputObject $process -EventName ErrorDataReceived -SourceIdentifier $errId
$started = $false
try {
    if (-not $process.Start()) { throw 'Test Core did not start.' }
    $started = $true
    $process.BeginOutputReadLine(); $process.BeginErrorReadLine()
    $clock = [Diagnostics.Stopwatch]::StartNew(); $ready = $false
    while ($clock.Elapsed.TotalSeconds -lt 25) {
        $remaining = [Math]::Max(1, [int][Math]::Ceiling(25 - $clock.Elapsed.TotalSeconds))
        $event = Wait-Event -SourceIdentifier $outId -Timeout $remaining
        if ($null -eq $event) { break }
        $line = $event.SourceEventArgs.Data
        Remove-Event -EventIdentifier $event.EventIdentifier
        if ($line -and $line.Contains('API server started successfully')) { $ready = $true; break }
        if ($null -eq $line) { break }
    }
    if (-not $ready) { throw 'Test Core did not report readiness.' }
    if ($process.HasExited) { throw 'Test Core exited before inspection.' }
    $heartbeat = Invoke-FixtureGet $port $process.Id '/keep-alive' $password
    if ($heartbeat.Status -ne 200) { throw "Test keep-alive returned $($heartbeat.Status)." }
    $unauth = Invoke-FixtureGet $port $process.Id '/v0/management/model-inspector/status' ''
    $status = Invoke-FixtureGet $port $process.Id '/v0/management/model-inspector/status' $password
    Write-Host "Plugin status: unauthenticated=$($unauth.Status), authenticated=$($status.Status)."
    if ($status.Status -ne 200) {
        $listing = Invoke-FixtureGet $port $process.Id '/v8/management/plugins' $password
        Write-Host "Core plugin listing HTTP status: $($listing.Status)."
        if ($listing.Status -eq 200) {
            $listData = $listing.Body | ConvertFrom-Json
            Write-Host "Plugin listing fields: $(($listData.PSObject.Properties.Name -join ', '))."
            Write-Host "Fixture plugin listed: $($listing.Body.Contains('model-inspector'))."
        }
        throw "Plugin status returned $($status.Status)."
    }
    if ($unauth.Status -ne 401 -and $unauth.Status -ne 403 -and $unauth.Status -ne 404) { throw "Unexpected unauthenticated status: $($unauth.Status)." }
    $inventory = Invoke-FixtureGet $port $process.Id '/v0/management/model-inspector/inventory' $password
    if ($inventory.Status -ne 200) { throw "Inventory returned $($inventory.Status)." }
    foreach ($secret in @($syntheticApiKey, $syntheticApiKey2, $syntheticOAuthA, $syntheticOAuthB, $password, 'fixture-a@example.invalid', 'fixture-b@example.invalid')) {
        if ($inventory.Body.Contains($secret)) { throw 'Synthetic sensitive fixture appeared in inventory.' }
    }
    $data = $inventory.Body | ConvertFrom-Json
    $oauth = @($data.credentials | Where-Object { $_.auth_kind -eq 'oauth' })
    $api = @($data.credentials | Where-Object { $_.auth_kind -eq 'api_key' })
    Write-Host "Registry inventory: OAuth=$($oauth.Count), API-key=$($api.Count), total=$(@($data.credentials).Count)."
    foreach ($entry in @($data.credentials)) {
        Write-Host "  provider=$($entry.provider), auth_kind=$($entry.auth_kind), models_state=$($entry.models_state), model_count=$(@($entry.models).Count)"
    }
    if ($oauth.Count -ne 2 -or @($data.credentials).Count -ne 4) { throw 'Unexpected synthetic credential inventory.' }
    if (@($oauth | Select-Object -ExpandProperty credential_id -Unique).Count -ne 2) { throw 'OAuth credential variants were merged.' }
    if (@($oauth | Where-Object { @($_.models).Count -gt 0 }).Count -ne 2) { throw 'Synthetic OAuth registry models are missing.' }
    $fixtureGroup = @($data.credentials | Where-Object { $_.provider -eq 'openai-compatible-fixture-provider' })
    if ($fixtureGroup.Count -ne 1 -or @($fixtureGroup[0].models).Count -eq 0) { throw 'Synthetic API-key provider or model is missing.' }
    Write-Host "Synthetic provider models: $(@($fixtureGroup[0].models) -join ', ')."
    if (@($fixtureGroup[0].models) -notcontains 'fixture/synthetic-alias') { throw 'Expected prefixed synthetic alias is missing.' }
    if ($api.Count -ne 2 -or $fixtureGroup[0].auth_kind -ne 'api_key') {
        $unknownCompat = @($data.credentials | Where-Object { $_.provider -like 'openai-compatible-*' -and $_.auth_kind -eq 'unknown' })
        if (-not $AllowUnknownApiKeyKind -or $unknownCompat.Count -ne 2) { throw 'Synthetic provider is present, but its API-key auth kind is not identifiable in inventory.' }
        Write-Warning 'This core reports API-key auth kind as unknown (known gap without the auth_kind patch); continuing because -AllowUnknownApiKeyKind is set.'
    }
    if (@($data.credentials | Where-Object { $_.provider -like 'openai-compatible-*' -and @($_.models).Count -gt 0 }).Count -ne 2) { throw 'Synthetic API-key model is missing.' }
    Write-Host 'Isolated Core inventory checks passed.'
    # The match route never downloads by itself; without a catalog every pair is not_found.
    $matchesUnauth = Invoke-FixtureGet $port $process.Id '/v0/management/model-inspector/matches' ''
    if ($matchesUnauth.Status -ne 401 -and $matchesUnauth.Status -ne 403) { throw "Unexpected unauthenticated matches status: $($matchesUnauth.Status)." }
    $matchesResponse = Invoke-FixtureGet $port $process.Id '/v0/management/model-inspector/matches' $password
    if ($matchesResponse.Status -ne 200) { throw "Matches returned $($matchesResponse.Status)." }
    foreach ($secret in @($syntheticApiKey, $syntheticApiKey2, $syntheticOAuthA, $syntheticOAuthB, $password, 'fixture-a@example.invalid', 'fixture-b@example.invalid')) {
        if ($matchesResponse.Body.Contains($secret)) { throw 'Synthetic sensitive fixture appeared in matches.' }
    }
    $matchData = $matchesResponse.Body | ConvertFrom-Json
    $pairs = @($matchData.models)
    if ($matchData.catalog.state -ne 'missing' -or $pairs.Count -eq 0 -or @($pairs | Where-Object { $_.match.status -ne 'not_found' }).Count -ne 0) { throw 'Unexpected match result without catalog.' }
    Write-Host "Match route: catalog=$($matchData.catalog.state), pairs=$($pairs.Count), all not_found without catalog."

    # ---- Reviewed write path: read section + ETag, plugin plan, PUT with If-Match, read back ----
    $json = @{ 'Content-Type' = 'application/json' }
    $clientKey = 'synthetic-client-' + $random
    function Get-Config([string] $sectionPath) { return Invoke-FixtureGet $port $process.Id "/v8/management/config/$sectionPath" $password }
    function Get-ETag { $r = Get-Config 'api-keys/openai-compatibility'; if ($r.Status -ne 200 -or -not $r.Headers['etag']) { throw 'Config ETag unavailable.' }; return $r.Headers['etag'] }
    function ConvertTo-Canonical($value) { return ConvertTo-Json -InputObject $value -Depth 64 -Compress }
    function Invoke-PlanApply([string] $kind, [string] $sectionJson, [string] $changesJson, [int] $expectedDiff = 1) {
        $r = Invoke-FixtureRequest $port $process.Id 'POST' '/v0/management/model-inspector/plan' $password ('{"action":"apply","kind":"' + $kind + '","section":' + $sectionJson + ',"changes":' + $changesJson + '}') $json
        if ($r.Status -ne 200) { $detail = ($r.Body | ConvertFrom-Json -ErrorAction SilentlyContinue); throw "Plan ($kind) returned $($r.Status): $($detail.error) $($detail.message)" }
        $plan = $r.Body | ConvertFrom-Json -Depth 64
        if (@($plan.diff).Count -ne $expectedDiff) { throw "Plan ($kind) diff has $(@($plan.diff).Count) entries." }
        return [string]$plan.section_json
    }
    function Invoke-ConfigPut([string] $sectionPath, [string] $body, [string] $etag) {
        return Invoke-FixtureRequest $port $process.Id 'PUT' "/v8/management/config/$sectionPath" $password $body @{ 'Content-Type' = 'application/json'; 'If-Match' = $etag }
    }
    function Wait-ContextLength([string[]] $ids, [long] $expected) {
        $seen = 'none'
        for ($i = 0; $i -lt 32; $i++) {
            # The isolated core shuts down after 10 s without keep-alive requests.
            [void](Invoke-FixtureGet $port $process.Id '/keep-alive' $password)
            # The OpenAI /v1/models list omits context_length; the Gemini-format
            # list reports inputTokenLimit, which falls back to ContextLength.
            $models = Invoke-FixtureGet $port $process.Id '/v1beta/models' $clientKey
            $seen = "HTTP $($models.Status)"
            if ($models.Status -eq 200) {
                $names = @($ids | ForEach-Object { "models/$_" })
                $entries = @(($models.Body | ConvertFrom-Json -Depth 64).models | Where-Object { $names -contains $_.name })
                $seen = "HTTP 200, entries: " + (($entries | ForEach-Object { "$($_.name)=$($_.inputTokenLimit)" }) -join ', ')
                $hit = @($entries | Where-Object { $_.inputTokenLimit -eq $expected })
                if ($hit.Count -gt 0) { return $hit[0].name }
            }
            Start-Sleep -Milliseconds 250
        }
        throw "Effective context_length $expected not observed for $($ids -join ', ') (last: $seen)."
    }

    $original = Get-Config 'api-keys/openai-compatibility'
    if ($original.Status -ne 200) { throw "Config GET returned $($original.Status)." }
    $originalSection = $original.Body | ConvertFrom-Json -Depth 64
    $originalCanon = ConvertTo-Canonical $originalSection
    Write-Host "Config section fields (group 0): $(($originalSection[0].PSObject.Properties.Name) -join ', ')."
    $etag1 = $original.Headers['etag']
    $candidate = Invoke-PlanApply 'openai-compatibility' $originalCanon '[{"target":{"provider":"openai-compatible-fixture-provider","model_id":"fixture/synthetic-alias"},"field":"max-context-length","value":123456}]'
    $put = Invoke-ConfigPut 'api-keys/openai-compatibility' $candidate $etag1
    if ($put.Status -ne 200) { throw "Config PUT returned $($put.Status): $($put.Body.Length) bytes." }
    $etag2 = $put.Headers['etag']
    if (-not $etag2 -or $etag2 -eq $etag1) { throw 'ETag did not change after write.' }
    # Documented side effect (shown as a preview warning): comments inside the replaced list.
    $fileAfter = [IO.File]::ReadAllText($configPath)
    Write-Host "Comment inside the replaced list after write: $(if ($fileAfter.Contains('# Second group')) { 'kept' } else { 'lost' })."
    $readback = (Get-Config 'api-keys/openai-compatibility').Body | ConvertFrom-Json -Depth 64
    $fixture = @($readback | Where-Object { $_.name -eq 'fixture-provider' })[0]
    $untouchedBefore = ConvertTo-Canonical (@($originalSection | Where-Object { $_.name -eq 'untouched-provider' })[0])
    $untouchedAfter = ConvertTo-Canonical (@($readback | Where-Object { $_.name -eq 'untouched-provider' })[0])
    if ($fixture.models[0].'max-context-length' -ne 123456) { throw 'Written value not read back.' }
    if ($untouchedBefore -ne $untouchedAfter) { throw 'Untouched provider group changed.' }
    if (-not (ConvertTo-Canonical $readback).Contains($syntheticApiKey) -or -not (ConvertTo-Canonical $readback).Contains($syntheticApiKey2)) { throw 'Upstream key changed by write.' }
    $effectiveId = Wait-ContextLength @('synthetic-alias', 'fixture/synthetic-alias') 123456
    Write-Host "Effective value observed ($effectiveId); testing stale ETag."
    # Empty body: the core checks If-Match before reading it. Should the check
    # be bypassed, the empty body is rejected as invalid JSON and nothing is written.
    # (A rejected request with an unread body ends in a TCP reset on Windows.)
    $stale = Invoke-ConfigPut 'api-keys/openai-compatibility' '' $etag1
    if ($stale.Status -ne 412) { throw "Stale If-Match returned $($stale.Status), expected 412." }
    Write-Host 'Stale ETag rejected; checking the core still responds.'
    [void](Invoke-FixtureGet $port $process.Id '/keep-alive' $password)
    Write-Host "API-key write: PUT 200, read back, untouched group and keys unchanged, stale ETag 412, effective context length via /v1beta/models ($effectiveId)."
    $current = Get-Config 'api-keys/openai-compatibility'
    $undo = Invoke-PlanApply 'openai-compatibility' (ConvertTo-Canonical ($current.Body | ConvertFrom-Json -Depth 64)) '[{"target":{"provider":"openai-compatible-fixture-provider","model_id":"synthetic-alias"},"field":"max-context-length","delete":true,"expect":123456}]'
    $undoPut = Invoke-ConfigPut 'api-keys/openai-compatibility' $undo $current.Headers['etag']
    if ($undoPut.Status -ne 200) { throw "Undo PUT returned $($undoPut.Status)." }
    if ((ConvertTo-Canonical ((Get-Config 'api-keys/openai-compatibility').Body | ConvertFrom-Json -Depth 64)) -ne $originalCanon) { throw 'Undo did not restore the original section.' }
    Write-Host 'API-key undo: section equals the original again.'

    $codexModel = @($oauth | Where-Object { $_.provider -eq 'codex' })[0].models[0]
    $oauthGet = Get-Config 'oauth/settings'
    $oauthSection = if ($oauthGet.Status -eq 200) { $oauthGet.Body } elseif ($oauthGet.Status -eq 404) { '{}' } else { throw "OAuth settings GET returned $($oauthGet.Status)." }
    $oauthCandidate = Invoke-PlanApply 'oauth-settings' $oauthSection ('[{"target":{"provider":"codex","model_id":"' + $codexModel + '"},"field":"max-context-length","value":777777}]')
    $oauthPut = Invoke-ConfigPut 'oauth/settings' $oauthCandidate (Get-ETag)
    if ($oauthPut.Status -ne 200) { throw "OAuth settings PUT returned $($oauthPut.Status)." }
    $oauthRead = (Get-Config 'oauth/settings').Body | ConvertFrom-Json -Depth 64
    if (@($oauthRead.codex | Where-Object { $_.name -eq $codexModel -and $_.'max-context-length' -eq 777777 }).Count -ne 1) { throw 'OAuth override not read back.' }
    $oauthEffective = Wait-ContextLength @($codexModel) 777777
    Write-Host "OAuth write: PUT 200, read back, effective context length via /v1beta/models ($oauthEffective)."
    $oauthNow = Get-Config 'oauth/settings'
    $oauthUndo = Invoke-PlanApply 'oauth-settings' $oauthNow.Body ('[{"target":{"provider":"codex","model_id":"' + $codexModel + '"},"field":"max-context-length","delete":true,"expect":777777}]')
    $oauthUndoPut = Invoke-ConfigPut 'oauth/settings' $oauthUndo $oauthNow.Headers['etag']
    if ($oauthUndoPut.Status -ne 200) { throw "OAuth undo PUT returned $($oauthUndoPut.Status)." }
    $oauthAfter = Get-Config 'oauth/settings'
    if ($oauthAfter.Status -eq 200 -and @(($oauthAfter.Body | ConvertFrom-Json -Depth 64).PSObject.Properties).Count -ne 0) { throw 'OAuth undo left settings behind.' }
    Write-Host 'OAuth undo: settings empty again.'

    # ---- Config export/import as the page does it: GET and PUT config.yaml with If-Match ----
    $yamlHeaders = @{ 'Content-Type' = 'application/yaml' }
    $export = Invoke-FixtureGet $port $process.Id '/v8/management/config.yaml' $password
    if ($export.Status -ne 200 -or -not $export.Headers['etag']) { throw "Config export returned $($export.Status)." }
    if (-not $export.Body.Contains($syntheticApiKey)) { throw 'Exported config lacks the synthetic key.' }
    $badYaml = Invoke-FixtureRequest $port $process.Id 'PUT' '/v8/management/config.yaml' $password "api-keys: [`n" ($yamlHeaders + @{ 'If-Match' = $export.Headers['etag'] })
    if ($badYaml.Status -lt 400 -or $badYaml.Status -ge 500) { throw "Invalid YAML import returned $($badYaml.Status), expected 4xx." }
    $staleYaml = Invoke-FixtureRequest $port $process.Id 'PUT' '/v8/management/config.yaml' $password '' ($yamlHeaders + @{ 'If-Match' = '"0000000000000000000000000000000000000000000000000000000000000000"' })
    if ($staleYaml.Status -ne 412) { throw "Stale import returned $($staleYaml.Status), expected 412." }
    $afterRejects = Invoke-FixtureGet $port $process.Id '/v8/management/config.yaml' $password
    if ($afterRejects.Headers['etag'] -ne $export.Headers['etag']) { throw 'A rejected import changed the config.' }
    $import = Invoke-FixtureRequest $port $process.Id 'PUT' '/v8/management/config.yaml' $password $export.Body ($yamlHeaders + @{ 'If-Match' = $export.Headers['etag'] })
    if ($import.Status -ne 200) { throw "Config import returned $($import.Status)." }
    if ((ConvertTo-Canonical ((Get-Config 'api-keys/openai-compatibility').Body | ConvertFrom-Json -Depth 64)) -ne $originalCanon) { throw 'Import round trip changed the API-key section.' }
    [void](Invoke-FixtureGet $port $process.Id '/keep-alive' $password)
    Write-Host "Config export/import: export 200 with ETag, invalid YAML $($badYaml.Status), stale ETag 412, rejected imports left the file unchanged, round trip 200 with the section unchanged."

    # ---- API-key family: create a Claude group through the config API, then edit
    # display name, context and thinking budget through /plan; the core validates the result ----
    $claudeKey = $syntheticApiKey + '-claude'
    $claudeGroup = '[{"name":"synthetic-claude","base-url":"' + $denyUrl + '","keys":[{"api-key":"' + $claudeKey + '"}],"models":[{"name":"claude-synthetic","alias":"claude-synthetic-alias"}]}]'
    $claudeCreate = Invoke-ConfigPut 'api-keys/claude' $claudeGroup (Get-ETag)
    if ($claudeCreate.Status -ne 200) { throw "Creating the synthetic Claude group returned $($claudeCreate.Status)." }
    $claudeNow = Get-Config 'api-keys/claude'
    if ($claudeNow.Status -ne 200) { throw "Claude section GET returned $($claudeNow.Status)." }
    if ($env:INSPECTOR_TEST_VERBOSE -eq '1') { Write-Host ('Claude section (key redacted): ' + $claudeNow.Body.Replace($claudeKey, '[key]')) }
    $claudeTarget = '{"provider":"claude","model_id":"claude-synthetic-alias"}'
    $claudeChanges = '[' + (@(
        ('{"target":' + $claudeTarget + ',"field":"display-name","value":"Synthetic Claude","expect_absent":true}'),
        ('{"target":' + $claudeTarget + ',"field":"max-context-length","value":222222,"expect_absent":true}'),
        ('{"target":' + $claudeTarget + ',"field":"thinking.min","value":1024}'),
        ('{"target":' + $claudeTarget + ',"field":"thinking.max","value":24000}'),
        ('{"target":' + $claudeTarget + ',"field":"thinking.zero-allowed","value":true}')
    ) -join ',') + ']'
    $claudeCandidate = Invoke-PlanApply 'claude-api-key' $claudeNow.Body $claudeChanges 5
    $claudePut = Invoke-ConfigPut 'api-keys/claude' $claudeCandidate $claudeNow.Headers['etag']
    if ($claudePut.Status -ne 200) { throw "Claude group PUT returned $($claudePut.Status): $($claudePut.Body.Length) bytes." }
    $claudeRead = (Get-Config 'api-keys/claude').Body | ConvertFrom-Json -Depth 64
    $claudeModel = @($claudeRead)[0].models[0]
    if ($claudeModel.'display-name' -ne 'Synthetic Claude' -or $claudeModel.'max-context-length' -ne 222222 -or $claudeModel.thinking.min -ne 1024 -or $claudeModel.thinking.max -ne 24000 -or $claudeModel.thinking.'zero-allowed' -ne $true) { throw 'Claude group values not read back.' }
    if (-not (ConvertTo-Canonical $claudeRead).Contains($claudeKey)) { throw 'Claude group key changed by write.' }
    if ((ConvertTo-Canonical ((Get-Config 'api-keys/openai-compatibility').Body | ConvertFrom-Json -Depth 64)) -ne $originalCanon) { throw 'Claude write changed the OpenAI-compatible section.' }
    $claudeRuntime = 'not observed'
    try { $claudeRuntime = Wait-ContextLength @('claude-synthetic-alias') 222222 } catch { Write-Warning "Claude group: effective context length not observed via /v1beta/models ($($_.Exception.Message))." }
    Write-Host "API-key family (claude): group created via config API, plan with 5 field changes, PUT 200, display name, context and thinking budget read back, key and other sections unchanged; runtime context: $claudeRuntime."
    Write-Host 'Isolated Core write-path checks passed.'
} finally {
    $didExit = $true; $exitCode = 0
    if ($started) {
        $didExit = $process.WaitForExit(30000)
        if ($didExit) { $exitCode = $process.ExitCode; Write-Host "Isolated Core exited naturally (exit code $exitCode)." }
        else { Write-Warning "Isolated Core PID $($process.Id) did not exit on its own; it was NOT terminated. Workspace: $root" }
    }
    $logEvents = @(Get-Event -SourceIdentifier $errId -ErrorAction SilentlyContinue)
    if ($env:INSPECTOR_TEST_VERBOSE -eq '1') { $logEvents += @(Get-Event -SourceIdentifier $outId -ErrorAction SilentlyContinue) }
    foreach ($ev in $logEvents) {
        $message = [string]$ev.SourceEventArgs.Data
        if ($message -match 'pluginhost:' -or $env:INSPECTOR_TEST_VERBOSE -eq '1') {
            foreach ($secret in @($syntheticApiKey, $syntheticApiKey2, $syntheticOAuthA, $syntheticOAuthB, $password, 'fixture-a@example.invalid', 'fixture-b@example.invalid')) { $message = $message.Replace($secret, '[redacted]') }
            Write-Host $message
        }
    }
    Unregister-Event -SourceIdentifier $outId -ErrorAction SilentlyContinue
    Unregister-Event -SourceIdentifier $errId -ErrorAction SilentlyContinue
    $process.Dispose()
    $denyListener.Stop()
    [void](Wait-Job $denyJob -Timeout 5); Remove-Job $denyJob -Force -ErrorAction SilentlyContinue
    if (-not $didExit) { throw 'Isolated Core did not exit naturally; no termination was attempted.' }
    if ($exitCode -ne 0) { throw "Isolated Core exited with code $exitCode." }
}
