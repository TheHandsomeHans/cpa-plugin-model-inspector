# Runs the core's own plugin-store client (sdk/pluginstore, github-release
# install type) against a release package, fully offline: registry, "latest
# release" and asset downloads are answered from local files by a fake HTTP
# client. No token, no network, no running core. Requires the isolated core
# checkout and its module cache under build/ (see README).
param(
    [string] $ReleaseDirectory = 'dist/release-0.2.0',
    [string] $Version = '0.2.0'
)
$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
$coreSource = Join-Path $project 'build/isolated-core-source'
$control = Join-Path $project 'build/core-build-control'
foreach ($path in @($coreSource, (Join-Path $control 'go.work'), (Join-Path $control 'modcache'))) {
    if (-not (Test-Path $path)) { throw "Missing $path; the isolated core checkout is required." }
}
$archiveName = "model-inspector_${Version}_windows_amd64.zip"
$release = (Resolve-Path (Join-Path $project $ReleaseDirectory)).Path
$zip = Join-Path $release $archiveName
$checksums = Join-Path $release 'checksums.txt'
$registry = Join-Path $project 'store/registry.json'
foreach ($path in @($zip, $checksums, $registry)) { if (-not (Test-Path $path)) { throw "Missing $path" } }

$checker = @'
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginstore"
)

const (
	registryURL = "https://raw.githubusercontent.com/TheHandsomeHans/cpa-plugin-model-inspector/main/store/registry.json"
	latestURL   = "https://api.github.com/repos/TheHandsomeHans/cpa-plugin-model-inspector/releases/latest"
	downloadURL = "https://github.com/TheHandsomeHans/cpa-plugin-model-inspector/releases/download/"
)

// fake answers from local files. With private set it behaves like a private
// GitHub repository: requests without the expected bearer token get 404.
type fake struct {
	files   map[string][]byte
	private bool
}

