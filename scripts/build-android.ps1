# Builds the Android arm64-v8a bridge (.so) and APK locally on Windows, mirroring
# all gates from .github/workflows/android-ci.yml.
#
#   powershell -ExecutionPolicy Bypass -File scripts\build-android.ps1 -Release -Offline
#   powershell -ExecutionPolicy Bypass -File scripts\build-android.ps1 -Release -Install

[CmdletBinding()]
param(
    [switch]$Release,
    [switch]$DebugApk,
    [switch]$Install,
    [switch]$Offline
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$isRelease = if ($DebugApk -and -not $Release) { $false } else { $true }

Write-Host ('Vane: Android build ({0})' -f $(if ($isRelease) { 'release' } else { 'debug' })) -ForegroundColor Cyan

# --- 0. toolchain & preflight ------------------------------------------------
. (Join-Path $PSScriptRoot 'env.ps1')

foreach ($tool in @('go', 'gradle')) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        throw "missing toolchain: $tool is not on PATH"
    }
}
if (-not $env:ANDROID_HOME -or -not (Test-Path -LiteralPath $env:ANDROID_HOME)) {
    throw 'ANDROID_HOME is not set or does not exist'
}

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

$assetsDir = Join-Path $root 'android\app\src\main\assets\vane'
foreach ($asset in @('manifest.json', 'geo\geoip.metadb', 'rules\geosite-cn.mrs')) {
    $p = Join-Path $assetsDir $asset
    if (-not (Test-Path -LiteralPath $p)) {
        throw "missing Android offline asset: $p (run scripts/fetch-android-assets.sh first)"
    }
}

# Locate NDK (aarch64-linux-android29-clang.cmd + llvm-readelf.exe)
function Find-AndroidNdkBin {
    $candidates = @()
    if ($env:ANDROID_NDK_HOME) { $candidates += $env:ANDROID_NDK_HOME }
    if ($env:ANDROID_NDK_ROOT) { $candidates += $env:ANDROID_NDK_ROOT }
    $ndkParent = Join-Path $env:ANDROID_HOME 'ndk'
    if (Test-Path -LiteralPath $ndkParent) {
        $candidates += (Get-ChildItem -LiteralPath $ndkParent -Directory | Sort-Object Name -Descending | ForEach-Object { $_.FullName })
    }
    foreach ($ndk in $candidates) {
        $bin = Join-Path $ndk 'toolchains\llvm\prebuilt\windows-x86_64\bin'
        $cc = Join-Path $bin 'aarch64-linux-android29-clang.cmd'
        $re = Join-Path $bin 'llvm-readelf.exe'
        if ((Test-Path -LiteralPath $cc) -and (Test-Path -LiteralPath $re)) {
            return [pscustomobject]@{ Ndk = $ndk; Bin = $bin; Clang = $cc; ReadElf = $re }
        }
    }
    throw "no usable Android NDK found under ANDROID_HOME=$($env:ANDROID_HOME)"
}

$ndkInfo = Find-AndroidNdkBin
Write-Host "using NDK: $($ndkInfo.Ndk)" -ForegroundColor DarkGray

# --- 1. Build native bridge (arm64-v8a, 16 KB pages) -------------------------
Write-Host "building libvane_bridge.so ($appVersion)" -ForegroundColor Cyan
$jniDir = Join-Path $root 'android\app\src\main\jniLibs\arm64-v8a'
New-Item -ItemType Directory -Force -Path $jniDir | Out-Null
$soPath = Join-Path $jniDir 'libvane_bridge.so'
$headerPath = Join-Path $jniDir 'libvane_bridge.h'

$prevCgo = $env:CGO_ENABLED
$prevGoos = $env:GOOS
$prevGoarch = $env:GOARCH
$prevCc = $env:CC
$prevCgoLd = $env:CGO_LDFLAGS

