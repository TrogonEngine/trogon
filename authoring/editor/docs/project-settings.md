# Project settings

Use **Ctrl+.** in Studio to set up one project. The **gear** in the top bar opens the same panel. Studio keeps a draft until you choose **Apply** or press **Ctrl+S** inside the panel. The shared file is `trogon.project.json` in the project root. It can be checked into source control.

## Lighting, device profiles and audio

- Configure dynamic global illumination in Studio and game launches, including probe grid density, bounces, rays, probes per frame and specular transport.
- Choose inherited renderer settings from device profiles and inspect the matching rule and effective memory budget in Studio's configuration report.
- Detect the host graphics adapter with `-detect-device`. Configure voice limits, sample rate and mono or stereo output in Studio and verify the settings with an offline mixer workload.

## Set up a project

1. Open a project with `studio -project /path/to/project`. Add `-scene scenes/start.scene` to open a particular scene.
2. Under **General**, enter the project name and, optionally, the team, version label and application ID. Use a reverse-domain identifier such as `org.example.forest`. Enable **Project in window title** in Startup to display the name.
3. Under **Maps & startup**, click **Studio maps**. Type part of the path to filter the list, then click a scene. To save several tabs as a set, first open them together with `-scene scenes/a.scene,scenes/b.scene` and select the multi-scene entry. Choose **None** for a project that opens without a screen.
4. Select **Editing** and choose a snap distance. Each Studio override starts at **Inherit** and shows your current personal value. Click the undo arrow beside an override to restore inheritance. **Reset section** resets every setting in the current section.
5. Choose **Apply**. The next time you open the project without explicit file flags, Studio uses the new startup files.

## Choose the program that Play runs

**Maps & startup → Go program** names the folder of the Go main package that Play builds and runs. Choose **None** to play the scene inside Studio. The list shows the main packages of the project.

A program is code that came with the project, so opening a project never builds or runs it. The first time you press **Play** or **Build game**, Studio names the program and asks whether you trust it. Your answer counts for this project folder and this program. Studio keeps it in `trusted-programs.json` beside your personal `settings.json`, never in the project. The `-preview` flag names a program too, wins over this setting and counts as trust.

## Search and leave

**Ctrl+F** searches across sections. Click the middle of a choice to search its values. The arrow buttons beside the page count move through longer lists. **Esc** leaves a choice list or cancels the current text edit. **Cancel** closes the panel without writing the draft.

## Find changed settings

Click a star next to a field to pin it. The star button above the settings shows only favorites. **Modified** shows values that differ from their defaults, including explicit overrides of inherited settings. These filters work together with **Ctrl+F** across sections. Click the reset arrow on a row to restore the default or inheritance. To return to the last saved value instead, use **Review → Revert**.

Favorites follow you across projects. Studio stores them in `project-favorites.json` beside your personal `settings.json`. Starring a field takes effect immediately, even if you cancel the project draft.

## Transfer settings between projects

Use **Presets** to copy one group from the current draft. Choose **Rendering**, **Player window**, **Maps & startup**, **3D preview**, **Studio overrides** or a registered module page. Project identity, other profiles and personal preferences stay out of the export.

1. In the source project, open **Presets** and choose the export group. For a module, first select its platform in **Modules**. Use **Copy JSON**, or enter a unique name and choose **Export preset**. Studio saves a JSON file under `presets` beside your personal settings. Names accept 1–48 letters, numbers, spaces, hyphens or underscores. Existing files are never overwritten.
2. In the destination project, open the intended setup and choose **Presets**. Select a saved preset and click **Preview import**, or use **Preview clipboard**. Studio checks the data, installed module fields and project-relative paths before showing changes. Presets are limited to 64 KiB.
3. Check the differences. The preset replaces the group's known settings, so omitted fields can return to defaults. A platform-specific module preset affects that platform across all profiles. Unrecognized settings already in the destination module survive.
4. **Discard** returns to the preset picker. **Use in draft** stages the changes and opens **Review**. Revert any individual changes you want to skip. **Apply** saves to the destination project. **Cancel** discards the draft.

## Save and compare setups

Use a named profile for a recurring task such as level editing, presentation or testing on a smaller display. Each profile captures the game map, player window and renderer, Studio startup files, preview and project overrides. An inherited preference continues to use each developer’s own value. The project name, company, version and application ID stay shared.

