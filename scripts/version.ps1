# Single-source version management for Vane 2.0 (Go Core/Daemon/CLI, Desktop Wails, Android).
#
#   pwsh -NoProfile -File scripts/version.ps1 -Check
#   pwsh -NoProfile -File scripts/version.ps1 -Sync
#   pwsh -NoProfile -File scripts/version.ps1 -Print
#   pwsh -NoProfile -File scripts/version.ps1 -Set 2.0.0-alpha.2 [-VersionCode 21]
#   pwsh -NoProfile -File scripts/version.ps1 -Bump patch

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
        throw "invalid version in version.json: '$ver' (expected SemVer, e.g. 2.0.0-alpha.1)"
    }
    $code = 0
    if ($null -ne $doc.androidVersionCode) {
        $code = [int]$doc.androidVersionCode
    }
    if ($code -lt 1) {
        throw "invalid androidVersionCode in version.json: '$($doc.androidVersionCode)' (expected integer >= 1)"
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

function Sync-OptionalTarget {
    param(
        [string]$RelPath,
        [string]$Label,
        [string]$Pattern,
        [string]$Replacement,
        [bool]$Apply,
        [bool]$OptionalPattern = $false
    )
    $fullPath = Join-Path $repoRoot $RelPath
    if (-not (Test-Path -LiteralPath $fullPath)) {
        return [pscustomobject]@{ Present = $false; Changed = $false; Label = $Label }
    }
    $raw = [System.IO.File]::ReadAllText($fullPath, $utf8NoBom)
    $rx = [regex]$Pattern
    $m = $rx.Match($raw)
    if (-not $m.Success) {
        if ($OptionalPattern) {
            return [pscustomobject]@{ Present = $false; Changed = $false; Label = $Label }
        }
        throw "version pattern did not match in $RelPath ($Label)"
    }
    $updated = $rx.Replace($raw, $Replacement, 1)
    $changed = ($updated -ne $raw)
    if ($Apply -and $changed) {
        [System.IO.File]::WriteAllText($fullPath, $updated, $utf8NoBom)
    }
    return [pscustomobject]@{ Present = $true; Changed = $changed; Label = $Label }
}

function Invoke-TargetSync([string]$Version, [int]$AndroidCode, [bool]$Apply) {
    $specs = @(
        @{
            RelPath         = 'core\buildinfo\buildinfo.go'
            Label           = 'core/buildinfo/buildinfo.go (Version)'
            Pattern         = '(?m)^(\s*var\s+Version\s*=\s*")([^"]+)(")'
            Replacement     = "`${1}$Version`${3}"
            OptionalPattern = $false
        },
        @{
            RelPath         = 'desktop\wails.json'
            Label           = 'desktop/wails.json (productVersion)'
            Pattern         = '(?m)^(\s*"productVersion"\s*:\s*")([^"]+)(")'
            Replacement     = "`${1}$Version`${3}"
            OptionalPattern = $false
        },
        @{
            RelPath         = 'desktop\frontend\package.json'
            Label           = 'desktop/frontend/package.json (version)'
            Pattern         = '(?m)^(\s*"version"\s*:\s*")([^"]+)(")'
            Replacement     = "`${1}$Version`${3}"
            OptionalPattern = $false
        },
        @{
            RelPath         = 'desktop\frontend\package-lock.json'
            Label           = 'desktop/frontend/package-lock.json (root version)'
            Pattern         = '(?s)(\{\s*"name"\s*:\s*"vane-desktop-frontend"\s*,\s*"version"\s*:\s*")([^"]+)(")'
            Replacement     = "`${1}$Version`${3}"
            OptionalPattern = $true
        },
        @{
            RelPath         = 'desktop\frontend\package-lock.json'
            Label           = 'desktop/frontend/package-lock.json (packages[""] version)'
            Pattern         = '(?s)(""[\s]*:[\s]*\{\s*"name"\s*:\s*"vane-desktop-frontend"\s*,\s*"version"\s*:\s*")([^"]+)(")'
            Replacement     = "`${1}$Version`${3}"
            OptionalPattern = $true
        },
        @{
            RelPath         = 'desktop\package.json'
            Label           = 'desktop/package.json (version)'
            Pattern         = '(?m)^(\s*"version"\s*:\s*")([^"]+)(")'
            Replacement     = "`${1}$Version`${3}"
            OptionalPattern = $false
        },
        @{
            RelPath         = 'android\app\build.gradle.kts'
            Label           = 'android/app/build.gradle.kts (versionCode)'
            Pattern         = '(?m)^(\s*versionCode\s*=\s*)(\d+)'
            Replacement     = "`${1}$AndroidCode"
            OptionalPattern = $false
        },
        @{
            RelPath         = 'android\app\build.gradle.kts'
            Label           = 'android/app/build.gradle.kts (versionName)'
            Pattern         = '(?m)^(\s*versionName\s*=\s*")([^"]+)(")'
            Replacement     = "`${1}$Version`${3}"
            OptionalPattern = $false
        }
    )

    $checked = 0
    $drifts = @()
    foreach ($s in $specs) {
        $res = Sync-OptionalTarget `
            -RelPath $s.RelPath `
            -Label $s.Label `
            -Pattern $s.Pattern `
            -Replacement $s.Replacement `
            -Apply $Apply `
            -OptionalPattern $s.OptionalPattern
        if ($res.Present) {
            $checked++
            if ($res.Changed) {
                $drifts += $res.Label
            }
        }
    }
    return [pscustomobject]@{
        CheckedCount = $checked
        Drifts       = $drifts
    }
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
    $res = Invoke-TargetSync -Version $manifest.version -AndroidCode $manifest.androidVersionCode -Apply $true
    if ($res.Drifts.Count -eq 0) {
        Write-Host ("ok: version {0} (androidVersionCode={1}) already in sync ({2} active targets)" -f $manifest.version, $manifest.androidVersionCode, $res.CheckedCount) -ForegroundColor Green
    }
    else {
        Write-Host ("synced version {0} (androidVersionCode={1}) -> updated: {2}" -f $manifest.version, $manifest.androidVersionCode, ($res.Drifts -join ', ')) -ForegroundColor Green
    }
    if ($Print) { Write-Output $manifest.version }
    exit 0
}

# Default action: -Check
$res = Invoke-TargetSync -Version $manifest.version -AndroidCode $manifest.androidVersionCode -Apply $false
if ($res.Drifts.Count -gt 0) {
    Write-Host ("FAIL: version drift against version.json ({0}, androidVersionCode={1}):" -f $manifest.version, $manifest.androidVersionCode) -ForegroundColor Red
    foreach ($d in $res.Drifts) {
        Write-Host "  - $d" -ForegroundColor Red
    }
    Write-Host 'Run: pwsh -NoProfile -File scripts/version.ps1 -Sync' -ForegroundColor Yellow
    exit 1
}

Write-Host ("ok: version {0} (androidVersionCode={1}) verified across {2} active target(s)" -f $manifest.version, $manifest.androidVersionCode, $res.CheckedCount) -ForegroundColor Green
if ($Print) { Write-Output $manifest.version }
exit 0
