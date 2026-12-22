# Builds the Vane 2.0 Android arm64-v8a gomobile AAR (16 KB ELF page-aligned),
# syncs the 20 verified binary .srs rule-sets into Android assets, assembles the
# debug (dev.vane.android.dev), R8-optimized devRelease (dev.vane.android.dev) or
# release (dev.vane.android) APK, and verifies
# 16 KB ELF LOAD alignment, uncompressed 16 KB APK zip alignment, and signature.
#
# Usage:
#   pwsh -NoProfile -File scripts/build-android.ps1 -DebugApk
#   pwsh -NoProfile -File scripts/build-android.ps1 -DevRelease
#   pwsh -NoProfile -File scripts/build-android.ps1 -Release
#   pwsh -NoProfile -File scripts/build-android.ps1 -AarOnly

[CmdletBinding()]
param(
    [switch]$Release,
    [switch]$DevRelease,
    [switch]$DebugApk,
    [switch]$AarOnly,
    [switch]$Install,
    [switch]$Offline
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
if ($Release -and $DevRelease) {
    throw '-Release and -DevRelease are mutually exclusive'
}
$isRelease = if ($Release) { $true } else { $false }
$isDevRelease = if ($DevRelease) { $true } else { $false }

Write-Host ('Vane 2.0: Android build ({0})' -f $(if ($AarOnly) { 'aar-only' } elseif ($isRelease) { 'release (dev.vane.android)' } elseif ($isDevRelease) { 'devRelease R8 (dev.vane.android.dev)' } else { 'debug (dev.vane.android.dev)' })) -ForegroundColor Cyan

# --- 0. Toolchain & Preflight ------------------------------------------------
. (Join-Path $PSScriptRoot 'env.ps1')

if (-not (Get-Command 'go' -ErrorAction SilentlyContinue)) {
    throw 'missing toolchain: go is not on PATH'
}
$gopath = (& go env GOPATH).Trim()
if ($gopath) {
    Add-PathFrontOnce -Dir (Join-Path $gopath 'bin')
}

if (-not $AarOnly -and -not (Get-Command 'gradle' -ErrorAction SilentlyContinue)) {
    throw 'missing toolchain: gradle is not on PATH'
}
if (-not $env:ANDROID_HOME -or -not (Test-Path -LiteralPath $env:ANDROID_HOME)) {
    throw 'ANDROID_HOME is not set or does not exist'
}

foreach ($bindTool in @('gomobile', 'gobind')) {
    if (-not (Get-Command $bindTool -ErrorAction SilentlyContinue)) {
        Write-Host "installing $bindTool into GOPATH\bin..." -ForegroundColor Yellow
        & go install golang.org/x/mobile/cmd/gomobile@latest
        if ($LASTEXITCODE -ne 0) { throw 'failed to install gomobile' }
        & gomobile init
        if ($LASTEXITCODE -ne 0) { throw 'gomobile init failed' }
        break
    }
}

function Find-AndroidNdkInfo {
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

function Parse-ElfAlignValue([string]$raw) {
    $t = $raw.Trim()
    if ($t -match '^0x([0-9a-fA-F]+)$') {
        return [Convert]::ToInt64($matches[1], 16)
    }
    return [int64]$t
}

function Assert-Elf16KbAndSymbols([string]$soPath, [string]$readElfExe, [string]$label) {
    Write-Host "gate ($label): 16 KB ELF LOAD alignment & dynamic symbols" -ForegroundColor Cyan
    $readelfLoads = & $readElfExe -lW $soPath
    if ($LASTEXITCODE -ne 0) { throw "llvm-readelf -lW failed on $soPath" }
    $loadChecked = 0
    foreach ($line in $readelfLoads) {
        $trimmed = $line.Trim()
        if ($trimmed -notmatch '^LOAD\s') { continue }
        $fields = $trimmed -split '\s+'
        $alignRaw = $fields[-1]
        $alignVal = Parse-ElfAlignValue $alignRaw
        $loadChecked++
        if ($alignVal -lt 16384 -or ($alignVal % 16384) -ne 0) {
            throw "ELF 16 KB gate failed ($label): LOAD #$loadChecked alignment $alignRaw ($alignVal) is < 16384 or not a 16 KB multiple"
        }
        Write-Host ("  LOAD #{0} alignment {1} ({2} bytes): ok" -f $loadChecked, $alignRaw, $alignVal) -ForegroundColor DarkGray
    }
    if ($loadChecked -eq 0) {
        throw "ELF gate failed ($label): no LOAD segments found in $soPath"
    }

    $dynSyms = & $readElfExe --dyn-syms --wide $soPath
    if ($LASTEXITCODE -ne 0) { throw "llvm-readelf --dyn-syms failed on $soPath" }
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
    $allowedUnd = '(@LIBC(_[0-9A-Za-z.]+)?$)|(@LIBDL(_[0-9A-Za-z.]+)?$)|(^__android_log_)'
    $unexpectedUnd = @($undefinedSyms | Where-Object { $_ -notmatch $allowedUnd } | Sort-Object -Unique)
    if ($unexpectedUnd.Count -gt 0) {
        throw ("$label leaves unexpected undefined symbols: {0}" -f ($unexpectedUnd -join ', '))
    }
    $hasGoBindExports = $false
    foreach ($s in $definedSyms) {
        if ($s.StartsWith('Java_go_Seq_') -or $s.StartsWith('Java_dev_vane_') -or $s -eq 'JNI_OnLoad') {
            $hasGoBindExports = $true
            break
        }
    }
    if (-not $hasGoBindExports) {
        throw "$label does not export expected gomobile JNI symbols"
    }
    Write-Host ("  symbols ok: {0} defined, {1} undefined (all NDK libc/libdl/liblog)" -f $definedSyms.Count, $undefinedSyms.Count) -ForegroundColor DarkGray
}

$ndkInfo = Find-AndroidNdkInfo
Write-Host "using NDK: $($ndkInfo.Ndk)" -ForegroundColor DarkGray

# --- 1. Version & Offline .srs Asset Sync ------------------------------------
Write-Host 'checking version sync' -ForegroundColor Cyan
& pwsh -NoProfile -File (Join-Path $PSScriptRoot 'version.ps1') -Check
if ($LASTEXITCODE -ne 0) {
    throw 'version check failed; run scripts/version.ps1 -Sync'
}
$appVersion = (& pwsh -NoProfile -File (Join-Path $PSScriptRoot 'version.ps1') -Print).Trim()
if (-not $appVersion) {
    throw 'failed to read version from version.json'
}

Write-Host 'verifying & syncing 20 offline .srs rule-sets into Android assets' -ForegroundColor Cyan
& pwsh -NoProfile -File (Join-Path $PSScriptRoot 'fetch-assets.ps1') -Check
if ($LASTEXITCODE -ne 0) {
    throw 'offline .srs asset verification failed; run scripts/fetch-assets.ps1 first'
}

$srcManifest = Join-Path $root 'resources\manifest.json'
$srcRulesDir = Join-Path $root 'resources\rules'
$dstAssetsBase = Join-Path $root 'android\app\src\main\assets\vane'
$dstRulesDir = Join-Path $dstAssetsBase 'rules'

if (Test-Path -LiteralPath $dstAssetsBase) {
    Remove-Item -LiteralPath $dstAssetsBase -Recurse -Force
}
New-Item -ItemType Directory -Force -Path $dstRulesDir | Out-Null
Copy-Item -LiteralPath $srcManifest -Destination (Join-Path $dstAssetsBase 'manifest.json') -Force

$srsFiles = @(Get-ChildItem -LiteralPath $srcRulesDir -Filter '*.srs' -File)
if ($srsFiles.Count -ne 20) {
    throw "expected 20 .srs files in $srcRulesDir, found $($srsFiles.Count)"
}
foreach ($srs in $srsFiles) {
    Copy-Item -LiteralPath $srs.FullName -Destination (Join-Path $dstRulesDir $srs.Name) -Force
}
Write-Host ("  synced manifest.json + {0} .srs files -> android/app/src/main/assets/vane/" -f $srsFiles.Count) -ForegroundColor DarkGray

# --- 1b. Build the shared desktop/Android rule-table frontend bundle --------
Write-Host 'building shared rule-table frontend for Android WebView' -ForegroundColor Cyan
Push-Location (Join-Path $root 'desktop\frontend')
try {
    & npm run build:rule-table
    if ($LASTEXITCODE -ne 0) { throw 'shared rule-table frontend build failed' }
}
finally {
    Pop-Location
}
$sharedRuleEntry = Join-Path $root 'android\app\src\main\assets\rule-table\rule-table.html'
if (-not (Test-Path -LiteralPath $sharedRuleEntry)) {
    throw "shared rule-table bundle missing: $sharedRuleEntry"
}

# --- 2. Build gomobile bind AAR (arm64-v8a, 16 KB page alignment) ------------
$gobindDir = Join-Path $root 'android\gobind'
$libsDir = Join-Path $root 'android\app\libs'
New-Item -ItemType Directory -Force -Path $libsDir | Out-Null
$aarPath = Join-Path $libsDir 'vane-core.aar'

$rootGoModBefore = [System.IO.File]::ReadAllBytes((Join-Path $root 'go.mod'))

$prevNdk = $env:ANDROID_NDK_HOME
$prevNdkRoot = $env:ANDROID_NDK_ROOT
$prevCgoLd = $env:CGO_LDFLAGS

Write-Host "building gomobile AAR ($appVersion, arm64-v8a, 16 KB page size)..." -ForegroundColor Cyan
Push-Location $gobindDir
try {
    $env:ANDROID_NDK_HOME = $ndkInfo.Ndk
    $env:ANDROID_NDK_ROOT = $ndkInfo.Ndk
    if (-not (Test-Path -LiteralPath (Join-Path $gobindDir 'go.sum'))) {
        & go mod tidy
        if ($LASTEXITCODE -ne 0) { throw 'go mod tidy in android/gobind failed' }
    }
    $xnetVer = (& go list -m -f '{{if .Replace}}{{.Replace.Version}}{{else}}{{.Version}}{{end}}' golang.org/x/net).Trim()
    if ($xnetVer -ne 'v0.63.0') {
        throw "golang.org/x/net in android/gobind drifted to '$xnetVer' (must stay v0.63.0 for sing-box v1.14.9)"
    }

    $env:CGO_LDFLAGS = '-Wl,-z,max-page-size=16384 -Wl,-z,common-page-size=16384'
    $ldflags = "-checklinkname=0 -s -w -X github.com/vane-proxy/vane/core/buildinfo.Version=$appVersion -extldflags=-Wl,-z,max-page-size=16384,--pack-dyn-relocs=android+relr"

    & gomobile bind `
        -target=android/arm64 `
        -androidapi 29 `
        -javapkg dev.vane.core `
        -trimpath `
        -tags 'with_gvisor,with_quic,with_utls,with_wireguard,with_tailscale' `
        -ldflags $ldflags `
        -o $aarPath `
        .
    if ($LASTEXITCODE -ne 0) {
        throw 'gomobile bind failed'
    }
}
finally {
    Pop-Location
    $env:ANDROID_NDK_HOME = $prevNdk
    $env:ANDROID_NDK_ROOT = $prevNdkRoot
    $env:CGO_LDFLAGS = $prevCgoLd
}

$rootGoModAfter = [System.IO.File]::ReadAllBytes((Join-Path $root 'go.mod'))
if ([System.Convert]::ToBase64String($rootGoModBefore) -ne [System.Convert]::ToBase64String($rootGoModAfter)) {
    throw 'FATAL: root E:\vane\go.mod was modified during Android AAR build!'
}

if (-not (Test-Path -LiteralPath $aarPath)) {
    throw "AAR was not produced at $aarPath"
}

# --- 3. Gate: Inspect AAR jni/arm64-v8a/libgojni.so for 16 KB LOAD alignment --
Add-Type -AssemblyName System.IO.Compression.FileSystem
$tempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("vane-aar-check-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $tempDir | Out-Null
try {
    $aarZip = [System.IO.Compression.ZipFile]::OpenRead($aarPath)
    try {
        $soEntry = $aarZip.GetEntry('jni/arm64-v8a/libgojni.so')
        if (-not $soEntry) {
            throw "vane-core.aar is missing jni/arm64-v8a/libgojni.so"
        }
        $extractedSo = Join-Path $tempDir 'libgojni.so'
        [System.IO.Compression.ZipFileExtensions]::ExtractToFile($soEntry, $extractedSo, $true)
    }
    finally {
        $aarZip.Dispose()
    }
    Assert-Elf16KbAndSymbols -soPath $extractedSo -readElfExe $ndkInfo.ReadElf -label 'AAR jni/arm64-v8a/libgojni.so'
}
finally {
    Remove-Item -LiteralPath $tempDir -Recurse -Force -ErrorAction SilentlyContinue
}

$aarSizeMb = [math]::Round((Get-Item -LiteralPath $aarPath).Length / 1MB, 2)
Write-Host ("built AAR: {0} ({1} MB)" -f $aarPath, $aarSizeMb) -ForegroundColor Green

if ($AarOnly) {
    exit 0
}

# --- 4. Assemble APK via Gradle ----------------------------------------------
$gradleCmd = (Get-Command 'gradle').Source
$gradleTask = if ($isRelease) { ':app:assembleRelease' } elseif ($isDevRelease) { ':app:assembleDevRelease' } else { ':app:assembleDebug' }
$gradleArgs = @('-p', (Join-Path $root 'android'), $gradleTask, '--no-daemon')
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
        throw "gradle $gradleTask failed"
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
}
elseif ($isDevRelease) {
    Join-Path $root 'android\app\build\outputs\apk\devRelease\app-devRelease.apk'
}
else {
    Join-Path $root 'android\app\build\outputs\apk\debug\app-debug.apk'
}
if (-not (Test-Path -LiteralPath $apkPath)) {
    throw "APK not produced: $apkPath"
}

# --- 5. Gate: APK contents, 20 .srs files, 16 KB uncompressed zip & ELF ------
Write-Host 'gate: APK contents, 20 .srs assets, and 16 KB ZIP/ELF alignment' -ForegroundColor Cyan
$apkTempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("vane-apk-check-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $apkTempDir | Out-Null
try {
    $zip = [System.IO.Compression.ZipFile]::OpenRead($apkPath)
    try {
        $entryNames = @($zip.Entries | ForEach-Object { $_.FullName })
        foreach ($req in @('lib/arm64-v8a/libgojni.so', 'assets/vane/manifest.json')) {
            if ($entryNames -notcontains $req) {
                throw "APK missing required entry: $req"
            }
        }
        $apkSrsEntries = @($entryNames | Where-Object { $_ -like 'assets/vane/rules/*.srs' })
        if ($apkSrsEntries.Count -ne 20) {
            throw "APK expected 20 .srs rule assets, found $($apkSrsEntries.Count)"
        }
        $apkSoEntry = $zip.GetEntry('lib/arm64-v8a/libgojni.so')
        $apkExtractedSo = Join-Path $apkTempDir 'libgojni.so'
        [System.IO.Compression.ZipFileExtensions]::ExtractToFile($apkSoEntry, $apkExtractedSo, $true)
        $entryCount = $entryNames.Count
    }
    finally {
        $zip.Dispose()
    }
    Assert-Elf16KbAndSymbols -soPath $apkExtractedSo -readElfExe $ndkInfo.ReadElf -label 'APK lib/arm64-v8a/libgojni.so'
}
finally {
    Remove-Item -LiteralPath $apkTempDir -Recurse -Force -ErrorAction SilentlyContinue
}

# Verify raw ZIP header for lib/arm64-v8a/libgojni.so: STORED (method 0) at 16 KB boundary
$targetEntry = 'lib/arm64-v8a/libgojni.so'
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
        $null = $br.ReadBytes(6)
        $method = $br.ReadUInt16()
        $null = $br.ReadBytes(16)
        $nameLen = $br.ReadUInt16()
        $extraLen = $br.ReadUInt16()
        $commentLen = $br.ReadUInt16()
        $null = $br.ReadBytes(8)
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
    Write-Host ("  APK ZIP ok: {0} entries, 20 .srs assets, libgojni.so STORED at 0x{1:x} (16 KB aligned)" -f $entryCount, $dataOffset) -ForegroundColor DarkGray
}
finally {
    $br.Dispose()
    $fs.Dispose()
}

# --- 6. Gate: apksigner certificate verification -----------------------------
Write-Host 'gate: apksigner certificate verification' -ForegroundColor Cyan
$btParent = Join-Path $env:ANDROID_HOME 'build-tools'
$apksigner = Get-ChildItem -LiteralPath $btParent -Directory |
    Sort-Object Name -Descending |
    ForEach-Object { Join-Path $_.FullName 'apksigner.bat' } |
    Where-Object { Test-Path -LiteralPath $_ } |
    Select-Object -First 1
if (-not $apksigner) {
    throw "apksigner.bat not found under $btParent"
}
$certOut = (& $apksigner verify --verbose --print-certs $apkPath 2>&1) | Out-String
if ($LASTEXITCODE -ne 0) {
    throw "apksigner verify failed:`n$certOut"
}
if ($isRelease -and $usedPersonalKeystore) {
    if ($certOut -match 'CN=Android Debug') {
        throw 'APK is signed with Android Debug key instead of personal release key'
    }
    Write-Host '  signature ok: personal release keystore' -ForegroundColor DarkGray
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
