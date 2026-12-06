# Builds every Windows artifact Vane needs, in the order that fails fastest.
#
#   powershell -ExecutionPolicy Bypass -File scripts\build-win.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\build-win.ps1 -Release
#
# The order is deliberate: the encoding check is read-only and instant, so a file that
# was saved as UTF-16 or with a BOM is caught before a compiler produces an error that
# points at the wrong line.

[CmdletBinding()]
param(
    [switch]$Release
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot

Write-Host 'Vane: Windows build' -ForegroundColor Cyan

# --- toolchain ---------------------------------------------------------------
# Go lives outside the default PATH on this machine, and cargo outside it too. Both
# are added here rather than assumed, so the script works from a clean shell.
. (Join-Path $PSScriptRoot 'env.ps1')
$cargoBin = Join-Path $env:USERPROFILE '.cargo\bin'
if (Test-Path $cargoBin) {
    $env:PATH = "$cargoBin;$env:PATH"
}

foreach ($tool in @('go', 'node', 'pnpm', 'cargo')) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        throw "missing toolchain: $tool is not on PATH"
    }
}

# --- 1. encoding -------------------------------------------------------------
# A BOM or a replacement character in a source file is a corrupt file, and it is
# cheaper to refuse to build than to ship it.
Write-Host 'checking file encoding' -ForegroundColor Cyan
& (Join-Path $PSScriptRoot 'check-utf8.ps1')
if ($LASTEXITCODE -ne 0) {
    throw 'encoding check failed; fix the files above before building'
}

Write-Host 'checking version sync' -ForegroundColor Cyan
& (Join-Path $PSScriptRoot 'version.ps1') -Check
if ($LASTEXITCODE -ne 0) {
    throw 'version check failed; run scripts\version.ps1 -Sync'
}
$appVersion = (& (Join-Path $PSScriptRoot 'version.ps1') -Print).Trim()
if (-not $appVersion) {
    throw 'failed to read version from version.json'
}

# --- 2. Go: the core and the CLI --------------------------------------------
# Both are built with CGO off: neither links a C library, and a pure-Go binary is a
# single file with no redistributable to place beside it.
Write-Host "building vane-core, vane-service and vane ($appVersion)" -ForegroundColor Cyan
$coreOut = Join-Path $root 'desktop\src-tauri\bin\vane-core.exe'
$svcOut = Join-Path $root 'desktop\src-tauri\bin\vane-service.exe'
$cliOut = Join-Path $root 'resources\bin\vane.exe'
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $coreOut) | Out-Null
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $cliOut) | Out-Null

$env:CGO_ENABLED = '0'
$goLdFlags = "-X main.version=$appVersion"
Push-Location (Join-Path $root 'cmd')
try {
    & go build -trimpath -ldflags $goLdFlags -o $coreOut ./vane-core
    if ($LASTEXITCODE -ne 0) { throw 'vane-core build failed' }
    & go build -trimpath -ldflags $goLdFlags -o $svcOut ./vane-service
    if ($LASTEXITCODE -ne 0) { throw 'vane-service build failed' }
    & go build -trimpath -ldflags $goLdFlags -o $cliOut ./vane
    if ($LASTEXITCODE -ne 0) { throw 'vane CLI build failed' }
}
finally {
    Pop-Location
}

# --- 3. frontend -------------------------------------------------------------
Write-Host 'typechecking and bundling the frontend' -ForegroundColor Cyan
Push-Location (Join-Path $root 'desktop')
try {
    & pnpm typecheck
    if ($LASTEXITCODE -ne 0) { throw 'typecheck failed' }
    & pnpm build
    if ($LASTEXITCODE -ne 0) { throw 'frontend build failed' }
}
finally {
    Pop-Location
}

# --- 4. the shell ------------------------------------------------------------
Write-Host 'building the Tauri shell' -ForegroundColor Cyan
Push-Location (Join-Path $root 'desktop\src-tauri')
try {
    if ($Release) {
        & cargo build --release --features custom-protocol --bin vane-desktop
        if ($LASTEXITCODE -ne 0) { throw 'cargo build --release failed' }
        $exe = Join-Path $PWD 'target\release\vane-desktop.exe'
    }
    else {
        & cargo build --bin vane-desktop
        if ($LASTEXITCODE -ne 0) { throw 'cargo build failed' }
        $exe = Join-Path $PWD 'target\debug\vane-desktop.exe'
    }
}
finally {
    Pop-Location
}

