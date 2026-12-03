# Safe CORS + core lifecycle smoke test for Phase 1B.
#
# What it proves, and why each part matters:
#
#   * a local-origin preflight is answered (the webview's fetch would fail otherwise)
#   * an authorised GET returns the snapshot with the origin echoed back
#   * --no-system-proxy is actually in force, so this test cannot have touched the
#     machine's real proxy settings
#   * POST /v1/shutdown stops the core AND its child engine, and removes runtime.json
#
# It never sets WinINet. It never kills a process by name: the engine is matched by
# ParentProcessId, because this machine has another mihomo running for real work.
#
# HttpClient rather than Invoke-WebRequest: -SkipHttpErrorCheck is PowerShell 7 only,
# and a 401 or a 204 must be readable here, not thrown.

[CmdletBinding()]
param(
    [string]$Root = 'E:\vane'
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Net.Http

$coreExe = Join-Path $Root 'desktop\src-tauri\bin\vane-core.exe'
$assets = Join-Path $Root 'resources'
if (-not (Test-Path $coreExe)) { throw "missing $coreExe" }

$temp = Join-Path $env:TEMP ('vane-smoke-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Force -Path $temp | Out-Null

$failures = @()
function Check([string]$name, [bool]$ok, [string]$detail = '') {
    if ($ok) {
        Write-Host ("  PASS  {0}" -f $name) -ForegroundColor Green
    }
    else {
        Write-Host ("  FAIL  {0} {1}" -f $name, $detail) -ForegroundColor Red
        $script:failures += $name
    }
}

# One client, no redirects, no cookies: every expectation here is a status and a
# header, and a redirect would hide the status we are checking.
$handler = New-Object System.Net.Http.HttpClientHandler
$handler.AllowAutoRedirect = $false
$handler.UseCookies = $false
$client = New-Object System.Net.Http.HttpClient($handler)
$client.Timeout = [TimeSpan]::FromSeconds(20)

function Send-Request {
    param(
        [string]$Method,
        [string]$Uri,
        [hashtable]$Headers = @{},
        [string]$Body = ''
    )
    $request = New-Object System.Net.Http.HttpRequestMessage([System.Net.Http.HttpMethod]::new($Method), $Uri)
    foreach ($key in $Headers.Keys) {
        [void]$request.Headers.TryAddWithoutValidation($key, [string]$Headers[$key])
    }
    if ($Body) {
        $request.Content = New-Object System.Net.Http.StringContent($Body, [System.Text.Encoding]::UTF8, 'application/json')
    }
    $response = $client.SendAsync($request).GetAwaiter().GetResult()
    $text = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult()

    $headerMap = @{}
    foreach ($header in $response.Headers) { $headerMap[$header.Key] = ($header.Value -join ', ') }
    foreach ($header in $response.Content.Headers) { $headerMap[$header.Key] = ($header.Value -join ', ') }

    $status = [int]$response.StatusCode
    $request.Dispose()
    $response.Dispose()

    return [pscustomobject]@{ Status = $status; Headers = $headerMap; Body = $text }
}

$proc = $null
try {
    Write-Host "starting vane-core (temp data dir $temp, no system proxy)" -ForegroundColor Cyan
    $proc = Start-Process -FilePath $coreExe `
        -ArgumentList @('--data-dir', $temp, '--assets-dir', $assets, '--no-system-proxy') `
        -PassThru -WindowStyle Hidden

    $runtimePath = Join-Path $temp 'runtime.json'
    $deadline = (Get-Date).AddSeconds(45)
    while (-not (Test-Path $runtimePath) -and (Get-Date) -lt $deadline) {
        if ($proc.HasExited) { throw "vane-core exited early with $($proc.ExitCode)" }
        Start-Sleep -Milliseconds 200
    }
    if (-not (Test-Path $runtimePath)) { throw 'runtime.json never appeared' }

    # The file is replaced rather than appended, so a read can land mid-write.
    $runtime = $null
    for ($i = 0; $i -lt 20 -and -not $runtime; $i++) {
        try { $runtime = Get-Content $runtimePath -Raw | ConvertFrom-Json } catch { Start-Sleep -Milliseconds 150 }
    }
    if (-not $runtime) { throw 'runtime.json never parsed' }

    $endpoint = $runtime.apiEndpoint
    $token = $runtime.apiToken
    Check 'runtime.json has an endpoint' ([bool]$endpoint) $endpoint
    Check 'runtime.json has a token' ([bool]$token)

    $base = "http://$endpoint"
    $origin = 'http://tauri.localhost'

    # --- CORS preflight ------------------------------------------------------
    $pre = Send-Request -Method 'OPTIONS' -Uri "$base/v1/snapshot" -Headers @{
        'Origin'                         = $origin
        'Access-Control-Request-Method'  = 'GET'
        'Access-Control-Request-Headers' = 'Authorization'
    }
    Check 'preflight answers 204' ($pre.Status -eq 204) "got $($pre.Status)"
    Check 'preflight echoes the origin' ($pre.Headers['Access-Control-Allow-Origin'] -eq $origin) "got '$($pre.Headers['Access-Control-Allow-Origin'])'"
    Check 'preflight allows Authorization' ($pre.Headers['Access-Control-Allow-Headers'] -match 'Authorization') "got '$($pre.Headers['Access-Control-Allow-Headers'])'"
    Check 'preflight allows PATCH' ($pre.Headers['Access-Control-Allow-Methods'] -match 'PATCH') "got '$($pre.Headers['Access-Control-Allow-Methods'])'"
    Check 'preflight sets Vary: Origin' ($pre.Headers['Vary'] -match 'Origin') "got '$($pre.Headers['Vary'])'"

    # A foreign origin must not be echoed: the API is for this machine's windows.
    $foreign = Send-Request -Method 'GET' -Uri "$base/v1/snapshot" -Headers @{
        'Origin'        = 'https://example.com'
        'Authorization' = "Bearer $token"
    }
    Check 'a foreign origin is not allowed' (-not $foreign.Headers['Access-Control-Allow-Origin']) "got '$($foreign.Headers['Access-Control-Allow-Origin'])'"

    # --- an authorised snapshot ---------------------------------------------
    $snap = Send-Request -Method 'GET' -Uri "$base/v1/snapshot" -Headers @{
        'Origin'        = $origin
        'Authorization' = "Bearer $token"
    }
    Check 'GET /v1/snapshot answers 200' ($snap.Status -eq 200) "got $($snap.Status)"
    Check 'GET echoes the origin' ($snap.Headers['Access-Control-Allow-Origin'] -eq $origin)

    $body = $snap.Body | ConvertFrom-Json
    Check 'noSystemProxy is in force' ([bool]$body.takeover.noSystemProxy) "takeover.noSystemProxy=$($body.takeover.noSystemProxy)"
    Check 'the snapshot carries routes' ($body.routes.Count -gt 0) "routes=$($body.routes.Count)"
    # A client needs the run's identity to tell a restarted core from a stale one, so
    # the field must be there and non-empty from the first snapshot.
    Check 'the snapshot identifies its core run' ([bool]$body.instanceId) "instanceId='$($body.instanceId)'"
    # Revision starts at 0 and only increases on a mutation, so an untouched core is
    # expected to report 0. What matters here is that the field is present and sane.
    Check 'the snapshot reports a revision' ($null -ne $body.revision -and $body.revision -ge 0) "revision=$($body.revision)"
    Check 'the snapshot has a timestamp' ($body.generatedAt -gt 0) "generatedAt=$($body.generatedAt)"

    # A mutation must move the revision forward, which is what makes a client able to
    # drop a snapshot it received late.
    $mode = Send-Request -Method 'POST' -Uri "$base/v1/mode" -Headers @{ Authorization = "Bearer $token" } -Body '{"mode":"direct"}'
    Check 'POST /v1/mode is accepted' ($mode.Status -eq 200) "got $($mode.Status)"
    $after = (Send-Request -Method 'GET' -Uri "$base/v1/snapshot" -Headers @{ Authorization = "Bearer $token" }).Body | ConvertFrom-Json
    Check 'a mutation advances the revision' ($after.revision -gt $body.revision) "before=$($body.revision) after=$($after.revision)"

    # --- a rejected token is a 401, not a 200 --------------------------------
    $bad = Send-Request -Method 'GET' -Uri "$base/v1/snapshot" -Headers @{
        'Origin'        = $origin
        'Authorization' = 'Bearer not-the-token'
    }
    Check 'a wrong token is refused' ($bad.Status -eq 401) "got $($bad.Status)"
    $tokenless = Send-Request -Method 'GET' -Uri "$base/v1/snapshot"
    Check 'a tokenless request is refused' ($tokenless.Status -eq 401) "got $($tokenless.Status)"

    # --- children, before shutdown ------------------------------------------
    $engineBefore = @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$($proc.Id)" |
            Where-Object { $_.Name -eq 'mihomo.exe' })
    Check 'the core started an engine child' ($engineBefore.Count -ge 1) "found $($engineBefore.Count)"

    # --- shutdown -----------------------------------------------------------
    $stop = Send-Request -Method 'POST' -Uri "$base/v1/shutdown" -Headers @{ Authorization = "Bearer $token" } -Body '{}'
    Check 'POST /v1/shutdown answers 200' ($stop.Status -eq 200) "got $($stop.Status)"

    $exitDeadline = (Get-Date).AddSeconds(30)
    while (-not $proc.HasExited -and (Get-Date) -lt $exitDeadline) { Start-Sleep -Milliseconds 200 }
    Check 'vane-core exited' $proc.HasExited 'still running'
    if (-not $proc.HasExited) { $proc.Kill() }

    foreach ($engine in $engineBefore) {
        $still = Get-Process -Id $engine.ProcessId -ErrorAction SilentlyContinue
        Check "engine child $($engine.ProcessId) exited" ($null -eq $still)
    }

    $runtimeGone = -not (Test-Path $runtimePath)
    if (-not $runtimeGone) {
        Start-Sleep -Milliseconds 500
        $runtimeGone = -not (Test-Path $runtimePath)
    }
    Check 'runtime.json was removed' $runtimeGone

    # The port must be free afterwards, which is the point of the dynamic port.
    $port = [int]($endpoint.Split(':')[-1])
    $held = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue
    Check 'the API port was released' (-not $held)
}
finally {
    $client.Dispose()
    if ($proc -and -not $proc.HasExited) {
        # Only this process tree: a by-name kill would take down the host's own proxy.
        foreach ($child in @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$($proc.Id)")) {
            Stop-Process -Id $child.ProcessId -Force -ErrorAction SilentlyContinue
        }
        Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host ''
if ($failures.Count -gt 0) {
    Write-Host ("FAILED: {0} check(s): {1}" -f $failures.Count, ($failures -join ', ')) -ForegroundColor Red
    exit 1
}
Write-Host 'ok: CORS, snapshot and core lifecycle all behaved' -ForegroundColor Green
exit 0
