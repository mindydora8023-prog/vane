# Phase 5C — the phone's own tailnet

What this phase adds, why it is built this way, and what to do when it does not work.

## The decision that shapes everything

The tailnet is **an outbound inside the engine**, not a second VPN.

An Android app can only hold one `VpnService` at a time, and Vane already holds it. A second
VPN would mean either a second interface fighting for the routing table or a proxy app
nothing routes to. mihomo already has a `tailscale` outbound: `tsnet` runs inside the
engine's process, dials through a userspace netstack, and hands back TCP and UDP
connections like any other proxy. That is the shape that coexists with the proxy by
construction - one TUN, one routing table, one DNS configuration, and one more place a
matching connection can go.

Consequences worth knowing before changing any of it:

- Traffic to the tailnet is **routed by rule**, so the rules are what make the switch do
  anything. Removing them disables the feature without touching the client.
- The client's own control connection and DERP traffic go out through mihomo's dialer,
  which calls the platform's `protect()` hook. They leave the phone on the underlying
  network instead of re-entering the tunnel, which is the loop that would take networking
  down.
- Because it is an outbound, turning it off has to *close* it. mihomo's config reload
  replaces its proxy table without closing the proxies it drops, and a `tsnet` server that
  is merely forgotten keeps its control connection: the node stays online in the tailnet
  with nothing on the phone using it. See "Teardown" below.

## Build tags

`with_gvisor` is what compiles the outbound in; `no_tailscale` is what compiles it out.
Both are properties of the engine build, not of this phase:

```text
cmd/android-bridge   -tags "with_gvisor,cmfa"     tailscale present
resources/bin/mihomo (desktop)                     tailscale absent
```

The library Vane already shipped carries `tsnet` (grep the `.so` for `tsnet`: the symbol
strings are there), so enabling this feature costs **no APK size and no build time**. What
Phase 5C adds is configuration, not code in the engine.

`cmfa` matters for one more reason: it makes mihomo accept a `state-dir` outside its own
home directory, which is what lets the app keep tsnet's state under its own files
directory.

## What the compiler writes, and only when

Only when all three hold: the platform is Android, the switch is on, and a key is stored.
Otherwise the config has no tailscale outbound, no tailnet rules and no `tailscale://`
resolver - a phone with the switch on but no key compiles a working proxy config, and the
settings page says why.

```yaml
proxies:
  - name: vane-tailnet
    type: tailscale
    hostname: xiao18-fold
    auth-key: tskey-auth-…          # the only place the plaintext exists outside memory
    state-dir: <files>/data/tailscale
    udp: true
dns:
  nameserver-policy:
    +.ts.net: [tailscale://vane-tailnet]
  fake-ip-filter: [ …, +.ts.net ]
rules:                              # head, after per-app rules
  - DOMAIN-SUFFIX,ts.net,vane-tailnet
  - IP-CIDR,100.64.0.0/10,vane-tailnet,no-resolve
  - IP-CIDR6,fd7a:115c:a1e0::/48,vane-tailnet,no-resolve
```

Three details that are load-bearing:

1. **Order.** `100.64.0.0/10` is Tailscale's range *and* the carrier-grade NAT range, so
   the LAN rules claim it too. The tailnet rules go before them, and the LAN rule for that
   prefix is dropped while the tailnet owns it - otherwise the DIRECT rule wins and every
   tailnet address is sent around the tunnel.
2. **`fake-ip-filter`.** A MagicDNS name that got a fake address stays broken until the
   cache is dropped, which outlives a restart.
3. **`udp: true`.** A tailnet carries DNS and QUIC; without it those connections fail
   while TCP appears to work.

## Credential handling

| Where | What |
| --- | --- |
| `local.json` | switch, hostname, suffix, and a boolean `credentialStored`. Never the key |
| `<files>/data/tailscale-authkey.bin` | the key, sealed by the Android Keystore (`:vpn` process), mode 0600 |
| `<files>/data/tailscale/` | tsnet's node key and profile |
| `/v1/snapshot` | the summary: no credential field exists |
| `/v1/tailnet` | the view: `credentialStored` is a boolean |
| engine errors | the key is replaced with `tskey-***` before the string is stored |

