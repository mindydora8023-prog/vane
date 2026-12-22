# Vane 2.0

> [!WARNING]
> **项目状态：未完成 / 已停止开发，仅作归档开源参考。**
>
> **Status: Unfinished & Discontinued.** Active development has stopped; this repository is published as-is for reference only and is no longer maintained.

Single-core, dual-device (`Windows 11 2560×1600 @ 150%` + `Xiaomi 18 Fold arm64-v8a`) proxy workstation powered by an **in-process embedded `sing-box v1.14.9` engine**, a comment-preserving **`vane.yaml`** multi-source node & routing config, and a dual-platform pure-Go core (`core/*`, `cmd/vaned`, `cmd/vane`, `cmd/androidbind`).

> Legacy `v0.6.0` (Tauri + external `mihomo` + JNI `c-shared`) is archived intact under tag `v0.6.0` and branch `v1-archive`.

## Architecture Overview (Stages 0–4)

```text
vane.yaml (synced, comment-preserving AST) + local.json (device-local state) + cache/providers/*.json + SecretBox
                                        │
                                  core/app.Service
      ┌─────────────────┬───────────────┼───────────────┬─────────────────┐
core/compiler      core/engine     core/sub        core/sync        core/sysproxy
(v1.14 options,    (embedded       (URI + Clash    (Argon2id +      (WinINet HKCU/SID,
 region URLTest,    sing-box,       parser, ETag    AES-256-GCM      UWP loopback,
 route explain)     Selector,       disk cache)     WebDAV, .bak)    Tailscale & MagicDNS
                    Tracker,                                         coexistence)
                    probes/DNS)
                                        │
            ┌───────────────────────────┴───────────────────────────┐
   Windows Named Pipe IPC (`core/ipc`, DACL + Peer PID)     Android `:vpn` (`cmd/androidbind` + `android/gobind`)
            │                                               (`gomobile bind` 16 KB AAR + AIDL `RemoteCallbackList`)
   ┌────────┼────────────────┐                                      │
`cmd/vaned` `cmd/vane`  `desktop`                              `android`
(SCM / dev) (CLI + MCP) (880×620 Win11 Mica WebView2 +         (Xiaomi 18 Fold 3-posture Edge-to-Edge Compose +
                         native Win32 tray, zero sing-box)      `VaneVpnService` + `VaneTileService` + Keystore)
```

## Module Responsibilities

