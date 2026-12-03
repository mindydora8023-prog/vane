# <copyright>
# Encoding guard for the whole repository.
#
# Two failures this catches, both of which have already happened once in this
# project:
#
#   * a source file rewritten through PowerShell's text pipeline, which re-encodes
#     it with the console code page and turns every non-ASCII literal into mojibake
#   * a file written with a UTF-8 BOM, which Go's encoding/json and some editors
#     refuse to read
#
# It only reads. It never writes, so running it cannot cause the damage it looks
# for.
#
#   .\scripts\check-utf8.ps1              check the whole repo
#   .\scripts\check-utf8.ps1 -Fix         (not supported: fix by editing the file)
#
# Exits non-zero on the first problem class found, listing every file.
#
# </copyright>

[CmdletBinding()]
param(
    [string]$RepoRoot,
    [switch]$Quiet
)

$ErrorActionPreference = 'Stop'

# $PSScriptRoot is not reliably populated inside a param() default when the script is
# launched with -File, so the root is resolved here instead. Without this the script
# fails before it checks anything, which reads as "the check passed" in a build log.
if (-not $RepoRoot) {
    $here = if ($PSScriptRoot) { $PSScriptRoot } else { Split-Path -Parent $MyInvocation.MyCommand.Definition }
    $RepoRoot = Split-Path -Parent $here
}
$RepoRoot = (Resolve-Path -LiteralPath $RepoRoot).Path

# Directories that hold generated or third-party content. Checking them would
# report thousands of files nobody wrote and nobody can fix.
$skipDirs = @('node_modules', 'target', '.git', 'dist', 'build', '.gradle', '.next')

$extensions = @(
    '.go', '.rs', '.ts', '.tsx', '.js', '.jsx', '.css', '.html',
    '.json', '.toml', '.yaml', '.yml', '.md', '.ps1', '.sh', '.kt'
)

# The strict decoder throws on invalid UTF-8 instead of substituting U+FFFD, which
# is what makes a corrupted file detectable at all.
$strictUtf8 = New-Object System.Text.UTF8Encoding($false, $true)

$bom = [byte[]](0xEF, 0xBB, 0xBF)
$replacement = [char]0xFFFD

$files = Get-ChildItem -Path $RepoRoot -Recurse -File -ErrorAction SilentlyContinue | Where-Object {
    $path = $_.FullName
    foreach ($dir in $skipDirs) {
        if ($path -match "[\\/]$([regex]::Escape($dir))[\\/]") { return $false }
    }
    return $extensions -contains $_.Extension.ToLowerInvariant()
}

$badEncoding = @()
$badBom = @()
$badReplacement = @()

foreach ($file in $files) {
    $bytes = [System.IO.File]::ReadAllBytes($file.FullName)

    if ($bytes.Length -ge 3 -and $bytes[0] -eq $bom[0] -and $bytes[1] -eq $bom[1] -and $bytes[2] -eq $bom[2]) {
        $badBom += $file.FullName
    }

    try {
        $text = $strictUtf8.GetString($bytes)
    } catch {
        $badEncoding += $file.FullName
        continue
    }

    if ($text.IndexOf($replacement) -ge 0) {
        $badReplacement += $file.FullName
    }
}

$problems = 0
function Report([string]$title, [string[]]$items) {
    if ($items.Count -eq 0) { return }
    Write-Host "`n$title ($($items.Count)):" -ForegroundColor Red
    foreach ($item in $items) {
        Write-Host "  $($item.Substring($RepoRoot.Length).TrimStart('\'))" -ForegroundColor Red
    }
}

Report 'not valid UTF-8' $badEncoding
Report 'UTF-8 BOM (must be absent)' $badBom
Report 'contains U+FFFD (mojibake)' $badReplacement

$problems = $badEncoding.Count + $badBom.Count + $badReplacement.Count
if ($problems -gt 0) {
    Write-Host "`nFAIL: $problems problem(s) across $($files.Count) files checked" -ForegroundColor Red
    exit 1
}

if (-not $Quiet) {
    Write-Host "ok: $($files.Count) files, UTF-8 without BOM, no U+FFFD" -ForegroundColor Green
}
exit 0
