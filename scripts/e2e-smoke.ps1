# <copyright>
# End-to-end smoke test for Phase 1A.
#
# It runs the real vane-core and vane binaries against a temp data directory with
# --no-system-proxy, so nothing here can change this machine's proxy. It checks the
# things that only a real run can prove:
#
#   * runtime.json appears with OS-chosen ports and a token
#   * the engine really starts and answers its controller
#   * the CLI's reads and writes go through the real API
#   * a lock warns instead of claiming protection it cannot give
#   * the WebSocket delivers a snapshot and then a tick
#   * stop leaves no vane-core, no engine child and no runtime.json behind
#
# Any failure exits non-zero with the step that failed.
#
# </copyright>

[CmdletBinding()]
param(
    [string]$RepoRoot = 'E:\vane'
)

$ErrorActionPreference = 'Stop'

$bin = Join-Path $env:TEMP 'vane-e2e-bin'
$data = Join-Path $env:TEMP 'vane-e2e-data'
$assets = Join-Path $RepoRoot 'resources'
$vane = Join-Path $bin 'vane.exe'
$core = Join-Path $bin 'vane-core.exe'

function Step([string]$name) { Write-Host "`n=== $name ===" -ForegroundColor Cyan }
function Ok([string]$what) { Write-Host "  ok  $what" -ForegroundColor Green }
function Fail([string]$what) { Write-Host "  FAIL $what" -ForegroundColor Red; throw $what }

# Clean slate, so a leftover from a previous run cannot be mistaken for this one.
foreach ($d in @($bin, $data)) {
    if (Test-Path $d) { Remove-Item -Recurse -Force $d -ErrorAction SilentlyContinue }
}
New-Item -ItemType Directory -Path $bin, $data -Force | Out-Null

Step 'build'
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    $envScript = Join-Path $RepoRoot 'scripts\env.ps1'
    if (Test-Path $envScript) { . $envScript }
}
Push-Location (Join-Path $RepoRoot 'cmd')
try {
    $env:CGO_ENABLED = '0'
    & go build -o (Join-Path $bin 'vane-core.exe') ./vane-core
    if ($LASTEXITCODE -ne 0) { Fail 'vane-core did not build' }
    & go build -o $vane ./vane
    if ($LASTEXITCODE -ne 0) { Fail 'vane did not build' }
} finally {
    Pop-Location
}
Ok "built into $bin"