| Package | Responsibility |
| :--- | :--- |
| `core` (`deps_pin.go`) | Root Go module (`github.com/vane-proxy/vane`) dependency & linkname baseline pins |
| `core/buildinfo` | Single-source version metadata and compile-time Production vs `--dev` isolation profiles |
| `core/redact` | Deterministic URL (`scheme://host[:port]`), share-URI, `tskey-*`, key-value, and secret masking |
| `core/config` | `vane.yaml` schema validation, comment-preserving `yaml.Node` AST mutations, `local.json` self-healing store, recursive `Redacted()` deep-scrub, and `v1` `shared.json` migration |
| `core/sub` | Multi-protocol share-URI & Clash YAML subscription parser, HTTP fetcher, and atomic per-provider cache |
| `core/compiler` | Compiles `vane.yaml` + `local.json` + cached nodes + host network into native `sing-box v1.14.9` `option.Options` (Rule Actions, DNS Transports, Fake-IP, regional `urltest` groups, WireGuard endpoints, and offline `Explain`) |
| `core/engine` | Mutex-serialized in-process `sing-box` lifecycle (`Rebuild`, in-memory `SelectOutbound`, `FlushCacheDB`, 1Hz `Tracker`, bounded `ProbeLatency`, `ProbeExit`, serialized `QueryDNS`) |
| `core/sysproxy` | Windows WinINet registry proxy manager (`HKCU` + Session 0 `HKEY_USERS\<SID>` fallback), UWP loopback exemption, and Tailscale / MagicDNS detection without ISP CGNAT false positives |
| `core/sync` | Platform `SecretBox` (Windows DPAPI / callback / memory), Argon2id + AES-256-GCM E2EE envelope, 3-way SHA-256/ETag WebDAV sync, pre-overwrite YAML validation, and mandatory atomic `vane.yaml.bak` backup |
| `core/app` | Thread-safe core orchestrator (`Service`) unifying config, subscriptions, compiler, engine, sysproxy, sync, 1Hz event pub/sub, and atomic `MigrateV1` |
| `core/ipc` | Windows Named Pipe NDJSON RPC server/client with strict SDDL DACL (`SYSTEM` + `Administrators` + interactive `UserSID`), `FILE_FLAG_FIRST_PIPE_INSTANCE`, peer PID logging, and event streaming |
| `core/mcp` | Dual-framing (`Content-Length` LSP + NDJSON) stdio MCP server (`vane mcp`) enforcing recursive credential redaction and static `local.json` `mcpAllowWrite` gating (`get_raw_yaml` / `save_raw_yaml` excluded by design) |
| `cmd/vaned` | Windows daemon & SCM service entrypoint (`--dev`, `run`, `install`, `uninstall`) |
| `cmd/vane` | Fast CLI controller and `vane mcp` stdio entrypoint with interactive user-session WinINet proxy alignment |
| `cmd/androidbind` | `gomobile bind` primitive-only (`string`/`int32`/`int64`/`bool`/`[]byte`/`error`) bridge for Android `:vpn` |
| `desktop` | Standalone Go + WebView2 (Wails v2) Windows 11 Mica `880×620` GUI, native Win32 `TrackPopupMenu` system tray, interactive WinINet alignment, and 150% DPI 3-page React/TS frontend (`desktop/frontend`) |
| `android/gobind` | Isolated `gomobile bind` submodule tracking `golang.org/x/net v0.63.0` for sing-box v1.14.9 to emit the 16 KB ELF page-aligned `arm64-v8a` `vane-core.aar` |
| `android` | Kotlin + Jetpack Compose Android client. `:vpn` hosts the resident guard (`VaneVpnService` + guard sing-box owning TUN and direct/DNS forwarding); `:engine` hosts the restartable full core + proxy-only sing-box (`VaneEngineService`, private loopback mixed inbound). The engine publishes `guard-plan.json`; the guard routes proxy-intended flows to the engine through a `socks` outbound and keeps direct rules local. Pure AIDL Binder RPC + `RemoteCallbackList`, Android Keystore `SecretBox`, and Xiaomi 18 Fold 3-posture adaptive UI |

## Hard Constraints & Isolation Baseline

1. **`--dev` Host Safety**: `--dev` forces `NoSystemProxy = true`, port `17891`, pipe `\\.\pipe\vane-dev`, and `%LOCALAPPDATA%\VaneDev`, never touching an active `v0.6.0` host installation (`17890`, `HKCU` WinINet, or `%LOCALAPPDATA%\Vane`).
2. **Comment & Backup Integrity**: Structured mutations edit `yaml.Node` AST in place to preserve 100% of user comments; WebDAV `Pull`/`Sync` validates incoming YAML before touching disk, and both WebDAV overwrites and `MigrateV1 --apply` atomically commit `vane.yaml.bak` (aborting on backup error) before replacing `vane.yaml`.
3. **Dual-Platform Tailscale Coexistence**:
   - **Windows** (`-tags "with_gvisor,with_quic,with_utls,with_wireguard"`): `tsnet` is never linked; `vaned` coexists with native Windows Tailscale via `route_exclude_address` and MagicDNS routing (only when an active Tailscale interface or `fd7a:115c:a1e0::/48` ULA is present—plain ISP/campus `100.64.0.0/10` CGNAT NICs never trigger Tailscale exclusions).
   - **Android** (`-tags "with_gvisor,with_quic,with_utls,with_wireguard,with_tailscale"`): embeds `tsnet` inside Vane's single `VpnService` (`arm64-v8a`, 16 KB page aligned).
