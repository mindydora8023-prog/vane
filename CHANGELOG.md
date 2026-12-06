# Changelog

## [0.2.0] - 2026-12-06

### Version Management & Release Tooling
- Added `version.json` as the single source of truth (`version = "0.2.0"`, `androidVersionCode = 5`).
- Added `scripts/version.ps1` (`-Check`, `-Sync`, `-Print`, `-Bump`, `-Set`) to validate and synchronize `desktop/package.json`, `desktop/src-tauri/tauri.conf.json`, `desktop/src-tauri/Cargo.toml`, `desktop/src-tauri/Cargo.lock`, and `android/app/build.gradle.kts`.
- Injected build-time version metadata into `vane-core`, `vane-service`, `vane`, `libvane_bridge.so`, and Windows `install-manifest.json`, and enforced version consistency in `.github/workflows/android-ci.yml`.
- Added `scripts/build-android.ps1` with local 16 KB ELF, JNI surface, dynamic symbol, APK alignment, and signature verification gates.

### Security, Reliability & Cross-Platform Fixes (Health Check)
- **Go Core & API**: Added `App`/`ProcessDriver`/`Supervisor` lifecycle locking, `PATCH /v1/settings/*` engine reload & snapshot broadcast, `SharedSettingsPatch.language`, `ProviderSpec`/`RuleSetSpec` filename & kind validation, imported-routing provider staging, `AutoSync` scheduling, `ProviderInline` hydration updates, `tskey-` / URL query redaction, strict route matching, WebSocket read limits/deadlines, and atomic `sync-secret.bin` writes.
- **Windows Service, Tauri & Scripts**: Locked `VaneService` `WorkDir` containment and reparse-point guards, fixed SCM `StopPending` shutdown deadlock and overlapped named-pipe deadlines, prevented orphaned `vane-core.exe` on early exit, fixed chunked `/v1/snapshot` hotkey parsing, and hardened Windows install/switch/env scripts.
- **Desktop React**: Fixed `ApprovalBar` queue-shift race with `activeId` + in-flight ID tracking, cleared stale `CoreConnection` on retry/401, protected `NodeSelectionEditor` from background snapshot resets, added `Escape` modal layering, failure rollbacks, and offline disconnect indicators.
- **Android Bridge, VPN & Compose UI**: Added IPv6 TUN addressing/routes, self-exclusion fallback when all allowed packages are missing, conditional `protect(fd)`, UTF-16 JNI string handling, serialized VPN start/stop/rebuild generation tokens, Keystore recovery, 401 reconnect handling, delayed undo toasts until mutation completion, and Xiaomi 18 Fold posture & scrolling polish.
