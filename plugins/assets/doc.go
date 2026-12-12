// Package assets is the asset plugin (§6, §11): the runtime registry that
// streams baked assets in by GUID, the VRAM account, and the file watcher
// behind hot reload. It provides [assets.CapAssets] and stores the
// [assets.Registry] and [assets.VRAM] resources. The formats are in
// contracts/assets; the bake library (importers, .meta files, the bake
// cache, the glTF importer) is plugins/assets/bake, and the texture
// block-compression codec is plugins/assets/bake/bc. A release build
// links bc (to decompress where BC sampling is missing) but not bake.
//
// # One runtime loader
//
// The registry reads baked bytes from a [Source] and decodes them with
// contracts/assets, in a dev build and a release build alike (§11):
//
//   - release: [DirSource], a directory of <guid>.g3b files (what
//     bake.Baker.Export writes), or [MemSource]; the pak reader is M6;
//   - dev: bake.Baker, which bakes sources on first use into its
//     content-addressed cache and serves the same bytes. It is also a
//     [ChangeSource], which turns on hot reload.
//
// # Loading
//
// [Registry.Request] returns a handle at once and loads in the background
// on a fixed set of loader tasks started through a core.TaskGroup (no
// bare goroutines). Jobs run highest priority first
// ([Registry.RequestPriority]). Finished loads are swapped into their
// slots by [SystemApply] in PreUpdate, within a time budget, and events
// ([assets.Event]) are delivered there, on the frame goroutine. Getters
// (Mesh, Texture, ...) take a read lock and do not allocate.
//
//   - Duplicate-load suppression: every load of a GUID goes through one
//     single-flight table, so any number of requests, scopes and tool
//     calls ([Registry.Load]) share one read and decode.
//   - Cancellation: a load's context is cancelled when its last waiter
//     leaves: the last scope holding it is released, or every Load
//     caller's context ends.
//   - Scopes: [Registry.NewScope] groups requests (a level, a UI screen);
//     [Registry.ReleaseScope] drops its holds, and an asset no scope holds
//     unloads. Assets shared by scopes load once and stay while any holds
//     them.
//   - Dependencies follow: a material requests its textures and a model
//     its meshes and materials, in the scopes holding it.
//   - Failures: a missing or corrupt asset gives an EventFailed event, a
//     typed error in its status (assets.NotFound has core.CodeNotFound)
//     and a placeholder (a magenta checker texture, a cube, a magenta
//     material with the PLACEHOLDER feature), so a broken reference is
//     visible but not fatal (§15.15). A failure is remembered for
//     RegistryConfig.FailureTTL so a hot loop of requests does not hammer
//     the disk.
//
// # Hot reload
//
// With Config.Watch and a ChangeSource, a [Watcher] task watches the
// source tree (fsnotify, falling back to polling where the OS has no
// events, such as js/wasm or network mounts) and delivers debounced
// batches of changed paths. The ChangeSource re-bakes what they affect
// (dependents too: a changed #include re-bakes its shaders) and returns
// the GUIDs whose bytes changed; [Registry.Invalidate] reloads them. A
// handle survives a reload: the slot keeps its last good contents until
// the new ones land (EventReloaded, with a new Revision), and a failed
// reload (EventReloadFailed) keeps them. The renderer and the world
// plugin subscribe to these events to rebuild pipelines and scenes.
// TestHotReloadLatencyEvents measures save-to-event latency in a 60 Hz
// loop, about 50 ms with file events and 100 ms polling, against the
// M2 gate of 200 ms; cmd/internal/integration's TestSceneReloadLatency*
// measure a scene and a prefab edit up to the rebuilt world, with the
// world plugin's scene importer, about 70 to 130 ms.
//
// # VRAM
//
// [VRAMAccount] implements [assets.VRAM]: the renderer's GPU memory is
// reported into it by category (plugins/scenerender reports the change once
// a frame), and the account tracks use, peak and a budget. When a texture would not fit the headroom, the loader drops its
// largest mips (down to RegistryConfig.MinMipEdge) before it is uploaded,
// and counts the drop; the stats are a JSON struct for the debug tools.
// RegistryConfig.DecompressTextures decodes block-compressed textures to
// RGBA8 at load for devices without BC sampling (decision 0003, option A).
package assets
