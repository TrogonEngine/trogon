# Fonts

Third-party fonts, all under the [SIL Open Font License 1.1](OFL.txt). The shaped text path in `plugins/text/shape` uses them as one fallback chain: Inter, then Noto Sans Arabic, then Noto Sans Hebrew. The rest of the UI still draws through gogpu/ui's own embedded Inter.

| File | Source | Version | SHA-256 |
|---|---|---|---|
| `Inter-Regular.ttf` | `github.com/gogpu/ui` v0.1.56-0.20261211114805-680fdff770e7, `internal/render/fonts` | 4.001 | `40d692fce188e4471e2b3cba937be967878f631ad3ebbbdcd587687c7ebe0c82` |
| `Inter-Bold.ttf` | as above | 4.001 | `288316099b1e0a47a4716d159098005eef7c0066921f34e3200393dbdb01947f` |
| `NotoSansArabic.ttf` | Fedora 44 `google-noto-sans-arabic-vf-fonts-20251201-2`, `NotoSansArabic[wght].ttf` | 2.013 | `3fae4d7239d1faa55b234bda8091019a5251ff79df40d5e29367d84bed2a8138` |
| `NotoSansHebrew.ttf` | Fedora 44 `google-noto-sans-hebrew-vf-fonts-20251201-2`, `NotoSansHebrew[wght].ttf` | 3.001 | `9d81d81ad592644487b03843da73a87b99cd28a2c4da4a096e1db8fbd14fda61` |

The two Noto files are variable fonts. The shaper and the rasterizer both set `wght` to 400 or 700, because the Hebrew file's default instance is Light.

The blueprint plans an `assets/LICENCES.json` listing every third-party file (§16.5). It does not exist yet; add these four files when it does.
