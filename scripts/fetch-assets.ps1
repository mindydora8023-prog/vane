# Downloads and verifies Vane 2.0 pinned sing-box binary rule-sets (.srs)
# from MetaCubeX/meta-rules-dat at an immutable 40-char commit SHA.
#
#   pwsh -NoProfile -File scripts/fetch-assets.ps1
#   pwsh -NoProfile -File scripts/fetch-assets.ps1 -Check
#   pwsh -NoProfile -File scripts/fetch-assets.ps1 -Force

[CmdletBinding()]
param(
    [switch]$Check,
    [switch]$Force
)

$ErrorActionPreference = 'Stop'

# Pinned 40-char commit SHA from https://github.com/MetaCubeX/meta-rules-dat (branch: sing).
# Floating branch names in download URLs are strictly prohibited.
$SingRulesRepo   = 'MetaCubeX/meta-rules-dat'
$SingRulesBranch = 'sing'
$SingRulesCommit = 'c23902cd520da6af2ae0a4edb8e9ae19e1058a21'

$GeositeNames = @(
    'category-ads-all',
    'openai',
    'anthropic',
    'google-gemini',
    'category-ai-!cn',
    'netflix',
    'youtube',
    'disney',
    'spotify',
    'github',
    'google',
    'telegram',
    'steam',
    'apple',
    'microsoft',
    'cn',
    'private'
)

$GeoipNames = @(
    'cn',
    'private',
    'telegram'
)

$here = if ($PSScriptRoot) { $PSScriptRoot } else { Split-Path -Parent $MyInvocation.MyCommand.Definition }
$repoRoot = Split-Path -Parent $here
$rulesDir = Join-Path $repoRoot 'resources\rules'
$manifestPath = Join-Path $repoRoot 'resources\manifest.json'
$utf8NoBom = New-Object System.Text.UTF8Encoding $false

function Build-AssetSpecs {
    $list = New-Object System.Collections.Generic.List[object]
    foreach ($name in $GeositeNames) {
        $encoded = [uri]::EscapeDataString($name).Replace('!', '%21')
        $fileName = "geosite-$name.srs"
        $list.Add([pscustomobject]@{
            Kind     = 'geosite'
            Name     = $name
            FileName = $fileName
            RelPath  = "resources/rules/$fileName"
            FullPath = (Join-Path $rulesDir $fileName)
            Url      = "https://raw.githubusercontent.com/$SingRulesRepo/$SingRulesCommit/geo/geosite/$encoded.srs"
        })
    }
    foreach ($name in $GeoipNames) {
        $encoded = [uri]::EscapeDataString($name).Replace('!', '%21')
        $fileName = "geoip-$name.srs"
        $list.Add([pscustomobject]@{
            Kind     = 'geoip'
            Name     = $name
            FileName = $fileName
            RelPath  = "resources/rules/$fileName"
            FullPath = (Join-Path $rulesDir $fileName)
            Url      = "https://raw.githubusercontent.com/$SingRulesRepo/$SingRulesCommit/geo/geoip/$encoded.srs"
        })
    }
    return $list
}

function Get-FileMetadata([string]$Path) {
    $fi = Get-Item -LiteralPath $Path
    if ($fi.Length -lt 4) {
        throw "invalid .srs file (too small: $($fi.Length) bytes): $Path"
    }
    $fs = [System.IO.File]::OpenRead($Path)
    try {
        $hdr = New-Object byte[] 3
        $read = $fs.Read($hdr, 0, 3)
        if ($read -ne 3 -or $hdr[0] -ne 0x53 -or $hdr[1] -ne 0x52 -or $hdr[2] -ne 0x53) {
            throw "invalid .srs magic header (expected 'SRS'): $Path"
        }
        $fs.Position = 0
        $sha = [System.Security.Cryptography.SHA256]::Create()
        try {
            $hashBytes = $sha.ComputeHash($fs)
        }
        finally {
            $sha.Dispose()
        }
    }
    finally {
        $fs.Dispose()
    }
    $hex = ([System.BitConverter]::ToString($hashBytes)).Replace('-', '').ToLowerInvariant()
    return [pscustomobject]@{
        Size   = [int64]$fi.Length
        Sha256 = $hex
    }
}

$specs = Build-AssetSpecs