Push-Location (Join-Path $root 'cmd\android-bridge')
try {
    $env:CGO_ENABLED = '1'
    $env:GOOS = 'android'
    $env:GOARCH = 'arm64'
    $env:CC = $ndkInfo.Clang
    $env:CGO_LDFLAGS = '-Wl,-z,max-page-size=16384 -Wl,-z,common-page-size=16384'
    $ldflags = "-checklinkname=0 -s -w -X main.Version=$appVersion -extldflags=-Wl,-z,max-page-size=16384,--no-undefined,--pack-dyn-relocs=android+relr"
    & go build -buildmode=c-shared -trimpath -tags 'with_gvisor,cmfa' -ldflags $ldflags -o $soPath .
    if ($LASTEXITCODE -ne 0) {
        throw 'android-bridge go build failed'
    }
}
finally {
    Pop-Location
    $env:CGO_ENABLED = $prevCgo
    $env:GOOS = $prevGoos
    $env:GOARCH = $prevGoarch
    $env:CC = $prevCc
    $env:CGO_LDFLAGS = $prevCgoLd
}

if (Test-Path -LiteralPath $headerPath) {
    Remove-Item -LiteralPath $headerPath -Force
}

# --- 2. Gate: 16 KB ELF LOAD alignment --------------------------------------
Write-Host 'gate: 16 KB ELF LOAD alignment' -ForegroundColor Cyan
$readelfLoads = & $ndkInfo.ReadElf -lW $soPath
if ($LASTEXITCODE -ne 0) { throw 'llvm-readelf -lW failed' }
$loadChecked = 0
foreach ($line in $readelfLoads) {
    $trimmed = $line.Trim()
    if ($trimmed -notmatch '^LOAD\s') { continue }
    $fields = $trimmed -split '\s+'
    $alignRaw = $fields[-1]
    $alignVal = [int64]$alignRaw
    $loadChecked++
    if ($alignVal -lt 16384 -or ($alignVal % 16384) -ne 0) {
        throw "ELF gate failed: LOAD #$loadChecked alignment $alignRaw is not a 16 KB multiple"
    }
    Write-Host ("  LOAD #{0} alignment {1}: ok" -f $loadChecked, $alignRaw) -ForegroundColor DarkGray
}
if ($loadChecked -eq 0) {
    throw "ELF gate failed: no LOAD segments found in $soPath"
}

# --- 3. Gate: JNI surface matches between Go and Kotlin ----------------------
Write-Host 'gate: JNI surface match' -ForegroundColor Cyan
$utf8 = New-Object System.Text.UTF8Encoding $false
$goJni = [System.IO.File]::ReadAllText((Join-Path $root 'cmd\android-bridge\jni_android.go'), $utf8)
$ktJni = [System.IO.File]::ReadAllText((Join-Path $root 'android\app\src\main\kotlin\dev\vane\vpn\NativeBridge.kt'), $utf8)

$exported = @([regex]::Matches($goJni, '//export Java_dev_vane_vpn_NativeBridge_(\w+)') | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique)
$declared = @([regex]::Matches($ktJni, 'external fun (\w+)\(') | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique)
$onlyGo = @($exported | Where-Object { $declared -notcontains $_ })
$onlyKt = @($declared | Where-Object { $exported -notcontains $_ })
if ($onlyGo.Count -gt 0 -or $onlyKt.Count -gt 0) {
    throw ("JNI surface mismatch. onlyGo=[{0}] onlyKt=[{1}]" -f ($onlyGo -join ','), ($onlyKt -join ','))
}
foreach ($sig in @('"(I)Z"', '"(ILjava/lang/String;ILjava/lang/String;I)Ljava/lang/String;"', '"([B)[B"')) {
    if ($goJni.IndexOf($sig, [System.StringComparison]::Ordinal) -lt 0) {
        throw "JNI callback signature missing in jni_android.go: $sig"
    }
}
Write-Host ("  JNI surface: {0} functions, callback signatures match" -f $exported.Count) -ForegroundColor DarkGray

