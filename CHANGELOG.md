# Changelog

## [0.6.0] - 2026-12-11

### Desktop Scheme A Redesign & Interaction Overhaul (`desktop/`)
- **Vercel Geist High-Contrast Visual Language**: Unified Desktop light (`#ffffff` / `#f7f7f8`) and dark (`#000000` / `#0a0a0a`) themes around crisp monochrome surfaces, `1px` hairlines, lifted-surface segmented controls, and semantic-only status/latency color, while preserving Vane's signature `#FF3D00` dual-wing brand mark.
- **50px Integrated Top Header & Fixed `1140 × 740` Proportion**: Replaced the 188px navigation sidebar with a 50px integrated top bar whose 264px brand header aligns cleanly with the Master-Detail divider, added a fixed-width stacked Up/Down live rate readout (zero horizontal jitter), locked the main window to a balanced `1140 × 740` proportion without DPI drift, and removed the unused global system hotkeys feature.
- **Master-Detail Proxy Workspace & In-Place Rules**: Rebuilt `ProxiesPage` into a 264px draggable priority Master Pane (with full live Down/Up telemetry, 60s sparkline, and Today/Session totals) paired with an in-place tabbed Detail Pane (`节点` / `分流规则` / `节点池筛选` / `进程与规则集`), eliminating the nested 1020px modal drawer. Added 0ms optimistic updates with rollback, animated probe shimmer, double-click exit verification, and full keyboard navigation (`[ ]`, `↑/↓`, `Enter`, `T`, `R`, `L`, `/`, `Esc`).
- **Windows System Theme & Optical Alignment Polish**: Fixed `跟随系统` theme resolution by clearing WebView2 overrides (`set_theme(None)`) and reading Windows `AppsUseLightTheme` directly from the registry; aligned typography optically with `.v-text-cap` across headers, chips, node tiles, and `SettingRow` / `SettingGroup` cards, and gave `清除配置` a bordered danger button aligned flush with sibling controls.

### Android & Xiaomi 18 Fold Scheme A Parity (`android/`)
- **Unified Vercel Geist High-Contrast Palette**: Aligned `VaneTheme.kt` value-for-value with Desktop `v0.6.0` (OLED `#000000` / `#0A0A0A` dark, `#FFFFFF` / `#F7F7F8` light, monochrome `accent` / `accentFg` buttons, switches & dark-mode checkbox checkmarks, and signature `#FF3D00` `VaneLogo`).
- **Craft & Interaction Polish**: Upgraded the TopBar live rate to a fixed-width right-aligned stacked Up/Down readout (zero 1Hz jitter), refined selected node cards (`1.5dp` high-contrast border + green check), added a leaf-isolated live telemetry + 60s `Sparkline` panel to the Fold landscape left column, removed the redundant outer card around the inner-portrait mode bar when connected, and added 0ms optimistic updates with rollback for `setMode`, `selectNode`, and `setPolicy` in `VaneViewModel`.

### Engineering Quality, Contract & Modularity (`core/`, `desktop/`, `android/`, `.github/`)
- **Go ↔ Android Kotlin Wire Contract**: Added `core/api/contract_kotlin_test.go` verifying all 42 `VaneModels.kt` JSON parsers against `core/api/types.go`, alongside `TestEventsWebSocketOriginPolicy` enforcing `IsAllowedOrigin` on `/v1/events` WebSocket upgrades.
- **Windows CI & Quality Gates**: Added `.github/workflows/windows-ci.yml`, Biome lint + Vitest unit tests (`desktop/`), and Android Fold/format JVM unit tests (`VaneFormatAndFoldTest.kt`).
- **Domain Modularity**: Split `core/app` (`app.go`, `phase2.go`, `phase2b.go`), `desktop/src/components/primitives.tsx`, and `android/.../ProvidersAndRoutesScreens.kt` into focused domain modules, and refreshed `README.md`, `desktop/README.md`, and `android/README.md`.

## [0.5.0] - 2026-12-09

