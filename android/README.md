# android

The Android client: Kotlin + Jetpack Compose (`arm64-v8a`, `minSdk 29`, `targetSdk 35`), tailored for Xiaomi 18 Fold across all three screen postures.

## Layout

| Path | Role |
| --- | --- |
| `app/src/main/kotlin/dev/vane/vpn/` | `VaneVpnService` in `:vpn` process (IPv4/IPv6 TUN, per-app split tunnel, Quick Settings tile, boot receiver, Keystore-backed secret box, offline asset sync, and `NativeBridge` JNI bindings). |
| `app/src/main/kotlin/dev/vane/data/` | Local HTTP/WS client (`VaneApiClient.kt`) and JSON models (`VaneModels.kt`, verified against `core/api/types.go` by Go contract tests). |
| `app/src/main/kotlin/dev/vane/state/` | `VaneViewModel` and recovery/rebind backoff state machines (`VaneRecovery.kt`). |
| `app/src/main/kotlin/dev/vane/ui/` | Compose theme, icons, `MainActivity`, and adaptive screens (`ProxyWorkspaceScreen`, `ProvidersScreen`, `RoutesScreen`, `ActivityScreen`, `SettingsScreen`). |
| `app/src/main/jniLibs/arm64-v8a/libvane_bridge.so` | Built from `cmd/android-bridge` with 16 KB ELF alignment (gitignored; produced locally via `scripts/build-android.ps1` or by `.github/workflows/android-ci.yml`). |

## Foldable Postures (Xiaomi 18 Fold)

| Case | Logical size | Layout |
| --- | --- | --- |
| Outer, folded | 425 × 623 | Bottom navigation bar, single-column dense cards, modal sheets |
| Inner, unfolded | 860 × 608 | Navigation rail + multi-column / master-detail workspace |
| Inner, rotated | 608 × 860 | Navigation rail + stacked adaptive layout |

## Excluded Apps vs. Per-App Rules

- **Per-app rule**: routes a specific app's traffic to a chosen route group via UID/package lookup inside the VPN.
- **Excluded apps (`addDisallowedApplication`)**: bypasses the VPN interface completely (applied on next tunnel rebuild).

## Build & Test

```powershell
# From repo root, configure JDK 21 + Android SDK + Gradle:
. .\scripts\env.ps1

# Run JVM unit tests (no emulator required)
cd android
gradle :app:testDebugUnitTest

# Full local APK build + 16 KB ELF / JNI / alignment / signature verification
cd ..
pwsh -NoProfile -File scripts/build-android.ps1
```