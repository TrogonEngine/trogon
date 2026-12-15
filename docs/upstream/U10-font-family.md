# Theme font family and fallback (U10, local carry)

TrogonEngine/ui branch `feat/u10-font-family` carries two commits on top of the merged U1, U2, U3, U9, U12 and U16, because it builds on U9's text measuring. Filing it upstream needs U9 first.

## Problem

Nothing read `theme.Typography.FontFamily`. Every painter drew with the embedded Inter Regular or Bold, and a character Inter lacks showed as a missing glyph.

## Patch

- 2bac02d: the font registry kept stale answers after a better face was registered.
- 16c29e2: text is measured and painted in the theme's family, with regular or bold and upright or italic. `Typography.FontFallback` lists the families to try, in order, for characters the first one lacks. Layout and both canvases split text with the same code, so they agree on every glyph's face. The direct canvas also paints a custom shaper's glyphs now, which closes the gap U9 left.

`render.RegisterFontFamily` and the gg shaper are process-wide. The family and fallback belong to the theme, so an editor and a game UI can each set their own through `app.WithTheme` or a `ThemeScope`. Without a family, or with one that is not registered, text stays in Inter, and offscreen renders were identical to before.

`render.MeasureText` and `render.WrapText` take the context first.

## Limits

Medium, semibold and variable axes are not selected. Runs in different faces are not reordered for mixed-direction text. Inter is not an automatic last fallback. Register fonts before the first frame.

## Tests

Patch coverage is 362 of 366 lines. The editor tests and Waterworks editor and game tests pass unmodified. The GPU path has no test of its own.
