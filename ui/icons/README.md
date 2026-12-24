# Editor icons

The owner supplied 24-unit SVGs in `god3-ui-icons.zip` on 2026-12-12. [svgicon.go](../svgicon.go) embeds them and `TestIcons` checks rendering.

`trogon-logo.svg` is the bird from the project's brand files. The rasteriser keeps one layer per colour, so repeated colours differ by one step to stay in paint order. The icons for Studio's views, widgets and status (`button`, `check`, `chevron-right`, `copy`, `expand`, `eye`, `eye-off`, `flag`, `grid`, `group`, `help`, `lock`, `lock-open`, `loop`, `meter`, `minus`, `mute`, `next`, `panel`, `pause`, `person`, `previous`, `refresh`, `save`, `screen`, `side-panel`, `sound`, `speech`, `step`, `stop`, `terrain`, `text`, `tile`, `trash`, `warning`) were drawn for this repository on the same grid.

Keep the [Lucide (ISC) and Feather (MIT) notices](LICENSE). Verify each icon’s provenance before release.