# --- 5. the portable release -------------------------------------------------
# A folder that runs from anywhere: the executables beside a resources\ directory,
# which is the layout vane-core prefers and the only layout that needs no installer.
# No NSIS package is produced; this repository is not distributed.
$portable = $null
if ($Release) {
    Write-Host 'assembling the portable release' -ForegroundColor Cyan
    $portable = Join-Path $root 'dist\vane-win-x64'
    # A live install may be running from this folder. Deleting it would pull the
    # executables and resources out from under a running session (and can break the
    # TUN tunnel), so when it is in use we assemble beside it and leave the live copy
    # untouched. On a normal build the folder is free and is replaced as usual.
    if (Test-Path $portable) {
        $inUse = $false
        try {
            $full = (Resolve-Path -LiteralPath $portable).Path
            $inUse = [bool](Get-Process -ErrorAction SilentlyContinue | Where-Object {
                    $_.Path -and $_.Path.StartsWith($full, [StringComparison]::OrdinalIgnoreCase)
                })
        }
        catch { $inUse = $true }
        if ($inUse) {
            $portable = Join-Path $root 'dist\vane-win-x64.next'
            if (Test-Path $portable) { Remove-Item -LiteralPath $portable -Recurse -Force -ErrorAction SilentlyContinue }
            Write-Host ("  live copy in use; assembling to {0}" -f $portable) -ForegroundColor Yellow
        }
        else {
            Remove-Item -LiteralPath $portable -Recurse -Force
        }
    }
    New-Item -ItemType Directory -Force -Path $portable | Out-Null

    foreach ($path in @($exe, $coreOut, $svcOut, $cliOut)) {
        if (-not (Test-Path $path)) { throw "missing $path" }
        Copy-Item -LiteralPath $path -Destination $portable -Force
    }

    # resources\ holds the engine and the rule data. The CLI is not copied into it:
    # resources\bin\ is the engine's folder, and a second program there would be
    # misleading to anyone reading the layout.
    $resSrc = Join-Path $root 'resources'
    $resDst = Join-Path $portable 'resources'
    New-Item -ItemType Directory -Force -Path (Join-Path $resDst 'bin') | Out-Null
    New-Item -ItemType Directory -Force -Path (Join-Path $resDst 'geo') | Out-Null
    New-Item -ItemType Directory -Force -Path (Join-Path $resDst 'rules') | Out-Null

    Copy-Item -LiteralPath (Join-Path $resSrc 'bin\mihomo.exe') -Destination (Join-Path $resDst 'bin') -Force
    Copy-Item -LiteralPath (Join-Path $resSrc 'geo\geoip.metadb') -Destination (Join-Path $resDst 'geo') -Force
    Copy-Item -Path (Join-Path $resSrc 'rules\*.mrs') -Destination (Join-Path $resDst 'rules') -Force
    Copy-Item -LiteralPath (Join-Path $resSrc 'manifest.json') -Destination $resDst -Force

    $ruleCount = @(Get-ChildItem (Join-Path $resDst 'rules') -Filter *.mrs).Count
    Write-Host ("  resources: {0} .mrs files, mihomo.exe, geoip.metadb" -f $ruleCount) -ForegroundColor DarkGray
}

Write-Host ''
Write-Host 'built:' -ForegroundColor Green
$artifacts = @($coreOut, $svcOut, $cliOut, $exe)
foreach ($path in $artifacts) {
    if (Test-Path $path) {
        $size = [math]::Round((Get-Item $path).Length / 1MB, 2)
        Write-Host ("  {0}  ({1} MB)" -f $path, $size)
    }
    else {
        Write-Host ("  MISSING: {0}" -f $path) -ForegroundColor Red
    }
}
if ($portable) {
    Write-Host ''
    Write-Host ("portable release: {0}" -f $portable) -ForegroundColor Green
}
