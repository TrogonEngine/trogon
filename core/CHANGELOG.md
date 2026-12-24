# Changelog

## v0.3.0 - 2026-12-24

### Added

- feat(gfx): contracts for texture arrays, async compute and shading rates ([#70](https://github.com/TrogonEngine/core/pull/70))
- feat(gfx): describe the scenes of the graphics round ([#69](https://github.com/TrogonEngine/core/pull/69))
- feat(map2d): add the tile map contract ([#68](https://github.com/TrogonEngine/core/pull/68))
- feat(gfx): expose desktop compute and character material optics ([#63](https://github.com/TrogonEngine/core/pull/63))
- feat: input actions, the gameplay runtime and wider render contracts ([#66](https://github.com/TrogonEngine/core/pull/66))

### Fixed

- fix(assets): check counts before converting them to int ([#65](https://github.com/TrogonEngine/core/pull/65))

### Performance

- perf: hash and save only the components an entity has ([#64](https://github.com/TrogonEngine/core/pull/64))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.2.1...v0.3.0)

## v0.2.1 - 2026-12-23

### Changed

- Test fixed-tick jobs directly ([#58](https://github.com/TrogonEngine/core/pull/58))
- Add font and paragraph text contracts ([#60](https://github.com/TrogonEngine/core/pull/60))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.2.0...v0.2.1)

## v0.2.0 - 2026-12-23

### Added

- feat: share model lights and renderer contracts with standalone consumers ([#61](https://github.com/TrogonEngine/core/pull/61))

### Fixed

- fix(ci): reject version downgrades and start checks for generated PRs ([#59](https://github.com/TrogonEngine/core/pull/59))

### Changed

- Add hull and compound collider shapes ([#56](https://github.com/TrogonEngine/core/pull/56))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.1.0...v0.2.0)

## v0.1.0 - 2026-12-21

### Added

- feat(gfx): expose surface, climate and compute contracts ([#53](https://github.com/TrogonEngine/core/pull/53))

### Changed

- refactor: keep the texture decoders in contracts ([#55](https://github.com/TrogonEngine/core/pull/55))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.1.0-alpha.6...v0.1.0)

## v0.1.0-alpha.6 - 2026-12-21

### Performance

- perf(world): expose changed global transforms for incremental extraction ([#51](https://github.com/TrogonEngine/core/pull/51))

### Changed

- Accept second UV set and vertex colour mesh layouts ([#45](https://github.com/TrogonEngine/core/pull/45))
- Run independent systems in parallel when asked ([#50](https://github.com/TrogonEngine/core/pull/50))
- Propagate only changed transforms and update the sweep in place ([#44](https://github.com/TrogonEngine/core/pull/44))
- Add forces, torques and BoxCast to the physics contract ([#47](https://github.com/TrogonEngine/core/pull/47))
- Add Doppler to the audio contract ([#46](https://github.com/TrogonEngine/core/pull/46))
- Reuse checkpoint capture buffers ([#43](https://github.com/TrogonEngine/core/pull/43))
- Speed up asset conversion, shader encoding and state word packing ([#41](https://github.com/TrogonEngine/core/pull/41))
- Expose ray scene resources, motion IDs and physical materials ([#42](https://github.com/TrogonEngine/core/pull/42))
- Guard scene reloads, command cancellation and replay input ([#40](https://github.com/TrogonEngine/core/pull/40))
- Connect Trogon Core to the GitHub Pages guides ([#39](https://github.com/TrogonEngine/core/pull/39))
- Extend graphics contracts for temporal cameras, foliage and outdoor lighting ([#36](https://github.com/TrogonEngine/core/pull/36))
- Extend graphics and ground contracts for the integrated runtime ([#37](https://github.com/TrogonEngine/core/pull/37))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.1.0-alpha.5...v0.1.0-alpha.6)

## v0.1.0-alpha.5 - 2026-12-16

### Added

- feat: let a game decide the ticks of a frame ([#34](https://github.com/TrogonEngine/core/pull/34))
- feat: checkpoint the events that wait for the next tick ([#33](https://github.com/TrogonEngine/core/pull/33))
- feat: add arithmetic that is the same on every processor ([#32](https://github.com/TrogonEngine/core/pull/32))
- feat(gfx): pack the joints of a frame's characters into one list ([#31](https://github.com/TrogonEngine/core/pull/31))
- feat(physics): contract for height grounds ([#30](https://github.com/TrogonEngine/core/pull/30))
- feat(agent): captures can draw a UI screen over the world ([#25](https://github.com/TrogonEngine/core/pull/25))
- feat(gfx,assets): morph targets and their weights ([#24](https://github.com/TrogonEngine/core/pull/24))
- feat(agent,ui): selection, transforms and agent halos in the contracts ([#19](https://github.com/TrogonEngine/core/pull/19))
- feat(physics): joint, motor and break contracts ([#23](https://github.com/TrogonEngine/core/pull/23))
- feat(gfx): fog, decals and camera lens contracts ([#21](https://github.com/TrogonEngine/core/pull/21))
- feat(agent): entity lookup, performance, jobs and reload methods ([#20](https://github.com/TrogonEngine/core/pull/20))

### Changed

- docs: demonstrate deterministic stepping and plugin lifetimes ([#35](https://github.com/TrogonEngine/core/pull/35))
- docs(agent): structural batches have an undo revision, and merges take them ([#27](https://github.com/TrogonEngine/core/pull/27))
- docs(agent): name the screen parameter in the method list ([#26](https://github.com/TrogonEngine/core/pull/26))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.1.0-alpha.4...v0.1.0-alpha.5)

## v0.1.0-alpha.4 - 2026-12-16

### Breaking changes

- fix(gfx)!: keep frame packets free of pointers ([#17](https://github.com/TrogonEngine/core/pull/17))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.1.0-alpha.3...v0.1.0-alpha.4)

## v0.1.0-alpha.3 - 2026-12-16

### Breaking changes

- feat!: add the rigid body contract ([#14](https://github.com/TrogonEngine/core/pull/14))

### Added

- feat(gfx): add particle looks, life and custom shaders to billboards ([#16](https://github.com/TrogonEngine/core/pull/16))
- feat: add bus effects, reverb, speed and fades to the audio contract ([#15](https://github.com/TrogonEngine/core/pull/15))

### Fixed

- fix(pool): default to at least two workers on a small CPU ([#12](https://github.com/TrogonEngine/core/pull/12))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.1.0-alpha.2...v0.1.0-alpha.3)

## v0.1.0-alpha.2 - 2026-12-14

### Added

- feat(physics): add overlap, all-hits and capsule cast queries and mesh triggers ([#9](https://github.com/TrogonEngine/core/pull/9))

[Full comparison](https://github.com/TrogonEngine/core/compare/v0.1.0-alpha.1...v0.1.0-alpha.2)

## v0.1.0-alpha.1 - 2026-12-13

- Run the simulation loop, schedule systems and replay sessions.
