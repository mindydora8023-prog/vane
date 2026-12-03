# Vane

A private, from-scratch mihomo (Clash Meta) client for exactly two machines:

| | |
| --- | --- |
| **Windows** | This PC. 2560 × 1600 at 150% scaling → a 1707 × 920 logical viewport, plus a 360 × 480 tray popover. `x86_64`. |
| **Android** | Xiaomi 18 Fold, Android 15/16, 440 dpi. `arm64-v8a` only. Outer screen 425 × 623; inner screen 860 × 608 unfolded and 608 × 860 rotated. |

Not published, not distributed, not translated. One user, two devices, and
whatever makes those two devices good at proxying traffic.

```mermaid
flowchart TB
    subgraph Shared["core/ — shared Go, no mihomo"]
        API["Local API (HTTP + WS, bearer token)"]
        Route["Routing compiler, rules, rule sets"]
        Prov["Providers: subscriptions, node links, YAML"]
        Probe["Speed queue, 403/401 refusal detection, exit probe"]
        DevNet["DevNet: LAN, Tailscale, VPN"]
        Sync["WebDAV snapshot sync"]
        Driver["EngineDriver: start / reload / stop"]
        Ctrl["mihomo controller client"]
    end

    subgraph Win["Windows"]
        Tauri["Tauri v2 shell: window, tray popover"]
        React["React + TS + Tailwind"]
        Core["vane-core.exe"]
        Svc["vane-service.exe (elevated, TUN only)"]
        Exe["mihomo.exe"]
    end

    subgraph And["Android"]
        Compose["Kotlin + Compose"]
        Vpn["VaneVpnService (:vpn)"]
        AAR["bridge.aar — Go, links mihomo"]
    end

    React --> Tauri --> Core
    Core --> Driver --> Exe
    Driver -.->|TUN| Svc --> Exe
    Core --> Ctrl --> Exe
    Compose <-->|HTTP + WS| API
    Compose <-->|Binder| Vpn --> AAR
    AAR --> Driver
    AAR --> Ctrl
```

## The five constraints this repository is built around

These came out of the planning session and they are the reason several things
look unusual. Read them before changing the layout.

### 1. `core/` never depends on mihomo

`core/` and `cmd/` must build on this machine with nothing but Go: no mihomo, no
cgo, no Android NDK. mihomo is a large tree with its own Go version floor, and
folding it into the Windows module would tie the Windows binaries to it forever.

- `core/engine` holds the **interface** and the mihomo **controller client** only.
- The in-process Android driver lives in `cmd/android-bridge/`, which is a module
  of its own (`go.mod` of its own) and is the only place `metacubex/mihomo`
  appears.
- `core/engine/driver_test.go` fails the suite if an mihomo import or `require`
  appears in `core/`.

### 2. Ports are chosen, not assumed

Both Vane's API and mihomo's controller bind `127.0.0.1:0` and let the OS pick.
Nothing guesses a number, so two runs and two copies of the app can coexist.

The chosen ports are published in `runtime.json` in the data directory
(`pid`, `apiEndpoint`, `apiToken`, `controllerEndpoint`, `controllerSecret`,
`mixedPort`, `noSystemProxy`, `startedAt`), written atomically and removed on a
clean exit. That file is how the Tauri UI, the CLI and an MCP client find a
running core.

- The **mixed proxy port is not ephemeral**: it defaults to `17890`, because a
  proxy address written into another program has to survive restarts. It
  deliberately avoids `7890`, `7897` and `7899`, which other clients on this
  machine already use.
- `--no-system-proxy` makes a core refuse to read or write the Windows system
  proxy at all. Every development and test run uses it, so no experiment can
  leave this machine without a working network.

### 3. Rule data is `.mrs` and `geoip.metadb`, never `.dat`

`GeoIP.dat` and `GeoSite.dat` are the old text databases: tens of megabytes
loaded eagerly, which on a phone is memory and cold-start time before the first
connection. mihomo reads binary `.mrs` rule providers and `geoip.metadb`
instead, memory-mapped and touched only when a rule looks at them.

`scripts/fetch-core.ps1` therefore downloads, and only downloads:

