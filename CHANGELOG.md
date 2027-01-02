# Changelog

## v0.9.0 - 2027-01-02

### Breaking changes

- feat!: integrate UI, styles and audio drivers into the Trogon SDK ([#273](https://github.com/TrogonEngine/trogon/pull/273))

### Changed

- Feature Trogon Flight and Harbor in the Trogon Engine README ([#276](https://github.com/TrogonEngine/trogon/pull/276))
- Group all 27 SDK subsystems into 11 source areas ([#275](https://github.com/TrogonEngine/trogon/pull/275))
- Consolidate shared SDK code and standardize the 27 subsystem folders ([#274](https://github.com/TrogonEngine/trogon/pull/274))
- Build the SDK, Studio and Steam bindings with Trogon Native ([#272](https://github.com/TrogonEngine/trogon/pull/272))
- Add an opt-in native GPU pass reuse path for command replay ([#265](https://github.com/TrogonEngine/trogon/pull/265))
- Reuse the CPU overlay when Studio repaints at the same size ([#266](https://github.com/TrogonEngine/trogon/pull/266))
- render: reuse draw order across frames with the optional Go fork sorter ([#267](https://github.com/TrogonEngine/trogon/pull/267))
- render: share Vulkan geometry and generate visible indexed ranges on the GPU ([#269](https://github.com/TrogonEngine/trogon/pull/269))
- render: preserve virtual shadow pages during camera motion and plan Vulkan integration ([#268](https://github.com/TrogonEngine/trogon/pull/268))
- Skip GPU-owned shadow slots in AVX2 masks and measure pre-present waits ([#264](https://github.com/TrogonEngine/trogon/pull/264))
- Compact small rigid shadow draws in the shared Vulkan dispatch ([#261](https://github.com/TrogonEngine/trogon/pull/261))
- Review terrain revisions and reuse masked brushes and streaming profiles ([#262](https://github.com/TrogonEngine/trogon/pull/262))
- Expand native Go Studio tools, animation and terrain editing, and engine rendering ([#260](https://github.com/TrogonEngine/trogon/pull/260))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.8.0...v0.9.0)

## v0.8.0 - 2026-12-31

### Added

- feat(agents): add nine Trogon skills and local SDK and MCP helpers ([#259](https://github.com/TrogonEngine/trogon/pull/259))

### Changed

- Fix the gofmt check in render/programs.go ([#257](https://github.com/TrogonEngine/trogon/pull/257))
- Model irregular coastal wave sets and shallow-water breaking ([#256](https://github.com/TrogonEngine/trogon/pull/256))
- Add a Steam packaging profile for games with external asset packs ([#255](https://github.com/TrogonEngine/trogon/pull/255))
- Expand scene3d and reduce viewer memory during playback and export ([#254](https://github.com/TrogonEngine/trogon/pull/254))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.7.1...v0.8.0)

## v0.7.1 - 2026-12-31

### Performance

- perf(render): reuse visibility work and draw groups for translated rigid instances ([#251](https://github.com/TrogonEngine/trogon/pull/251))
- perf(engine): accelerate entity search, transform updates and physics contacts ([#248](https://github.com/TrogonEngine/trogon/pull/248))

### Changed

- Fix Windows preview reloads, shader generation and rendering tests ([#252](https://github.com/TrogonEngine/trogon/pull/252))
- Show the Faultlight cave flythrough in the README ([#250](https://github.com/TrogonEngine/trogon/pull/250))
- Improve engine performance, rendering, Studio previews and MCP playtests ([#249](https://github.com/TrogonEngine/trogon/pull/249))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.7.0...v0.7.1)

## v0.7.0 - 2026-12-30

### Breaking changes

- refactor: clearer package and constructor names ([#234](https://github.com/TrogonEngine/trogon/pull/234))
- refactor: tidy the top-level folders ([#230](https://github.com/TrogonEngine/trogon/pull/230))

### Added

- feat(posegraph): play a crowd next to other characters ([#232](https://github.com/TrogonEngine/trogon/pull/232))

### Fixed

- fix(effects): keep the single ring of a seeded variation ([#237](https://github.com/TrogonEngine/trogon/pull/237))
- fix: integrate December 28 engine, Studio and tooling fixes ([#238](https://github.com/TrogonEngine/trogon/pull/238))
- fix: three failures the graphics suite found after #228 ([#231](https://github.com/TrogonEngine/trogon/pull/231))
- fix(studio): keep local rotation axes stable when switching constraints ([#229](https://github.com/TrogonEngine/trogon/pull/229))
- fix: 82 bugs across the engine, the editor and the tools ([#226](https://github.com/TrogonEngine/trogon/pull/226))

### Changed

- Profile scene objects and diagnose engine performance in Studio, games and MCP ([#244](https://github.com/TrogonEngine/trogon/pull/244))
- Isolate DXIL compilation from the render shard’s Go test timer ([#241](https://github.com/TrogonEngine/trogon/pull/241))
- Keep reference volume shaders within the DXIL inlining budget ([#240](https://github.com/TrogonEngine/trogon/pull/240))
- Restore keyboard focus after closing Studio’s asset dependency review ([#246](https://github.com/TrogonEngine/trogon/pull/246))
- Prevent Studio from saving invalid replay tests after manual Play edits ([#245](https://github.com/TrogonEngine/trogon/pull/245))
- Studio: redesign the workspace, asset workflows and shortcut editor ([#243](https://github.com/TrogonEngine/trogon/pull/243))
- Studio: add live MCP playtesting, regression replay and .tmod scripting ([#242](https://github.com/TrogonEngine/trogon/pull/242))
- Render P1/P2 improvements for streaming, lighting, motion and offline passes ([#227](https://github.com/TrogonEngine/trogon/pull/227))
- Add Studio authoring tools, navigation previews and portable game exports ([#239](https://github.com/TrogonEngine/trogon/pull/239))
- Correct frame history, streaming, shadows and light selection ([#236](https://github.com/TrogonEngine/trogon/pull/236))
- test(render): give the mirror resize test time for its pipelines ([#235](https://github.com/TrogonEngine/trogon/pull/235))
- test(studio): cover erasing with an unassigned terrain brush ([#225](https://github.com/TrogonEngine/trogon/pull/225))
- Fix the Audio3D quickstart after the package move ([#233](https://github.com/TrogonEngine/trogon/pull/233))
- test(packaging): verify a Linux trial ZIP after moving a level ([#223](https://github.com/TrogonEngine/trogon/pull/223))
- test(ai): cover a patrol returning through a reopened door ([#222](https://github.com/TrogonEngine/trogon/pull/222))
- Integrate renderer, Studio and runtime fixes from 39 review branches ([#228](https://github.com/TrogonEngine/trogon/pull/228))
- Implement the graphics roadmap and animate Afterglow fire and reflections ([#221](https://github.com/TrogonEngine/trogon/pull/221))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.6.1...v0.7.0)

## v0.6.1 - 2026-12-27

### Fixed

- fix(film): name every Cryptomatte matte in the manifest ([#220](https://github.com/TrogonEngine/trogon/pull/220))
- fix(diagnostics): redact a Windows home directory in every spelling ([#219](https://github.com/TrogonEngine/trogon/pull/219))
- fix(playtest): find Windows paths in JSON before exporting ([#218](https://github.com/TrogonEngine/trogon/pull/218))
- fix(steam): sync past a cloud file without bytes ([#217](https://github.com/TrogonEngine/trogon/pull/217))
- fix(saves): keep a newer save that is over the size limit ([#216](https://github.com/TrogonEngine/trogon/pull/216))
- fix(film): stop a rolling shutter at a camera cut ([#215](https://github.com/TrogonEngine/trogon/pull/215))
- fix(netcode): keep things moving evenly when a state is lost ([#214](https://github.com/TrogonEngine/trogon/pull/214))
- fix(anim): forget the old pose of a layer without weight ([#213](https://github.com/TrogonEngine/trogon/pull/213))
- fix(ai): keep hearing after listeners leave ([#212](https://github.com/TrogonEngine/trogon/pull/212))
- fix(online): unlock an achievement that the service has at its goal ([#211](https://github.com/TrogonEngine/trogon/pull/211))
- fix(worlds): judge edits by where everything ends up ([#210](https://github.com/TrogonEngine/trogon/pull/210))
- fix(studio): count the pictures that a screen shows as used ([#209](https://github.com/TrogonEngine/trogon/pull/209))
- fix(studio): use Photoshop, Krita and Aseprite files in materials and tilesets ([#208](https://github.com/TrogonEngine/trogon/pull/208))
- fix(core): mask whole Authorization and Cookie headers in logs ([#207](https://github.com/TrogonEngine/trogon/pull/207))
- fix(text): no blank lines in a column narrower than a letter ([#203](https://github.com/TrogonEngine/trogon/pull/203))
- fix(diagnostics): report a frame that hangs after a script ([#202](https://github.com/TrogonEngine/trogon/pull/202))
- fix(document): place objects between an object and its copy ([#201](https://github.com/TrogonEngine/trogon/pull/201))
- fix(render): show screens and panels at the UI luminance in HDR ([#200](https://github.com/TrogonEngine/trogon/pull/200))
- fix(video): open recordings that were cut off and keep the picture in a loop ([#199](https://github.com/TrogonEngine/trogon/pull/199))
- fix(studio): refuse a second rollback without ending the first ([#198](https://github.com/TrogonEngine/trogon/pull/198))
- fix(studio): take a key from its command in every view ([#197](https://github.com/TrogonEngine/trogon/pull/197))
- fix(modmenu): keep a click that comes right after a scroll ([#196](https://github.com/TrogonEngine/trogon/pull/196))
- fix(online): undo a change that could not be written ([#195](https://github.com/TrogonEngine/trogon/pull/195))
- fix(plugin): read the last reply of a plugin that has exited ([#194](https://github.com/TrogonEngine/trogon/pull/194))
- fix(window): send again what a full queue refused of a controller ([#193](https://github.com/TrogonEngine/trogon/pull/193))
- fix(agents): press again when another action takes a held button ([#192](https://github.com/TrogonEngine/trogon/pull/192))
- fix(ai): interrupt only when the branch gets past all its conditions ([#191](https://github.com/TrogonEngine/trogon/pull/191))
- fix(voice): play the start of a speech that follows at once ([#190](https://github.com/TrogonEngine/trogon/pull/190))
- fix(window): keep a touch that comes before the focus ([#189](https://github.com/TrogonEngine/trogon/pull/189))
- fix(ai): end a walk whose route ends in reach of its goal ([#188](https://github.com/TrogonEngine/trogon/pull/188))

### Changed

- Reroute patrols around closed doors and fix navigation fallback ties ([#184](https://github.com/TrogonEngine/trogon/pull/184))
- Protect Studio Play selections and keep checkpoint and rollback replay consistent ([#185](https://github.com/TrogonEngine/trogon/pull/185))
- Add spectral caustics, adaptive sampling and high-end rendering features ([#206](https://github.com/TrogonEngine/trogon/pull/206))
- Use the DXIL and Metal ray query compiler fixes ([#205](https://github.com/TrogonEngine/trogon/pull/205))
- Use the platform HDR10 surface and frame timing fixes ([#204](https://github.com/TrogonEngine/trogon/pull/204))
- Scale deterministic crowds and improve runtime stability ([#186](https://github.com/TrogonEngine/trogon/pull/186))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.6.0...v0.6.1)

## v0.6.0 - 2026-12-26

### Added

- feat: let agents play games, add Lantern, and improve 2D graphics ([#183](https://github.com/TrogonEngine/trogon/pull/183))
- feat: let players join from a browser ([#179](https://github.com/TrogonEngine/trogon/pull/179))
- feat: open the microphone for voice chat ([#177](https://github.com/TrogonEngine/trogon/pull/177))
- feat: run a dedicated server for a world that it owns ([#176](https://github.com/TrogonEngine/trogon/pull/176))
- feat: carry the speech of players ([#175](https://github.com/TrogonEngine/trogon/pull/175))
- feat: let a server own the world and show each player a part ([#174](https://github.com/TrogonEngine/trogon/pull/174))
- feat: read touch screens and show a controller on them ([#173](https://github.com/TrogonEngine/trogon/pull/173))
- feat: add controllers, enemy AI, cameras and a loading screen ([#167](https://github.com/TrogonEngine/trogon/pull/167))
- feat: connect games to Steam ([#161](https://github.com/TrogonEngine/trogon/pull/161))
- feat: automatic tile edges, solid tile layers and a sound check in Studio ([#157](https://github.com/TrogonEngine/trogon/pull/157))

### Fixed

- fix(core): notice controllers that come or go in the photo mode ([#181](https://github.com/TrogonEngine/trogon/pull/181))
- fix(netcode): keep riders and destroyed scene objects right for players ([#180](https://github.com/TrogonEngine/trogon/pull/180))
- fix(studio): stop a sound check that prints without end ([#172](https://github.com/TrogonEngine/trogon/pull/172))
- fix(playtest): keep the snapshots of a crashed game to itself ([#171](https://github.com/TrogonEngine/trogon/pull/171))
- fix(steam): tell two cloud saves of one second apart ([#170](https://github.com/TrogonEngine/trogon/pull/170))
- fix(studio): apply texture transforms in the character preview ([#163](https://github.com/TrogonEngine/trogon/pull/163))
- fix: use a graphics library that gives the memory of a lost device back ([#178](https://github.com/TrogonEngine/trogon/pull/178))
- fix: keep graphics settings after a lost device ([#168](https://github.com/TrogonEngine/trogon/pull/168))

### Changed

- test(core): wait for the last job in the capture test ([#182](https://github.com/TrogonEngine/trogon/pull/182))
- docs: run the examples from the repository root ([#164](https://github.com/TrogonEngine/trogon/pull/164))
- test(render): wait for the materials in the mixed transparency test ([#162](https://github.com/TrogonEngine/trogon/pull/162))
- test: wait for a complete frame in the cloud tests ([#169](https://github.com/TrogonEngine/trogon/pull/169))
- ci: remove the guard on agent changes ([#165](https://github.com/TrogonEngine/trogon/pull/165))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.5.0...v0.6.0)

## v0.5.0 - 2026-12-25

### Added

- feat: let agents see file changes and roll files back ([#154](https://github.com/TrogonEngine/trogon/pull/154))
- feat: let agents check a game's sound against its events ([#143](https://github.com/TrogonEngine/trogon/pull/143))

### Fixed

- fix(assets): import a glTF with spare channels and bind matrices ([#151](https://github.com/TrogonEngine/trogon/pull/151))
- fix(assets): accept a specular colour above 1 in a glTF ([#149](https://github.com/TrogonEngine/trogon/pull/149))
- fix(agentapi): keep linked entities in place in one batch ([#148](https://github.com/TrogonEngine/trogon/pull/148))
- fix(character): keep texture transforms in an exported GLB ([#147](https://github.com/TrogonEngine/trogon/pull/147))
- fix(assets): read packed rotation keys of a glTF ([#146](https://github.com/TrogonEngine/trogon/pull/146))
- fix(navigation): keep the marks of a query that grows ([#145](https://github.com/TrogonEngine/trogon/pull/145))
- fix(assets): decode the image names of a glTF ([#150](https://github.com/TrogonEngine/trogon/pull/150))
- fix(assets): turn glTF textures the right way ([#152](https://github.com/TrogonEngine/trogon/pull/152))
- fix(release): attach Studio to every release ([#144](https://github.com/TrogonEngine/trogon/pull/144))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.4.1...v0.5.0)

## v0.4.1 - 2026-12-25

### Fixed

- fix(lobby): start several servers on a new database ([#140](https://github.com/TrogonEngine/trogon/pull/140))
- fix(child): do not wait for a process that left the group ([#139](https://github.com/TrogonEngine/trogon/pull/139))
- fix(assetbake): know every component the game registers ([#138](https://github.com/TrogonEngine/trogon/pull/138))
- fix(newgame): never save a defeated player ([#137](https://github.com/TrogonEngine/trogon/pull/137))
- fix(online): keep the last snapshot on every possible host ([#136](https://github.com/TrogonEngine/trogon/pull/136))
- fix(online): pace guests in real time at any tick rate ([#135](https://github.com/TrogonEngine/trogon/pull/135))
- fix(server): make up for 0.1 s of a stall only ([#134](https://github.com/TrogonEngine/trogon/pull/134))
- fix(traverse): open a lost way again ([#133](https://github.com/TrogonEngine/trogon/pull/133))
- fix(assetcheck): find every material of a MaterialX file ([#132](https://github.com/TrogonEngine/trogon/pull/132))
- fix(packaging): start a .deb game in the player's folder ([#129](https://github.com/TrogonEngine/trogon/pull/129))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.4.0...v0.4.1)

## v0.4.0 - 2026-12-25

### Breaking changes

- Merge the engine modules into one Go module ([#124](https://github.com/TrogonEngine/trogon/pull/124))

### Added

- feat: package Studio for Linux and Windows ([#128](https://github.com/TrogonEngine/trogon/pull/128))
- feat(wgpu): open a device with the baseline limits only ([#127](https://github.com/TrogonEngine/trogon/pull/127))

### Dependencies

- deps: take the render pass cache fix from gpu ([#125](https://github.com/TrogonEngine/trogon/pull/125))

### Changed

- docs: point the module guides at the one engine version ([#126](https://github.com/TrogonEngine/trogon/pull/126))
- test(relay): exchange datagrams through a TURN server ([#118](https://github.com/TrogonEngine/trogon/pull/118))
- test(lobby): recover a start from PostgreSQL ([#123](https://github.com/TrogonEngine/trogon/pull/123))
- build(deps): take the performance work of render and effects v0.2.0 ([#122](https://github.com/TrogonEngine/trogon/pull/122))
- test(relay): map an IPv6 address through STUN ([#120](https://github.com/TrogonEngine/trogon/pull/120))
- test(lobby): cover the shared store with SQLite ([#119](https://github.com/TrogonEngine/trogon/pull/119))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.3.0...v0.4.0)

## v0.3.0 - 2026-12-24

### Added

- feat(packaging): release games for Linux and Windows ([#96](https://github.com/TrogonEngine/trogon/pull/96))
- feat(lobby): list open rooms through a Cluster ([#101](https://github.com/TrogonEngine/trogon/pull/101))
- feat(window): take -vram-mib and -no-occlusion from renderflags ([#94](https://github.com/TrogonEngine/trogon/pull/94))

### Fixed

- fix(macapp): keep the old bundle when the new one fails ([#109](https://github.com/TrogonEngine/trogon/pull/109))
- fix(packaging): install over files an uninstall kept ([#116](https://github.com/TrogonEngine/trogon/pull/116))
- fix(newgame): save to disks without hard links ([#115](https://github.com/TrogonEngine/trogon/pull/115))
- fix(traverse): repeat a lost request for an introduction ([#114](https://github.com/TrogonEngine/trogon/pull/114))
- fix(online): pace a guest only once its commands arrive ([#113](https://github.com/TrogonEngine/trogon/pull/113))
- fix(traverse): resend the member list on each renewal ([#112](https://github.com/TrogonEngine/trogon/pull/112))
- fix(dedicated): refuse room names over 16 bytes ([#111](https://github.com/TrogonEngine/trogon/pull/111))
- fix(packaging): accept ordinary punctuation in game titles ([#110](https://github.com/TrogonEngine/trogon/pull/110))
- fix(packaging): leave removed files out of a trial build ([#106](https://github.com/TrogonEngine/trogon/pull/106))
- fix(packaging): treat brackets in content patterns as plain text ([#105](https://github.com/TrogonEngine/trogon/pull/105))
- fix(newgame): check the save folder at launch ([#104](https://github.com/TrogonEngine/trogon/pull/104))
- fix(film): let other users read the frames and receipts ([#103](https://github.com/TrogonEngine/trogon/pull/103))

### Dependencies

- chore(deps): update compatible Trogon plugin versions ([#93](https://github.com/TrogonEngine/trogon/pull/93))

### Changed

- docs: start Studio with cmd/studio ([#117](https://github.com/TrogonEngine/trogon/pull/117))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.2.0...v0.3.0)

## v0.2.0 - 2026-12-24

### Added

- feat(packaging): release games for Linux and Windows ([#100](https://github.com/TrogonEngine/trogon/pull/100))
- feat(netcode): lobbies, server directory, relay and match resume ([#95](https://github.com/TrogonEngine/trogon/pull/95))

### Fixed

- fix(headless): draw the indirect light room without steps or blotches ([#102](https://github.com/TrogonEngine/trogon/pull/102))
- fix(assetbake): let other users read the pak and sky files ([#97](https://github.com/TrogonEngine/trogon/pull/97))
- fix(netcode): keep the send count of a command at 255 ([#98](https://github.com/TrogonEngine/trogon/pull/98))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.1...v0.2.0)

## v0.1.1 - 2026-12-23

### Fixed

- fix(headless): pass the VRAM budget and culling options in agent mode ([#91](https://github.com/TrogonEngine/trogon/pull/91))
- fix(server): close the player sessions when the game ends Run early ([#90](https://github.com/TrogonEngine/trogon/pull/90))
- fix(traverse): tell the old room when a client at its address moves rooms ([#89](https://github.com/TrogonEngine/trogon/pull/89))
- fix(traverse): do not charge relayed datagrams to the control budget ([#88](https://github.com/TrogonEngine/trogon/pull/88))
- fix(plugin): keep accepted limits when a build fails for another reason ([#87](https://github.com/TrogonEngine/trogon/pull/87))
- fix(procmem): find the memory counters past the first buffer of status ([#86](https://github.com/TrogonEngine/trogon/pull/86))
- fix(scenefmt): treat one file named by two spellings as one file ([#85](https://github.com/TrogonEngine/trogon/pull/85))
- fix(sdkverify): read a go.mod given as a relative path with a directory ([#84](https://github.com/TrogonEngine/trogon/pull/84))
- fix(ci): reject version downgrades and start checks for generated PRs ([#81](https://github.com/TrogonEngine/trogon/pull/81))

### Dependencies

- deps: pin standalone asset and graphics modules and review Zstandard notices ([#92](https://github.com/TrogonEngine/trogon/pull/92))

### Changed

- ci: support the Mods release lifecycle in the shared action ([#83](https://github.com/TrogonEngine/trogon/pull/83))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0...v0.1.1)

## v0.1.0 - 2026-12-21

### Added

- feat: publish film rendering tools and integrate stable engine modules ([#80](https://github.com/TrogonEngine/trogon/pull/80))
- feat(posegraph): drive shared GPU pose playback from gameplay graphs ([#76](https://github.com/TrogonEngine/trogon/pull/76))

### Fixed

- fix: recognize navigation solids and the first-party Mods module ([#78](https://github.com/TrogonEngine/trogon/pull/78))

### Performance

- perf(sdk): integrate resident scenes, GPU visibility and animated lighting ([#72](https://github.com/TrogonEngine/trogon/pull/72))

### Changed

- test: wait for loaded assets instead of a fixed frame count ([#79](https://github.com/TrogonEngine/trogon/pull/79))
- Run systems in parallel by default ([#77](https://github.com/TrogonEngine/trogon/pull/77))
- Add a dedicated server, host migration and NAT traversal ([#68](https://github.com/TrogonEngine/trogon/pull/68))
- Hash rollback state less often and reuse checkpoints ([#66](https://github.com/TrogonEngine/trogon/pull/66))
- build(sdk): integrate renderer scene updates and Studio ([#75](https://github.com/TrogonEngine/trogon/pull/75))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.17...v0.1.0)

## v0.1.0-alpha.17 - 2026-12-20

### Changed

- Integrate resident scene updates and GPU pose sharing in the SDK ([#71](https://github.com/TrogonEngine/trogon/pull/71))
- Restore the published changelog heading for SDK release drafts ([#69](https://github.com/TrogonEngine/trogon/pull/69))
- Integrate renderer pose reuse, Vulkan light clustering and asynchronous terrain streaming ([#67](https://github.com/TrogonEngine/trogon/pull/67))
- Select map dependencies and verify desktop content updates ([#65](https://github.com/TrogonEngine/trogon/pull/65))
- Integrate renderer GI, Studio controls and crowd detail with the optimized engine modules ([#62](https://github.com/TrogonEngine/trogon/pull/62))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.16...v0.1.0-alpha.17)

## v0.1.0-alpha.16 - 2026-12-20

### Dependencies

- chore(deps): update compatible Trogon plugin versions ([#49](https://github.com/TrogonEngine/trogon/pull/49))

### Changed

- Update SDK dependencies for dynamic GI, animated rays and streaming ([#64](https://github.com/TrogonEngine/trogon/pull/64))
- Bound multiplayer history and add verified desktop packaging ([#63](https://github.com/TrogonEngine/trogon/pull/63))
- Extend mod examples and harden capture, reconnect and workspace handling ([#59](https://github.com/TrogonEngine/trogon/pull/59))
- Update Assets and recognize Mods as a first-party SDK library ([#61](https://github.com/TrogonEngine/trogon/pull/61))
- Align the SDK with Render’s zero-copy mesh encoding ([#60](https://github.com/TrogonEngine/trogon/pull/60))
- Connect Trogon to the GitHub Pages guides ([#58](https://github.com/TrogonEngine/trogon/pull/58))
- Isolate Go plugins and validate live replacements with Pine Crossing ([#52](https://github.com/TrogonEngine/trogon/pull/52))
- Add multiplayer transport, recorded sessions and a playable SDK example ([#51](https://github.com/TrogonEngine/trogon/pull/51))
- Add cross-language process plugins and a playable platform example ([#50](https://github.com/TrogonEngine/trogon/pull/50))
- docs(settings): track filters, favorites and preset review ([#48](https://github.com/TrogonEngine/trogon/pull/48))
- docs: record Studio plugin settings and renderer budget verification ([#47](https://github.com/TrogonEngine/trogon/pull/47))
- docs: plan Studio settings and plugin-owned configuration across modules ([#45](https://github.com/TrogonEngine/trogon/pull/45))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.15...v0.1.0-alpha.16)

## v0.1.0-alpha.15 - 2026-12-16

### Changed

- ci: verify multiplayer replay on native arm64 ([#40](https://github.com/TrogonEngine/trogon/pull/40))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.14...v0.1.0-alpha.15)

## v0.1.0-alpha.14 - 2026-12-16

### Added

- feat: a hundred people on the roads, one of whom speaks ([#36](https://github.com/TrogonEngine/trogon/pull/36))
- feat(together): walk one world with others ([#35](https://github.com/TrogonEngine/trogon/pull/35))
- feat(tour): walk a generated world from the hub to every landmark ([#33](https://github.com/TrogonEngine/trogon/pull/33))
- feat(plugin): serve Go process plugins and ship useful examples ([#25](https://github.com/TrogonEngine/trogon/pull/25))
- feat: newgame, assetbake pak and the trogonengine module paths ([#24](https://github.com/TrogonEngine/trogon/pull/24))
- feat(netcode): carry commands over a bad link ([#34](https://github.com/TrogonEngine/trogon/pull/34))
- feat(assetbake): bake an asset tree into a release pak ([#23](https://github.com/TrogonEngine/trogon/pull/23))

### Fixed

- fix(together): smooth remote position corrections without delaying local controls ([#42](https://github.com/TrogonEngine/trogon/pull/42))
- fix(crowd): keep walkers out of the speaker close-up ([#41](https://github.com/TrogonEngine/trogon/pull/41))
- fix(canary): check the selected GPU fork and document the module paths ([#39](https://github.com/TrogonEngine/trogon/pull/39))
- fix: unblock automatic SDK module upgrades ([#38](https://github.com/TrogonEngine/trogon/pull/38))
- fix(child): lower the priority of every thread a child has started ([#16](https://github.com/TrogonEngine/trogon/pull/16))

### Changed

- docs: update crowd measurements, replay results and Wayland checks ([#43](https://github.com/TrogonEngine/trogon/pull/43))
- docs(upstream): record which upstream changes our forks carry ([#27](https://github.com/TrogonEngine/trogon/pull/27))
- test: cover mesh triggers and the new physics queries through the plugin ([#26](https://github.com/TrogonEngine/trogon/pull/26))
- docs: clarify module workspaces, fork resolution and ownership ([#37](https://github.com/TrogonEngine/trogon/pull/37))
- docs: plan M8, M9 and M10 ([#31](https://github.com/TrogonEngine/trogon/pull/31))
- docs(platforms): goffi no longer tests Alpine ([#28](https://github.com/TrogonEngine/trogon/pull/28))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.13...v0.1.0-alpha.14)

## v0.1.0-alpha.13 - 2026-12-14

### Added

- feat(packaging): verify SDK tool provenance and restore bundles offline ([#18](https://github.com/TrogonEngine/trogon/pull/18))
- feat(tools): verify an SDK update on Waterworks and the lamps example ([#15](https://github.com/TrogonEngine/trogon/pull/15))

### Changed

- ci: run guardcheck on every pull request and push ([#22](https://github.com/TrogonEngine/trogon/pull/22))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.12...v0.1.0-alpha.13)

## v0.1.0-alpha.12 - 2026-12-14

### Changed

- Pin goffi b20c249, shader 7d50e35, gpu d54f583, platform d0c41e9 ([#14](https://github.com/TrogonEngine/trogon/pull/14))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.11...v0.1.0-alpha.12)

## v0.1.0-alpha.11 - 2026-12-14

### Changed

- Pin the forks at their synced heads ([#13](https://github.com/TrogonEngine/trogon/pull/13))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.10...v0.1.0-alpha.11)

## v0.1.0-alpha.10 - 2026-12-14

### Changed

- test: let the Blender .glb gate wait as long as the test binary allows ([#11](https://github.com/TrogonEngine/trogon/pull/11))
- docs: add the platform support matrix ([#12](https://github.com/TrogonEngine/trogon/pull/12))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.9...v0.1.0-alpha.10)

## v0.1.0-alpha.9 - 2026-12-13

### Dependencies

- chore(deps): pin physics v0.1.0-alpha.2 and host its two-plugin benchmarks ([d3631163](https://github.com/TrogonEngine/trogon/commit/d3631163f97b9261de2087b50615bcf1d7c2b5d3))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.8...v0.1.0-alpha.9)

## v0.1.0-alpha.8 - 2026-12-13

### Dependencies

- chore(deps): pin Trogon modules to their first releases and keep them updated ([94acb254](https://github.com/TrogonEngine/trogon/commit/94acb254017ba4480e364fe0da756c94953872ac))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.7...v0.1.0-alpha.8)

## v0.1.0-alpha.7 - 2026-12-13

### Added

- feat: select scene anti-aliasing in SDK windows and headless captures ([#10](https://github.com/TrogonEngine/trogon/pull/10))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.6...v0.1.0-alpha.7)

## v0.1.0-alpha.6 - 2026-12-13

### Dependencies

- chore(deps): update compatible Trogon plugin versions ([9a523a11](https://github.com/TrogonEngine/trogon/commit/9a523a11ec503db88b4b1298533726c1e437e53f))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.5...v0.1.0-alpha.6)

## v0.1.0-alpha.5 - 2026-12-13

### Changed

- Select the GPU revision with exact Vulkan depth bias ([#9](https://github.com/TrogonEngine/trogon/pull/9))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.4...v0.1.0-alpha.5)

## v0.1.0-alpha.4 - 2026-12-13

### Changed

- Update the SDK and fork documentation for platform and gpu ([#8](https://github.com/TrogonEngine/trogon/pull/8))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.3...v0.1.0-alpha.4)

## v0.1.0-alpha.3 - 2026-12-13

### Added

- Run Rust, C++ and other external plugins through the Trogon SDK ([#7](https://github.com/TrogonEngine/trogon/pull/7))

### Changed

- Verify matching window and headless Vulkan capabilities in the SDK ([#5](https://github.com/TrogonEngine/trogon/pull/5))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.2...v0.1.0-alpha.3)

## v0.1.0-alpha.2 - 2026-12-13

### Added

- Publish independent module releases and generate changelogs from merged PRs ([#6](https://github.com/TrogonEngine/trogon/pull/6))

[Full comparison](https://github.com/TrogonEngine/trogon/compare/v0.1.0-alpha.1...v0.1.0-alpha.2)

## v0.1.0-alpha.1 - 2026-12-13

- Split Mixer, Diagnostics, Effects and Text into independently tagged modules and test compatible updates daily.
- Package the SDK tools with a machine-readable version matrix.
- Add Switchyard, the Ridgeline example and Linux tool bundles ([#2](https://github.com/TrogonEngine/trogon/pull/2)).
- Align SDK dependencies and supervise input and child tasks ([#1](https://github.com/TrogonEngine/trogon/pull/1)).
- Point modules at the renamed Shader fork ([#3](https://github.com/TrogonEngine/trogon/pull/3)).
- Document the native GPU roadmap and simplify the SDK guides ([#4](https://github.com/TrogonEngine/trogon/pull/4)).
