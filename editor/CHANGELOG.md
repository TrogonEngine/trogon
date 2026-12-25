# Changelog

## v0.3.0 - 2026-12-24

### Added

- feat(uiscreen): edit looks in the screen view ([#77](https://github.com/TrogonEngine/editor/pull/77))
- feat(studio): make Studio easier to use, with prefabs, templates, Build game and Portuguese ([#73](https://github.com/TrogonEngine/editor/pull/73))

### Changed

- build: pin core main and the graphics round of render ([#76](https://github.com/TrogonEngine/editor/pull/76))
- refactor: rename cmd/editor to cmd/studio ([#74](https://github.com/TrogonEngine/editor/pull/74))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.2.0...v0.3.0)

## v0.2.0 - 2026-12-23

### Added

- feat(studio): gameplay editing, prop brushes, sky presets and game export ([#71](https://github.com/TrogonEngine/editor/pull/71))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.1...v0.2.0)

## v0.1.1 - 2026-12-23

### Fixed

- fix(ci): reject version downgrades and start checks for generated PRs ([#69](https://github.com/TrogonEngine/editor/pull/69))

### Changed

- Paint tile maps in Studio ([#68](https://github.com/TrogonEngine/editor/pull/68))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0...v0.1.1)

## v0.1.0 - 2026-12-21

### Added

- feat: add camera, material and effect editing and GPU inspection ([#67](https://github.com/TrogonEngine/editor/pull/67))

### Changed

- Import, preview, duplicate and delete assets in Studio ([#58](https://github.com/TrogonEngine/editor/pull/58))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.10...v0.1.0)

## v0.1.0-alpha.10 - 2026-12-21

### Added

- feat(studio): preview animation state machines with GPU skinning ([#65](https://github.com/TrogonEngine/editor/pull/65))

### Performance

- perf(studio): adopt incremental world extraction and resident GPU scenes ([#61](https://github.com/TrogonEngine/editor/pull/61))

### Changed

- build(studio): pick up retained scene and GPU deformation updates ([#64](https://github.com/TrogonEngine/editor/pull/64))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.9...v0.1.0-alpha.10)

## v0.1.0-alpha.9 - 2026-12-20

### Changed

- Use the resident renderer and reuse static views by default ([#60](https://github.com/TrogonEngine/editor/pull/60))
- Restore the published changelog heading for Studio release drafts ([#59](https://github.com/TrogonEngine/editor/pull/59))
- Configure global illumination, device profiles and audio in Studio ([#55](https://github.com/TrogonEngine/editor/pull/55))
- Expose ray queries and asset streaming in Studio and player settings ([#54](https://github.com/TrogonEngine/editor/pull/54))
- Connect Studio previews to game actions and expand character and project controls ([#53](https://github.com/TrogonEngine/editor/pull/53))
- Preserve document data during recovery, merging and workspace rebuilds ([#52](https://github.com/TrogonEngine/editor/pull/52))
- Connect Trogon Studio to the GitHub Pages guides ([#51](https://github.com/TrogonEngine/editor/pull/51))
- Expose Studio scene editing and extension commands ([#48](https://github.com/TrogonEngine/editor/pull/48))
- Add Studio character assembly and animation editing tools ([#49](https://github.com/TrogonEngine/editor/pull/49))
- Guide Studio users through a first scene, UI Design, settings and recovery ([#47](https://github.com/TrogonEngine/editor/pull/47))
- Add window controls and unsaved work confirmation, drag items directly in UI Design ([#45](https://github.com/TrogonEngine/editor/pull/45))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.8...v0.1.0-alpha.9)

## v0.1.0-alpha.8 - 2026-12-17

### Added

- feat(studio): preview responsive game screens across display scales ([#43](https://github.com/TrogonEngine/editor/pull/43))
- feat(studio): add game list widgets, project filters and preset transfer ([#42](https://github.com/TrogonEngine/editor/pull/42))
- feat(studio): register plugin settings and apply GPU limits per profile and platform ([#41](https://github.com/TrogonEngine/editor/pull/41))
- feat(studio): add named project profiles, change review and 3D preview settings ([#40](https://github.com/TrogonEngine/editor/pull/40))
- feat(studio): add shared project settings and inheritable workspace overrides ([#39](https://github.com/TrogonEngine/editor/pull/39))
- feat(studio): expand searchable workspace, input and display preferences ([#37](https://github.com/TrogonEngine/editor/pull/37))

### Changed

- Give Studio controls room and reorder menu and list entries in UI Design ([#44](https://github.com/TrogonEngine/editor/pull/44))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.7...v0.1.0-alpha.8)

## v0.1.0-alpha.7 - 2026-12-16

### Added

- feat(studio): add persistent settings and save all views before updates ([#35](https://github.com/TrogonEngine/editor/pull/35))
- feat(studio): hot reload tools and resume sessions automatically after updates ([#33](https://github.com/TrogonEngine/editor/pull/33))

### Changed

- test(studio): select the restored terrain by its stable ID ([#36](https://github.com/TrogonEngine/editor/pull/36))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.6...v0.1.0-alpha.7)

## v0.1.0-alpha.6 - 2026-12-16

### Added

- feat(studio): author a generated world ([#31](https://github.com/TrogonEngine/editor/pull/31))
- feat(studio): show and place models from the assets folder ([#30](https://github.com/TrogonEngine/editor/pull/30))
- feat(document): journal agent steps that add, remove or rebuild entities ([#27](https://github.com/TrogonEngine/editor/pull/27))
- feat(uiscreen): draw a screen file into a picture ([#26](https://github.com/TrogonEngine/editor/pull/26))
- feat(ui): show where agents work, with halos, names and a pause bar ([#24](https://github.com/TrogonEngine/editor/pull/24))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.5...v0.1.0-alpha.6)

## v0.1.0-alpha.5 - 2026-12-16

### Breaking changes

- feat(studio)!: a new look, one .screen editor and plugin commands ([#21](https://github.com/TrogonEngine/editor/pull/21))

### Added

- feat(ui): shape menu and HUD labels, and use the trogonengine module paths ([#20](https://github.com/TrogonEngine/editor/pull/20))
- feat(studio): draw Studio's UI on the GPU, and run plugin commands ([#22](https://github.com/TrogonEngine/editor/pull/22))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.4...v0.1.0-alpha.5)

## v0.1.0-alpha.4 - 2026-12-14

### Added

- feat: assemble, save and audition a digital human in Studio (CHARACTERS-04) ([#18](https://github.com/TrogonEngine/editor/pull/18))
- feat: reuse a worlds layout in 2D and 3D with locked rooms ([#17](https://github.com/TrogonEngine/editor/pull/17))
- feat: design Game UI screens on a live canvas in Studio ([#15](https://github.com/TrogonEngine/editor/pull/15))
- feat: author and play a 2D map in Studio with the inspector (NEXT-03) ([#13](https://github.com/TrogonEngine/editor/pull/13))
- feat: procedural graph panel with branch re-run, hand edits and one-step bake ([#12](https://github.com/TrogonEngine/editor/pull/12))
- feat: isolate Play from authored state and snap marker drags ([#11](https://github.com/TrogonEngine/editor/pull/11))

### Changed

- document: merge a workspace's added entities and undo them out of order ([#19](https://github.com/TrogonEngine/editor/pull/19))
- Recover an unsaved multi-scene edit after interruption (M4-02) ([#10](https://github.com/TrogonEngine/editor/pull/10))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.3...v0.1.0-alpha.4)

## v0.1.0-alpha.3 - 2026-12-14

### Changed

- Pin goffi b20c249, shader 7d50e35, gpu d54f583, platform d0c41e9 ([#9](https://github.com/TrogonEngine/editor/pull/9))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.2...v0.1.0-alpha.3)

## v0.1.0-alpha.2 - 2026-12-14

### Changed

- Pin the forks at their synced heads ([#8](https://github.com/TrogonEngine/editor/pull/8))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.1...v0.1.0-alpha.2)

## v0.1.0-alpha.1 - 2026-12-13

- Edit scenes in Studio with crash recovery.
