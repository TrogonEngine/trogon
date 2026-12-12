# Upstream roadmap

These planned changes track the [upstream review calendar](../upstream/README.md).

| Item | Repo | Change | Size | Work package |
|---|---|---|---|---|
| U0 | `ui` | Tag `main` on the pinned set | S | M3.1 |
| U3 | `ui` | `gpuview` follows layout size and scale; origin fix; texture contract documented | S | M3.10 (closes the S0 UI check) |
| U1 | `ui` | Embeddable renderer: draw in the host's frame, over existing content, into a texture view | M | M3.10 |
| U2 | `ui` | Event handling reports whether a widget consumed the event; "focus is in a text input" query | S | M3.10 |
| U8 | `gg` | `text.Measure` uses the installed shaper | S | M3.9 |
| U9 | `ui` | Text layout from real metrics, then wrapping | M + M | M3.10 |
| U10 | `ui` | Theme family, editor fallback and game fallback | S–M | M3.10, M4a.16, M6.4 |
| U12 | `ui` | Directional focus and focus scopes | M | M3.10 (keyboard), M6.5 (gamepad) |
| U16 | `ui` | Injectable clock | S | M3.10 |
| U5 | `gg` | Stop re-parsing font tables and outlines each frame | M | Measured M3.10; fixed M7.2 |
| U11a | `ui` | Resizable docking zones; `splitview` #275 | S | M4a.4 |
| U14a | `ui` | Menu items fire their shortcut | S | M4a.4 |
| U6 | `ui` | `treeview` flatten cache and #276 | S | M4a.6, only if `treeview` is used |
| U13a, U13b | `ui` | Drag-end and commit callbacks; number field | S; M | M4a.7 |
| U14b | `ui` | Undo inside a focused text field | S | M4a.7 |
| U7a | `ui` | `textfield` IME composition | M | M4a.7 |
| U7b | `gogpu` | Wayland `text-input-v3` IME | M | M4a.7 |
| U7c | `gogpu` | X11 XIM IME | L | Owner decision (§14) |
| U11b | `ui` | Dock layout save and restore | M | M4b.7 |
| U15 | `ui` | `dnd` wired into the window | M | M4b.3 |
| U13c | `ui` | Colour picker | M | M4b.3 |
| U11c | `ui` | Drag-to-dock | L | M4b or after v1.0 |
| U18 | `ui` | Accessibility tree and adapters | M, then L per OS | Not scheduled (recorded gap) |
| U19 | `gogpu` | Key labels: the character a physical key gives in the current layout (`KeyLabel`), and a layout-change event | S–M | M3.2 (planned), M4a.16 (shortcuts), M6.5 (game) |
| U24 | `gogpu` | Cursor warp or confine, only if neither exists, for mouse look when the pointer lock is refused | S | M3.2 |
| U20 | `gogpu` | Monitor list (name, bounds, work area, scale, refresh rate), fullscreen on a chosen monitor, window position | M | M4a.16 (restore), M6.8 (game) |
| U21 | `gogpu` | Present modes (FIFO, mailbox, immediate) and the monitor's refresh rate | S–M | M6.8 |
| U22 | `wgpu` | The device's memory budget and use, only if not reported | S | M4b.8, M7.2 |
| U23 | `wgpu` | Saving and loading pipeline-cache data, only if not supported | S–M | M6.7 |
