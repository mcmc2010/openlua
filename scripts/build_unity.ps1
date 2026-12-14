# Build the OpenLua native library for Unity on Windows (x86_64) into this
# repository's unity/ staging directory.  Copy unity\Assets\OpenLua into your
# Unity project afterwards.  The library contains the core only; the io
# extension is intentionally not linked.
#
# Usage (from the repository root):
#   powershell -ExecutionPolicy Bypass -File .\scripts\build_unity.ps1
#
# Requirements:
#   - Go 1.26+ in PATH
#   - MinGW-w64 gcc in PATH (MSYS2: pacman -S mingw-w64-x86_64-gcc)
#
# The resulting openlua.dll is used by both the Unity Editor and Windows
# standalone players.

[CmdletBinding()]
param(
    [string]$GoExe = "",
    [string]$CC = ""
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($GoExe)) {
    $GoExe = if ($env:GO) { $env:GO } else { "go" }
}
if ([string]::IsNullOrWhiteSpace($CC)) {
    $CC = if ($env:OPENLUA_CC) { $env:OPENLUA_CC } else { "gcc" }
}

$Root = Split-Path -Parent $PSScriptRoot
$OutDir = Join-Path $Root "unity\Assets\OpenLua\Plugins\x86_64"
$OutFile = Join-Path $OutDir "openlua.dll"

if (-not (Get-Command $GoExe -ErrorAction SilentlyContinue)) {
    throw "go not found: $GoExe"
}
if (-not (Get-Command $CC -ErrorAction SilentlyContinue)) {
    throw "C compiler not found: $CC (install MinGW-w64 and add it to PATH)"
}

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$oldCgo = $env:CGO_ENABLED
$oldGoos = $env:GOOS
$oldGoarch = $env:GOARCH
$oldCC = $env:CC

try {
    $env:CGO_ENABLED = "1"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $env:CC = $CC

    Push-Location $Root
    try {
        Write-Host "==> Windows x86_64: $OutFile"
        & $GoExe build -tags openlua_capi -buildmode=c-shared `
            -trimpath -ldflags "-s -w" -o $OutFile ./cmd/libopenlua
        if ($LASTEXITCODE -ne 0) {
            throw "go build failed with exit code $LASTEXITCODE"
        }

        $Header = Join-Path $OutDir "openlua.h"
        if (Test-Path $Header) { Remove-Item $Header }
    }
    finally {
        Pop-Location
    }
}
finally {
    $env:CGO_ENABLED = $oldCgo
    $env:GOOS = $oldGoos
    $env:GOARCH = $oldGoarch
    $env:CC = $oldCC
}

Write-Host ""
Write-Host "done: $OutFile"
Write-Host "Copy unity\Assets\OpenLua into your Unity project."
Write-Host "The same DLL is used by the Unity Editor and Windows players."
