# Upstream review calendar

Current milestone: M3

Run `go run ./tools/upstream` locally. Dates are provisional. Draft a reproduction, record owner approval before filing, then log the policy, license and URL. Mark fork patches carried until verified upstream. Warnings grant no permission to file or change pins. End upstream issues and PRs with `Written with AI-assisted tools.`

## Reproductions

On 2026-12-16 the animation and pointer scale reports were closed, the XWayland report was still open, and the UI team had merged the caret fix.

- Approved GoGPU reports under [MIT and contribution rules](https://github.com/gogpu/gogpu/blob/v0.56.0/CONTRIBUTING.md). [Animation startup](start-animation.md) [#621](https://github.com/gogpu/gogpu/issues/621) on Dec 11, 2026. [XWayland](gnome-xwayland.md) [#622](https://github.com/gogpu/gogpu/issues/622) and [fractional pointer scale](x11-scaled-lock.md) [#623](https://github.com/gogpu/gogpu/issues/623) on Dec 12.
- RTL caret selection [ui#286](https://github.com/gogpu/ui/issues/286) and [fix #287](https://github.com/gogpu/ui/pull/287), approved Dec 12 under [UI policy](https://github.com/gogpu/ui/blob/680fdff770e7/CONTRIBUTING.md) and MIT. [2205b0d](https://github.com/TrogonEngine/ui/commit/2205b0d3443e78fb4a7e354b8bb58a69dc848f0d) restored the first selection to 3.328125 px. Visual movement remains open. [Bidirectional text](shaped-text.md) stays local.
- [BC textures](window-bc.md) and [multi-draw indirect](window-multidraw.md) on RTX 3070 Ti are covered by [gogpu#510](https://github.com/gogpu/gogpu/pull/510).

| Item | Package | State | Need | Draft | Approved | Filed | Policy, licence and link |
|---|---|---|---|---|---|---|---|
| U0 | M3.1 | done | 2026-12-14 | 2026-12-11 | 2026-12-11 | 2026-12-11 | [Verified with ui v0.1.56](U0-ui-tag.md), [CONTRIBUTING](https://github.com/gogpu/ui/blob/680fdff770e7/CONTRIBUTING.md), MIT, [ui#285](https://github.com/gogpu/ui/issues/285) |
| U19 | M3.2 | carried | 2026-12-21 | 2026-12-12 | - | - | [Key labels in the platform fork](U19-key-labels.md). See [gogpu#556](https://github.com/gogpu/gogpu/pull/556) and [#557](https://github.com/gogpu/gogpu/pull/557). No duplicate filed. |
| U24 | M3.2 | done | 2026-12-21 | - | - | - | Warp and confine already exist on Windows, X11, Wayland (pointer constraints) and macOS. TrogonEngine/platform e6613d8 corrects the stale Wayland note in `SetCursorMode`. |
| U8 | M3.9 | filed | 2027-01-11 | 2026-12-12 | 2026-12-12 | 2026-12-12 | [Reproduction](U8-measure.md), [CONTRIBUTING](https://github.com/gogpu/gg/blob/v0.52.9/CONTRIBUTING.md), MIT, [gg#577](https://github.com/gogpu/gg/issues/577) |
| U1 | M3.10 | carried | 2027-01-18 | 2026-12-14 | - | - | [Local carry](U1-embeddable-renderer.md) |
| U2 | M3.10 | carried | 2027-01-18 | 2026-12-14 | - | - | [Local carry](U16-U2-clock-events.md) |
| U3 | M3.10 | carried | 2027-01-18 | 2026-12-14 | - | - | [Local carry](U3-gpuview-size.md) |
| U5 | M3.10 | done | 2027-01-18 | - | - | - | [Measured](U5-font-work.md) |
| U9 | M3.10 | carried | 2027-01-18 | 2026-12-14 | - | - | [Local carry](U9-text-metrics.md) |
| U10 | M3.10 | carried | 2027-01-18 | 2026-12-14 | - | - | [Local carry](U10-font-family.md) |
| U12 | M3.10 | carried | 2027-01-18 | 2026-12-14 | - | - | [Local carry](U12-directional-focus.md) |
| U16 | M3.10 | carried | 2027-01-18 | 2026-12-14 | - | - | [Local carry](U16-U2-clock-events.md) |
| U11a | M4a.4 | carried | 2027-03-15 | 2026-12-12 | - | - | [Local carry](U11a-splitview.md) of [ui#275](https://github.com/gogpu/ui/issues/275) |
| U14a | M4a.4 | planned | 2027-03-15 | - | - | - | - |
| U6 | M4a.6 | planned | 2027-03-29 | - | - | - | - |
| U19-editor | M4a.16 | planned | 2027-03-29 | - | - | - | - |
| U20-restore | M4a.16 | planned | 2027-03-29 | - | - | - | - |
| U10-editor | M4a.16 | planned | 2027-03-29 | - | - | - | - |
| U13a | M4a.7 | filed | 2027-04-12 | 2026-12-12 | 2026-12-12 | 2026-12-12 | [Slider reproduction](U13a-slider.md), [CONTRIBUTING](https://github.com/gogpu/ui/blob/680fdff770e7/CONTRIBUTING.md), MIT, [ui#289](https://github.com/gogpu/ui/pull/289). [Text field focus loss](U13a-slider.md#text-field-focus-loss), [ui#291](https://github.com/gogpu/ui/pull/291). [Carried locally](U13a-slider.md#local-carry). |
| U13b | M4a.7 | planned | 2027-04-12 | - | - | - | - |
| U14b | M4a.7 | carried | 2027-04-12 | 2026-12-12 | - | - | [Local carry](U14b-textfield-undo.md) |
| U7a | M4a.7 | carried | 2027-04-12 | 2026-12-12 | - | - | [Integrated fork changes](U7a-textfield-ime.md) |
| U7b | M4a.7 | carried | 2027-04-12 | 2026-12-12 | - | - | [Integrated fork changes](U7b-text-input-v3.md) |
| U15 | M4b.3 | planned | 2027-05-24 | - | - | - | - |
| U13c | M4b.3 | planned | 2027-05-24 | - | - | - | - |
| U11b | M4b.7 | planned | 2027-06-14 | - | - | - | - |
| U22 | M4b.8 | draft | 2027-07-05 | 2026-12-11 | - | - | [Device query](U22-memory-budget.md) |
| U10-game | M6.4 | planned | 2027-09-06 | - | - | - | - |
| U12-pad | M6.5 | planned | 2027-09-13 | - | - | - | - |
| U19-labels | M6.5 | planned | 2027-09-13 | - | - | - | - |
| U20 | M6.8 | planned | 2027-09-13 | - | - | - | - |
| U21 | M6.8 | planned | 2027-09-13 | - | - | - | - |
| U23 | M6.7 | planned | 2027-09-27 | - | - | - | - |
| U5-fix | M7.2 | carried | 2027-10-25 | 2026-12-15 | - | - | [Local carry](U5-font-work.md#patch) |
| U22-budget | M7.2 | planned | 2027-10-25 | - | - | - | - |
| U7c | Later | deferred | - | - | - | - | - |
| U11c | Later | deferred | - | - | - | - | - |
| U18 | Later | deferred | - | - | - | - | - |

## wgpu reproductions

[Metal callback leak](1-metal-blockptr-leak.md) fixed in [#475](https://github.com/gogpu/wgpu/pull/475) · [Metal limits](2-metal-default-limits.md) · [Fragment storage](3-metal-fragment-storage-buffer.md) · [Device release](4-vulkan-device-release.md) · [Logging](5-leak-log-ignores-setlogger.md)

## Vulkan instance lifetime on Linux

[wgpu#501](https://github.com/gogpu/wgpu/issues/501) filed with approval on 2026-12-12 under [MIT](https://github.com/gogpu/wgpu/blob/v0.35.6/LICENSE) and [reporting guidelines](https://github.com/gogpu/wgpu/blob/v0.35.6/CONTRIBUTING.md). With wgpu v0.35.6 on NVIDIA 620.85.02, adapter request 19 failed. Lavapipe passed all 32.

Run each group in a fresh process. Four RTX 3070 Ti mismatches persisted on both 9c92b39 and 50cd6ac. Lavapipe passed with the same thresholds.

| Reference | Pixels over 8 (limit 36) | SSIM (minimum 0.990) |
|---|---:|---:|
| m2-room-probe | 72 | 0.99733 |
| m2-room-noprobe | 79 | 0.99865 |
| m3-gi | 137 | 0.99458 |
| m2-error-fixed | 62 | 0.98352 |
