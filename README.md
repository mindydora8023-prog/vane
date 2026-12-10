# Vane

A private, cross-platform mihomo (Clash Meta) client tailored for two devices:

- **Windows Desktop** (`desktop/`): Tauri v2 (Rust) + React 19 + TypeScript + Tailwind CSS v4, with main window, tray popover, global hotkeys, and optional elevated Windows Service (`cmd/vane-service`) for TUN mode.
- **Android** (`android/`): Kotlin + Jetpack Compose (`arm64-v8a`), `:vpn` process running an embedded mihomo core (`cmd/android-bridge`, 16 KB ELF page aligned) with 3-posture adaptive layout for Xiaomi 18 Fold.

All business logic lives in a shared Go core (`core/`) that is strictly decoupled from `metacubex/mihomo`.

## Architecture Overview

| Directory | Role |
| --- | --- |
| `core/` | Shared Go core (no mihomo dependency): local HTTP/WS API, routing compiler, providers, speed/exit/bandwidth probes, DevNet, WebDAV E2E encrypted sync, MCP server, Tailnet, monitor/history. |
| `cmd/vane` | CLI client (`status`, `dns`, `mcp`, etc.) talking to the local API via `runtime.json`. |
| `cmd/vane-core` | Standalone Windows core daemon supervising `mihomo.exe` (or `vane-service`). |
| `cmd/vane-service` | Elevated Windows Service owning TUN mode. |
| `cmd/android-bridge` | Separate Go module embedding `mihomo` (`-tags "with_gvisor,cmfa"`) as `libvane_bridge.so` via JNI. |
| `desktop/` | Windows Tauri v2 shell (`src-tauri/`) + React UI (`src/`). |
| `android/` | Android Kotlin/Compose client + `VaneVpnService`. |
| `resources/` | Offline `.mrs` rulesets, `geoip.metadb`, pinned engine binary, and SHA-256 `manifest.json`. |
| `scripts/` | Toolchain setup (`env.ps1`), version sync (`version.ps1`), build/install/smoke scripts. |
| `docs/` | Architecture plan (`docs/PLAN.md`) and design notes (`docs/phase5c-tailnet.md`). |

## Core Invariants

1. **`core/` and `cmd/` never import `metacubex/mihomo`** — enforced by `core/engine/driver_test.go` and CI gates.
2. **Ephemeral API/controller ports (`127.0.0.1:0`)** published atomically via `runtime.json`, with a fixed default mixed proxy port (`17890`).
3. **Binary rule assets only** (`.mrs` + `geoip.metadb`), checksummed in `resources/manifest.json`.
4. **Contract-verified API** — Go structs in `core/api` are verified against both `desktop/src/api/types.ts` and `android/.../VaneModels.kt`.
5. **Single version source** — `version.json` drives all manifests via `scripts/version.ps1`.

## Local Development & Verification

```powershell
# Load Go, Rust, GCC, JDK, Android SDK, and Gradle onto PATH
. .\scripts\env.ps1

# Verify version consistency across all manifests
pwsh -NoProfile -File scripts/version.ps1 -Check

# Go core & CLI tests
Push-Location core; go vet ./...; go test -count=1 ./...; Pop-Location
Push-Location cmd;  go vet ./...; go test -count=1 ./...; Pop-Location

# Desktop Rust shell + React frontend checks
Push-Location desktop\src-tauri; cargo test --lib; Pop-Location
Push-Location desktop; pnpm typecheck; pnpm lint; pnpm test; pnpm build; Pop-Location

# Android JVM unit tests
Push-Location android; gradle :app:testDebugUnitTest; Pop-Location
```

See [docs/PLAN.md](docs/PLAN.md) for the full architectural specification and [CHANGELOG.md](CHANGELOG.md) for release history.