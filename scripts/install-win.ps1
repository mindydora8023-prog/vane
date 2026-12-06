# Installs or updates the Vane desktop app into the user's own programs folder.
#
#   powershell -ExecutionPolicy Bypass -File scripts\install-win.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\install-win.ps1 -Source dist\vane-win-x64.next
#
# What it does, and what it deliberately does not:
#
#   * Deploys vane-desktop.exe, vane-core.exe and resources\ from the portable
#     release into %LOCALAPPDATA%\Programs\Vane. No administrator rights are needed,
#     so this never triggers a UAC prompt.
#   * Verifies every copied file by SHA-256 (source hash == installed hash). A file
#     that already matches is left alone, which is what makes the script idempotent.
#   * Creates or refreshes the "Vane" Start Menu shortcut, always pointing at the
#     installed executable, never at dist\.
#   * Never writes to %ProgramData%\Vane\bin (that is VaneService's folder and needs
#     elevation). If the service binary in the release differs from the installed
#     one, it only prints a notice and leaves the service alone.
#
# It runs against whatever it is pointed at; -Source defaults to the portable release.

[CmdletBinding()]
param(
    [string]$Source,
    [switch]$NoShortcut,
    [switch]$Quiet
)

$ErrorActionPreference = 'Stop'

# $PSScriptRoot is not reliable inside a param() default, so the release path is
# resolved here in the body instead. Point -Source at another folder (for example a
# dist\vane-win-x64.next built while a live install holds the usual one).
$here = if ($PSScriptRoot) { $PSScriptRoot } else { Split-Path -Parent $MyInvocation.MyCommand.Definition }
$repoRoot = Split-Path -Parent $here
if (-not $Source) {
    $Source = Join-Path $repoRoot 'dist\vane-win-x64'
}

function Write-Step([string]$Message) {
    if (-not $Quiet) { Write-Host $Message -ForegroundColor Cyan }
}

# Install-File copies one file and proves it arrived intact.
# Returns 'updated', 'unchanged'.
function Install-File([string]$Src, [string]$Dst) {
    if (-not (Test-Path -LiteralPath $Src)) { throw "missing source file: $Src" }
    $srcHash = (Get-FileHash -LiteralPath $Src -Algorithm SHA256).Hash
    if (Test-Path -LiteralPath $Dst) {
        $dstHash = (Get-FileHash -LiteralPath $Dst -Algorithm SHA256).Hash
        if ($dstHash -eq $srcHash) { return 'unchanged' }
    }
    $dir = Split-Path -Parent $Dst
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    $tmp = "$Dst.installing"
    Copy-Item -LiteralPath $Src -Destination $tmp -Force
    $tmpHash = (Get-FileHash -LiteralPath $tmp -Algorithm SHA256).Hash
    if ($tmpHash -ne $srcHash) {
        Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue
        throw "checksum mismatch after copy: $Src"
    }
    try {
        Move-Item -LiteralPath $tmp -Destination $Dst -Force
    }
    catch {
        Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue
        throw "could not replace $Dst (is Vane running from it? exit Vane and retry): $($_.Exception.Message)"
    }
    return 'updated'
}

# --- validate the release ----------------------------------------------------
# Resolve to a full path without Resolve-Path (which can return an empty pipeline in
# some hosts); a plain full-path string plus Test-Path is enough and predictable.
$Source = [System.IO.Path]::GetFullPath($Source)
if (-not (Test-Path -LiteralPath $Source -PathType Container)) {
    throw "source folder not found: $Source (build first with scripts\build-win.ps1 -Release)"
}

foreach ($required in @('vane-desktop.exe', 'vane-core.exe', 'resources\bin\mihomo.exe', 'resources\geo\geoip.metadb')) {
    if (-not (Test-Path -LiteralPath (Join-Path $Source $required))) {
        throw "release is incomplete: $required is missing under $Source"
    }
}

$dest = Join-Path $env:LOCALAPPDATA 'Programs\Vane'
Write-Step "Vane install: $Source -> $dest"
New-Item -ItemType Directory -Force -Path $dest | Out-Null

