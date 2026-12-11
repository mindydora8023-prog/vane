# Vane 2.0

Single-core, dual-device (`Windows 11 2560×1600 @ 150%` + `Xiaomi 18 Fold arm64-v8a`) proxy workstation built around an **embedded `sing-box` engine** and a comment-preserving **`vane.yaml`** multi-source node pool.

> Legacy `v0.6.0` (Tauri + external `mihomo` + JNI `c-shared`) is archived intact under tag `v0.6.0` and branch `v1-archive`.

## Pinned Core & Asset Baseline

| Component | Pinned Version / Revision | Notes |
| :--- | :--- | :--- |
| Go Toolchain | `go1.27.3` (`E:\tools\go\bin`) | Single root module `github.com/vane-proxy/vane` |
| Embedded Engine | `github.com/sagernet/sing-box v1.12.25` | Native `v1.12+` Rule Actions (`route`/`reject`/`hijack-dns`/`sniff`/`resolve`) & DNS Transports (`golang.org/x/net` locked at `v0.43.0` for `v2rayhttp` linkname compatibility) |
| Windows Build `-tags` | `with_gvisor,with_quic,with_utls,with_wireguard` | Excludes `with_tailscale` (`tsnet` is never linked into `vaned.exe`; Windows coexists with native Tailscale via `route_exclude_address`) |
| Android Build `-tags` | `with_gvisor,with_quic,with_utls,with_wireguard,with_tailscale` | Enables embedded `tsnet` endpoint for single-`VpnService` proxy + Tailnet on Android (`arm64-v8a`, 16 KB page aligned) |
| Binary Rule-Sets (`.srs`) | `MetaCubeX/meta-rules-dat@c23902cd520da6af2ae0a4edb8e9ae19e1058a21` | 20 `.srs` files (`17 geosite + 3 geoip`) verified by SHA-256 against `resources/manifest.json` |

## Production vs `--dev` Isolation

`--dev` runs safely alongside an active `v0.6.0` host installation without touching `17890` or Windows system proxy settings:

| Parameter | Production Default | `--dev` Isolated Default |
| :--- | :--- | :--- |
| Mixed Port | `17890` | `17891` |
| Named Pipe | `\\.\pipe\vane` | `\\.\pipe\vane-dev` |
| Data Directory | `%LOCALAPPDATA%\Vane` | `%LOCALAPPDATA%\VaneDev` |
| Windows Service | `VaneServiceV2` | `VaneServiceDev` |
| System Proxy Mutation | Allowed (`NoSystemProxy = false`) | Disabled (`NoSystemProxy = true`) |
| Android Application ID | `dev.vane.android` | `dev.vane.android.dev` |

## Repository Layout

- `core/` — Pure Go shared core (`buildinfo`, `engine`, and upcoming config/compiler/provider/sysproxy/sync packages)
- `cmd/vaned/` — Windows service & Named Pipe daemon entrypoint
- `cmd/vane/` — CLI & redacted MCP server entrypoint
- `cmd/androidbind/` — `gomobile bind` primitive boundary package for Android `:vpn`
- `resources/` — Tracked `manifest.json` + local downloaded `resources/rules/*.srs`
- `scripts/` — Toolchain loader (`env.ps1`), single-source version sync (`version.ps1`), and immutable `.srs` asset fetcher (`fetch-assets.ps1`)

## Local Commands (PowerShell)

```powershell
. .\scripts\env.ps1

# Verify version manifest and .srs SHA-256 manifest
pwsh -NoProfile -File scripts/version.ps1 -Check
pwsh -NoProfile -File scripts/fetch-assets.ps1 -Check

# Windows vet & unit tests (no with_tailscale)
go vet -tags "with_gvisor,with_quic,with_utls,with_wireguard" ./...
go test -tags "with_gvisor,with_quic,with_utls,with_wireguard" -count=1 ./...

# Android arm64 compile check (includes with_tailscale)
$env:GOOS = 'android'; $env:GOARCH = 'arm64'; $env:CGO_ENABLED = '0'
go build -tags "with_gvisor,with_quic,with_utls,with_wireguard,with_tailscale" ./cmd/androidbind
```
