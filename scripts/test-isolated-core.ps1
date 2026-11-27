# Requires PowerShell 7 on Windows. This test never signals or terminates a process.
param(
    [Parameter(Mandatory = $true)] [string] $CoreExecutable,
    [string] $PluginDll = (Join-Path (Split-Path -Parent $PSScriptRoot) 'dist/core-test-optin/model-inspector-v0.1.0.dll')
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
[IO.File]::Copy($pluginSource, (Join-Path $pluginPlatform 'model-inspector-v0.1.0.dll'), $false)

$random = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(24)).ToLowerInvariant()
$password = 'test-only-' + $random
$syntheticApiKey = 'synthetic-api-key-' + $random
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
        $wire = [Text.Encoding]::ASCII.GetBytes("GET $path HTTP/1.0`r`nHost: 127.0.0.1`r`n${header}Connection: close`r`n`r`n")
        $stream.Write($wire, 0, $wire.Length)
        $status = Read-AsciiLine $stream
        if ($status -notmatch '^HTTP/1\.[01] (\d{3})') { throw 'Invalid test HTTP response.' }
        $code = [int]$Matches[1]
        while ((Read-AsciiLine $stream) -ne '') { }
        $body = [IO.MemoryStream]::new()
        try {
            $buffer = [byte[]]::new(8192)
            while (($n = $stream.Read($buffer, 0, $buffer.Length)) -gt 0) {
                if ($body.Length + $n -gt 16777216) { throw 'Test response exceeds limit.' }
                $body.Write($buffer, 0, $n)
            }
            return [PSCustomObject]@{ Status = $code; Body = [Text.Encoding]::UTF8.GetString($body.ToArray()) }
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
    foreach ($secret in @($syntheticApiKey, $syntheticOAuthA, $syntheticOAuthB, $password, 'fixture-a@example.invalid', 'fixture-b@example.invalid')) {
        if ($inventory.Body.Contains($secret)) { throw 'Synthetic sensitive fixture appeared in inventory.' }
    }
    $data = $inventory.Body | ConvertFrom-Json
    $oauth = @($data.credentials | Where-Object { $_.auth_kind -eq 'oauth' })
    $api = @($data.credentials | Where-Object { $_.auth_kind -eq 'api_key' })
    Write-Host "Registry inventory: OAuth=$($oauth.Count), API-key=$($api.Count), total=$(@($data.credentials).Count)."
    foreach ($entry in @($data.credentials)) {
        Write-Host "  provider=$($entry.provider), auth_kind=$($entry.auth_kind), models_state=$($entry.models_state), model_count=$(@($entry.models).Count)"
    }
    if ($oauth.Count -ne 2 -or @($data.credentials).Count -ne 3) { throw 'Unexpected synthetic credential inventory.' }
    if (@($oauth | Select-Object -ExpandProperty credential_id -Unique).Count -ne 2) { throw 'OAuth credential variants were merged.' }
    if (@($oauth | Where-Object { @($_.models).Count -gt 0 }).Count -ne 2) { throw 'Synthetic OAuth registry models are missing.' }
    $fixtureGroup = @($data.credentials | Where-Object { $_.provider -eq 'openai-compatible-fixture-provider' })
    if ($fixtureGroup.Count -ne 1 -or @($fixtureGroup[0].models).Count -eq 0) { throw 'Synthetic API-key provider or model is missing.' }
    Write-Host "Synthetic provider models: $(@($fixtureGroup[0].models) -join ', ')."
    if (@($fixtureGroup[0].models) -notcontains 'fixture/synthetic-alias') { throw 'Expected prefixed synthetic alias is missing.' }
    if ($api.Count -ne 1 -or $fixtureGroup[0].auth_kind -ne 'api_key') { throw 'Synthetic provider is present, but its API-key auth kind is not identifiable in inventory.' }
    if (@($api | Where-Object { @($_.models).Count -gt 0 }).Count -ne 1) { throw 'Synthetic API-key model is missing.' }
    Write-Host 'Isolated Core inventory checks passed.'
    # The match route never downloads by itself; without a catalog every pair is not_found.
    $matchesUnauth = Invoke-FixtureGet $port $process.Id '/v0/management/model-inspector/matches' ''
    if ($matchesUnauth.Status -ne 401 -and $matchesUnauth.Status -ne 403) { throw "Unexpected unauthenticated matches status: $($matchesUnauth.Status)." }
    $matchesResponse = Invoke-FixtureGet $port $process.Id '/v0/management/model-inspector/matches' $password
    if ($matchesResponse.Status -ne 200) { throw "Matches returned $($matchesResponse.Status)." }
    foreach ($secret in @($syntheticApiKey, $syntheticOAuthA, $syntheticOAuthB, $password, 'fixture-a@example.invalid', 'fixture-b@example.invalid')) {
        if ($matchesResponse.Body.Contains($secret)) { throw 'Synthetic sensitive fixture appeared in matches.' }
    }
    $matchData = $matchesResponse.Body | ConvertFrom-Json
    $pairs = @($matchData.models)
    if ($matchData.catalog.state -ne 'missing' -or $pairs.Count -eq 0 -or @($pairs | Where-Object { $_.match.status -ne 'not_found' }).Count -ne 0) { throw 'Unexpected match result without catalog.' }
    Write-Host "Match route: catalog=$($matchData.catalog.state), pairs=$($pairs.Count), all not_found without catalog."
} finally {
    $didExit = $true; $exitCode = 0
    if ($started) {
        $didExit = $process.WaitForExit(30000)
        if ($didExit) { $exitCode = $process.ExitCode; Write-Host "Isolated Core exited naturally (exit code $exitCode)." }
        else { Write-Warning "Isolated Core PID $($process.Id) did not exit on its own; it was NOT terminated. Workspace: $root" }
    }
    foreach ($ev in @(Get-Event -SourceIdentifier $errId -ErrorAction SilentlyContinue)) {
        $message = [string]$ev.SourceEventArgs.Data
        if ($message -match 'pluginhost:') {
            foreach ($secret in @($syntheticApiKey, $syntheticOAuthA, $syntheticOAuthB, $password, 'fixture-a@example.invalid', 'fixture-b@example.invalid')) { $message = $message.Replace($secret, '[redacted]') }
            Write-Host $message
        }
    }
    Unregister-Event -SourceIdentifier $outId -ErrorAction SilentlyContinue
    Unregister-Event -SourceIdentifier $errId -ErrorAction SilentlyContinue
    $process.Dispose()
    $denyListener.Stop()
    if (-not $didExit) { throw 'Isolated Core did not exit naturally; no termination was attempted.' }
    if ($exitCode -ne 0) { throw "Isolated Core exited with code $exitCode." }
}
