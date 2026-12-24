# Changelog

## v0.2.0 - 2026-12-23

### Added

- feat: bake punctual lights, surface graphs and Zstandard KTX2 textures ([#27](https://github.com/TrogonEngine/assets/pull/27))

### Fixed

- fix(ci): reject version downgrades and start checks for generated PRs ([#25](https://github.com/TrogonEngine/assets/pull/25))

[Full comparison](https://github.com/TrogonEngine/assets/compare/v0.1.0...v0.2.0)

## v0.1.0 - 2026-12-21

### Added

- feat: bake material graphs and glass surfaces ([#24](https://github.com/TrogonEngine/assets/pull/24))

### Changed

- Bake ETC2, EAC and ASTC for mobile targets and import KTX2 ([#23](https://github.com/TrogonEngine/assets/pull/23))
- Import more of glTF: extra skin sets, quantization, texture transform, UV1, colours ([#22](https://github.com/TrogonEngine/assets/pull/22))
- Document asset imports with a runnable shader bake ([#17](https://github.com/TrogonEngine/assets/pull/17))
- Bake clearcoat and glass properties into materials ([#21](https://github.com/TrogonEngine/assets/pull/21))
- Extend asset baking, import profiles and reload validation ([#18](https://github.com/TrogonEngine/assets/pull/18))
- Connect Trogon Assets to the GitHub Pages guides ([#19](https://github.com/TrogonEngine/assets/pull/19))

[Full comparison](https://github.com/TrogonEngine/assets/compare/v0.1.0-alpha.5...v0.1.0)

## v0.1.0-alpha.5 - 2026-12-16

### Added

- feat(link): use Blender, paint, vector and audio files directly ([#14](https://github.com/TrogonEngine/assets/pull/14))
- feat(bake): morph targets and weight animations from glTF ([#11](https://github.com/TrogonEngine/assets/pull/11))

### Changed

- docs: verify a bake and load round trip ([#16](https://github.com/TrogonEngine/assets/pull/16))

[Full comparison](https://github.com/TrogonEngine/assets/compare/v0.1.0-alpha.4...v0.1.0-alpha.5)

## v0.1.0-alpha.4 - 2026-12-14

### Changed

- refactor(bake): return baked objects; callers write the pak ([#9](https://github.com/TrogonEngine/assets/pull/9))

[Full comparison](https://github.com/TrogonEngine/assets/compare/v0.1.0-alpha.3...v0.1.0-alpha.4)

## v0.1.0-alpha.3 - 2026-12-14

### Added

- feat(pak): one-file release packs with aligned entries, checked index and fuzzed reader ([#7](https://github.com/TrogonEngine/assets/pull/7))

[Full comparison](https://github.com/TrogonEngine/assets/compare/v0.1.0-alpha.2...v0.1.0-alpha.3)

## v0.1.0-alpha.2 - 2026-12-14

### Fixed

- fix(bake): rebuild a content pack byte for byte from any path or cache ([#5](https://github.com/TrogonEngine/assets/pull/5))

[Full comparison](https://github.com/TrogonEngine/assets/compare/v0.1.0-alpha.1...v0.1.0-alpha.2)

## v0.1.0-alpha.1 - 2026-12-13

- Load, cache, bake and hot-reload assets.