func (f fake) Do(r *http.Request) (*http.Response, error) {
	body, ok := f.files[r.URL.String()]
	authorized := r.Header.Get("Authorization") == "Bearer synthetic-store-token"
	if f.private && !authorized {
		ok = false
	}
	fmt.Fprintf(os.Stderr, "request %s %s auth=%v -> %v\n", r.Method, r.URL.String(), authorized, ok)
	code := http.StatusOK
	if !ok {
		code, body = http.StatusNotFound, []byte(`{"message":"Not Found"}`)
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/octet-stream"}}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
}

func main() {
	registryFile, zipFile, checksumFile, tag, outDir, mode := os.Args[1], os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6]
	read := func(p string) []byte {
		b, err := os.ReadFile(p)
		if err != nil {
			panic(err)
		}
		return b
	}
	zipName := zipFile[strings.LastIndexAny(zipFile, `/\`)+1:]
	releaseJSON, _ := json.Marshal(map[string]any{"tag_name": tag, "assets": []map[string]string{
		{"name": zipName, "browser_download_url": downloadURL + tag + "/" + zipName, "url": "https://api.github.com/repos/TheHandsomeHans/cpa-plugin-model-inspector/releases/assets/1"},
		{"name": "checksums.txt", "browser_download_url": downloadURL + tag + "/checksums.txt", "url": "https://api.github.com/repos/TheHandsomeHans/cpa-plugin-model-inspector/releases/assets/2"},
	}})
	f := fake{private: mode == "private", files: map[string][]byte{
		registryURL: read(registryFile),
		latestURL:   releaseJSON,
		downloadURL + tag + "/" + zipName:     read(zipFile),
		downloadURL + tag + "/checksums.txt": read(checksumFile),
		// Private repositories serve assets through the API URL with a token.
		"https://api.github.com/repos/TheHandsomeHans/cpa-plugin-model-inspector/releases/assets/1": read(zipFile),
		"https://api.github.com/repos/TheHandsomeHans/cpa-plugin-model-inspector/releases/assets/2": read(checksumFile),
	}}
	client := pluginstore.NewClient(f, registryURL)
	if mode == "private" {
		// Same rules as documented in INSTALL.md; the token comes from the environment.
		client = pluginstore.NewClientWithAuth(f, registryURL, []pluginstore.AuthConfig{
			{Match: "https://raw.githubusercontent.com/TheHandsomeHans/cpa-plugin-model-inspector/", ApplyTo: []string{"registry"}, Type: "bearer", TokenEnv: "CPA_STORE_GITHUB_TOKEN"},
			{Match: "https://api.github.com/repos/TheHandsomeHans/cpa-plugin-model-inspector/", ApplyTo: []string{"metadata", "artifact"}, Type: "bearer", TokenEnv: "CPA_STORE_GITHUB_TOKEN"},
		})
	}
	ctx := context.Background()
	registry, err := client.FetchRegistry(ctx)
	if err != nil {
		fmt.Println("FAIL registry:", err)
		os.Exit(1)
	}
	var plugin *pluginstore.Plugin
	for i := range registry.Plugins {
		if registry.Plugins[i].ID == "model-inspector" {
			plugin = &registry.Plugins[i]
		}
	}
	if plugin == nil {
		fmt.Println("FAIL registry: model-inspector not listed")
		os.Exit(1)
	}
	if err := pluginstore.ValidatePlugin(*plugin); err != nil {
		fmt.Println("FAIL validate:", err)
		os.Exit(1)
	}
	result, err := client.Install(ctx, *plugin, pluginstore.InstallOptions{PluginsDir: outDir, GOOS: "windows", GOARCH: "amd64"})
	if err != nil {
		fmt.Println("FAIL install:", err)
		os.Exit(1)
	}
	out, _ := json.Marshal(result)
	fmt.Println("OK", string(out))
}
'@

$checkerDir = Join-Path $coreSource 'cmd/model-inspector-storecheck'
if (Test-Path $checkerDir) { throw "$checkerDir already exists." }
$work = Join-Path $project ('build/store-check-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory $checkerDir, $work | Out-Null
$saved = @{}
foreach ($name in 'GOWORK', 'GOMODCACHE', 'GOCACHE', 'GOTOOLCHAIN', 'GOPROXY', 'GOFLAGS', 'CPA_STORE_GITHUB_TOKEN') { $saved[$name] = [Environment]::GetEnvironmentVariable($name) }
try {
    [IO.File]::WriteAllText((Join-Path $checkerDir 'main.go'), $checker, [Text.UTF8Encoding]::new($false))
    $env:GOWORK = (Resolve-Path (Join-Path $control 'go.work')).Path
    $env:GOMODCACHE = (Resolve-Path (Join-Path $control 'modcache')).Path
    $env:GOCACHE = (Resolve-Path (Join-Path $control 'gocache')).Path
    $env:GOTOOLCHAIN = 'local'; $env:GOPROXY = 'off'; $env:GOFLAGS = ''
    $exe = Join-Path $work 'storecheck.exe'
    Push-Location $coreSource
    try { & go build -o $exe ./cmd/model-inspector-storecheck; if ($LASTEXITCODE -ne 0) { throw 'Building the store checker failed.' } } finally { Pop-Location }

    $expectedDll = (Get-FileHash (Join-Path $project "dist/build-$Version/model-inspector-v$Version.dll") -Algorithm SHA256 -ErrorAction SilentlyContinue).Hash
    # 1) Public and 2) private repository: the core's store client must install the package.
    $env:CPA_STORE_GITHUB_TOKEN = 'synthetic-store-token'
    foreach ($mode in 'public', 'private') {
        $plugins = Join-Path $work "plugins-$mode"
        $output = & $exe $registry $zip $checksums "v$Version" $plugins $mode 2>&1
        $output | ForEach-Object { Write-Host "  [$mode] $_" }
        $ok = @($output | Where-Object { "$_".StartsWith('OK ') })
        if ($ok.Count -ne 1) { throw "Store install ($mode) of the release package failed." }
        $result = ("$($ok[0])").Substring(3) | ConvertFrom-Json
        if ((Split-Path $result.path -Leaf) -ne "model-inspector-v$Version.dll") { throw "Unexpected installed file name $($result.path)." }
        if ($expectedDll -and (Get-FileHash $result.path -Algorithm SHA256).Hash -ne $expectedDll) { throw 'Installed DLL differs from the built DLL.' }
        Write-Host "Store install ($mode) OK: version $($result.version), type $($result.install_type), file $(Split-Path $result.path -Leaf)."
    }
    # 3) Private repository without token: nothing must be installed.
    $env:CPA_STORE_GITHUB_TOKEN = ''
    $noToken = & $exe $registry $zip $checksums "v$Version" (Join-Path $work 'plugins-notoken') 'private' 2>&1
    if (@($noToken | Where-Object { "$_".StartsWith('OK ') }).Count -ne 0) { throw 'Private install without token succeeded unexpectedly.' }
    Write-Host "Private repository without token rejected: $(@($noToken | Where-Object { "$_".StartsWith('FAIL') })[0])"

    # 4) Tampered checksum: the core must refuse to install.
    $bad = Join-Path $work 'checksums-bad.txt'
    [IO.File]::WriteAllText($bad, ('0' * 64) + "  $archiveName`n")
    $badOutput = & $exe $registry $zip $bad "v$Version" (Join-Path $work 'plugins-bad') 'public' 2>&1
    if (@($badOutput | Where-Object { "$_".StartsWith('OK ') }).Count -ne 0) { throw 'Tampered checksum was accepted.' }
    Write-Host "Tampered checksum rejected: $(@($badOutput | Where-Object { "$_".StartsWith('FAIL') })[0])"
    Write-Host 'Store install checks passed.'
} finally {
    Remove-Item $checkerDir -Recurse -Force -ErrorAction SilentlyContinue
    foreach ($name in $saved.Keys) { [Environment]::SetEnvironmentVariable($name, $saved[$name]) }
}
