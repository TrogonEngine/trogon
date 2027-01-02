# Fonts

[Shaped text](../shape) falls back from Inter to Noto Sans Arabic, Noto Sans Hebrew and Noto Sans Devanagari. All five fonts use [SIL OFL 1.1](OFL.txt).

| File | Source | Version | SHA-256 |
|---|---|---|---|
| `Inter-Regular.ttf` | `github.com/trogonengine/ui` v0.1.56-0.20261211114805-680fdff770e7, `internal/render/fonts` | 4.001 | `40d692fce188e4471e2b3cba937be967878f631ad3ebbbdcd587687c7ebe0c82` |
| `Inter-Bold.ttf` | as above | 4.001 | `288316099b1e0a47a4716d159098005eef7c0066921f34e3200393dbdb01947f` |
| `NotoSansArabic.ttf` | Fedora 44 `google-noto-sans-arabic-vf-fonts-20251201-2`, `NotoSansArabic[wght].ttf` | 2.013 | `3fae4d7239d1faa55b234bda8091019a5251ff79df40d5e29367d84bed2a8138` |
| `NotoSansHebrew.ttf` | Fedora 44 `google-noto-sans-hebrew-vf-fonts-20251201-2`, `NotoSansHebrew[wght].ttf` | 3.001 | `9d81d81ad592644487b03843da73a87b99cd28a2c4da4a096e1db8fbd14fda61` |
| `NotoSansDevanagari.ttf` | Fedora 44 `google-noto-sans-devanagari-vf-fonts-20251201-2`, `NotoSansDevanagari[wght].ttf` | 2.006 | `ffb0d05ef3d8e6d0c3d7c9380099127b003854242c11d0751b6a2e85e1f8f1b5` |

Set `wght` to 400 or 700 in both shaper and rasterizer. The Hebrew font defaults to Light.