1. Make changes in Project settings. Open **Profiles**, enter a unique name such as `Art review` and choose **Save copy**. The copy reflects the draft at that moment. Names are case-sensitive and can contain up to 40 printable characters. **Default** is reserved.
2. Choose **Review** to see the saved and draft values side by side. **Revert** restores one field or one profile entry. To save a new profile while keeping the previous default, revert the setup edits and leave the new profile entry in the draft.
3. Choose **Apply** to write the draft and profiles to the same project file. **Cancel** discards all pending changes.
4. To edit the new profile directly, launch Studio with its name.

```sh
studio -project /path/to/project -profile "Art review"
```

The footer identifies the setup being edited. A named launch saves setup changes to that profile. Launch without `-profile` to edit the default setup. Other profiles stay available under **Profiles**. To copy a different setup into the open one, pick it and choose **Compare**, then go back and confirm **Load into draft**. You can still revert fields before Apply. **Replace** updates a saved copy from the current draft. **Delete** removes a copy. Each of these actions requires a second click, then Apply to write the file.

A missing profile name stops a normal launch. Explicit file flags still win over the profile's startup choices. A game host can call `project.ReadProfile(root, "Art review")` in place of `project.ReadSettings(root)` in the example below. The host chooses the name explicitly.

## Adjust the 3D preview

**Stage lighting** controls the background, sun color and direction, ambient fill and shadow distance. Turn on **Performance → Preview shadows** for shadows. **Camera & floor** controls elevation, opening heading, near clipping, grid spacing and colored axes. The heading applies to a scene you open for the first time and when you edit it. After that, Studio returns to where you left the camera. Other adjustments preserve your current orbit.

These controls affect the Studio preview only. A finer floor grid leaves snapping unchanged. Use **Editing → Snap spacing** to change movement. The floor is hidden on terrain and when **Viewport → 3D floor grid** is off.

