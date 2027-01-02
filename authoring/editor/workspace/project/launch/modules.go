package launch

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/window"
)

// RendererPages is the schema shared by Studio and headless game hosts.
// Each call returns independently owned descriptors.
func RendererPages() []module.Page {
	number := func(id, label, help, unit, zero string, options ...int) module.Field {
		f := module.Field{ID: id, Label: label, Help: help, Unit: unit, Default: 0, PerPlatform: true, Options: []module.Option{{Value: 0, Label: zero}}}
		for _, v := range options {
			f.Options = append(f.Options, module.Option{Value: v})
		}
		return f
	}
	toggle := func(id, label, help string, enabled bool) module.Field {
		return module.Field{ID: id, Label: label, Help: help, Default: enabled, PerPlatform: true, Options: []module.Option{{Value: false}, {Value: true}}}
	}
	return []module.Page{
		{ID: "render.memory", Label: "GPU resources", ApplyAt: "Player launch", Fields: []module.Field{
			number("ceiling_mib", "Memory ceiling", "Can lower the Rendering budget.", "MiB", "No extra cap", 16, 32, 64, 128, 256, 512, 1024, 2048, 4096, 8192, 16384, 32768, 65536),
			number("deferred_mib", "Deferred deletion", "Wait for old GPU resources above this limit.", "MiB", "Renderer default", 32, 64, 128, 256, 512, 1024),
			number("frames", "Frames in flight", "Limit frames queued on the GPU.", "", "Renderer default", 1, 2, 3, 4),
			number("bucket_px", "Target size step", "Round render targets up to this step.", "px", "Renderer default", 1, 16, 32, 64, 128, 256),
		}},
		{ID: "render.pipeline", Label: "GPU pipeline", ApplyAt: "Scene controls in viewport and player", Fields: []module.Field{
			number("probe_px", "Probe resolution", "Size of each reflection cube face.", "px", "Renderer default", 16, 32, 64, 128, 256),
			number("variants", "Shader variants", "Maximum variants per shader.", "", "Renderer default", 16, 32, 64, 128, 256, 512, 1024),
			toggle("occlusion", "Occlusion culling", "Skip meshlets hidden by other geometry.", true),
			toggle("prewarm", "Background warmup", "Prepare shaders before first use.", true),
			number("local_lights", "Local lights per view", "Limit point and spot lights for both CPU and GPU clustering.", "", "Renderer default (256)", 256, 512, 1024),
			toggle("gpu_clusters", "GPU light clustering", "Group 64 or more local lights on supported Vulkan, DX12 and Metal GPUs. Uses 182–242 KiB extra per view.", false),
			toggle("virtual_shadows", "Virtual shadows", "Cache sun shadows by quadrant and share shadow pages among local lights. Detail can decrease when many lights cast shadows.", false),
			toggle("gpu_instances", "GPU instance culling", "Keep large opaque batches on the GPU and draw only visible instances.", false),
			toggle("gpu_shadow_culling", "GPU shadow culling", "Filter large batches of shadow casters on the GPU.", false),
			toggle("gpu_shadow_invalidation", "GPU shadow updates", "Select changed sun and local shadow maps or pages on Vulkan. Enables GPU shadow culling.", false),
			toggle("redraw_on_change", "Reuse static views", "Skip unchanged frames after lighting and temporal effects settle.", true),
			number("pixel_lights", "Local lights per pixel", "Bound the number of lights evaluated on each surface, particle and decal.", "", "All lights in the cluster", 8, 16, 32, 64, 128),
			toggle("optical_blend", "Order-independent transparency", "Mix overlapping glass, hair and smoke in one HDR buffer. Explicit layer ordering takes priority.", false),
			toggle("adaptive_instances", "Adaptive instance culling", "Choose GPU visibility for large batches when many objects are offscreen. GPU instance culling forces it on.", true),
			number("screen_bounce", "Screen-space bounce (%)", "Gather diffuse light from nearby visible surfaces. Start at 35 percent.", "", "Off", 15, 35, 50, 75, 100, 150, 200),
			toggle("deep_transparency", "Extra transparent layers", "Double the layer limits for glass shadows, ordered transparency and pixel GI. Uses more GPU memory.", false),
			toggle("transparent_shadows", "Transparent shadows in player", "Allow translucent surfaces to cast shadows at player launch. Extra layers enable textured glass shadows.", false),
		}},
		{ID: "render.features", Label: "Ray tracing and streaming", ApplyAt: "Viewport and player", Fields: []module.Field{
			toggle("hardware_ray_queries", "Hardware ray queries", "Use native traversal when available, with compute fallback.", false),
			toggle("geometry_streaming", "Geometry streaming", "Load detail progressively on large meshes.", false),
			toggle("virtual_textures", "Virtual textures", "Stream tiles of large base color maps.", false),
		}},
		globalIlluminationPage(),
	}
}