`local.json` is the one file the sync layer does not read, which is the whole guarantee that
this never reaches the Windows machine or WebDAV.

The key is typed in the UI process and crosses the loopback API once. It is sealed inside
`:vpn` and is never read back by the UI - `GET /v1/tailnet` has no field that could carry
it, which is a property of the type rather than a rule a handler could forget.

## Persistence and trust

`<files>/data/tailscale` is created once and reused:

- switching the VPN off and on reuses it, so the node stays the same device;
- `adb install -r` keeps it, because app data is not touched;
- **uninstalling or clearing app data removes it**, and the next enrolment is a new node.

Two actions, deliberately different:

- **清除凭据** removes the sealed key only. Re-entering a key re-enrols the *same* node.
- **重置节点身份** removes the key and the state directory. The next enrolment is a new
  node; the old one stays in the admin console's machine list, because nothing on the phone
  can delete it there.

## Teardown

A change cannot always restart the engine: stopping it closes the TUN descriptor the
`VpnService` owns, and the new engine would be handed a dead device. So:

- **VPN off** → the core restarts the engine, which closes the old `tsnet` server properly.
- **VPN on** → the core reloads in place and answers `needsTunnelRebuild: true`; the
  service re-establishes the tunnel, which gives the new engine a fresh descriptor and
  closes the old engine with it.

A reload alone would leave the old client connected, which is exactly the zombie node the
switch is meant to avoid.

## Status

`GET /v1/tailnet` asks MagicDNS for `<hostname>.<suffix>` through the engine's own resolver
(`/dns/query`). That is a slow request by nature - the first one starts the client - so it
is separate from the snapshot. A `100.x` answer is evidence in the strongest available
sense: the name resolved and the resolver that resolved it is the tailnet's own.

| `status` | Meaning |
| --- | --- |
| `off` | switch off (or never configured) |
| `waiting-credential` | switched on, no key stored |
| `no-suffix` | switched on and enrolled, but no tailnet suffix to look the node up under |
| `engine-stopped` | configured, no engine to run it in |
| `running` | MagicDNS answered with this node's address |
| `error` | the lookup failed; the message says why |
| `unsupported` | not Android |

## Tests

- `core/routes/tailnet_test.go` — Windows never sees the outbound (and the real
  `mihomo -t` still passes); Android gets the proxy, the rules in the right order, the DNS
  policy and the fake-IP filter; a switch with no key compiles nothing.
- `core/app/tailnet_test.go` — the key is sealed on disk, absent from `local.json`, from
  the snapshot and from the status view; an engine error that contains it is scrubbed; the
  state directory is persistent; clear and reset do different things.
- `core/tailnet/tailnet_test.go` — the store itself: what it refuses and what it writes.
- `core/api/tailnet_test.go` — the endpoints, and the bytes that actually go out.
- `cmd/android-bridge/tailnet_test.go` — the compiled document through mihomo's real
  parser (`executor.ParseWithBytes`, the same loader `mihomo -t` runs), with
  `-tags with_gvisor,cmfa`.

## When it does not come up

1. **`waiting-credential`** — the key was refused at the door (a paste that is not
   `tskey-…`). The message says which.
2. **`error: 查询 … 失败`** — the tailnet is not reachable from this network. Check that the
   node is authorised in the admin console; the control connection is direct (not through the
   proxy), so a network that blocks outbound 443 fails here while the proxy still works.
3. **`error: MagicDNS 没有返回 …`** — the node connected but MagicDNS is off for the
   tailnet, or the suffix typed on the page is not this tailnet's.
4. **A second node in the console** — the state directory was cleared (uninstall, "clear
   data", 重置节点身份). Delete the old entry; the new one is the phone.