For planned settings, delivery order and plugin ownership, see the [Studio settings roadmap](https://trogonengine.github.io/docs/trogon/settings-roadmap/).

## Module settings

Open **Ctrl+. → Modules**. Pick **GPU resources**, **GPU pipeline · 1**, **GPU pipeline · 2**, **Ray tracing and streaming**, **Global illumination** or **Audio mixer** in the first menu. The second menu selects **All platforms**, **Linux**, **Windows** or **macOS**. Use **Ctrl+F** to find a field across providers, or press **Up** and **Down** to move between pages. The selected target stays active in search results.

Choose **Inherit** or click the undo arrow to remove an override. The row shows the source and the inherited value. A specific value, even if it matches today's default, stays pinned. **Reset section** clears overrides on the visible page for this target. **Review** shows pending edits across all targets and lets you revert one at a time. **Apply** writes the draft. The game host reads these settings at player launch. Studio also applies **Ray tracing and streaming** and **Global illumination** immediately to its viewport using the current machine’s platform. Editing an override for a different platform leaves the viewport unchanged.

| GPU resources | Allowed values | Effect |
| --- | --- | --- |
| Memory ceiling | No extra cap or powers of two from 16 to 65,536 MiB | The smaller nonzero limit from here and **Rendering → Video memory budget** wins. The device can lower it further. Texture uploads may discard high-detail mip levels. |
| Deferred deletion | Renderer default or powers of two from 32 to 1,024 MiB | The renderer waits for old GPU objects to be freed when the queue exceeds this size. |
| Frames in flight | Renderer default or 1–4 | Bounds how many frames the GPU can work on at once. |
| Target size step | Renderer default or 1, 16, 32, 64, 128, 256 px | Rounds allocations up to a multiple of the step. Choose 1 for exact sizes. |

| GPU pipeline | Allowed values | Effect |
| --- | --- | --- |
| Probe resolution | Renderer default or powers of two from 16 to 256 px | Sets the side of each reflection cube face. |
| Shader variants | Renderer default or powers of two from 16 to 1,024 | Limits the variants kept per shader. |
| Occlusion culling | On by default | Skips meshlets hidden behind other geometry. |
| Background warmup | On by default | Prepares built-in pipelines before first use. |
| Local lights per view (`local_lights`) | Renderer default (256), 256, 512 or 1,024 | Limits the number of point and spot lights selected for each view with either CPU or GPU clustering. |
| GPU light clustering (`gpu_clusters`) | Off by default | Groups local lights on supported Vulkan, DX12 and Metal GPUs in perspective views with at least 64 local lights. Other views and unsupported devices use the CPU. |
| Virtual shadows (`virtual_shadows`) | Off by default | Shares shadow pages among point and spot lights. Sun shadows stay unchanged. |
| GPU instance culling (`gpu_instances`) | Off by default | Keeps large opaque batches on the GPU and draws visible instances with indirect commands. |
| GPU shadow culling (`gpu_shadow_culling`) | Off by default | Filters batches of at least 256 casters per shadow map on supported devices. |
| GPU shadow updates (`gpu_shadow_invalidation`) | Off by default | Also enables GPU shadow culling. Vulkan checks stable sun cascades, local maps and virtual pages shared by multiple views. Small and large caster batches can share the GPU path. |
| Reuse static views (`redraw_on_change`) | On by default | Keeps simulation running and requests a new window image only for a visual change, pending rendering work or a host redraw. Disable this for custom rendering that changes outside the scene without reporting a view revision. |
| Adaptive instance culling (`adaptive_instances`) | On by default | Samples visibility on Vulkan in scenes of at least 1,024 objects. Dense views can bypass GPU compaction. GPU instance culling forces supported GPU paths. |

On **GPU pipeline · 1**, raising **Local lights per view** from 256 to 1,024 increases each view’s light masks from 108 KiB to 432 KiB and its light records from 16 KiB to 64 KiB. **GPU light clustering** adds 182 KiB per view at 256 lights or 242 KiB at 1,024.

Open **GPU pipeline · 2** for the instance, shadow and offscreen reuse settings. At normal quality, enabling this setting gives point and spot lights a shared pool of 48 pages in 12 depth layers, each half the width and height of a full shadow map. When demand exceeds the available pages, some shadows use coarser detail. With the setting off, the renderer has 12 full-size local shadow maps. To try virtual shadows for one launch, pass `-set render.pipeline/virtual_shadows=true`.

Applying scene reuse, instance culling, GPU light clustering and shadow controls updates the Studio viewport and future player launches. The viewport uses the current platform. Allocation limits, warmup and light budgets take effect at player launch. To try 512 lights with GPU clustering for one launch, pass `-set render.pipeline/local_lights=512 -set render.pipeline/gpu_clusters=true`. Set `local_lights` to 0 to use the renderer default.

| Ray tracing and streaming | Default | Effect |
| --- | --- | --- |
| Hardware ray queries | Off | Requests native traversal on supported devices with a compute fallback. |
| Geometry streaming | Off | Streams detail for eligible large meshes. |
| Virtual textures | Off | Loads large base color maps in tiles. |

The page stores its three switches under `render.features` as `hardware_ray_queries`, `geometry_streaming` and `virtual_textures`. Standalone players receive these flags through `launch.ConfigFor`. Hardware queries select the Default quality preset at startup. Native traversal requires a build with `-tags trogon_rayquery` and a supported Vulkan device.

| Global illumination | Allowed values | Effect |
| --- | --- | --- |
| Dynamic GI (`enabled`) | Off by default | Update indirect lighting from scene meshes and lights. |
| Probe grid (`quality`) | Low, Medium (default), High | A denser grid captures smaller changes in lighting and takes more probes to refresh. |
| Bounces (`bounces`) | 1–8, default 3 | Limit the number of surfaces each light path visits. |
| Rays per probe (`rays`) | Powers of two from 8 to 4096, default 64 | More rays reduce noise and increase GPU work per probe. |
| Probes per frame (`probe_budget`) | Powers of two from 1 to 4096, default 32 | A larger budget refreshes lighting faster and increases work per frame. |
| Specular transport (`specular`) | Off by default | Include reflected and refracted light in indirect diffuse lighting with at least two bounces. |

Turning **Dynamic GI** off keeps the other five settings in `render.gi`. With built-in lighting, the renderer updates probes on supported Vulkan, DX12 and Metal GPUs. The **Low** renderer preset suspends updates even when GI is on. Choosing **Low** for the probe grid only changes its density.

Studio retains mesh, material and texture sources so you can enable GI after loading a scene. A game offering the same toggle should set `render.Config.RetainGISources` before creating the renderer and call `Renderer.SetDynamicGI` between frames.

| Audio mixer | Allowed values | Effect |
| --- | --- | --- |
| Voice limit | Powers of two from 1 to 128, default 32 | Limits how many voices mix at once. Higher priority sounds take precedence. |
| Sample rate | 22050, 24000, 32000, 44100, 48000 or 96000 Hz | Sets mixer output rate. The default is 48000 Hz. |
| Output layout | Mono (1) or stereo (2) | Sets the number of output channels. The default is stereo. |

To create the mixer in a game, call `report.Audio.NewMixer()` on the result of `launch.ReportFor` or `launch.DeviceConfigFor`. Use the same rate and channel count for the audio output device. Changing these settings takes effect on the next player launch.

### Scope and storage

For module values, the last layer with an explicit value wins.

1. The provider supplies defaults.
2. The project supplies shared values in `modules`.
3. A named setup supplies its own `profiles.<name>.modules`. **Save copy** captures explicit values from the current setup. Absent fields continue to inherit.
4. A target supplies `platforms.<os>` for fields marked `PerPlatform`. Target edits are shared across **all profiles**, even while editing a named setup.
5. A host using `launch.DeviceConfigFor` can apply a [device profile](#match-a-renderer-profile-to-the-device) and its ancestors.
6. A game can pass temporary overrides to `launch.ConfigFor` or `launch.DeviceConfigFor`. These remain in memory.

`launch.Config` uses the running OS. To test Windows from another OS, call `launch.ConfigFor(file.Values, "windows", nil)`. This example sets the project ceiling to 512 MiB and lowers it on Windows.

```json
{
  "schema_version": 1,
  "modules": { "render.memory": { "ceiling_mib": 512 } },
  "platforms": {
    "windows": { "render.memory": { "ceiling_mib": 256 } }
  }
}
```

A missing provider leaves its JSON in place. Studio flags unavailable modules, retains unknown fields on unrelated edits and shows whole-provider changes when loading a different setup. Reinstall the provider in the host to edit its fields again. A project cannot install code or use module data to modify your personal autosave or update settings.

### Inspect the effective renderer configuration

Run either command from the editor repository. Both print the same JSON without opening a window. The optional `-set` flag can be repeated. Values apply only to this invocation.

```sh
go run ./cmd/studio -project examples/module-settings -profile Compact -target linux -config-report -set render.memory/ceiling_mib=32
go run ./examples/module-settings -profile Compact -target linux -config-report -set render.memory/ceiling_mib=32
```

For example, preview the settings for a high-density grid with a budget of 16 probes per frame.

```sh
go run ./cmd/studio -project examples/module-settings -target linux -config-report -set render.gi/enabled=true -set render.gi/quality=high -set render.gi/probe_budget=16
```

The report lists each renderer and mixer field, the layer that supplied it, and whether it is enabled. The effective byte budget also respects any lower project limit. Zero leaves that limit to the device. The Studio memory ceiling row previews the same budget before you apply the draft. Unsupported provider and field IDs appear without their values. Keep credentials out of profile and field names.

### Match a renderer profile to the device

Pass a device catalog to the sample or Studio's report command. The host supplies the platform, device class and memory. These examples simulate a desktop with 512 MiB of video memory.

```sh
go run ./cmd/studio -project examples/module-settings -config-report -target linux -device-profiles examples/module-settings/devices.json -device-kind desktop -vram-mib 512
go run ./examples/module-settings -target linux -device-profiles examples/module-settings/devices.json -device-kind desktop -vram-mib 512
```

The [example catalog](../examples/module-settings/devices.json) selects `constrained` for this device. It inherits the 16 MiB ceiling from `safe` and disables shader prewarming. Try 4096 MiB for `desktop` or an unknown class for the `safe` fallback. The JSON report gives the chosen profile, matching rule or fallback reason, and source of each value.

Profiles are checked in file order. The first matching rule wins. A rule can combine `target`, `kind`, `min_vram_mib` and `max_vram_mib`. All its conditions must match. Bounds are inclusive positive integers. Unknown memory (zero) satisfies no memory bound. Each profile may extend one parent. Only settings are inherited. The fallback must name a profile, and missing parents or cycles invalidate the entire catalog.

Device settings apply after the project, named setup and target. Parents apply before children, and explicit `-set` values win. The project's separate rendering budget can still impose a lower cap. With no catalog, device selection is disabled. Game hosts can pass their own facts and catalog bytes to `launch.DeviceConfigFor` at startup. The command-line sample uses the null renderer for measurements. Studio uses these flags only for `-config-report`.

### Detect the host adapter

Use `-detect-device` with a catalog on the host OS. Omit the simulated device flags. The probe briefly opens and closes the renderer's preferred headless adapter. An unavailable adapter selects the catalog fallback. A CPU Vulkan driver reports `cpu`, which selects `safe` in this example.

```sh
go run ./cmd/studio -project examples/module-settings -config-report -device-profiles examples/module-settings/devices.json -detect-device
go run ./examples/module-settings -device-profiles examples/module-settings/devices.json -detect-device
```

The report's `detection` object contains availability, device class and the current memory budget when available. Only discrete GPUs supply a budget. It can vary across runs and represents the driver's current allowance for the process. Shared or unavailable memory stays unknown. Adapter names, device IDs and driver strings stay out of the report. A game that already has an adapter can use `launch.DeviceFromCaps(dev.Caps())` to classify it without opening another device.

### Verify mixer priorities

The sample renders 512 audio frames offline. A quiet voice cue competes with 63 louder effects. At one voice, only the cue should be audible. At 64 voices, every sound should be audible. No speakers are needed.

```sh
go run ./examples/module-settings -set audio.mixer/voices=1 -set audio.mixer/channels=1
go run ./examples/module-settings -set audio.mixer/voices=64
```

Check `mixed`, `priority_audible` and `lowest_audible` in the output. The catalog selects 32 voices at 48000 Hz stereo for desktop, 16 at 24000 Hz stereo for constrained devices, and 8 at 24000 Hz mono for the safe fallback.

### Verify the renderer budget

Run these commands from the editor repository. The sample uploads the same eight textures to the renderer's null device and reports its allocation counters. It needs neither a desktop nor a physical GPU.

```sh
go run ./examples/module-settings
go run ./examples/module-settings -profile Compact
```

The sample's project ceiling is 128 MiB. The 16 MiB **Compact** profile should report more dropped mips and fewer resident texture bytes. To try your own settings, add `-project /path/to/project` and choose a profile that exists there. These counters measure mip selection in the test backend. Measure performance separately on your target hardware.

### Register a plugin page

Define a page in a package shared with the runtime. A field's default determines its type. List the allowed boolean, integer or string values, including the default. Set `Requires` to a boolean field ID on the same page to disable dependent controls when that switch is off. The saved value survives while disabled.

```go
var audio = module.Page{
    ID: "example.audio", Label: "Audio", ApplyAt: "Player launch",
    Fields: []module.Field{{
        ID: "voices", Label: "Voice limit", Help: "Maximum simultaneous voices.",
        Default: 32, PerPlatform: true,
        Options: []module.Option{{Value: 16}, {Value: 32}, {Value: 64}},
    }},
}

// In the Studio plugin's Build method
func (p AudioPlugin) Build(app *core.App) error {
    return extension.Settings(app).Register(audio)
}
```

Import `github.com/trogonengine/trogon/authoring/editor/workspace/project/module` in the shared package. Only the Studio plugin needs `github.com/trogonengine/trogon/authoring/editor/extension`. Compose that plugin in `studio.Config.Plugins`. Register during **Build**, before Studio takes its snapshot in **Init**. Duplicate page IDs and invalid descriptors fail registration.

The game calls `audio.Resolve(file.Values.ModuleLayers(target, nil)...)`, checks the error and reads `fields["voices"].Value.(int)` when `fields["voices"].Enabled`. A host writing settings directly should call `file.Values.CheckModules(pages)` before `file.Save(file.Values)`. Studio performs this check for every registered provider, saved profile and platform before Apply. See the [renderer adapter](https://github.com/TrogonEngine/trogon/blob/main/authoring/editor/workspace/project/launch/modules.go) for a working consumer.

## Which settings take effect?

| Scope | Behavior |
| --- | --- |
| User | **Ctrl+,** edits your personal defaults. Studio marks preferences with a project override. Appearance, shortcuts, saving, recovery, update checks and timers always stay personal. |
| Project | Workspace, viewport, navigation, editing and preview shadows apply when saved. Studio startup, window and other performance changes take effect when opening Studio. Removing an override restores the current personal value. |
| Launch | Explicit `-scene`, `-screen` and `-character` flags take precedence independently. An explicit `-screen=` disables the screen for that launch. |
| Update | The replacement process recovers the files that were open when Studio saved the session. A changed startup map waits for a normal launch. |
| Game | Game map, player window, rendering and mixer defaults are available to game hosts. Studio Play keeps using the current scene. |

When no Studio maps are configured, Studio looks for `scenes/marker.scene`. If that file is absent, a normal launch tries the first sorted scene with a valid sidecar. Explicit scene paths and `-recover` skip this fallback. To recover an earlier session after changing maps, pass `-recover -scene` with the original scene list.

## Example file

This example uses files in the minimal project. Omitted fields use their defaults. Paths start at the project root and use forward slashes. A missing `startup.screen` key follows the default `screens/hud.screen`. An empty string disables the screen.

```json
{
  "schema_version": 1,
  "name": "Forest",
  "app_id": "org.example.forest",
  "game_scene": "scenes/grove.scene",
  "window": { "width": 1280, "height": 720, "max_fps": 60 },
  "rendering": { "anti_aliasing": "fxaa", "scale_percent": 75 },
  "startup": {
    "scenes": ["scenes/marker.scene", "scenes/platform.scene"],
    "screen": "screens/hud.screen",
    "locale": "en"
  },
  "studio": { "snap": true, "snap-step": 50, "move": 25 }
}
```

If someone changes the file while you edit it, Studio keeps your draft open and reports the conflict. **Reload** discards the draft and loads the other version. Reapply the edits you want to keep. For invalid JSON or unsupported fields, fix the file first, then reload. For a missing scene or sidecar, supply a valid `-scene` path to reopen Studio and update the selection.

## Read player defaults in Go

A program that calls `starter.Main` uses these settings already, in its own window and in Studio's Play. Other game hosts can read the project file before constructing the window and renderer plugins. Apply device and player preferences after reading these defaults. Load `GameScene` through your own scene loader when it is set.

```go
package game

import (
    "github.com/trogonengine/trogon/authoring/editor/workspace/project"
    "github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
    "github.com/trogonengine/trogon/graphics/render"
    "github.com/trogonengine/trogon/graphics/render/window"
)

func defaults(root string) (string, window.Config, render.Config, error) {
    file, err := project.ReadSettings(root)
    if err != nil {
        return "", window.Config{}, render.Config{}, err
    }
    w, r, err := launch.Config(file.Values)
    return file.Values.GameScene, w, r, err
}
```

The quality buttons set the following starting values. Adjust individual choices afterward. The presets clear the general video memory budget. A module ceiling still applies. A custom budget is measured in MiB.

| Preset | Anti-aliasing | Scene scale | Shadow map | Sun cascades |
| --- | --- | --- | --- | --- |
| Low | Off | 50% | 512 px | 1 |
| Medium | FXAA | 75% | 1024 px | 2 |
| High | Automatic | 100% | 2048 px | 4 |

### Enable or disable an optional Studio plugin

To install or change the version of a plugin in standalone Studio, use [Manage Go extensions](../GUIDE.md#manage-go-extensions). The controls below select which linked plugins participate in the project.

In an embedded host, pass trusted add-ons through `studio.Config.OptionalPlugins`. Use `Config.Plugins` for required extensions. The Distribute example demonstrates the optional registration on a temporary copy of the project.

Open **Project settings → Modules → Plugins**. Change the selection, inspect it in **Review**, then choose **Apply** and reopen Studio. If disabling a provider would leave a required capability unavailable, Studio explains the dependency and keeps the saved file unchanged. Changes apply to all setups. A disabled plugin's stored settings survive while it is absent.

The project stores only disabled IDs in `disabled_plugins`. It cannot install or load code by name. Hosts with no optional plugins omit the selector. The Distribute scratch project is deleted on exit, so use a persistent project to test restarting.
