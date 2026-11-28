# Requires PowerShell 5.1+ and a Go installation with a compatible C compiler.
param([string] $OutputDirectory = 'dist')
$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
if ([System.IO.Path]::IsPathRooted($OutputDirectory) -or ($OutputDirectory -split '[\\/]' -contains '..')) {
    throw 'OutputDirectory must be a relative path inside the project.'
}
$destination = Join-Path $project $OutputDirectory
$dll = Join-Path $destination 'model-inspector-v0.4.0.dll'
$checksum = Join-Path $destination 'SHA256SUMS.txt'
$header = Join-Path $destination 'model-inspector-v0.4.0.h'

if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw 'Go was not found.' }
if (-not (Get-Command gcc -ErrorAction SilentlyContinue)) { throw 'A C compiler (gcc) was not found.' }
if ((Test-Path -LiteralPath $dll) -or (Test-Path -LiteralPath $checksum) -or (Test-Path -LiteralPath $header)) {
    throw 'Build output already exists; move it aside before building.'
}
if (-not (Test-Path -LiteralPath $destination)) {
    New-Item -ItemType Directory -Path $destination | Out-Null
}

$oldGOOS, $oldGOARCH, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
Push-Location $project
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '1'
    & go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw "Tests failed ($LASTEXITCODE)." }
    & go build -trimpath -buildmode=c-shared -o $dll ./cmd/model-inspector
    if ($LASTEXITCODE -ne 0) { throw "Build failed ($LASTEXITCODE)." }
    $hash = (Get-FileHash -LiteralPath $dll -Algorithm SHA256).Hash.ToLowerInvariant()
    [System.IO.File]::WriteAllText($checksum, "$hash  $([System.IO.Path]::GetFileName($dll))`n", [System.Text.UTF8Encoding]::new($false))
    Write-Host "Built: $dll"
    Write-Host "SHA-256: $hash"
} finally {
    Pop-Location
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldGOOS, $oldGOARCH, $oldCGO
}
