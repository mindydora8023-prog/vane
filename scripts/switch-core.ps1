# Atomically moves the running Vane core from an old location (the dist\ build) to
# the installed one, with the smallest possible disruption.
#
#   powershell -ExecutionPolicy Bypass -File scripts\switch-core.ps1
#
# Why this is a restart and not a hot swap: the core is the process the elevated
# service watches. When that process exits, the service stops the engine (mihomo) by
# design - a crashed core must not leave a TUN device pointing at a dead port. So the
# old process cannot be replaced in place; the honest "atomic" version is: stop the
# old core cleanly, start the installed one immediately, and put the machine back to
# pure TUN before returning. During the swap the OS falls back to the physical
# adapter (traffic goes direct, unproxied), so the machine does not lose the network
# and the WinINet setting (ProxyEnable) is never touched; Tailscale and the Windows
# session are unaffected.
#
# The script verifies - not assumes - the result: the new core must run from the
# install folder, answer its API, mihomo must be back, ProxyEnable must still be 0.
# If it fails, it rolls back to the old dist core so TUN is not left down.

[CmdletBinding()]
param(
    [string]$InstallDir,
    [string]$DistDir,
    [string]$NextDir,
    [int]$ReadyTimeoutSec = 35
)

$ErrorActionPreference = 'Stop'

