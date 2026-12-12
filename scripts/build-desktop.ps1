# Builds Vane 2.0 Windows 11 Desktop GUI (Go + WebView2 Mica + Native Win32 Tray).
#
# Usage:
#   pwsh -NoProfile -File E:\vane\scripts\build-desktop.ps1
#   pwsh -NoProfile -File E:\vane\scripts\build-desktop.ps1 -Output E:\vane\desktop\build\vane-desktop.exe
#   pwsh -NoProfile -File E:\vane\scripts\build-desktop.ps1 -SkipTests

[CmdletBinding()]
param(
    [string]$Output = '',
    [switch]$SkipTests,
    [switch]$Console
)

$ErrorActionPreference = 'Stop'

$scriptDir = if ($PSScriptRoot) { $PSScriptRoot } else { Split-Path -Parent $MyInvocation.MyCommand.Definition }
$repoRoot = Split-Path -Parent $scriptDir
$desktopDir = Join-Path $repoRoot 'desktop'
$frontendDir = Join-Path $desktopDir 'frontend'

if (-not $Output) {
    $Output = Join-Path $desktopDir 'build\vane-desktop.exe'
}

# 1. Load pinned local toolchains (Go 1.27.3, w64devkit MinGW/windres)
. (Join-Path $scriptDir 'env.ps1')

# 2. Verify single-source version alignment across version.json, desktop/wails.json, and desktop/frontend/package.json
$version = (& pwsh -NoProfile -File (Join-Path $scriptDir 'version.ps1') -Check -Print | Select-Object -Last 1).Trim()
if ($LASTEXITCODE -ne 0 -or -not $version) {
    throw "version.ps1 -Check failed (exit=$LASTEXITCODE)"
}
Write-Host "[1/5] Version verified: $version" -ForegroundColor Cyan

# 3. Frontend install (if needed), TypeScript check, Vitest unit tests, and Vite production bundle
Push-Location $frontendDir
try {
    if (-not (Test-Path -LiteralPath (Join-Path $frontendDir 'node_modules'))) {
        Write-Host '[2/5] Installing frontend dependencies...' -ForegroundColor Cyan
        & npm install --no-audit --no-fund
        if ($LASTEXITCODE -ne 0) { throw "npm install failed (exit=$LASTEXITCODE)" }
    }

    Write-Host '[2/5] Running frontend TypeScript check...' -ForegroundColor Cyan
    & npm run typecheck
    if ($LASTEXITCODE -ne 0) { throw "frontend typecheck failed (exit=$LASTEXITCODE)" }

    if (-not $SkipTests) {
        Write-Host '[3/5] Running frontend unit tests...' -ForegroundColor Cyan
        & npm test
        if ($LASTEXITCODE -ne 0) { throw "frontend unit tests failed (exit=$LASTEXITCODE)" }
    }

    Write-Host '[4/5] Building frontend static bundle...' -ForegroundColor Cyan
    & npx vite build
    if ($LASTEXITCODE -ne 0) { throw "vite build failed (exit=$LASTEXITCODE)" }
}
finally {
    Pop-Location
}

# 4. Compile Win32 PerMonitorV2 + ComCtl32 v6 manifest resource (.syso) and build Go binary
Push-Location $desktopDir
try {
    $windres = Get-Command windres -ErrorAction SilentlyContinue
    if ($windres -and (Test-Path -LiteralPath (Join-Path $desktopDir 'vane.rc'))) {
        & $windres.Source -i vane.rc -O coff -o rsrc_windows_amd64.syso
        if ($LASTEXITCODE -ne 0) { throw "windres failed (exit=$LASTEXITCODE)" }
    }

    if (-not $SkipTests) {
        Write-Host '[4.5/5] Running desktop Go unit tests...' -ForegroundColor Cyan
        $prevCgo = $env:CGO_ENABLED
        $env:CGO_ENABLED = '1'
        & go test -race -count=1 ./...
        $testCode = $LASTEXITCODE
        $env:CGO_ENABLED = $prevCgo
        if ($testCode -ne 0) { throw "desktop go test -race failed (exit=$testCode)" }
    }

    $outDir = Split-Path -Parent $Output
    if ($outDir -and -not (Test-Path -LiteralPath $outDir)) {
        New-Item -ItemType Directory -Path $outDir -Force | Out-Null
    }

    $ldflags = "-w -s -X github.com/vane-proxy/vane/core/buildinfo.Version=$version"
    if (-not $Console) {
        $ldflags = "$ldflags -H windowsgui"
    }

    Write-Host "[5/5] Compiling $Output ..." -ForegroundColor Cyan
    $env:CGO_ENABLED = '0'
    & go build -trimpath -tags 'desktop,production' -ldflags $ldflags -o $Output .
    if ($LASTEXITCODE -ne 0) { throw "go build failed (exit=$LASTEXITCODE)" }

    $item = Get-Item -LiteralPath $Output
    $mb = [math]::Round($item.Length / 1MB, 2)
    Write-Host ("OK: built {0} ({1} MB, version={2})" -f $item.FullName, $mb, $version) -ForegroundColor Green
}
finally {
    Pop-Location
}
