# Packs a built DLL (from scripts/build.ps1) into the release format the
# CLIProxyAPI plugin store installs from (github-release install type):
#   <id>_<version>_<goos>_<goarch>.zip  with the DLL at the archive root
#   checksums.txt                       "<sha256>  <archive name>"
# Never overwrites existing output.
param(
    [string] $BuildDirectory = 'dist/apply-v1',
    [string] $OutputDirectory = 'dist/release',
    [string] $Version = '0.5.0'
)
$ErrorActionPreference = 'Stop'
$id = 'model-inspector'
$project = Split-Path -Parent $PSScriptRoot
Push-Location $project
try {
    foreach ($dir in @($BuildDirectory, $OutputDirectory)) {
        if ([IO.Path]::IsPathRooted($dir) -or ($dir -split '[\\/]' -contains '..')) { throw 'Directories must be relative paths inside the project.' }
    }
    if ($Version -notmatch '^[0-9][0-9A-Za-z.+-]*$') { throw "Invalid version $Version." }
    $dllName = "$id-v$Version.dll"
    $dll = Join-Path $BuildDirectory $dllName
    $sums = Join-Path $BuildDirectory 'SHA256SUMS.txt'
    if (-not (Test-Path $dll) -or -not (Test-Path $sums)) { throw "Build output missing in $BuildDirectory; run scripts/build.ps1 first." }
    $expected = (Get-Content $sums -Raw).Split(' ')[0].Trim()
    $actual = (Get-FileHash $dll -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expected -ne $actual) { throw 'DLL checksum does not match SHA256SUMS.txt.' }
    if (Test-Path $OutputDirectory) { throw "$OutputDirectory already exists; choose another directory." }
    New-Item -ItemType Directory $OutputDirectory | Out-Null
    $stage = Join-Path $OutputDirectory 'stage'
    New-Item -ItemType Directory $stage | Out-Null
    # The store accepts exactly one library named <id>.dll or <id>-v<version>.dll at the root.
    Copy-Item $dll, 'INSTALL.md', 'LICENSE', 'THIRD_PARTY_NOTICES.md' $stage
    $archiveName = "${id}_${Version}_windows_amd64.zip"
    $zip = Join-Path $OutputDirectory $archiveName
    Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip
    Remove-Item $stage -Recurse
    $zipHash = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText((Join-Path $OutputDirectory 'checksums.txt'), "$zipHash  $archiveName`n", [Text.UTF8Encoding]::new($false))
    Write-Host "Archive:       $zip"
    Write-Host "SHA-256 (zip): $zipHash"
    Write-Host "SHA-256 (dll): $actual"
} finally { Pop-Location }