Step 'start vane-core'
$coreOut = Join-Path $env:TEMP 'vane-e2e-core.log'
$coreErr = Join-Path $env:TEMP 'vane-e2e-core.err'
$proc = Start-Process -FilePath $core -PassThru -NoNewWindow -RedirectStandardOutput $coreOut -RedirectStandardError $coreErr `
    -ArgumentList @('--no-system-proxy', '--data-dir', $data, '--assets-dir', $assets)
Ok "started pid $($proc.Id)"

# If anything below throws, stop only this core. Never a process by name: another
# client on this machine runs its own engine.
$coreProc = $proc
trap {
    if ($coreProc -and -not $coreProc.HasExited) {
        try { $coreProc.Kill() } catch {}
    }
    throw
}

$runtimePath = Join-Path $data 'runtime.json'
$deadline = (Get-Date).AddSeconds(60)
while (-not (Test-Path $runtimePath)) {
    if ((Get-Date) -gt $deadline) {
        Write-Host (Get-Content $coreErr -Raw -ErrorAction SilentlyContinue)
        Fail 'runtime.json never appeared'
    }
    if ($proc.HasExited) {
        Write-Host (Get-Content $coreErr -Raw -ErrorAction SilentlyContinue)
        Fail "vane-core exited early with $($proc.ExitCode)"
    }
    Start-Sleep -Milliseconds 250
}
Ok 'runtime.json appeared'

$rt = Get-Content $runtimePath -Raw | ConvertFrom-Json
if (-not $rt.apiEndpoint) { Fail 'runtime.json has no apiEndpoint' }
if (-not $rt.apiToken) { Fail 'runtime.json has no apiToken' }
if (-not $rt.controllerEndpoint) { Fail 'runtime.json has no controllerEndpoint' }
if ($rt.mixedPort -ne 17890) { Fail "mixedPort is $($rt.mixedPort), expected 17890" }
if (-not $rt.noSystemProxy) { Fail 'noSystemProxy is not recorded' }
Ok "api=$($rt.apiEndpoint) controller=$($rt.controllerEndpoint) port=$($rt.mixedPort)"

Step 'CLI reads'
$statusJSON = & $vane --data-dir $data --json status
if ($LASTEXITCODE -ne 0) { Fail 'vane status failed' }
$status = $statusJSON | ConvertFrom-Json
if (-not $status.takeover.engineRunning) { Fail "the engine is not running: $($status.takeover.engineError)" }
if (-not $status.takeover.noSystemProxy) { Fail 'the snapshot does not report --no-system-proxy' }
if ($status.takeover.mixedPort -ne 17890) { Fail "snapshot mixedPort is $($status.takeover.mixedPort)" }
Ok "engine running, no-system-proxy recorded, port $($status.takeover.mixedPort)"

$routesJSON = & $vane --data-dir $data --json routes
if ($LASTEXITCODE -ne 0) { Fail 'vane routes failed' }
$routes = $routesJSON | ConvertFrom-Json
$ids = $routes | ForEach-Object { $_.id }
$expected = @('block', 'ai', 'streaming', 'dev', 'direct', 'default')
if ($ids.Count -ne 6) { Fail "got $($ids.Count) routes, expected 6" }
foreach ($id in $expected) {
    if ($ids -notcontains $id) { Fail "route $id is missing" }
}
Ok "6 routes in priority order: $($ids -join ' > ')"

Step 'CLI writes'
& $vane --data-dir $data mode global | Out-Null
if ($LASTEXITCODE -ne 0) { Fail 'mode global failed' }
$after = (& $vane --data-dir $data --json status) | ConvertFrom-Json
if ($after.mode -ne 'global') { Fail "mode is $($after.mode) after switching to global" }
& $vane --data-dir $data mode rule | Out-Null
$after = (& $vane --data-dir $data --json status) | ConvertFrom-Json
if ($after.mode -ne 'rule') { Fail "mode is $($after.mode) after switching back" }
Ok 'mode global then rule applied and read back'

Step 'rules'
& $vane --data-dir $data rules add ai example-ai.test | Out-Null
if ($LASTEXITCODE -ne 0) { Fail 'rules add failed' }
$testJSON = & $vane --data-dir $data --json rules test api.example-ai.test
if ($LASTEXITCODE -ne 0) { Fail 'rules test failed' }
$result = $testJSON | ConvertFrom-Json
if ($result.groupId -ne 'ai') { Fail "the host went to '$($result.groupId)', expected 'ai'" }
Ok "api.example-ai.test -> $($result.groupId) ($($result.matched.rule))"

Step 'exit lock boundary'
# The CLI writes the warning to stderr, which PowerShell turns into a terminating
# error under 'Stop'. The warning is the expected result here, so the preference is
# relaxed for this one call and the text is captured either way.
$previous = $ErrorActionPreference
$ErrorActionPreference = 'Continue'
$lockOut = & $vane --data-dir $data route lock ai on 2>&1
$lockExit = $LASTEXITCODE
$ErrorActionPreference = $previous
if ($lockExit -ne 0) { Fail 'route lock failed' }
$lockText = ($lockOut | Out-String)
# Under a system proxy the lock is written but cannot be kept, so a warning is the
# correct answer, and the absence of one would be a lie.
# Use \uXXXX escapes so Windows PowerShell 5.1 (which parses BOM-less .ps1 files
# using the system ANSI code page) still builds the exact UTF-16 regex.
if ($lockText -notmatch '\u63a5\u7ba1|\u7cfb\u7edf\u4ee3\u7406|TUN|VPN') {
    Fail "a lock that cannot be kept produced no warning: $lockText"
}
$routesAfter = (& $vane --data-dir $data --json routes) | ConvertFrom-Json
$ai = $routesAfter | Where-Object { $_.id -eq 'ai' }
if (-not $ai.locked) { Fail 'the ai route is not marked locked' }
if ($ai.lockEffective) { Fail 'the ai lock claims to be effective under a system proxy' }
if (-not $ai.lockWarning) { Fail 'the ai route has no lockWarning' }
Ok "lock accepted with warning: $($ai.lockWarning)"
Ok "lockEffective=$($ai.lockEffective) (correct for system-proxy mode)"

Step 'websocket'
# A tiny .NET client: the UI uses the same endpoint, so this is the real path.
$ws = New-Object System.Net.WebSockets.ClientWebSocket
$uri = [Uri]("ws://" + $rt.apiEndpoint + "/v1/events?token=" + $rt.apiToken)
$cts = New-Object System.Threading.CancellationTokenSource
$cts.CancelAfter(20000)
$null = $ws.ConnectAsync($uri, $cts.Token).GetAwaiter().GetResult()

$buffer = New-Object byte[] 262144
$frames = @()
$ct = 0
while ($frames.Count -lt 2 -and $ct -lt 6) {
    $seg = New-Object System.ArraySegment[byte] -ArgumentList @(,$buffer)
    $received = $ws.ReceiveAsync($seg, $cts.Token).GetAwaiter().GetResult()
    $text = [System.Text.Encoding]::UTF8.GetString($buffer, 0, $received.Count)
    $frames += ($text | ConvertFrom-Json)
    $ct++
}
$ws.Dispose()

if ($frames.Count -lt 2) { Fail "only $($frames.Count) websocket frames arrived" }
if ($frames[0].type -ne 'snapshot') { Fail "first frame is '$($frames[0].type)', expected snapshot" }
if (-not $frames[0].snapshot) { Fail 'the snapshot frame carries no snapshot' }
if ($frames[1].type -ne 'tick') { Fail "second frame is '$($frames[1].type)', expected tick" }
if (-not $frames[1].tick) { Fail 'the tick frame carries no tick' }
Ok "frames: $($frames[0].type), $($frames[1].type)"

# The engine child must be recorded before stop so its exit can be checked.
#
# Scoped by parent process id on purpose: another client on this machine runs its
# own engine, and a check by name alone would find that one and either mistake it
# for a leak or, worse, kill it.
$mihomoPids = @()
Get-CimInstance Win32_Process -Filter "Name='mihomo.exe' AND ParentProcessId=$($proc.Id)" -ErrorAction SilentlyContinue |
    ForEach-Object { $mihomoPids += $_.ProcessId }
if ($mihomoPids.Count -eq 0) { Fail "no mihomo.exe child of vane-core($($proc.Id)) was found" }
Ok "engine child pids: $($mihomoPids -join ', ')"

Step 'stop'
& $vane --data-dir $data stop | Out-Null
if ($LASTEXITCODE -ne 0) { Fail 'vane stop failed' }

$deadline = (Get-Date).AddSeconds(20)
while (-not $proc.HasExited) {
    if ((Get-Date) -gt $deadline) { Fail 'vane-core did not exit within 20s of stop' }
    Start-Sleep -Milliseconds 200
}
Ok "vane-core exited (code $($proc.ExitCode))"

# runtime.json must be gone, or a later CLI would talk to a dead port.
Start-Sleep -Milliseconds 500
if (Test-Path $runtimePath) {
    Fail 'runtime.json was left behind after stop'
}
Ok 'runtime.json removed'

# And no engine child may survive: that is the zombie-process check.
#
# $pid is a read-only automatic variable in PowerShell, so the loop variable must
# not be called that: assigning to it throws, and the throw would be mistaken for a
# leaked process.
$alive = @()
foreach ($enginePid in $mihomoPids) {
    $p = Get-Process -Id $enginePid -ErrorAction SilentlyContinue
    if ($p) { $alive += $enginePid }
}
if ($alive.Count -gt 0) {
    Fail "engine processes survived stop: $($alive -join ', ')"
}
Ok 'no engine process survived'

Step 'result'
Write-Host 'PASS - Phase 1A end-to-end' -ForegroundColor Green

# Leave the temp directories only if the run failed, so they can be inspected.
Remove-Item -Recurse -Force $bin, $data -ErrorAction SilentlyContinue
Remove-Item -Force $coreOut, $coreErr -ErrorAction SilentlyContinue