| File | What it is |
| --- | --- |
| `resources/bin/mihomo.exe` | the pinned engine, `v1.19.33` |
| `resources/geo/geoip.metadb` | country database, memory-mapped |
| `resources/rules/geosite-<name>.mrs` | domain rule sets, one per scene |
| `resources/rules/geoip-<name>.mrs` | CIDR rule sets |

`resources/manifest.json` records every file's version, size and SHA-256, so a
build can say what rule data it is running on and a re-run skips what has not
changed. The binaries and the rule data are ignored by git; the manifest is the
lockfile.

Note where the `.mrs` files actually live, since the obvious URL is wrong:
`releases/download/latest/geosite/cn.mrs` returns 404. They are on the `meta`
branch: `https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/<name>.mrs`,
likewise `.../geo/geoip/<name>.mrs`, with `!` percent-encoded in names such as
`category-ai-!cn`.

### 4. Two phases, not one

The backend contract is frozen before any pixel is placed.

- **Phase 1A** — Go core, local API, CLI. Ends with the API exercised from
  tests and CLI, and the generated TypeScript types for it committed.
- **Phase 1B** — Tauri shell, React, the five screens and the tray popover,
  built against those frozen types.

### 5. Boundaries that the UI must not overstate

- **Exit lock is a TUN-mode promise.** Locking a route group so its traffic can
  never fall back to a direct connection is only fully enforceable when Vane
  owns the network stack: TUN on Windows, the VPN on Android. Under a plain
  system proxy a program that ignores the proxy setting still connects
  directly. So the lock control is offered, explained and marked as
  **"TUN / VPN only"** — the UI must never claim leak protection it cannot
  keep. Phase 1A's API reports which lock guarantees are in force; the UI reads
  that, it does not assume.
- **Android binding has a fallback that is not a redesign.** Phase 3 uses
  `gomobile bind`. If gomobile and the Go/mihomo toolchain disagree, switch to
  `-buildmode=c-shared` plus a thin JNI wrapper. The six bridge exports are
  already shaped for it, so the cost is a wrapper, not a redesign. Do not spend
  days on gomobile.

## Verified: embedding mihomo v1.19.33 with `-tags "with_gvisor,cmfa"`

Checked against the module source in the local cache, not from memory. With
those two tags there are **no patches** to upstream:

| Tag effect | File | What it buys |
| --- | --- | --- |
| `//go:build android && !cmfa` excludes | `listener/sing_tun/server_android.go` | the package-manager path that reads `/data/system/packages.list`, which apps may not open |
| `!features.CMFA` guard skips | `tunnel/tunnel.go` | the `/proc/net` socket-table lookup, when a package-name resolver is installed |
| `//go:build android && cmfa` adds | `dns/patch_android.go` | `dns.UpdateSystemDNS(addrs []string)`, so the phone's resolvers are used |
| `//go:build android && cmfa` sets | `hub/route/patch_android.go` | `route.SetEmbedMode(true)`: controller read endpoints stay alive and reloads go in-process |

Package names get back to mihomo through `process.DefaultPackageNameResolver`,
which the bridge installs and Kotlin answers with
`ConnectivityManager.getConnectionOwnerUid`.

## Layout

```
core/                    shared Go; no mihomo, ever
  engine/                EngineDriver interface, controller client
  runtimeinfo/           runtime.json
cmd/                     module: Windows binaries (no mihomo)
  vane-core/             the core process: routing, API, monitoring, sync
  vane-service/          elevated service for TUN, installed once
  vane/                  CLI, and `vane mcp`
  android-bridge/        module of its own: the only mihomo importer
desktop/                 Tauri v2 + React (Phase 1B)
android/                 Kotlin + Compose (Phase 3)
resources/               downloaded engine and rule data (ignored) + manifest
scripts/                 env.ps1, fetch-core.ps1, builds
docs/                    this plan and later notes
```

## Building

```powershell
. .\scripts\env.ps1      # puts E:\tools\go\bin and %USERPROFILE%\.cargo\bin on PATH
.\scripts\fetch-core.ps1 # engine + rule data, verified against the manifest

cd core; go test ./...    # no cgo needed
cd cmd;  go build ./...   # Windows binaries
```

`go test -race` needs cgo; `scripts/env.ps1` adds `E:\tools\w64devkit\bin` so a
MinGW GCC can serve, and `CGO_ENABLED=0` is the fast default.
