# Single-source version management for Vane (Go Core/CLI/Bridge, Desktop Tauri, Android).
#
#   powershell -ExecutionPolicy Bypass -File scripts\version.ps1 -Check
#   powershell -ExecutionPolicy Bypass -File scripts\version.ps1 -Sync
#   powershell -ExecutionPolicy Bypass -File scripts\version.ps1 -Print
#   powershell -ExecutionPolicy Bypass -File scripts\version.ps1 -Bump patch
#   powershell -ExecutionPolicy Bypass -File scripts\version.ps1 -Set 0.3.0 [-VersionCode 6]

[CmdletBinding()]
param(
    [switch]$Check,
    [switch]$Sync,
    [switch]$Print,
    [ValidateSet('', 'patch', 'minor', 'major')]
    [string]$Bump,
    [string]$Set,
    [int]$VersionCode = 0
)

$ErrorActionPreference = 'Stop'

$here = if ($PSScriptRoot) { $PSScriptRoot } else { Split-Path -Parent $MyInvocation.MyCommand.Definition }
$repoRoot = Split-Path -Parent $here
$versionPath = Join-Path $repoRoot 'version.json'
$semverPattern = '^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$'
$utf8NoBom = New-Object System.Text.UTF8Encoding $false

function Read-VersionManifest {
    if (-not (Test-Path -LiteralPath $versionPath)) {
        throw "missing version manifest: $versionPath"
    }
    $raw = [System.IO.File]::ReadAllText($versionPath, $utf8NoBom)
    $doc = $raw | ConvertFrom-Json
    $ver = [string]$doc.version
    if ($ver -notmatch $semverPattern) {
        throw "invalid version in version.json: '$ver' (expected SemVer, e.g. 0.2.0)"
    }
    $code = 0
    if ($null -ne $doc.androidVersionCode) {
        $code = [int]$doc.androidVersionCode
    }
    if ($code -lt 1) {
        throw "invalid androidVersionCode in version.json: '$($doc.androidVersionCode)' (expected positive integer)"
    }
    return [pscustomobject]@{
        version            = $ver
        androidVersionCode = $code
    }
}

function Write-VersionManifest([string]$Version, [int]$AndroidCode) {
    if ($Version -notmatch $semverPattern) {
        throw "invalid SemVer version: '$Version'"
    }
    if ($AndroidCode -lt 1) {
        throw "androidVersionCode must be >= 1, got $AndroidCode"
    }
    $json = @"
{
  "version": "$Version",
  "androidVersionCode": $AndroidCode
}
"@
    $json = $json.Replace("`r`n", "`n").TrimEnd() + "`n"
    [System.IO.File]::WriteAllText($versionPath, $json, $utf8NoBom)
}

function Update-RegexMatch([string]$RelPath, [string]$Pattern, [string]$Replacement, [bool]$Apply) {
    $fullPath = Join-Path $repoRoot $RelPath
    if (-not (Test-Path -LiteralPath $fullPath)) {
        throw "version target file not found: $RelPath"
    }
    $raw = [System.IO.File]::ReadAllText($fullPath, $utf8NoBom)
    $rx = [regex]$Pattern
    $m = $rx.Match($raw)
    if (-not $m.Success) {
        throw "version pattern did not match in $RelPath"
    }
    $updated = $rx.Replace($raw, $Replacement, 1)
    $changed = ($updated -ne $raw)
    if ($Apply -and $changed) {
        [System.IO.File]::WriteAllText($fullPath, $updated, $utf8NoBom)
    }
    return $changed
}

