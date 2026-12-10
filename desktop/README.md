# desktop

The Windows client: a Tauri v2 (Rust) shell paired with a React 19 + TypeScript + Tailwind CSS v4 frontend, communicating with `vane-core` over the loopback HTTP/WebSocket API.

## Layout

| Path | Role |
| --- | --- |
| `src-tauri/` | Thin Rust shell: single-instance lock, tray icon & popover, global hotkeys, Win32 `WM_QUERYENDSESSION` proxy cleanup, window state persistence, and `vane-core` lifecycle supervision. |
| `src/api/` | Frozen API contract (`types.ts`, verified by `core/api/contract_test.go`) and HTTP/WS client (`client.ts`). |
| `src/store/` | Zustand stores (`stores.ts`) for snapshots, 1 Hz ticks, toast queue, and persisted UI preferences. |
| `src/styles/` | Design tokens and themes (`theme.css`: light & dark surfaces, tabular numerals, 1px borders). |
| `src/components/` | Shared UI primitives, alert/approval bars, region flags, and `Ctrl+K` command palette. |
| `src/pages/` | Unified 4-tab workspace views: `ProxiesPage`, `ProvidersPage`, `ActivityPage`, `SettingsPage`, plus slide-over `RoutesPage`. |
| `src/windows/` | Main window shell (`MainWindow.tsx`) and compact tray popover (`TrayPanel.tsx`). |

## Visual Language

**Dense, quiet, tool-shaped** (Linear / OrbStack neutral surfaces with restrained emerald accent `#059669` / `#10B981`, tabular numerals, no decorative bloat).

## Development & Checks

```powershell
# From repo root, put toolchains on PATH first:
. .\scripts\env.ps1

# Frontend typecheck, lint, unit tests, and production bundle
cd desktop
pnpm typecheck
pnpm lint
pnpm test
pnpm build

# Rust shell unit tests
cd src-tauri
cargo test --lib
```

To produce a release Windows bundle, run `scripts/build-win.ps1 -Release` from the repository root.