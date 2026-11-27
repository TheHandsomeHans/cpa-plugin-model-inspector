# Packs a built DLL (from scripts/build.ps1) with its checksum and the install
# guide into a release ZIP. Never overwrites existing output.
param(
    [string] $BuildDirectory = 'dist/apply-v1',
    [string] $OutputDirectory = 'dist/release'
)
$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
Push-Location $project
try {
    foreach ($dir in @($BuildDirectory, $OutputDirectory)) {
        if ([IO.Path]::IsPathRooted($dir) -or ($dir -split '[\\/]' -contains '..')) { throw 'Directories must be relative paths inside the project.' }
    }
    $dll = Join-Path $BuildDirectory 'model-inspector-v0.1.0.dll'
    $sums = Join-Path $BuildDirectory 'SHA256SUMS.txt'
    if (-not (Test-Path $dll) -or -not (Test-Path $sums)) { throw "Build output missing in $BuildDirectory; run scripts/build.ps1 first." }
    $expected = (Get-Content $sums -Raw).Split(' ')[0].Trim()
    $actual = (Get-FileHash $dll -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expected -ne $actual) { throw 'DLL checksum does not match SHA256SUMS.txt.' }
    if (Test-Path $OutputDirectory) { throw "$OutputDirectory already exists; choose another directory." }
    New-Item -ItemType Directory $OutputDirectory | Out-Null
    $stage = Join-Path $OutputDirectory 'stage'
    New-Item -ItemType Directory $stage | Out-Null
    Copy-Item $dll, $sums, 'INSTALL.md', 'LICENSE', 'THIRD_PARTY_NOTICES.md' $stage
    $zip = Join-Path $OutputDirectory 'model-inspector-v0.1.0-windows-amd64.zip'
    Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip
    Remove-Item $stage -Recurse
    $zipHash = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText((Join-Path $OutputDirectory 'SHA256SUMS.txt'), "$zipHash  $([IO.Path]::GetFileName($zip))`n", [Text.UTF8Encoding]::new($false))
    Write-Host "Package: $zip"
    Write-Host "SHA-256 (zip): $zipHash"
    Write-Host "SHA-256 (dll): $actual"
} finally { Pop-Location }
