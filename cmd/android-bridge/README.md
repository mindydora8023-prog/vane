# android-bridge

The one Vane module that links **mihomo** into the app, and the only place an
`embedded` engine driver lives.

## Why it is its own module

`core/` and `cmd/` must build on a Windows machine with nothing but the Go
toolchain: no mihomo, no cgo, no Android NDK. mihomo is a large dependency tree
with its own Go version floor, and putting it in the same module as the Windows
binaries would tie them to it. So this directory is a separate module with its
own `go.mod`, and it is the only place `github.com/metacubex/mihomo` appears.

`core/engine/driver_test.go` enforces that from the other side: it fails the
core's test suite if an mihomo import or a mihomo `require` appears there.

## What the Kotlin side sees

Exactly six exported functions and two callback interfaces, so no Go struct or
slice crosses the language boundary:

| Export | Purpose |
| --- | --- |
| `Init(dataDir string)` | open the store, build the app object; called once from `Application.onCreate` |
| `StartVPN(tunFd int, protect func(int) bool) error` | hand the VpnService's TUN descriptor to the embedded engine, which starts mihomo with it |
| `StopVPN()` | stop the engine, close the TUN |
| `UpdateNetworks(interfaces string)` | tell mihomo which interfaces are up, so devnet and the outbound binding follow the phone |
| `APIEndpoint() string` / `APIToken() string` | where Vane's local API is, and the token it wants |

The Compose UI then speaks the same HTTP + WebSocket API as the Windows UI, so
screens, contracts and tests are shared rather than reimplemented.

Package-name resolution (for `PROCESS-NAME` rules on Android) goes the other
way: mihomo asks a resolver function that this module installs into
`process.DefaultPackageNameResolver`, and Kotlin answers it with
`ConnectivityManager.getConnectionOwnerUid`.

## Build tags, verified against mihomo v1.19.33

Build with:

```sh
go build -buildmode=c-archive -tags "with_gvisor,cmfa" ...
```

`cmfa` is what makes upstream mihomo usable when embedded, with **no patches**:

- `listener/sing_tun/server_android.go` is `//go:build android && !cmfa`, so the
  package-manager path that reads `/data/system/packages.list` is left out and
  `server_notandroid.go` is used instead.
- `tunnel/tunnel.go` skips the `/proc/net` socket-table lookup when
  `process.DefaultPackageNameResolver` is set, which this module sets.
- `dns/patch_android.go` enables `dns.UpdateSystemDNS(addrs []string)`, so the
  phone's resolvers can be passed in as the VPN comes up.
- `hub/route/patch_android.go` calls `route.SetEmbedMode(true)`, which keeps
  the controller's read endpoints (`/proxies`, `/connections`, `/logs`, delay
  tests) alive while reloads happen in-process through
  `executor.ParseWithBytes` + `executor.ApplyConfig`.

## Binding: gomobile first, c-shared as the fallback

Phase 3 binds with `gomobile bind`. If `gomobile` and the current Go/mihomo
toolchain conflict, do not fight it: switch to
`go build -buildmode=c-shared` plus a thin JNI wrapper in Kotlin. The six
exports above are already shaped for that, so the switch costs a wrapper, not a
redesign.
