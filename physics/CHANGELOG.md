# Changelog

## v0.2.0 - 2026-12-23

### Added

- feat(ragdoll): hand the pose over when a body gets up ([#39](https://github.com/TrogonEngine/physics/pull/39))
- feat(flat): collide with tile maps ([#38](https://github.com/TrogonEngine/physics/pull/38))
- feat: convex compounds, cloth, vehicles, damage and marine forces ([#36](https://github.com/TrogonEngine/physics/pull/36))

[Full comparison](https://github.com/TrogonEngine/physics/compare/v0.1.1...v0.2.0)

## v0.1.1 - 2026-12-23

### Fixed

- fix(ci): reject version downgrades and start checks for generated PRs ([#35](https://github.com/TrogonEngine/physics/pull/35))

### Changed

- Test the static BVH and ground sweeps directly ([#33](https://github.com/TrogonEngine/physics/pull/33))
- Collide convex hulls and compounds, and let meshes be rigid bodies ([#32](https://github.com/TrogonEngine/physics/pull/32))

[Full comparison](https://github.com/TrogonEngine/physics/compare/v0.1.0...v0.1.1)

## v0.1.0 - 2026-12-21

### Changed

- Run physics.step and ragdoll.follow alone ([#30](https://github.com/TrogonEngine/physics/pull/30))

[Full comparison](https://github.com/TrogonEngine/physics/compare/v0.1.0-alpha.6...v0.1.0)

## v0.1.0-alpha.6 - 2026-12-20

### Changed

- Add forces, torques and box casts ([#29](https://github.com/TrogonEngine/physics/pull/29))
- Cache collider shapes and masses between steps ([#28](https://github.com/TrogonEngine/physics/pull/28))
- Index repeated local queries against dynamic colliders ([#27](https://github.com/TrogonEngine/physics/pull/27))
- Handle shallow casts and select the strongest manifold contact ([#26](https://github.com/TrogonEngine/physics/pull/26))
- Connect Trogon Physics to the GitHub Pages guides ([#25](https://github.com/TrogonEngine/physics/pull/25))
- Stabilize stationary colliders and track ground contacts on decks ([#23](https://github.com/TrogonEngine/physics/pull/23))
- Add physics queries and keep static collider ordering deterministic ([#22](https://github.com/TrogonEngine/physics/pull/22))

[Full comparison](https://github.com/TrogonEngine/physics/compare/v0.1.0-alpha.5...v0.1.0-alpha.6)

## v0.1.0-alpha.5 - 2026-12-16

### Added

- feat(ragdoll): fall like a person ([#20](https://github.com/TrogonEngine/physics/pull/20))
- feat: stand on terrain ([#18](https://github.com/TrogonEngine/physics/pull/18))
- feat(flat): rigid bodies, joints and contact events in 2D ([#15](https://github.com/TrogonEngine/physics/pull/15))
- feat: joints with limits, motors, springs and break forces ([#13](https://github.com/TrogonEngine/physics/pull/13))

### Fixed

- fix(ragdoll): wait for joints without an error ([#21](https://github.com/TrogonEngine/physics/pull/21))
- fix: step the same on every processor ([#19](https://github.com/TrogonEngine/physics/pull/19))

[Full comparison](https://github.com/TrogonEngine/physics/compare/v0.1.0-alpha.4...v0.1.0-alpha.5)

## v0.1.0-alpha.4 - 2026-12-16

### Added

- feat: simulate rigid bodies ([#11](https://github.com/TrogonEngine/physics/pull/11))
- feat: add 2D collision and characters in package flat ([#10](https://github.com/TrogonEngine/physics/pull/10))

[Full comparison](https://github.com/TrogonEngine/physics/compare/v0.1.0-alpha.3...v0.1.0-alpha.4)

## v0.1.0-alpha.3 - 2026-12-14

### Added

- feat: implement capsule casts, all-hits rays, overlaps and mesh triggers ([#7](https://github.com/TrogonEngine/physics/pull/7))

[Full comparison](https://github.com/TrogonEngine/physics/compare/v0.1.0-alpha.2...v0.1.0-alpha.3)
## v0.1.0-alpha.2 - 2026-12-13

### Fixed

- fix: move the two-plugin benchmarks to the SDK integration tests ([7553787e](https://github.com/TrogonEngine/physics/commit/7553787e5c094af5bf7c88208d257a96fab2536c))

[Full comparison](https://github.com/TrogonEngine/physics/compare/v0.1.0-alpha.1...v0.1.0-alpha.2)

## v0.1.0-alpha.1 - 2026-12-13

- Answer collision queries and move characters in a core app.