### Core Reliability, Diagnostics & Routing Fidelity (`core/`, `cmd/`)
- **Log Stream & Short-Lived Connection Ledger**: Fixed `Controller.stream` query separator (`&token=` instead of double `?`) so `StreamLogs` reliably receives `info` logs and captures short-lived connections in `ConnHistory`.
- **Custom RuleSets & Compiler Hardening**: Fixed custom `RuleSets` compiling with `behavior: "classical"` (matching classical `TYPE,value` payloads), skipped unstaged missing rule-set files with a warning instead of crashing engine load, added proxy-with-direct-fallback fetching (`ruleset.FetchWithFallback`), added `PATCH /v1/rulesets/{id}`, cleaned up orphan files/meta on provider and rule-set deletion, preserved Android `vane-tailnet` and full imported `proxy-groups` fields under imported routing, and avoided per-group disk meta reloads in `Snapshot()`.
- **Full-Fidelity Rule Tester & Live DNS Diagnostics**: Upgraded `POST /v1/rules/test` (`routes.ExplainHostFull`) to evaluate DevNet, Tailnet, custom `RuleSets`, `DOMAIN-REGEX`, true bit-suffix `IP-SUFFIX`, `FindShadowed` duplicate `DOMAIN-SUFFIX`, and `MATCH` fallback; added `GET /v1/dns/query` with Fake-IP (`198.18.0.0/16`) detection, `vane dns <host>` CLI command, and read-only `vane_query_dns` / `vane_conn_history` MCP tools.
- **Persistent Daily Traffic & Smarter Alerts/Avoidance**: Persisted daily traffic totals to `traffic-stats.json` across restarts; fixed health light on Android (`snap.Takeover.Enabled`), fixed provider quota/expiry alerts to check enabled providers' remaining `< 10%` quota with provider names, added configurable `autoAvoidBadExit` (`strict` / `cn-only` / `off`), fixed concurrent `.tmp` write races in exit/bandwidth caches, added missing snapshot broadcasts/auto-sync schedules, and skipped Windows SCM/UWP polling on Android.

### Desktop Craft & Daily-Driver Workflows (`desktop/`)
- **Visual Craft & Bug Fixes**: Defined `--accent-ink`, boosted light-mode `--text-faint`/`.v-seg`/`.v-kbd` contrast, aligned `AlertBar`/`ApprovalBar` to the `1280px` wide-screen content axis, removed fractional pixels (`2.5px`, `-0.5px`) and stray Dashboard last-row border/zero-quota bar/sparkline pause flash, normalized icon-button heights (`28px`), fixed `Settings` hotkey clear-slot shift, fixed `suggestSuffix` ccSLD handling (`com.cn`, `co.uk`, `co.jp`, etc.), fixed narrow-viewport `ActivityPage` drawer clipping, and unified boot backgrounds (`#0c0e12` / `#f7f8fa`).
- **Tray, Proxies, Routes, Activity & Command Palette Upgrades**: Fixed Tray Auto/Fallback active state (`group.policy`), surfaced inline alerts + 1-click Repair + keyboard nav (`↑/↓/Enter`) + auto-scroll active node + Copy Terminal Proxy & Flush DNS in Tray; prevented `tray.rs` from clobbering live degraded/error status; persisted Proxies filters/sort in `useUIStore` with bandwidth sorting and inline bandwidth badges; made Routes tester interactive with clickable group jump, 1-click rule prefill, and live DNS / Fake-IP query; added 1-click process rule binding in Activity Inspector and kept search across sub-tabs; added Chinese region matching, CMD proxy, System theme, Flush DNS, Close All Connections, and Settings deep-links in `Ctrl+K`, plus queued hover-pausing Toasts.

### Android & Xiaomi 18 Fold Craft (`android/`)
- **VPN Lifecycle & Reliability**: Published underlying physical networks immediately after tunnel establishment (ignoring `TRANSPORT_VPN` when ranking physical links), added retryable core startup instead of one-shot latch wedging, replaced hardcoded `800ms` tunnel reconcile with bounded polling + `lastError` toast surfacing, bounded `worker.awaitTermination` on destroy, requested `POST_NOTIFICATIONS` on Android 13+, localized the VPN notification to Chinese with an inline **断开** action, added `MY_PACKAGE_REPLACED` to `BootReceiver`, and added transitional "正在连接…" state to `VaneTileService`.
- **Foldable Compose Craft & Parity**: Isolated 1Hz `tickFlow` out of `RouteList`/`RouteDetail` roots into leaf composables, added `.navigationBarsPadding()` to Edge-to-Edge Toast, fixed `ProviderCard` footer `⋯` clipping on narrow widths, fixed `VaneKeyValue`/`HealthStatusRow` label crushing, fixed SplitTunnel's missing "刷新列表" button when empty/unchecked, fixed `ProxySection` port error alignment, replaced remaining native `Switch` controls with flat `VaneSwitch`, fixed `VaneIcons.Warning` dot fill and CJK monospace leaks, surfaced lock warnings and app-rule undo toasts, and added `autoAvoidBadExit` parity in Settings.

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
