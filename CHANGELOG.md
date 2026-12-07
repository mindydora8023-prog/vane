# Changelog

## [0.4.1] - 2026-12-07

### Interactive Built-in Service Selector (Desktop + Android)
- **Core & API (`core/api`, `core/app`)**: Exposed the full built-in rule catalog (`serviceCatalog`) in `Snapshot` and added `POST /v1/routes/{id}/services` to attach or remove built-in services per route group with validation, engine hot-reload, and auto-sync.
- **Desktop & Android UI**: Upgraded the route group "内置服务" section from read-only pills to an interactive toggleable selector so users can freely enable/disable `Telegram`, `Steam`, `Apple`, `Microsoft`, and all other built-in rule sets on any non-default route group.

## [0.4.0] - 2026-12-07

### Unified Scheme A UI/UX & Architecture B (Desktop + Android)
- **Visual Language**: Unified Windows Desktop and Android (Xiaomi 18 Fold 3 postures) on Scheme A (OrbStack / Linear paper-white & polar charcoal surfaces, restrained emerald `#059669` / `#10B981` accent, crisp even-height controls, tabular numerals, and clean light-mode contrast).
- **Architecture B Navigation**: Split dedicated **Dashboard** (`仪表盘`) and **Proxies** (`节点`) workspaces across both platforms (6-tab navigation: Dashboard, Proxies, Routes, Providers, Activity, Settings).
- **Proxies Overhaul**: Implemented vertically stacked collapsible route group accordions (Layout B) with ultra-minimal single-line node cards (Option C), responsive 1/2/3-column layouts on Android, and long-press/hover inspection.
- **Craft & Alignment Polish**: Fixed Edge-to-Edge system bar continuity on Android, replaced bulky inputs with flat `38dp` `VaneTextField` / `VaneSwitch`, unified 2-line equal-height route cards with centered enlarged latency in portrait mode, masked subscription token URLs to host-only with single-line card footers, cleaned internal node hashes from connection chains, and fixed export-lock status messaging.
- **Built-in Rule Catalog**: Added built-in `Telegram` (domain + GeoIP), `Steam`, `Apple`, and `Microsoft` rule services with pinned `.mrs` offline assets synced across Windows and Android.

## [0.3.2] - 2026-12-06

### Subscription Auto-Update
- **Background Scheduler (`core/app`)**: Added `providersAutoUpdateLoop` (wakes 45s after startup and every 5 minutes) to automatically refresh enabled subscriptions with `UpdateHours > 0` once due, with mixed-port proxy + direct fallback fetching, YAML inspection before overwriting cached provider files, 1-hour failure retry backoff, hot engine reload, and snapshot broadcast.
- **Desktop & Android Controls**: Added per-subscription auto-update toggles (`6h` / `12h` / `24h` / `72h` presets) on subscription cards and defaulted new subscription links to `24h` auto-update in the add-provider dialogs.

## [0.3.1] - 2026-12-06

### Speed Test Reliability
- **Unified HTTP `generate_204` Defaults**: Switched all 4 builtin proxy groups (`ai`, `streaming`, `dev`, `default`) and fallback probe URLs to `http://www.gstatic.com/generate_204` (`expected: 204`), eliminating inner-TLS handshake drops across multi-hop relays and Cloudflare false `403` rejections on `api.openai.com` probes while smoothly migrating unmodified legacy defaults.
- **Superset Deduplication**: Enhanced `ProbeSpeed` to reuse a single `/group/{group}/delay` measurement when a smaller group (such as a filtered `ai` subset) shares the same probe target with a larger superset group, preventing duplicate engine probes without leaking unrelated nodes into the subset group.

## [0.3.0] - 2026-12-06

### Speed Test Overhaul
- **Native Group Delay Probing**: Replaced isolated HTTP port `GET` probing and `/proxies/{node}/delay` (which 404s on `proxy-providers` leaf nodes) with mihomo's native `GET /group/{group}/delay` endpoint (`TestGroupDelay`), honouring `unified-delay`, true parallel probing inside mihomo, and live `url-test` cache updates; tightened per-node timeout to `5s`, widened batch speed-test budget to `3m`, prevented cancelled probes from storing false timeouts, and removed bare-key `speedResults` cross-group bleed.
- **Lightweight Default Targets & Deduplication**: Unified `streaming`, `dev`, and `default` probe targets to `https://www.gstatic.com/generate_204` (`204`) with cross-group deduplication while keeping `ai` on `https://api.openai.com/v1/models` (`401` expected + `403` refusal detection), and migrated unmodified legacy defaults in `migrateBuiltinProbeDefaults`.

### Features & Platform Improvements
- **Probing, Assets & Cache Tools**: Added node bandwidth probing (`POST/DELETE /v1/probe/bandwidth`), online rule-asset updates (`POST /v1/assets/update`), DNS/Fake-IP cache flushing (`POST /v1/cache/flush`), `REJECT-DROP` rule support, automatic exit verification & bad-exit node avoidance, and live tick/snapshot node & delay synchronization.
- **Android**: Added boot auto-start (`BootReceiver` / `BootPrefs`), extended `slowHttp` read timeout to `180s` for batch speed tests, and aligned UI/settings controls across Desktop and Android.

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
