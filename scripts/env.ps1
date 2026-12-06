# Puts the machine's Go, Rust and cgo toolchains on PATH for this shell.
#
# None of them is installed where a fresh shell would find it: Go lives in the
# tools folder, rustup was installed with --no-modify-path so it does not touch
# the user's environment, and the MinGW GCC that cgo needs is in w64devkit.
# Dot-source this from the repo root:
#
#   . .\scripts\env.ps1
#
# Nothing here overwrites a toolchain that is already on PATH.

$ErrorActionPreference = 'Stop'

function Add-PathOnce {
    param([string]$Dir, [string]$Probe)
    if (-not (Test-Path $Dir)) { return }
    if (Get-Command $Probe -ErrorAction SilentlyContinue) { return }
    $env:PATH = $Dir + ';' + $env:PATH
}

Add-PathOnce -Dir 'E:\tools\go\bin' -Probe 'go'
Add-PathOnce -Dir (Join-Path $env:USERPROFILE '.cargo\bin') -Probe 'cargo'
# cgo, which `go test -race` needs. CGO_ENABLED stays off unless a caller sets
# it, so an ordinary build never waits on a C compiler it does not use.
Add-PathOnce -Dir 'E:\tools\w64devkit\bin' -Probe 'gcc'

# Android build toolchain (Gradle requires JDK 17+; system PATH defaults to Java 11).
if (-not $env:JAVA_HOME -and (Test-Path 'E:\tools\jdk-21.0.12.1+1')) {
    $env:JAVA_HOME = 'E:\tools\jdk-21.0.12.1+1'
}
if ($env:JAVA_HOME -and (Test-Path (Join-Path $env:JAVA_HOME 'bin'))) {
    $jdkBin = (Join-Path $env:JAVA_HOME 'bin').TrimEnd('\')
    $pathEntries = @($env:PATH -split ';' | ForEach-Object { $_.Trim().TrimEnd('\') } | Where-Object { $_ })
    if ($pathEntries -notcontains $jdkBin) {
        $env:PATH = $jdkBin + ';' + $env:PATH
    }
}
if (-not $env:ANDROID_HOME -and (Test-Path 'E:\tools\android-sdk')) {
    $env:ANDROID_HOME = 'E:\tools\android-sdk'
}
if (-not $env:ANDROID_SDK_ROOT -and $env:ANDROID_HOME) {
    $env:ANDROID_SDK_ROOT = $env:ANDROID_HOME
}
Add-PathOnce -Dir 'E:\tools\gradle-8.11.1\bin' -Probe 'gradle'
Add-PathOnce -Dir 'E:\tools\platform-tools' -Probe 'adb'

function Show-Tool {
    param([string]$Probe, [string[]]$ToolArgs)
    if (-not (Get-Command $Probe -ErrorAction SilentlyContinue)) {
        Write-Host ("{0,-6} missing" -f $Probe)
        return
    }
    # A native tool's stderr arrives as an error record; a broken toolchain
    # (rustup with no manifest, say) must not abort this script, which is
    # sourced by everything else.
    $ErrorActionPreference = 'Continue'
    $out = & $Probe @ToolArgs 2>&1 | Select-Object -First 1
    $ErrorActionPreference = 'Stop'
    Write-Host ("{0,-6} {1}" -f $Probe, $out)
}

Show-Tool -Probe 'go' -ToolArgs @('version')
Show-Tool -Probe 'rustc' -ToolArgs @('--version')
Show-Tool -Probe 'cargo' -ToolArgs @('--version')
Show-Tool -Probe 'gcc' -ToolArgs @('--version')
