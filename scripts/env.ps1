# Configures Vane 2.0 local toolchains (Go, MinGW GCC, JDK 21, Android SDK, Gradle, ADB)
# for the current PowerShell session without polluting global user environment variables.
#
# Usage from repository root:
#   . .\scripts\env.ps1
#   . .\scripts\env.ps1 -Show

param(
    [switch]$Show
)

$ErrorActionPreference = 'Stop'

function Add-PathFrontOnce {
    param([string]$Dir)
    if (-not $Dir -or -not (Test-Path -LiteralPath $Dir)) { return }
    $norm = $Dir.Trim().TrimEnd('\')
    $entries = @($env:PATH -split ';' | ForEach-Object { $_.Trim().TrimEnd('\') } | Where-Object { $_ })
    if ($entries -notcontains $norm) {
        $env:PATH = $norm + ';' + $env:PATH
    }
}

Add-PathFrontOnce -Dir 'E:\tools\go\bin'
Add-PathFrontOnce -Dir 'E:\tools\w64devkit\bin'

if (Test-Path -LiteralPath 'E:\tools\jdk-21.0.12.1+1') {
    $env:JAVA_HOME = 'E:\tools\jdk-21.0.12.1+1'
    Add-PathFrontOnce -Dir (Join-Path $env:JAVA_HOME 'bin')
}

if (Test-Path -LiteralPath 'E:\tools\android-sdk') {
    $env:ANDROID_HOME = 'E:\tools\android-sdk'
    $env:ANDROID_SDK_ROOT = $env:ANDROID_HOME
}

Add-PathFrontOnce -Dir 'E:\tools\gradle-8.11.1\bin'
Add-PathFrontOnce -Dir 'E:\tools\platform-tools'

if ($Show) {
    foreach ($item in @(
        @{ Name = 'go';     Args = @('version') },
        @{ Name = 'gcc';    Args = @('--version') },
        @{ Name = 'java';   Args = @('-version') },
        @{ Name = 'gradle'; Args = @('--version') },
        @{ Name = 'adb';    Args = @('version') }
    )) {
        $cmd = Get-Command $item.Name -ErrorAction SilentlyContinue
        if (-not $cmd) {
            Write-Host ("{0,-7} missing" -f $item.Name)
            continue
        }
        $prev = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $line = (& $item.Name @($item.Args) 2>&1 | Where-Object { "$_" -match '[A-Za-z0-9]' } | Select-Object -First 1)
        $ErrorActionPreference = $prev
        Write-Host ("{0,-7} {1}" -f $item.Name, $line)
    }
}