4. **Zero-Leak Secret Boundary**: WebDAV passwords, sync passphrases, and Tailscale auth keys live exclusively in `SecretBox` (never in `vane.yaml` or `local.json`). All CLI `--json` errors, redacted snapshots, and `vane mcp` outputs scrub URLs to `scheme://host[:port]` and mask nested credentials/UUIDs/headers.
5. **Pinned Toolchain & Assets**: Go `go1.27.3`, `github.com/sagernet/sing-box v1.14.9` (root `golang.org/x/net v0.58.0`, Android gobind `v0.63.0`), and 20 immutable `.srs` rule-sets (`17 geosite + 3 geoip` from `MetaCubeX/meta-rules-dat@c23902cd520da6af2ae0a4edb8e9ae19e1058a21`) verified by SHA-256 against `resources/manifest.json`.
6. **Per-route Proxy Fail-Closed**: `vane.yaml` defaults to `proxy_fail_closed: true`. When no proxy outbound is available (empty node pool, unavailable target, or a missing group), only traffic and DNS classified as proxy-intended is rejected; explicit and built-in direct rules keep working unchanged. The built-in `proxy` selector never offers `direct` as a member, and selecting `direct` as `main_outbound` is rejected unless the config explicitly opts out with `proxy_fail_closed: false`. Use routing mode `direct` for deliberate all-direct operation. This protects the data plane while the Vane engine is alive; killing the Android `VpnService` process still removes the TUN and is outside this in-process guarantee.
7. **Android Guard / Restartable Engine Split**: On Android the `:vpn` process runs a resident guard sing-box that owns `VpnService`/TUN, the app-facing mixed port, direct routes and direct DNS. The full control core and proxy-only sing-box run in `:engine`; the engine never opens TUN, rewrites every direct route to reject, listens only on `127.0.0.1:mixedPort+1`, and publishes the guard plan into the shared data directory. If the engine dies, its loopback port stops accepting and the guard rejects only proxy-intended flows; direct-classified traffic continues through the resident guard. A restarted engine reuses the deterministic port and republishes an identical guard plan, so the guard does not need to reopen TUN. Explicit force-stop of the whole app / VPN revocation still removes TUN and remains outside this guarantee.

| Parameter | Production Default | `--dev` Isolated Default |
| :--- | :--- | :--- |
| Mixed Port | `17890` | `17891` |
| Named Pipe | `\\.\pipe\vane` | `\\.\pipe\vane-dev` |
| Data Directory | `%LOCALAPPDATA%\Vane` | `%LOCALAPPDATA%\VaneDev` |
| Windows Service | `VaneServiceV2` | `VaneServiceDev` |
| System Proxy Mutation | Allowed (`NoSystemProxy = false`) | Disabled (`NoSystemProxy = true`) |
| Android Application ID | `dev.vane.android` | `dev.vane.android.dev` |

## Build & `-race` Verification Gates (PowerShell)

```powershell
. .\scripts\env.ps1

# 1. Version manifest & .srs SHA-256 asset check
pwsh -NoProfile -File scripts/version.ps1 -Check
pwsh -NoProfile -File scripts/fetch-assets.ps1 -Check

# 2. Windows static vet & full race-detector test suite (15/15 packages)
go vet -tags "with_gvisor,with_quic,with_utls,with_wireguard" ./...
$env:CGO_ENABLED = '1'
go test -race -tags "with_gvisor,with_quic,with_utls,with_wireguard" -count=1 ./...

# 3. Build Windows binaries (vaned.exe & vane.exe)
go build -tags "with_gvisor,with_quic,with_utls,with_wireguard" -o bin/vaned.exe ./cmd/vaned
go build -tags "with_gvisor,with_quic,with_utls,with_wireguard" -o bin/vane.exe ./cmd/vane

# 4. Build Windows 11 Desktop GUI (typecheck + Vitest + Vite bundle + Go -race tests + vane-desktop.exe)
pwsh -NoProfile -File scripts/build-desktop.ps1

# 5. Build Android arm64 16 KB page-aligned AAR & Debug APK (dev.vane.android.dev) + Kotlin unit tests
pwsh -NoProfile -File scripts/build-android.ps1 -DebugApk
gradle -p android :app:testDebugUnitTest --no-daemon
```

