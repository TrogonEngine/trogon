# Asset overrides

The asset plugin uses [Trogon Mods](https://github.com/TrogonEngine/trogon/tree/main/content/mods)
for discovery, load order and preferences. A game that registers only
`assets.NewPlugin` gets automatic asset overrides from `mods/` beside the
executable. Set `Config.ModsDir` to change that location.

To share the manager with gameplay scripts, add the independent plugin.
The asset plugin supplies the decoder and registry limit during Build
and reads the shared manager during Init.

```go
import (
    "github.com/trogonengine/trogon/content/assets"
    "github.com/trogonengine/trogon/content/mods/manager"
    modruntime "github.com/trogonengine/trogon/content/mods/runtime"
)
```

```go
options := manager.Options{Dir: dir, API: game.ModAPI(), OpenPack: assets.OpenModPack}
plugins := []core.Plugin{
    modruntime.NewPlugin(options),
    assets.NewPlugin(assets.Config{Source: source}),
}
```

Use the same options for the F1 menu and CLI. Pass `DisableMods: true`
to the asset plugin and omit the explicit mod and menu plugins for safe
mode. Standalone registries always use their configured source.