# --- 4. Gate: undefined dynamic symbols check --------------------------------
Write-Host 'gate: undefined symbols check' -ForegroundColor Cyan
$dynSyms = & $ndkInfo.ReadElf --dyn-syms --wide $soPath
if ($LASTEXITCODE -ne 0) { throw 'llvm-readelf --dyn-syms failed' }
$definedSyms = New-Object 'System.Collections.Generic.HashSet[string]'
$undefinedSyms = @()
foreach ($line in $dynSyms) {
    $fields = ($line.Trim()) -split '\s+'
    if ($fields.Count -lt 8 -or -not $fields[0].EndsWith(':')) { continue }
    $ndx = $fields[6]
    $symName = $fields[7]
    if (-not $symName) { continue }
    if ($ndx -eq 'UND') {
        $undefinedSyms += $symName
    }
    else {
        $null = $definedSyms.Add($symName)
    }
}
$allowedUnd = '(@LIBC(_[0-9.]+)?$)|(^__android_log_)'
$unexpectedUnd = @($undefinedSyms | Where-Object { $_ -notmatch $allowedUnd } | Sort-Object -Unique)
if ($unexpectedUnd.Count -gt 0) {
    throw ("bridge leaves unexpected undefined symbols: {0}" -f ($unexpectedUnd -join ', '))
}
$expectedDefined = @('JNI_OnLoad') + @($exported | ForEach-Object { "Java_dev_vane_vpn_NativeBridge_$_" })
$missingDefined = @($expectedDefined | Where-Object { -not $definedSyms.Contains($_) })
if ($missingDefined.Count -gt 0) {
    throw ("bridge does not define expected symbols: {0}" -f ($missingDefined -join ', '))
}
Write-Host ("  bridge ok: {0} exported, {1} undefined (all libc/liblog)" -f $expectedDefined.Count, $undefinedSyms.Count) -ForegroundColor DarkGray

# --- 5. Assemble APK (with local DPAPI release signing if available) ---------
$gradleCmd = (Get-Command 'gradle').Source
$gradleArgs = @('-p', (Join-Path $root 'android'))
$gradleArgs += if ($isRelease) { ':app:assembleRelease' } else { ':app:assembleDebug' }
$gradleArgs += '--no-daemon'
if ($Offline) { $gradleArgs += '--offline' }

$setSigningVars = $false
$usedPersonalKeystore = $false
$prevKsPath = $env:VANE_KEYSTORE_PATH
$prevStorePass = $env:VANE_STORE_PASSWORD
$prevKeyAlias = $env:VANE_KEY_ALIAS
$prevKeyPass = $env:VANE_KEY_PASSWORD

if ($env:VANE_KEYSTORE_PATH -and $env:VANE_STORE_PASSWORD -and $env:VANE_KEY_ALIAS -and $env:VANE_KEY_PASSWORD) {
    $usedPersonalKeystore = $true
}
elseif ($isRelease) {
    $jksPath = '.\local-secrets\vane-release.jks'
    $dpapiPath = '.\local-secrets\keystore-password.dpapi'
    if ((Test-Path -LiteralPath $jksPath) -and (Test-Path -LiteralPath $dpapiPath)) {
        Add-Type -AssemblyName System.Security
        $encBytes = [System.IO.File]::ReadAllBytes($dpapiPath)
        $plainBytes = [System.Security.Cryptography.ProtectedData]::Unprotect(
            $encBytes, $null, [System.Security.Cryptography.DataProtectionScope]::CurrentUser
        )
        $secretPass = [System.Text.Encoding]::UTF8.GetString($plainBytes)
        [Array]::Clear($plainBytes, 0, $plainBytes.Length)
        $env:VANE_KEYSTORE_PATH = $jksPath
        $env:VANE_STORE_PASSWORD = $secretPass
        $env:VANE_KEY_ALIAS = 'vane'
        $env:VANE_KEY_PASSWORD = $secretPass
        $secretPass = $null
        $setSigningVars = $true
        $usedPersonalKeystore = $true
    }
}