function Run-TargetSync([string]$Version, [int]$AndroidCode, [bool]$Apply) {
    $drifts = @()

    # 1. desktop/package.json
    if (Update-RegexMatch -RelPath 'desktop\package.json' `
            -Pattern '(?m)^(\s*"version"\s*:\s*")([^"]+)(")' `
            -Replacement "`${1}$Version`${3}" -Apply $Apply) {
        $drifts += 'desktop/package.json (version)'
    }

    # 2. desktop/src-tauri/tauri.conf.json
    if (Update-RegexMatch -RelPath 'desktop\src-tauri\tauri.conf.json' `
            -Pattern '(?m)^(\s*"version"\s*:\s*")([^"]+)(")' `
            -Replacement "`${1}$Version`${3}" -Apply $Apply) {
        $drifts += 'desktop/src-tauri/tauri.conf.json (version)'
    }

    # 3. desktop/src-tauri/Cargo.toml ([package] version)
    if (Update-RegexMatch -RelPath 'desktop\src-tauri\Cargo.toml' `
            -Pattern '(?ms)(\[package\]\r?\n.*?^version\s*=\s*")([^"]+)(")' `
            -Replacement "`${1}$Version`${3}" -Apply $Apply) {
        $drifts += 'desktop/src-tauri/Cargo.toml (version)'
    }

    # 4. desktop/src-tauri/Cargo.lock (only the vane crate entry)
    if (Update-RegexMatch -RelPath 'desktop\src-tauri\Cargo.lock' `
            -Pattern '(?ms)(\[\[package\]\]\r?\nname\s*=\s*"vane"\r?\nversion\s*=\s*")([^"]+)(")' `
            -Replacement "`${1}$Version`${3}" -Apply $Apply) {
        $drifts += 'desktop/src-tauri/Cargo.lock (vane package version)'
    }

    # 5. android/app/build.gradle.kts (versionCode + versionName)
    if (Update-RegexMatch -RelPath 'android\app\build.gradle.kts' `
            -Pattern '(?m)^(\s*versionCode\s*=\s*)(\d+)' `
            -Replacement "`${1}$AndroidCode" -Apply $Apply) {
        $drifts += 'android/app/build.gradle.kts (versionCode)'
    }
    if (Update-RegexMatch -RelPath 'android\app\build.gradle.kts' `
            -Pattern '(?m)^(\s*versionName\s*=\s*")([^"]+)(")' `
            -Replacement "`${1}$Version`${3}" -Apply $Apply) {
        $drifts += 'android/app/build.gradle.kts (versionName)'
    }

    return $drifts
}

$manifest = Read-VersionManifest

if ($Print -and -not $Bump -and -not $Set -and -not $Sync -and -not $Check) {
    Write-Output $manifest.version
    exit 0
}

if ($Bump -and $Set) {
    throw 'cannot combine -Bump and -Set'
}

if ($Bump) {
    if ($manifest.version -notmatch '^(\d+)\.(\d+)\.(\d+)(?:-[0-9A-Za-z.-]+)?$') {
        throw "cannot bump version '$($manifest.version)'"
    }
    $maj = [int]$matches[1]
    $min = [int]$matches[2]
    $pat = [int]$matches[3]
    switch ($Bump) {
        'major' { $maj++; $min = 0; $pat = 0 }
        'minor' { $min++; $pat = 0 }
        'patch' { $pat++ }
    }
    $newVersion = "$maj.$min.$pat"
    $newCode = if ($VersionCode -gt 0) { $VersionCode } else { $manifest.androidVersionCode + 1 }
    Write-VersionManifest -Version $newVersion -AndroidCode $newCode
    $manifest = Read-VersionManifest
    $Sync = $true
}
elseif ($Set) {
    $newCode = if ($VersionCode -gt 0) { $VersionCode } else { $manifest.androidVersionCode + 1 }
    Write-VersionManifest -Version $Set -AndroidCode $newCode
    $manifest = Read-VersionManifest
    $Sync = $true
}
elseif ($VersionCode -gt 0) {
    Write-VersionManifest -Version $manifest.version -AndroidCode $VersionCode
    $manifest = Read-VersionManifest
    $Sync = $true
}

if ($Sync) {
    $changed = Run-TargetSync -Version $manifest.version -AndroidCode $manifest.androidVersionCode -Apply $true
    if ($changed.Count -eq 0) {
        Write-Host ("version {0} (androidVersionCode={1}): already in sync" -f $manifest.version, $manifest.androidVersionCode) -ForegroundColor Green
    }
    else {
        Write-Host ("synced version {0} (androidVersionCode={1}) -> updated: {2}" -f $manifest.version, $manifest.androidVersionCode, ($changed -join ', ')) -ForegroundColor Green
    }
    if ($Print) { Write-Output $manifest.version }
    exit 0
}

# Default action: -Check
$drifts = Run-TargetSync -Version $manifest.version -AndroidCode $manifest.androidVersionCode -Apply $false
if ($drifts.Count -gt 0) {
    Write-Host ("FAIL: version drift against version.json ({0}, androidVersionCode={1}):" -f $manifest.version, $manifest.androidVersionCode) -ForegroundColor Red
    foreach ($d in $drifts) {
        Write-Host "  - $d" -ForegroundColor Red
    }
    Write-Host 'Run: powershell -ExecutionPolicy Bypass -File scripts\version.ps1 -Sync' -ForegroundColor Yellow
    exit 1
}

Write-Host ("ok: version {0} (androidVersionCode={1}) synced across all manifests" -f $manifest.version, $manifest.androidVersionCode) -ForegroundColor Green
if ($Print) { Write-Output $manifest.version }
exit 0
