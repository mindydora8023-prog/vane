# desktop

The Windows client: a Tauri v2 shell and a React + TypeScript UI.

**Not started yet.** This appears in Phase 1B, after Phase 1A freezes the local
API and the TypeScript types generated from it. Building the screens first
would mean designing against a contract that is still moving.

What belongs here, when it is built:

| | |
| --- | --- |
| `src-tauri/` | the thin Rust shell: main window, tray popover, single instance, starting `vane-core` |
| `src/api/` | the generated client and WebSocket binding, from Phase 1A's types |
| `src/styles/` | design tokens: Linear-style cold neutral greys, one light and one dark theme, 1px borders, tabular numerals |
| `src/components/` | status light, route row, provider card, sparkline, conflict dialog |
| `src/pages/` | Overview, Activity, Providers, Routes, Settings |

The visual language, once, so it is not re-litigated later: **dense, quiet,
tools-shaped.** No magazine headlines, no decorative world map on the first
screen. The first screen is a high-density board of the current state: the
provider allowances, every route group's exit and health, and a compact
throughput curve. Interaction skeleton: a segmented tab bar in the title bar
plus a tray popover card. Exit locations still show as text badges
(`HK · probed`) rather than as a map.