## Quick Command Reference (`vaned` / `vane` / `vane mcp`)

```powershell
# Run isolated foreground development daemon (port 17891, \\.\pipe\vane-dev, NoSystemProxy=true)
vaned --dev

# Inspect runtime status, traffic, and active outbound selections (add --json for JSON output)
vane --dev status

# Toggle takeover / takeover method / routing mode
vane --dev switch <on|off|sysproxy|tun|rule|global|direct>

# Switch active node or regional/custom outbound group in memory (zero restart)
vane --dev select <targetNodeOrGroup> [--group proxy]

# Manage subscription providers (preserves vane.yaml comments)
vane --dev sub list
vane --dev sub add <id> <url> [--name "主力"] [--badge "主力"] [--update 24h]
vane --dev sub refresh [id...]
vane --dev sub <enable|disable|rm> <id>

# Manage the single ordered rule table & simulate routing
vane --dev rule list                         # rows: value + own target, in priority order
vane --dev rule add suffix:claude.ai --to proxy
vane --dev rule add ruleset:ads --to block  # explicit import: expand once into independent rows
vane --dev rule list ooklaserver             # page/search the same table
vane --dev rule set-target 0 direct          # edit one row's target
vane --dev rule move 5 up                    # reorder one row (higher/lower priority)
vane --dev rule remove 5 'suffix:foo.com'    # remove any row, imported or manual, by index
vane --dev explain claude.ai [--app chrome.exe]

# Live DNS lookup / cache.db flush, latency & exit IP probes, and active connections
vane --dev dns <domain|flush>
vane --dev probe latency [groupOrNodeTag]
vane --dev probe exit <nodeTag>
vane --dev conn <list|close <id>|close-all>

# E2EE WebDAV sync & one-shot v1 shared.json migration
vane --dev sync <status|push|pull|sync> [--force]
vane --dev migrate-v1 [--from <v1DataDir>] [--out <yamlPath> | --apply]

# Launch zero-leak stdio MCP server (NDJSON & Content-Length framing)
vane --dev mcp
```

## User-owned individual rules

`vane.yaml` has exactly one ordered rule table:

```yaml
rules:
  - value: suffix:anythinktech.com
    to: block
  - value: suffix:workbuddy.ai
    to: proxy
  - value: suffix:baidu.com
    to: direct
```

Each row is one match value carrying its own target. Earlier rows win; unmatched traffic goes to the main outbound. There are no block/proxy/direct group rows and no persisted `exclude`. Bundled `.srs` files and curated supplements form an **import catalog**, not a runtime policy: `ruleset:<name>` is accepted by `rule add` only as explicit import input and immediately expands into individual `{value,to}` rows.

- Imported rows and manually added rows share the same table, index space, target column, pagination, add/remove/retarget/move operations. Nothing is privileged after import.
- `rule.list`, `rule.add`, `rule.remove`, `rule.set_target`, `rule.move` are the canonical RPCs (`RuleTable`, `AddRule`, `RemoveRule`, `SetRuleTarget`, `MoveRule` in Go). `AppendRules`, `RemoveRuleAt`, `SetRuleTarget`, `MoveRule` edit the YAML AST while preserving comments.
- Rules never follow upstream updates. Upgrading a binary does not touch stored rows; only an explicit re-import reads the current catalog into new rows, and existing values are not silently changed.
- `domain_regex` is a first-class match kind (`regex:<pattern>`), so import is lossless for sets containing regular expressions. Compile/Explain evaluate the same inline conditions and Explain reports the exact global `rule#N`.
- To keep the engine fast, compilation coalesces only adjacent rows with the same target into one OR matcher. That is an internal optimization; persistence, API and UI remain one flat ordered table.
- State pushes carry only `ruleTable` totals (`total`, `enabled`, counts per target for status). Desktop and Android read 8–12-row pages through `rule.list`. Legacy `routes:`, `routing:`, `route.*` and `exclude:` remain parser/compiler compatibility for migration only and are never emitted by the new UI.