if ($Check) {
    if (-not (Test-Path -LiteralPath $manifestPath)) {
        Write-Host "FAIL: missing asset manifest: $manifestPath" -ForegroundColor Red
        exit 1
    }
    $manifest = ([System.IO.File]::ReadAllText($manifestPath, $utf8NoBom)) | ConvertFrom-Json
    if ([string]$manifest.commit -ne $SingRulesCommit) {
        Write-Host ("FAIL: manifest commit '{0}' != pinned script commit '{1}'" -f $manifest.commit, $SingRulesCommit) -ForegroundColor Red
        exit 1
    }
    $byPath = @{}
    foreach ($entry in $manifest.files) {
        $byPath[[string]$entry.path] = $entry
    }
    if ($byPath.Count -ne $specs.Count) {
        Write-Host ("FAIL: manifest file count ({0}) != expected ({1})" -f $byPath.Count, $specs.Count) -ForegroundColor Red
        exit 1
    }
    $failures = @()
    foreach ($spec in $specs) {
        if (-not $byPath.ContainsKey($spec.RelPath)) {
            $failures += "missing manifest entry: $($spec.RelPath)"
            continue
        }
        if (-not (Test-Path -LiteralPath $spec.FullPath)) {
            $failures += "missing file on disk: $($spec.RelPath)"
            continue
        }
        try {
            $actual = Get-FileMetadata -Path $spec.FullPath
        }
        catch {
            $failures += "$($spec.RelPath): $($_.Exception.Message)"
            continue
        }
        $expected = $byPath[$spec.RelPath]
        if ([int64]$expected.size -ne $actual.Size) {
            $failures += "$($spec.RelPath): size mismatch (expected $($expected.size), got $($actual.Size))"
            continue
        }
        if (([string]$expected.sha256).ToLowerInvariant() -ne $actual.Sha256) {
            $failures += "$($spec.RelPath): sha256 mismatch (expected $($expected.sha256), got $($actual.Sha256))"
            continue
        }
    }
    if ($failures.Count -gt 0) {
        Write-Host "FAIL: .srs asset verification failed:" -ForegroundColor Red
        foreach ($f in $failures) {
            Write-Host "  - $f" -ForegroundColor Red
        }
        exit 1
    }
    Write-Host ("ok: verified {0} .srs rule-sets against manifest (commit {1})" -f $specs.Count, $SingRulesCommit.Substring(0, 12)) -ForegroundColor Green
    exit 0
}

New-Item -ItemType Directory -Force -Path $rulesDir | Out-Null

$existingByPath = @{}
if (-not $Force -and (Test-Path -LiteralPath $manifestPath)) {
    try {
        $prev = ([System.IO.File]::ReadAllText($manifestPath, $utf8NoBom)) | ConvertFrom-Json
        if ([string]$prev.commit -eq $SingRulesCommit -and $prev.files) {
            foreach ($e in $prev.files) {
                $existingByPath[[string]$e.path] = $e
            }
        }
    }
    catch {
        $existingByPath.Clear()
    }
}

$httpClient = [System.Net.Http.HttpClient]::new()
$httpClient.Timeout = [TimeSpan]::FromSeconds(60)
$httpClient.DefaultRequestHeaders.UserAgent.ParseAdd('vane-fetch-assets/2.0')

$manifestEntries = New-Object System.Collections.Generic.List[object]
$downloadedCount = 0
$reusedCount = 0

try {
    foreach ($spec in $specs) {
        $reuse = $false
        $meta = $null
        if (-not $Force -and $existingByPath.ContainsKey($spec.RelPath) -and (Test-Path -LiteralPath $spec.FullPath)) {
            try {
                $candidate = Get-FileMetadata -Path $spec.FullPath
                $prevEntry = $existingByPath[$spec.RelPath]
                if ([int64]$prevEntry.size -eq $candidate.Size -and ([string]$prevEntry.sha256).ToLowerInvariant() -eq $candidate.Sha256) {
                    $reuse = $true
                    $meta = $candidate
                    $reusedCount++
                }
            }
            catch {
                $reuse = $false
            }
        }

        if (-not $reuse) {
            $tmpPath = "$($spec.FullPath).tmp"
            $bytes = $httpClient.GetByteArrayAsync($spec.Url).GetAwaiter().GetResult()
            [System.IO.File]::WriteAllBytes($tmpPath, $bytes)
            $meta = Get-FileMetadata -Path $tmpPath
            Move-Item -LiteralPath $tmpPath -Destination $spec.FullPath -Force
            $downloadedCount++
        }

        $manifestEntries.Add([ordered]@{
            path   = $spec.RelPath
            size   = $meta.Size
            sha256 = $meta.Sha256
        })
    }
}
finally {
    $httpClient.Dispose()
}

$manifestObj = [ordered]@{
    repository = $SingRulesRepo
    branch     = $SingRulesBranch
    commit     = $SingRulesCommit
    files      = $manifestEntries
}
$jsonText = ($manifestObj | ConvertTo-Json -Depth 5).Replace("`r`n", "`n").TrimEnd() + "`n"
[System.IO.File]::WriteAllText($manifestPath, $jsonText, $utf8NoBom)

Write-Host ("ok: {0} .srs rule-sets ready (downloaded={1}, cached={2}, commit={3})" -f $manifestEntries.Count, $downloadedCount, $reusedCount, $SingRulesCommit.Substring(0, 12)) -ForegroundColor Green