# --- copy the app, the core and the resources --------------------------------
$plan = @()
foreach ($name in @('vane-desktop.exe', 'vane-core.exe', 'vane.exe')) {
    $src = Join-Path $Source $name
    if (Test-Path -LiteralPath $src) {
        $plan += [pscustomobject]@{ Relative = $name; Src = $src; Dst = (Join-Path $dest $name) }
    }
}
$resSrc = Join-Path $Source 'resources'
# Compute the relative path by string subtraction rather than [IO.Path]::GetRelativePath,
# which does not exist on Windows PowerShell 5.1's .NET Framework. This works on both
# 5.1 and pwsh 7, which is the point: the script must run from either shell.
$resRoot = (Resolve-Path -LiteralPath $resSrc).Path.TrimEnd('\')
Get-ChildItem -LiteralPath $resSrc -Recurse -File | ForEach-Object {
    $rel = 'resources\' + $_.FullName.Substring($resRoot.Length).TrimStart('\')
    $plan += [pscustomobject]@{ Relative = $rel; Src = $_.FullName; Dst = (Join-Path $dest $rel) }
}

$updated = 0
$unchanged = 0
$manifest = [ordered]@{}
foreach ($item in $plan) {
    $state = Install-File -Src $item.Src -Dst $item.Dst
    if ($state -eq 'updated') { $updated++ } else { $unchanged++ }
    $manifest[$item.Relative] = (Get-FileHash -LiteralPath $item.Dst -Algorithm SHA256).Hash
    if (-not $Quiet) { Write-Host ("  [{0}] {1}" -f $state, $item.Relative) -ForegroundColor DarkGray }
}

# --- write an install manifest (also a record for the SHA-256 check) ----------
$commit = 'unknown'
try { $commit = (& git -C $repoRoot rev-parse --short HEAD 2>$null) } catch {}
$appVersion = 'unknown'
$versionFile = Join-Path $repoRoot 'version.json'
if (Test-Path -LiteralPath $versionFile) {
    try {
        $vDoc = Get-Content -LiteralPath $versionFile -Raw | ConvertFrom-Json
        if ($vDoc.version) { $appVersion = [string]$vDoc.version }
    } catch {}
}
$manifestPath = Join-Path $dest 'install-manifest.json'
$manifestDoc = [ordered]@{
    product     = 'Vane'
    version     = $appVersion
    commit      = $commit
    source      = $Source
    installedAt = (Get-Date).ToString('o')
    files       = $manifest
}
$manifestJson = ($manifestDoc | ConvertTo-Json -Depth 5) + "`n"
[System.IO.File]::WriteAllText($manifestPath, $manifestJson, (New-Object System.Text.UTF8Encoding $false))

# --- VaneService: report only, never elevate ---------------------------------
$svcSource = Join-Path $Source 'vane-service.exe'
$svcInstalled = Join-Path $env:ProgramData 'Vane\bin\vane-service.exe'
$serviceNotice = $null
if (Test-Path -LiteralPath $svcSource) {
    if (Test-Path -LiteralPath $svcInstalled) {
        $a = (Get-FileHash -LiteralPath $svcSource -Algorithm SHA256).Hash
        $b = (Get-FileHash -LiteralPath $svcInstalled -Algorithm SHA256).Hash
        if ($a -ne $b) {
            $serviceNotice = 'VaneService binary changed in this release. Update it separately with an elevated service install; this script leaves %ProgramData%\Vane\bin untouched (no UAC).'
        }
    }
    else {
        $serviceNotice = 'VaneService is not installed under %ProgramData%\Vane\bin. Install the service separately if TUN is needed.'
    }
}

# --- Start Menu shortcut -----------------------------------------------------
$shortcutPath = $null
if (-not $NoShortcut) {
    $programs = [Environment]::GetFolderPath('Programs')
    if (-not $programs) { $programs = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs' }
    $lnk = Join-Path $programs 'Vane.lnk'
    $target = Join-Path $dest 'vane-desktop.exe'
    $shell = New-Object -ComObject WScript.Shell
    $shortcut = $shell.CreateShortcut($lnk)
    $shortcut.TargetPath = $target
    $shortcut.WorkingDirectory = $dest
    $shortcut.IconLocation = "$target,0"
    $shortcut.Description = 'Vane'
    $shortcut.WindowStyle = 1
    $shortcut.Save()
    $shortcutPath = $lnk
    Write-Step "Start Menu shortcut: $lnk -> $target"
}

# --- summary -----------------------------------------------------------------
Write-Host ''
Write-Host 'Vane install complete.' -ForegroundColor Green
Write-Host ("  target:   {0}" -f $dest)
Write-Host ("  files:    {0} updated, {1} unchanged (SHA-256 verified)" -f $updated, $unchanged)
if ($shortcutPath) { Write-Host ("  shortcut: {0}" -f $shortcutPath) }
if ($serviceNotice) { Write-Warning $serviceNotice }
Write-Host ("  launch:   {0}" -f (Join-Path $dest 'vane-desktop.exe'))
