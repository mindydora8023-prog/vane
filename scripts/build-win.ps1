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

# --- 2. Go: the core and the CLI --------------------------------------------
# Both are built with CGO off: neither links a C library, and a pure-Go binary is a
# single file with no redistributable to place beside it.
Write-Host 'building vane-core and vane' -ForegroundColor Cyan
$coreOut = Join-Path $root 'desktop\src-tauri\bin\vane-core.exe'
$cliOut = Join-Path $root 'resources\bin\vane.exe'
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $coreOut) | Out-Null
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $cliOut) | Out-Null

$env:CGO_ENABLED = '0'
Push-Location (Join-Path $root 'cmd')
try {
    & go build -trimpath -o $coreOut ./vane-core
    if ($LASTEXITCODE -ne 0) { throw 'vane-core build failed' }
    & go build -trimpath -o $cliOut ./vane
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
        & cargo build --release
        if ($LASTEXITCODE -ne 0) { throw 'cargo build --release failed' }
        $exe = Join-Path $PWD 'target\release\vane.exe'
    }
    else {
        & cargo build
        if ($LASTEXITCODE -ne 0) { throw 'cargo build failed' }
        $exe = Join-Path $PWD 'target\debug\vane.exe'
    }
}
finally {
    Pop-Location
}

Write-Host ''
Write-Host 'built:' -ForegroundColor Green
foreach ($path in @($coreOut, $cliOut, $exe)) {
    if (Test-Path $path) {
        $size = [math]::Round((Get-Item $path).Length / 1MB, 2)
        Write-Host ("  {0}  ({1} MB)" -f $path, $size)
    }
    else {
        Write-Host ("  MISSING: {0}" -f $path) -ForegroundColor Red
    }
}