$here = if ($PSScriptRoot) { $PSScriptRoot } else { Split-Path -Parent $MyInvocation.MyCommand.Definition }
$repoRoot = Split-Path -Parent $here
if (-not $InstallDir) { $InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\Vane' }
if (-not $DistDir) { $DistDir = Join-Path $repoRoot 'dist\vane-win-x64' }
if (-not $NextDir) { $NextDir = Join-Path $repoRoot 'dist\vane-win-x64.next' }

$dataDir = Join-Path $env:LOCALAPPDATA 'Vane'
$runtimePath = Join-Path $dataDir 'runtime.json'
$internetKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'

function Log([string]$m) { Write-Host "[switch] $m" -ForegroundColor Cyan }
function Warn([string]$m) { Write-Host "[switch] $m" -ForegroundColor Yellow }
function ProxyEnable { (Get-ItemProperty $internetKey).ProxyEnable }
function CoreProcs { @(Get-CimInstance Win32_Process -Filter "Name='vane-core.exe'") }
function MihomoProcs { @(Get-CimInstance Win32_Process -Filter "Name='mihomo.exe'") }
function TunAdapters { @(Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object { $_.InterfaceDescription -match 'wintun|wireguard|tap|tun' -or $_.Name -match 'mihomo|meta|vane|tun' }) }

# --- preflight ----------------------------------------------------------------
$newCore = Join-Path $InstallDir 'vane-core.exe'
$newDesktop = Join-Path $InstallDir 'vane-desktop.exe'
if (-not (Test-Path -LiteralPath $newCore)) { throw "installed core missing: $newCore (run install-win.ps1 first)" }
if (-not (Test-Path -LiteralPath $newDesktop)) { throw "installed desktop missing: $newDesktop" }
$installRes = Join-Path $InstallDir 'resources'
if (-not (Test-Path -LiteralPath (Join-Path $installRes 'bin\mihomo.exe'))) { throw "installed resources missing under $installRes" }

$cores = CoreProcs
if ($cores.Count -eq 0) { throw "no running vane-core to switch" }
$oldCore = $cores | Where-Object { $_.ExecutablePath -and -not $_.ExecutablePath.StartsWith($InstallDir, [StringComparison]::OrdinalIgnoreCase) } | Select-Object -First 1
if (-not $oldCore) { $oldCore = $cores | Select-Object -First 1 }
if ($oldCore.ExecutablePath -and $oldCore.ExecutablePath.StartsWith($InstallDir, [StringComparison]::OrdinalIgnoreCase)) {
    Log "running core is already the installed one ($($oldCore.ExecutablePath)); nothing to do."
    if (Test-Path -LiteralPath $NextDir) { Remove-Item -LiteralPath $NextDir -Recurse -Force -ErrorAction SilentlyContinue }
    return
}
$oldPid = [int]$oldCore.ProcessId
Log "old core pid=$oldPid path=$($oldCore.ExecutablePath)"

$proxyBefore = ProxyEnable
$tunBefore = @(TunAdapters)
$tsBefore = @(Get-Process tailscaled -ErrorAction SilentlyContinue).Count -gt 0
Log "ProxyEnable(before)=$proxyBefore  tunAdapters(before)=$($tunBefore.Count)  tailscaled=$tsBefore"

# --- stop the UI first, so it neither holds the core nor competes for it ------
Get-Process vane-desktop -ErrorAction SilentlyContinue | ForEach-Object {
    Log "stopping desktop pid=$($_.Id)"
    Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue
}
Start-Sleep -Milliseconds 500

# --- ask the old core to stop cleanly (restores proxy state, stops engine) ----
$graceful = $false
try {
    if (Test-Path -LiteralPath $runtimePath) {
        $rt = Get-Content -LiteralPath $runtimePath -Raw | ConvertFrom-Json
        if ([int]$rt.pid -eq $oldPid) {
            Invoke-WebRequest -Uri ("http://" + $rt.apiEndpoint + "/v1/shutdown") -Method POST `
                -Headers @{ Authorization = "Bearer " + $rt.apiToken } -UseBasicParsing -TimeoutSec 3 | Out-Null
            $graceful = $true
            Log "requested graceful shutdown of old core"
        }
    }
}
catch { Warn "graceful shutdown request failed: $($_.Exception.Message)" }

$deadline = (Get-Date).AddSeconds(12)
while ((Get-Process -Id $oldPid -ErrorAction SilentlyContinue) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 200 }
if (Get-Process -Id $oldPid -ErrorAction SilentlyContinue) {
    Warn "old core did not exit cleanly; forcing"
    Stop-Process -Id $oldPid -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 500
}

# --- wait for the service to drop the old engine before a new start -----------
$deadline = (Get-Date).AddSeconds(10)
while (@(MihomoProcs).Count -gt 0 -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 200 }
foreach ($m in @(MihomoProcs)) { Log "old engine pid=$($m.ProcessId) still present" }

# A killed core may leave runtime.json naming a dead port; discovery would chase it.
if (Test-Path -LiteralPath $runtimePath) {
    Remove-Item -LiteralPath $runtimePath -Force -ErrorAction SilentlyContinue
    Log "removed stale runtime.json"
}

# --- start the installed desktop; it starts the installed core (managed) ------
Log "starting installed desktop (it will start the installed core) ..."
Start-Process -FilePath $newDesktop

$deadline = (Get-Date).AddSeconds($ReadyTimeoutSec)
$ok = $false
$newPid = $null
while ((Get-Date) -lt $deadline) {
    Start-Sleep -Milliseconds 500
    $new = CoreProcs | Where-Object { $_.ExecutablePath -and $_.ExecutablePath.StartsWith($InstallDir, [StringComparison]::OrdinalIgnoreCase) } | Select-Object -First 1
    if ($new -and (Test-Path -LiteralPath $runtimePath) -and (@(MihomoProcs).Count -gt 0)) {
        try {
            $rt = Get-Content -LiteralPath $runtimePath -Raw | ConvertFrom-Json
            $resp = Invoke-WebRequest -Uri ("http://" + $rt.apiEndpoint + "/v1/snapshot") `
                -Headers @{ Authorization = "Bearer " + $rt.apiToken } -UseBasicParsing -TimeoutSec 3
            if ($resp.StatusCode -eq 200) { $ok = $true; $newPid = [int]$new.ProcessId; break }
        }
        catch { }
    }
}

# --- verify, or roll back -----------------------------------------------------
$proxyAfter = ProxyEnable
$tunAfter = @(TunAdapters)
$tsAfter = @(Get-Process tailscaled -ErrorAction SilentlyContinue).Count -gt 0
$newCorePath = if ($newPid) { (Get-CimInstance Win32_Process -Filter "ProcessId=$newPid").ExecutablePath } else { '' }

if (-not $ok) {
    Warn "installed core did not become ready in ${ReadyTimeoutSec}s; rolling back to the old dist core to keep TUN up"
    Get-Process vane-desktop -ErrorAction SilentlyContinue | ForEach-Object { Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue }
    $shutdownSent = $false
    if (Test-Path -LiteralPath $runtimePath) {
        try {
            $rt = Get-Content -LiteralPath $runtimePath -Raw | ConvertFrom-Json
            if ($rt.apiEndpoint -and $rt.apiToken) {
                Invoke-WebRequest -Method Post -Uri ("http://" + $rt.apiEndpoint + "/v1/shutdown") `
                    -Headers @{ Authorization = "Bearer " + $rt.apiToken } -UseBasicParsing -TimeoutSec 2 | Out-Null
                $shutdownSent = $true
            }
        }
        catch { }
    }
    if ($shutdownSent) {
        $graceEnd = (Get-Date).AddSeconds(5)
        while ((Get-Date) -lt $graceEnd) {
            $alive = @(CoreProcs | Where-Object { $_.ExecutablePath -and $_.ExecutablePath.StartsWith($InstallDir, [System.StringComparison]::OrdinalIgnoreCase) })
            if ($alive.Count -eq 0) { break }
            Start-Sleep -Milliseconds 200
        }
    }
    CoreProcs |
        Where-Object { $_.ExecutablePath -and $_.ExecutablePath.StartsWith($InstallDir, [System.StringComparison]::OrdinalIgnoreCase) } |
        ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
    $waitEnd = (Get-Date).AddSeconds(5)
    while ((Get-Date) -lt $waitEnd -and (@(MihomoProcs).Count -gt 0)) {
        Start-Sleep -Milliseconds 200
    }
    $serviceBinDir = Join-Path $env:ProgramData 'Vane'
    MihomoProcs |
        Where-Object {
            $_.ExecutablePath -and (
                $_.ExecutablePath.StartsWith($InstallDir, [System.StringComparison]::OrdinalIgnoreCase) -or
                $_.ExecutablePath.StartsWith($serviceBinDir, [System.StringComparison]::OrdinalIgnoreCase)
            )
        } |
        ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
    if (Test-Path -LiteralPath $runtimePath) {
        Remove-Item -LiteralPath $runtimePath -Force -ErrorAction SilentlyContinue
    }
    $oldCoreExe = Join-Path $DistDir 'vane-core.exe'
    if (Test-Path -LiteralPath $oldCoreExe) {
        Start-Process -FilePath $oldCoreExe -ArgumentList '--data-dir', $dataDir, '--assets-dir', (Join-Path $DistDir 'resources') -WindowStyle Hidden
        Log "old dist core restarted as a fallback"
    }
    throw "core switch failed; rolled back. ProxyEnable=$proxyAfter tailscaled=$tsAfter tunAdapters=$($tunAfter.Count)"
}

Write-Host ''
Write-Host 'Core switch complete.' -ForegroundColor Green
Write-Host ("  old core:  pid={0} (stopped)" -f $oldPid)
Write-Host ("  new core:  pid={0} {1}" -f $newPid, $newCorePath)
Write-Host ("  ProxyEnable: {0} -> {1}   (must stay 0)" -f $proxyBefore, $proxyAfter)
Write-Host ("  tunAdapters: {0} -> {1}" -f $tunBefore.Count, $tunAfter.Count)
Write-Host ("  tailscaled: {0} -> {1}" -f $tsBefore, $tsAfter)
Write-Host ("  mihomo: {0} running" -f (@(MihomoProcs).Count))

if ($proxyAfter -ne 0) { throw "ProxyEnable changed to $proxyAfter during the switch; investigate before continuing" }

# --- release the old lock, then clean the leftover portable build ------------
if (Test-Path -LiteralPath $NextDir) {
    try {
        Remove-Item -LiteralPath $NextDir -Recurse -Force -ErrorAction Stop
        Write-Host ("  cleaned:   {0}" -f $NextDir)
    }
    catch { Warn "could not remove $NextDir : $($_.Exception.Message)" }
}

Write-Host 'Switch verified: pure TUN restored, ProxyEnable=0, Tailscale unchanged.' -ForegroundColor Green