Write-Host ('running gradle {0}' -f ($gradleArgs -join ' ')) -ForegroundColor Cyan
try {
    & $gradleCmd @gradleArgs
    if ($LASTEXITCODE -ne 0) {
        throw "gradle $($gradleArgs[2]) failed"
    }
}
finally {
    if ($setSigningVars) {
        $env:VANE_KEYSTORE_PATH = $prevKsPath
        $env:VANE_STORE_PASSWORD = $prevStorePass
        $env:VANE_KEY_ALIAS = $prevKeyAlias
        $env:VANE_KEY_PASSWORD = $prevKeyPass
    }
}

$apkPath = if ($isRelease) {
    Join-Path $root 'android\app\build\outputs\apk\release\app-release.apk'
} else {
    Join-Path $root 'android\app\build\outputs\apk\debug\app-debug.apk'
}
if (-not (Test-Path -LiteralPath $apkPath)) {
    throw "APK not produced: $apkPath"
}

# --- 6. Gate: APK contents, 16 KB uncompressed zip alignment, signature -------
Write-Host 'gate: APK contents and 16 KB ZIP alignment' -ForegroundColor Cyan
Add-Type -AssemblyName System.IO.Compression.FileSystem
$zip = [System.IO.Compression.ZipFile]::OpenRead($apkPath)
try {
    $entryNames = @($zip.Entries | ForEach-Object { $_.FullName })
    foreach ($req in @(
        'lib/arm64-v8a/libvane_bridge.so',
        'assets/vane/manifest.json',
        'assets/vane/geo/geoip.metadb',
        'assets/vane/rules/geosite-cn.mrs'
    )) {
        if ($entryNames -notcontains $req) {
            throw "APK missing required entry: $req"
        }
    }
    $forbidden = @($entryNames | Where-Object { $_ -match '(?i)(\.h|\.exe|\.zip|mihomo)$' -or $_ -match '(?i)mihomo' })
    if ($forbidden.Count -gt 0) {
        throw ("APK contains forbidden entries: {0}" -f ($forbidden -join ', '))
    }
    $allowedLibs = @('lib/arm64-v8a/libvane_bridge.so', 'lib/arm64-v8a/libandroidx.graphics.path.so')
    $libs = @($entryNames | Where-Object { $_.StartsWith('lib/') })
    $unexpectedLibs = @($libs | Where-Object { $allowedLibs -notcontains $_ })
    if ($unexpectedLibs.Count -gt 0) {
        throw ("APK contains unexpected native libraries: {0}" -f ($unexpectedLibs -join ', '))
    }
    $entryCount = $entryNames.Count
}
finally {
    $zip.Dispose()
}

