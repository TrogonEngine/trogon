# Upstream review calendar

Current milestone: M3

M3.2 [X11 locked pointer at fractional scale](x11-scaled-lock.md) reproduced in the game and a standalone app. Filed with approval on 2026-12-12 as [gogpu#623](https://github.com/gogpu/gogpu/issues/623) after reviewing [CONTRIBUTING](https://github.com/gogpu/gogpu/blob/v0.56.0/CONTRIBUTING.md) and the MIT licence.

M3.2 [GNOME XWayland startup](gnome-xwayland.md) reproduced in two game launches and a standalone app. Filed with approval on 2026-12-12 as [gogpu#622](https://github.com/gogpu/gogpu/issues/622) after reviewing [CONTRIBUTING](https://github.com/gogpu/gogpu/blob/v0.56.0/CONTRIBUTING.md) and the MIT licence.

The 0021 caret probe reproduced collapsed selections with RTL clusters. Filed 2026-12-12 with approval as [ui#286](https://github.com/gogpu/ui/issues/286) after checking the [contributing policy](https://github.com/gogpu/ui/blob/680fdff770e7/CONTRIBUTING.md), roadmap and MIT licence. [Draft fix ui#287](https://github.com/gogpu/ui/pull/287) on 2026-12-12 preserves logical advances for descending, mixed and shared clusters. Both canvas paths failed the new test before the fix. On Linux amd64 Go 1.25.8, the UI build, full CGO-free suite, focused race tests and golangci-lint 2.12.2 passed. In a temporary modfile using [2205b0d](https://github.com/TrogonEngine/ui/commit/2205b0d3443e78fb4a7e354b8bb58a69dc848f0d), the Noto Sans Arabic probe measured the first selection at 3.328125 px instead of zero and total width stayed 74.5625 px. Directional visual movement remains open. The God3 module pin is unchanged.

M4a.7 and M4b.8 [shaped, bidirectional text](shaped-text.md) is carried locally in `plugins/text/shape` since 2026-12-12. Pins are unchanged. The note proposes four upstream steps after U8. Nothing has been filed, and filing needs approval.

M4b.8 [window device BC reproduction](window-bc.md) on RTX 3070 Ti. Existing [gogpu PR 510](https://github.com/gogpu/gogpu/pull/510) covers the request.

M4a.9 [window device without multi-draw indirect](window-multidraw.md), same cause, found 2026-12-12 on RTX 3070 Ti. The windowed game cannot cull store bottles by meshlet. [gogpu PR 510](https://github.com/gogpu/gogpu/pull/510) covers it. The note proposes asking for optional rather than required features. Nothing filed, and commenting needs approval.

During M4a.8 the README example crashed on gogpu v0.56.0. [Minimal reproduction](start-animation.md), approved and filed 2026-12-11 as [gogpu#621](https://github.com/gogpu/gogpu/issues/621) after checking [CONTRIBUTING](https://github.com/gogpu/gogpu/blob/v0.56.0/CONTRIBUTING.md) and the MIT licence. Acquire the animation token on the first update until resolved.

Roadmap and scope. These are provisional planning dates, assuming a 2026-12-14 start and five working days per week. Reforecast at M3.1 and each milestone opening. Dates refer to the first integration or investigation. Split follow-up work has its own row. Deferred work has no deadline.

Run `go run ./tools/upstream` from the repository root. The check is local. Change planned to draft when a reproduction exists, then record owner approval before filing. At filing record the policy and licence reviewed, with the issue link, and change state to filed. Use carried for a fork patch and done after verifying the upstream release. A warning never authorizes filing or changing pins. Every upstream issue and PR ends with the single line `Written with AI-assisted tools.`

| Item | Package | State | Need | Draft | Approved | Filed | Policy, licence and link |
|---|---|---|---|---|---|---|---|
| U0 | M3.1 | filed | 2026-12-14 | 2026-12-11 | 2026-12-11 | 2026-12-11 | [Reproduction](U0-ui-tag.md), [CONTRIBUTING](https://github.com/gogpu/ui/blob/680fdff770e7/CONTRIBUTING.md), MIT, [ui#285](https://github.com/gogpu/ui/issues/285) |
| U19 | M3.2 | draft | 2026-12-21 | 2026-12-12 | - | - | [X11 reproduction](U19-key-labels.md), already proposed in [gogpu#556](https://github.com/gogpu/gogpu/pull/556) and [#557](https://github.com/gogpu/gogpu/pull/557). No duplicate filed. |
| U24 | M3.2 | planned | 2026-12-21 | - | - | - | - |
| U8 | M3.9 | filed | 2027-01-11 | 2026-12-12 | 2026-12-12 | 2026-12-12 | [Reproduction](U8-measure.md), [CONTRIBUTING](https://github.com/gogpu/gg/blob/v0.52.9/CONTRIBUTING.md), MIT, [gg#577](https://github.com/gogpu/gg/issues/577) |
| U1 | M3.10 | planned | 2027-01-18 | - | - | - | - |
| U2 | M3.10 | planned | 2027-01-18 | - | - | - | - |
| U3 | M3.10 | planned | 2027-01-18 | - | - | - | - |
| U5 | M3.10 | planned | 2027-01-18 | - | - | - | - |
| U9 | M3.10 | planned | 2027-01-18 | - | - | - | - |
| U10 | M3.10 | planned | 2027-01-18 | - | - | - | - |
| U12 | M3.10 | planned | 2027-01-18 | - | - | - | - |
| U16 | M3.10 | planned | 2027-01-18 | - | - | - | - |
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
| U5-fix | M7.2 | planned | 2027-10-25 | - | - | - | - |
| U22-budget | M7.2 | planned | 2027-10-25 | - | - | - | - |
| U7c | Later | deferred | - | - | - | - | - |
| U11c | Later | deferred | - | - | - | - | - |
| U18 | Later | deferred | - | - | - | - | - |

## S0 issues for gogpu/wgpu

Five issues found in the S0 spikes, written ready to paste into
<https://github.com/gogpu/wgpu/issues/new>. Each file is one issue: the
first line is the title, the rest is the body. Each report
includes an inline reproduction.

| File | Backend | Matters to god3 because |
|---|---|---|
| [1-metal-blockptr-leak.md](1-metal-blockptr-leak.md) | Metal | We carry the patch (`tools/forks/wgpu`) until upstream ships it |
| [2-metal-default-limits.md](2-metal-default-limits.md) | Metal | Known failure in the feature matrix |
| [3-metal-fragment-storage-buffer.md](3-metal-fragment-storage-buffer.md) | Metal | Renderer rule: storage bindings visible to vertex and fragment |
| [4-vulkan-device-release.md](4-vulkan-device-release.md) | Vulkan | Forced device-loss recovery (M1) |
| [5-leak-log-ignores-setlogger.md](5-leak-log-ignores-setlogger.md) | All | Log noise outside our logger |

When one is filed, record its URL here. When a fix ships,
`tools/forks/patchstatus.sh` reports the fork patch as UPSTREAM (issue 1),
and the spike's feature matrix passes the test on Metal that it used to
fail (issues 2 and 3).

## Vulkan instance lifetime on Linux

[wgpu#501](https://github.com/gogpu/wgpu/issues/501) was filed on 2026-12-12
under the owner's permission to report reproduced issues. The public report
includes only a standalone instance and adapter loop, the driver comparison
and the AI disclosure. The pinned library has an
[MIT licence](https://github.com/gogpu/wgpu/blob/v0.35.6/LICENSE) and
[reporting guidelines](https://github.com/gogpu/wgpu/blob/v0.35.6/CONTRIBUTING.md).

On wgpu v0.35.6 and NVIDIA 620.85.02, the 19th RequestAdapter failed in
the same process even after releasing every adapter and instance. The
same binary completed all 32 cycles on lavapipe. Run Vulkan test groups
in fresh processes to distinguish this failure from pixel mismatches.
The cause remains open.

On the RTX 3070 Ti, four comparisons still exceeded the tolerance after
isolating processes. Both 9c92b39 and 50cd6ac gave the same counts and
SSIM. The corresponding Vulkan tests passed on lavapipe. No threshold
or reference image was changed.

| Reference | Pixels over 8 (limit 36) | SSIM (minimum 0.990) |
|---|---:|---:|
| m2-room-probe | 72 | 0.99733 |
| m2-room-noprobe | 79 | 0.99865 |
| m3-gi | 137 | 0.99458 |
| m2-error-fixed | 62 | 0.98352 |
