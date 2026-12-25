# Changelog

## v0.1.2 - 2026-12-23

### Fixed

- fix(ci): reject version downgrades and start checks for generated PRs ([#23](https://github.com/TrogonEngine/text/pull/23))

### Changed

- Implement the font and paragraph contracts ([#24](https://github.com/TrogonEngine/text/pull/24))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.1...v0.1.2)

## v0.1.1 - 2026-12-21

### Fixed

- fix: initialize the raster cache without a package init function ([#21](https://github.com/TrogonEngine/text/pull/21))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0...v0.1.1)

## v0.1.0 - 2026-12-21

### Changed

- Register game fonts and lay out multi-line paragraphs ([#20](https://github.com/TrogonEngine/text/pull/20))
- Parse fonts once and cache shaped and rendered lines ([#19](https://github.com/TrogonEngine/text/pull/19))
- Improve emoji discovery and text shaping fallback ([#16](https://github.com/TrogonEngine/text/pull/16))
- Connect Trogon Text to the GitHub Pages guides ([#17](https://github.com/TrogonEngine/text/pull/17))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0-alpha.8...v0.1.0)

## v0.1.0-alpha.8 - 2026-12-16

### Added

- feat(shape): read CJK fonts from collections and at the text's weight ([#12](https://github.com/TrogonEngine/text/pull/12))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0-alpha.7...v0.1.0-alpha.8)

## v0.1.0-alpha.7 - 2026-12-16

### Added

- feat(shape): report line breaks, and use the trogonengine module paths ([#9](https://github.com/TrogonEngine/text/pull/9))
- feat(shape): line breaks, our module paths and exact fractional sizes ([#11](https://github.com/TrogonEngine/text/pull/11))
- feat: catalogue limits and FuzzLoc ([#7](https://github.com/TrogonEngine/text/pull/7))

### Fixed

- fix(shape): keep the advances of fractional sizes ([#10](https://github.com/TrogonEngine/text/pull/10))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0-alpha.6...v0.1.0-alpha.7)

## v0.1.0-alpha.6 - 2026-12-14

### Changed

- Pin goffi b20c249, shader 7d50e35, gpu d54f583, platform d0c41e9 ([#5](https://github.com/TrogonEngine/text/pull/5))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0-alpha.5...v0.1.0-alpha.6)

## v0.1.0-alpha.5 - 2026-12-14

### Changed

- Pin the forks at their synced heads ([#4](https://github.com/TrogonEngine/text/pull/4))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0-alpha.4...v0.1.0-alpha.5)

## v0.1.0-alpha.4 - 2026-12-13

### Added

- feat(shape): render Devanagari conjuncts with an embedded fallback face ([#3](https://github.com/TrogonEngine/text/pull/3))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0-alpha.3...v0.1.0-alpha.4)

## v0.1.0-alpha.3 - 2026-12-13

### Changed

- Select the GPU revision with exact Vulkan depth bias ([#2](https://github.com/TrogonEngine/text/pull/2))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0-alpha.2...v0.1.0-alpha.3)

## v0.1.0-alpha.2 - 2026-12-13

### Changed

- Use the renamed TrogonEngine/gpu fork ([#1](https://github.com/TrogonEngine/text/pull/1))

[Full comparison](https://github.com/TrogonEngine/text/compare/v0.1.0-alpha.1...v0.1.0-alpha.2)

## v0.1.0-alpha.1 - 2026-12-13

- Load message catalogs and shape bidirectional text with font fallback and grapheme selection.