// Keep the GI controls on one page. Disabled fields retain their authored
// values, so re-enabling the page at another layer restores the same policy.
func globalIlluminationPage() module.Page {
	option := func(id, label, help string, def any, choices ...any) module.Field {
		f := module.Field{ID: id, Label: label, Help: help, Default: def, PerPlatform: true, Requires: "enabled"}
		for _, value := range choices {
			f.Options = append(f.Options, module.Option{Value: value})
		}
		return f
	}
	return module.Page{ID: "render.gi", Label: "Global illumination", ApplyAt: "Viewport and player", Fields: []module.Field{
		{ID: "enabled", Label: "Dynamic GI", Help: "Update indirect lighting from scene meshes and lights.", Default: false, PerPlatform: true, Options: []module.Option{{Value: false}, {Value: true}}},
		{ID: "quality", Label: "Probe grid", Help: "A denser grid follows finer changes in lighting.", Default: "medium", PerPlatform: true, Requires: "enabled", Options: []module.Option{
			{Value: "low", Label: "Low"}, {Value: "medium", Label: "Medium"}, {Value: "high", Label: "High"},
		}},
		option("bounces", "Bounces", "Limit surface hits along each lighting path.", 3, 1, 2, 3, 4, 5, 6, 7, 8),
		option("rays", "Rays per probe", "More rays reduce noise and cost more per probe.", 64, 8, 16, 32, 64, 128, 256, 512, 1024, 2048, 4096),
		option("probe_budget", "Probes per frame", "A larger budget reacts faster to lighting changes.", 32, 1, 2, 4, 8, 16, 32, 64, 128, 256, 512, 1024, 2048, 4096),
		option("specular", "Specular transport", "Include reflections and refraction with two or more bounces.", false, false, true),
	}}
}

// PlayerPages lists the built-in settings shared by Studio and game hosts.
func PlayerPages() []module.Page {
	return append(RendererPages(), AudioPage())
}

// ConfigFor resolves a specific build target and optional per-launch
// overrides without writing either back to the project.
func ConfigFor(s project.Settings, target string, transient module.Values) (window.Config, render.Config, error) {
	return resolve(s, target, transient, nil)
}

func resolve(s project.Settings, target string, transient module.Values, report *Report, device ...module.Layer) (window.Config, render.Config, error) {
	w, r, err := baseConfig(s)
	if err != nil {
		return w, r, err
	}
	layers := s.ModuleLayers(target, transient)
	// Device defaults follow the target, before any explicit launch values.
	at := len(layers)
	if transient != nil {
		at--
	}
	layers = slices.Insert(layers, at, device...)
	pages := PlayerPages()
	for _, p := range pages {
		fields, err := p.Resolve(layers...)
		if err != nil {
			return window.Config{}, render.Config{}, err
		}
		if report != nil {
			for _, f := range p.Fields {
				v := fields[f.ID]
				report.Fields[p.ID+"/"+f.ID] = Setting{Value: v.Value, Source: v.Source, Enabled: v.Enabled}
			}
		}
		switch p.ID {
		case "render.memory":
			limit := uint64(fields["ceiling_mib"].Value.(int)) << 20
			if limit > 0 && (r.VRAMBudget == 0 || r.VRAMBudget > limit) {
				r.VRAMBudget = limit
			}
			r.DeferredBytes = uint64(fields["deferred_mib"].Value.(int)) << 20
			r.FramesInFlight = fields["frames"].Value.(int)
			r.TargetBucket = uint32(fields["bucket_px"].Value.(int))
		case "render.pipeline":
			r.ProbeSize = uint32(fields["probe_px"].Value.(int))
			r.MaxVariants = fields["variants"].Value.(int)
			r.NoOcclusionCulling = !fields["occlusion"].Value.(bool)
			r.NoBackgroundPrewarm = !fields["prewarm"].Value.(bool)
			r.LocalLights = fields["local_lights"].Value.(int)
			r.OrderIndependentTransparency = fields["optical_blend"].Value.(bool)
			r.ScreenBounce = float32(fields["screen_bounce"].Value.(int)) / 100
			r.DeepTransparency = fields["deep_transparency"].Value.(bool)
			r.TransparentShadows = fields["transparent_shadows"].Value.(bool)
			r.PixelLights = fields["pixel_lights"].Value.(int)
			r.GPUClusters = fields["gpu_clusters"].Value.(bool)
			r.VirtualShadows = fields["virtual_shadows"].Value.(bool)
			r.VirtualSunShadows = r.VirtualShadows
			r.GPUInstances = fields["gpu_instances"].Value.(bool)
			r.GPUShadowInvalidation = fields["gpu_shadow_invalidation"].Value.(bool)
			r.GPUShadowCulling = fields["gpu_shadow_culling"].Value.(bool) || r.GPUShadowInvalidation
			r.RedrawOnChange = fields["redraw_on_change"].Value.(bool)
			w.RedrawOnChange = r.RedrawOnChange
			r.AdaptiveInstances = fields["adaptive_instances"].Value.(bool)
		case "render.features":
			r.HardwareRayQueries = fields["hardware_ray_queries"].Value.(bool)
			if r.HardwareRayQueries {
				r.Preset = "Default"
			}
			r.GeometryStreaming = fields["geometry_streaming"].Value.(bool)
			r.VirtualTextures = fields["virtual_textures"].Value.(bool)
		case "render.gi":
			if fields["enabled"].Value.(bool) {
				r.DynamicGI = render.GIConfig{
					Enabled:     true,
					Quality:     fields["quality"].Value.(string),
					Bounces:     fields["bounces"].Value.(int),
					Rays:        fields["rays"].Value.(int),
					ProbeBudget: fields["probe_budget"].Value.(int),
					Specular:    fields["specular"].Value.(bool),
				}
			}
		case "audio.mixer":
			if report != nil {
				report.Audio = audioConfig(fields)
			}
		default:
			return window.Config{}, render.Config{}, fmt.Errorf("no launch adapter for %q", p.ID)
		}
	}
	if report != nil {
		report.Budget = r.VRAMBudget
		report.Unsupported = unsupported(pages, layers)
	}
	return w, r, nil
}
