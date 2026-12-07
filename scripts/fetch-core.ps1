# Downloads the engine binary and the rule data Vane ships with.
#
#   mihomo.exe      the pinned engine, from mihomo's releases
#   geoip.metadb    the country database, in mihomo's memory-mapped form
#   *.mrs           binary rule sets, one per scene Vane's routing uses
#
# Two deliberate omissions:
#
#   * No GeoIP.dat or GeoSite.dat. Those are the old text databases, loaded
#     whole into memory; on a phone that is tens of megabytes before the first
#     connection. mihomo reads .mrs rule providers and geoip.metadb instead,
#     which are memory-mapped and stay cold until a rule looks at them.
#   * No rule set Vane does not reference. Every file here is listed in
#     resources/manifest.json and named by core/routing in Phase 1A.
#
# Re-running is safe: existing files with the right size and hash are kept.

[CmdletBinding()]
param(
    [switch]$Force
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$MihomoVersion = 'v1.19.33'
$repoRoot = Split-Path -Parent $PSScriptRoot
$binDir = Join-Path $repoRoot 'resources\bin'
$rulesDir = Join-Path $repoRoot 'resources\rules'
$geoDir = Join-Path $repoRoot 'resources\geo'

foreach ($d in @($binDir, $rulesDir, $geoDir)) {
    New-Item -ItemType Directory -Path $d -Force | Out-Null
}

# Rule sets: the geosite lists that recognise each scene, and the country and
# private networks.
$geositeNames = @(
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
$geoipNames = @('cn', 'private', 'telegram')

# Rule data is pinned to a commit, never to a branch or a release tag.
#
# `releases/download/latest/geoip.metadb` and the `meta` branch both move: upstream
# rebuilds the databases, the bytes change, and resources/manifest.json - the lockfile
# the CI digest gate compares against - ends up recording data that can no longer be
# fetched. That is exactly how the first CI run failed, on a manifest one day old.
# A commit URL returns the same bytes forever, so re-pinning becomes a deliberate edit
# (bump the SHA, re-run, commit the new digests) instead of a red build nobody asked for.
$metaCommit = '153578760b18c9f01ad2e60ec98c59534c88c98e'
$releaseCommit = '1c24a5c3e5fe263cf34cb6c0b57fa1fdd69d47e6'
$metaBranch = "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$metaCommit"
$metaDbUrl = "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$releaseCommit/geoip.metadb"

function Get-Hash([string]$Path) {
    (Get-FileHash -Path $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

# Fetch writes Url to Path unless the file is already there with the size and
# hash recorded in $Existing. Returns the file's record.
function Fetch {
    param(
        [string]$Url,
        [string]$Path,
        [string]$Label
    )
    $name = Split-Path -Leaf $Path
    if (-not $Force -and (Test-Path $Path)) {
        $size = (Get-Item $Path).Length
        if ($size -gt 0 -and $null -ne $script:Existing[$Label]) {
            $rec = $script:Existing[$Label]
            if ($rec.size -eq $size -and $rec.sha256 -eq (Get-Hash $Path)) {
                Write-Host ("  kept   {0,-28} {1,10:N0} bytes" -f $name, $size)
                return $rec
            }
        }
    }
    $tmp = "$Path.download"
    try {
        Invoke-WebRequest -Uri $Url -OutFile $tmp -UseBasicParsing -TimeoutSec 300
    } catch {
        throw "download failed: $Url`n$($_.Exception.Message)"
    }
    $size = (Get-Item $tmp).Length
    if ($size -le 0) { throw "downloaded an empty file: $Url" }
    Move-Item -Path $tmp -Destination $Path -Force
    Write-Host ("  got    {0,-28} {1,10:N0} bytes" -f $name, $size)
    return [ordered]@{ size = $size; sha256 = (Get-Hash $Path) }
}

# The manifest records what each file is and what it hashed to, so a build can
# say which rule data it is running on and a later run can skip unchanged files.
$manifestPath = Join-Path $repoRoot 'resources\manifest.json'
$script:Existing = @{}
if (Test-Path $manifestPath) {
    $prev = Get-Content $manifestPath -Raw | ConvertFrom-Json
    foreach ($f in $prev.files) { $script:Existing[$f.name] = $f }
}

Write-Host "mihomo $MihomoVersion"
$mihomoExe = Join-Path $binDir 'mihomo.exe'
$zipUrl = "https://github.com/MetaCubeX/mihomo/releases/download/$MihomoVersion/mihomo-windows-amd64-$MihomoVersion.zip"
$mihomoRec = $script:Existing['mihomo.exe']
$mihomoValid = (-not $Force) -and (Test-Path $mihomoExe) -and ($null -ne $mihomoRec) -and
    ((Get-Item $mihomoExe).Length -eq $mihomoRec.size) -and
    ((Get-Hash $mihomoExe) -eq $mihomoRec.sha256)
if (-not $mihomoValid) {
    $zip = Join-Path $env:TEMP "vane-mihomo-$MihomoVersion.zip"
    Write-Host "  downloading $zipUrl"
    Invoke-WebRequest -Uri $zipUrl -OutFile $zip -UseBasicParsing -TimeoutSec 600
    $unpack = Join-Path $env:TEMP "vane-mihomo-$MihomoVersion"
    if (Test-Path $unpack) { Remove-Item -Recurse -Force $unpack }
    Expand-Archive -Path $zip -DestinationPath $unpack -Force
    $found = Get-ChildItem -Path $unpack -Filter 'mihomo*.exe' -Recurse | Select-Object -First 1
    if ($null -eq $found) { throw "no mihomo exe inside $zip" }
    Copy-Item -Path $found.FullName -Destination $mihomoExe -Force
    Remove-Item -Recurse -Force $unpack, $zip
    $size = (Get-Item $mihomoExe).Length
    Write-Host ("  got    {0,-28} {1,10:N0} bytes" -f 'mihomo.exe', $size)
    $script:Existing['mihomo.exe'] = [ordered]@{
        name   = 'mihomo.exe'
        kind   = 'engine'
        source = $zipUrl
        size   = $size
        sha256 = (Get-Hash $mihomoExe)
    }
} else {
    Write-Host ("  kept   {0,-28} {1,10:N0} bytes" -f 'mihomo.exe', (Get-Item $mihomoExe).Length)
}

$versionLine = (& $mihomoExe -v | Out-String).Trim()
if ($versionLine -notmatch [regex]::Escape($MihomoVersion)) {
    throw "mihomo.exe reports '$versionLine', expected $MihomoVersion"
}
Write-Host "  $versionLine"

Write-Host "geoip.metadb"
$metadb = Join-Path $geoDir 'geoip.metadb'
$rec = Fetch -Url $metaDbUrl -Path $metadb -Label 'geoip.metadb'
$script:Existing['geoip.metadb'] = [ordered]@{
    name   = 'geoip.metadb'
    kind   = 'geoip'
    source = $metaDbUrl
    size   = $rec.size
    sha256 = $rec.sha256
}

Write-Host "geosite rule sets (.mrs)"
foreach ($n in $geositeNames) {
    # '!' is legal in a URL path but not in a PowerShell string on a command
    # line, which is why the URL is built here rather than typed inline.
    $url = "$metaBranch/geo/geosite/$n.mrs"
    $path = Join-Path $rulesDir "geosite-$n.mrs"
    $label = "geosite-$n.mrs"
    $rec = Fetch -Url $url -Path $path -Label $label
    $script:Existing[$label] = [ordered]@{
        name   = $label
        kind   = 'geosite'
        rule   = $n
        source = $url
        size   = $rec.size
        sha256 = $rec.sha256
    }
}

Write-Host "geoip rule sets (.mrs)"
foreach ($n in $geoipNames) {
    $url = "$metaBranch/geo/geoip/$n.mrs"
    $path = Join-Path $rulesDir "geoip-$n.mrs"
    $label = "geoip-$n.mrs"
    $rec = Fetch -Url $url -Path $path -Label $label
    $script:Existing[$label] = [ordered]@{
        name   = $label
        kind   = 'geoip'
        rule   = $n
        source = $url
        size   = $rec.size
        sha256 = $rec.sha256
    }
}

$manifest = [ordered]@{
    mihomoVersion = $MihomoVersion
    generatedAt   = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    files         = @($script:Existing.Values | Sort-Object { $_.name })
}
$json = $manifest | ConvertTo-Json -Depth 6
# Written as UTF-8 without a BOM: a BOM is legal in JSON's whitespace rules but
# some readers refuse it, and Go's encoding/json is one of them.
[System.IO.File]::WriteAllText($manifestPath, $json, (New-Object System.Text.UTF8Encoding $false))
Write-Host ""
Write-Host ("manifest: {0} files -> {1}" -f $manifest.files.Count, $manifestPath)
foreach ($f in $manifest.files) {
    Write-Host ("  {0,-26} {1,10:N0}  {2}" -f $f.name, $f.size, $f.sha256)
}
