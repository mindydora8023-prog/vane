# android

The Android client: Kotlin and Jetpack Compose, `arm64-v8a` only.

**Not started yet.** This appears in Phase 3, after the Windows side works and
the local API is settled, since the phone speaks the same API.

What belongs here, when it is built:

| | |
| --- | --- |
| `app/src/main/kotlin/dev/vane/vpn/` | `VaneVpnService` in its own `:vpn` process: the TUN descriptor, per-app rules, the excluded-apps list, a tile, a foreground notification with live throughput |
| `app/src/main/kotlin/dev/vane/data/` | the same HTTP + WebSocket client the Windows UI uses, plus the Binder channel to `:vpn` for the API address and token |
| `app/src/main/kotlin/dev/vane/ui/` | the Linear-style theme, value-for-value with `desktop/src/styles/`, and the adaptive screens |
| `app/libs/bridge.aar` | built by CI from `cmd/android-bridge`; ignored by git |

## Foldable layout, once, so it is not re-litigated

The Xiaomi 18 Fold gives three cases, and they are the only ones that matter:

| Case | Logical size | Layout |
| --- | --- | --- |
| Outer, folded | 425 × 623 | bottom tab bar, one column of dense cards, node picking in a modal sheet |
| Inner, unfolded | 860 × 608 | navigation rail plus list-detail: routes on the left, the selected route's candidates on the right |
| Inner, rotated | 608 × 860 | same rail and two panes, stacked allowance above the detail |

Do not design for a size that is not in that table. "Display size" in Android
settings moves the DPR and the logical width, so leave a margin either side of
each breakpoint.

## Excluded apps are not per-app rules

Two different things share this vocabulary and must not be conflated:

- A **per-app rule** sends one app's traffic to a route group. On Android 10 and
  later it works because the VPN service can ask the system which app owns a
  connection.
- The **excluded-apps list** (`addDisallowedApplication`) keeps an app out of the
  VPN entirely, so no rule ever sees it. A change applies at the next
  connection, and the UI says so.

`docs/PLAN.md` and the routing screens must keep the distinction in their
wording.