# Inspect raw ZIP headers to prove lib/arm64-v8a/libvane_bridge.so is STORED (method 0)
# and starts at an exact 16 KB boundary inside the APK.
$targetEntry = 'lib/arm64-v8a/libvane_bridge.so'
$fs = [System.IO.File]::OpenRead($apkPath)
$br = New-Object System.IO.BinaryReader($fs)
try {
    $fileLen = $fs.Length
    $searchStart = [Math]::Max([int64]0, $fileLen - 65557)
    $fs.Position = $searchStart
    $tail = $br.ReadBytes([int]($fileLen - $searchStart))
    $eocdIdx = -1
    for ($i = $tail.Length - 22; $i -ge 0; $i--) {
        if ($tail[$i] -eq 0x50 -and $tail[$i + 1] -eq 0x4B -and $tail[$i + 2] -eq 0x05 -and $tail[$i + 3] -eq 0x06) {
            $eocdIdx = $i
            break
        }
    }
    if ($eocdIdx -lt 0) { throw 'APK is missing ZIP EOCD signature' }
    $cdOffset = [BitConverter]::ToUInt32($tail, $eocdIdx + 16)
    $totalEntries = [BitConverter]::ToUInt16($tail, $eocdIdx + 10)

    $fs.Position = $cdOffset
    $foundBridge = $false
    $compMethod = -1
    $localHdrOffset = [int64]-1
    for ($e = 0; $e -lt $totalEntries; $e++) {
        $sig = $br.ReadUInt32()
        if ($sig -ne 0x02014B50) { throw "bad central directory header signature at entry $e" }
        $null = $br.ReadBytes(6) # verMade, verNeed, flags
        $method = $br.ReadUInt16()
        $null = $br.ReadBytes(16) # time, date, crc, compSize, uncompSize
        $nameLen = $br.ReadUInt16()
        $extraLen = $br.ReadUInt16()
        $commentLen = $br.ReadUInt16()
        $null = $br.ReadBytes(8) # disk, intAttr, extAttr
        $relOffset = $br.ReadUInt32()
        $nameBytes = $br.ReadBytes($nameLen)
        $entryName = [System.Text.Encoding]::UTF8.GetString($nameBytes)
        if ($extraLen + $commentLen -gt 0) {
            $fs.Seek($extraLen + $commentLen, [System.IO.SeekOrigin]::Current) | Out-Null
        }
        if ($entryName -eq $targetEntry) {
            $foundBridge = $true
            $compMethod = $method
            $localHdrOffset = [int64]$relOffset
            break
        }
    }
    if (-not $foundBridge) { throw "central directory entry missing: $targetEntry" }
    if ($compMethod -ne 0) {
        throw "$targetEntry is compressed (method $compMethod); must be STORED (0)"
    }
    $fs.Position = $localHdrOffset
    $lSig = $br.ReadUInt32()
    if ($lSig -ne 0x04034B50) { throw "bad local header signature for $targetEntry" }
    $null = $br.ReadBytes(22)
    $lNameLen = $br.ReadUInt16()
    $lExtraLen = $br.ReadUInt16()
    $dataOffset = $localHdrOffset + 30 + $lNameLen + $lExtraLen
    if (($dataOffset % 16384) -ne 0) {
        throw ("{0} starts at 0x{1:x} ({1}), not a 16 KB multiple" -f $targetEntry, $dataOffset)
    }
    Write-Host ("  APK ok: {0} entries, library stored at 0x{1:x}, 16 KB aligned" -f $entryCount, $dataOffset) -ForegroundColor DarkGray
}
finally {
    $br.Dispose()
    $fs.Dispose()
}

Write-Host 'gate: apksigner certificate verification' -ForegroundColor Cyan
$apksigner = Join-Path $env:ANDROID_HOME 'build-tools\35.0.0\apksigner.bat'
if (-not (Test-Path -LiteralPath $apksigner)) {
    throw "apksigner not found at $apksigner"
}
$certOut = (& $apksigner verify --verbose --print-certs $apkPath 2>&1) | Out-String
if ($LASTEXITCODE -ne 0) {
    throw "apksigner verify failed:`n$certOut"
}
if ($isRelease -and $usedPersonalKeystore) {
    if ($certOut -match 'CN=Android Debug') {
        throw 'APK is signed with Android Debug key instead of personal release key'
    }
    if ($certOut -notmatch 'CN=Vane Personal') {
        throw 'APK certificate does not match CN=Vane Personal'
    }
    Write-Host '  signature ok: CN=Vane Personal' -ForegroundColor DarkGray
}
else {
    Write-Host '  signature ok' -ForegroundColor DarkGray
}

$apkSizeMb = [math]::Round((Get-Item -LiteralPath $apkPath).Length / 1MB, 2)
Write-Host ("built APK: {0} ({1} MB)" -f $apkPath, $apkSizeMb) -ForegroundColor Green

if ($Install) {
    if (-not (Get-Command 'adb' -ErrorAction SilentlyContinue)) {
        throw 'adb is not on PATH'
    }
    Write-Host 'installing APK via adb install -r ...' -ForegroundColor Cyan
    & adb install -r $apkPath
    if ($LASTEXITCODE -ne 0) {
        throw 'adb install -r failed'
    }
}
