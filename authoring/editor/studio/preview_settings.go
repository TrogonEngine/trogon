package studio

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

var stageLooks = surfaces.LightingPresets()

func (e *studio) viewportLighting(sun *gfx.DirectionalLight, env *gfx.Environment) {
	if e.shared != nil && !e.flat && e.play == nil {
		applyLighting(e.shared.Values.Preview, sun, env)
	}
}

func applyLighting(s project.PreviewSettings, sun *gfx.DirectionalLight, env *gfx.Environment) {
	if s.Outdoor > 0 && s.Outdoor <= len(stageLooks) {
		look := stageLooks[s.Outdoor-1]
		sun.Color, sun.Direction = look.Sun.Color, look.Sun.Direction
		env.Sky, env.Exposure, env.AO, env.Bloom = look.Environment.Sky, look.Environment.Exposure, look.Environment.AO, look.Environment.Bloom
	}
	switch s.Weather {
	case 1:
		env.Climate = weather.Climate{Wetness: .7, Puddles: .34}
	case 2:
		env.Climate = weather.Climate{Wetness: 1, Puddles: .85, Rain: 1}
	case 3:
		env.Climate = weather.Climate{Snow: 1}
	}
}

var backdrops = []mgl32.Vec4{{.014, .016, .018, 1}, {.06, .09, .14, 1}, {.28, .52, .81, 1}, {.88, .86, .80, 1}, {0, 0, 0, 1}}
var lightColors = []vec{{1, .95, .9}, {1, 1, 1}, {1, .72, .45}, {.65, .8, 1}}
var lightDirections = []vec{{-.5, -1, -.3}, {1, -.75, 0}, {-1, -.75, 0}, {0, -.75, -1}, {0, -.75, 1}}

func previewSections(s *project.PreviewSettings) []settingsSection {
	named := func(id, label, help string, n *int, names ...string) setting {
		return projectChoice(id, label, help, names, *n, func(i int) { *n = i })
	}
	axes := 0
	if s.HideAxes {
		axes = 1
	}
	looks := []string{"Manual"}
	for _, look := range stageLooks {
		looks = append(looks, look.Name)
	}
	return []settingsSection{
		{"Stage lighting", "light", []setting{
			named("outdoor", "Outdoor lighting", "Override the manual sky, sun colour and direction in this viewport.", &s.Outdoor, looks...),
			named("backdrop", "Background", "Colour behind the scene.", &s.Backdrop, "Graphite", "Slate", "Sky", "Paper", "Black"),
			named("sun-color", "Sun colour", "Tint the directional light.", &s.SunColor, "Studio", "Neutral", "Warm", "Cool"),
			named("sun-direction", "Sun direction", "Choose the side the light comes from.", &s.SunDirection, "Studio", "Left", "Right", "Front", "Back"),
			playerNumber("ambient", "Ambient light", "Fill shadowed surfaces.", &s.Ambient, 0, []int{0, 5, 10, 20, 35, 50, 65, 80, 100}, units("%", "Default · 55%")),
			playerNumber("shadow-distance", "Shadow distance", "Range when preview shadows are on.", &s.ShadowDistance, 0, []int{0, 5, 10, 20, 50, 75, 100, 200, 500}, units(" m", "Default · 35 m")),
		}},
		{"Camera & floor", "grid", []setting{
			named("weather", "Surface weather", "Preview the response of scene materials to water or snow.", &s.Weather, "Scene", "Damp", "Rain", "Snow"),
			playerNumber("elevation", "Camera elevation", "Tilt the camera down toward the scene.", &s.Elevation, 0, []int{0, 5, 10, 15, 25, 30, 35, 45, 60, 75, 89}, units("°", "Studio")),
			playerNumber("heading", "Opening heading", "Set the starting horizontal angle.", &s.Heading, 0, []int{0, 45, 90, 135, 180, 225, 270, 315, 360}, units("°", "Studio")),
			playerNumber("near", "Near clip plane", "Hide geometry closer to the camera.", &s.Near, 0, []int{0, 1, 2, 10, 15, 20, 25, 50}, units(" cm", "Default · 5 cm")),
			playerNumber("grid-spacing", "3D grid spacing", "Visual guide only. Snapping is separate.", &s.GridSpacing, 0, []int{0, 5, 10, 25, 50, 200, 500, 1000}, units(" cm", "Default · 1 m")),
			projectChoice("grid-axes", "3D axes", "Colour the origin lines on the floor.", []string{"On", "Off"}, axes, func(i int) { s.HideAxes = i == 1 }),
		}},
	}
}

// preview updates only the private camera, light and grid. The same camera
// parameters drive rendering and picking. Preserve orbit on unrelated edits.
func (v *viewport) preview(s project.PreviewSettings, resetYaw bool) error {
	if v.w == nil {
		return nil
	}
	st, _ := world.StoreOf(v.w)
	if resetYaw || s.Elevation != v.elevation {
		v.pitch, v.elevation = defaultPitch, s.Elevation
		if s.Elevation != 0 {
			v.pitch = float32(s.Elevation) * math.Pi / 180
		}
	}
	if resetYaw {
		v.yaw = .56
		if s.Heading != 0 {
			v.yaw = float32(s.Heading) * math.Pi / 180
		}
	}
	v.near = .05
	if s.Near != 0 {
		v.near = float32(s.Near) / 100
	}
	camera := st.Get(v.camera, gfx.CameraComponentID).(*gfx.Camera)
	camera.Clear, camera.Near = backdrops[s.Backdrop], v.near
	sun := st.Get(v.light, gfx.SunComponentID).(*gfx.Sun)
	sun.Color, sun.Ambient, sun.ShadowDistance, sun.Shadows = lightColors[s.SunColor], .55, 35, !v.hideShadows
	if s.Ambient != 0 {
		sun.Ambient = float32(s.Ambient) / 100
	}
	if s.ShadowDistance != 0 {
		sun.ShadowDistance = float32(s.ShadowDistance)
	}
	v.stageSun = *sun
	v.stageRotation = mgl32.QuatBetweenVectors(vec{0, 0, -1}, lightDirections[s.SunDirection].Normalize())
	st.Get(v.light, world.TransformComponentID).(*world.Transform).Rotation = v.stageRotation
	spacing := float32(1)
	if s.GridSpacing != 0 {
		spacing = float32(s.GridSpacing) / 100
	}
	// Keep at least five metres of floor on each side even for fine
	// spacing. Bound the number of grid meshes in hand-edited files.
	gridRadius := min(100, max(10, int(math.Ceil(5/float64(spacing)))))
	count := 1 + 2*(2*gridRadius+1)
	for len(v.grid) < count {
		e, err := cube(st, vec{}, vec{1, 1, 1}, mgl32.Vec4{})
		if err != nil {
			return err
		}
		v.grid = append(v.grid, e)
		v.gridIDs[st.ID(e)] = true
	}
	for len(v.grid) > count {
		i := len(v.grid) - 1
		id := st.ID(v.grid[i])
		if err := st.Destroy(v.grid[i]); err != nil {
			return err
		}
		delete(v.gridIDs, id)
		v.grid = v.grid[:i]
	}
	half := float32(gridRadius) * spacing
	thickness := min(.012, max(.002, .006*spacing))
	floor := func(index int, pos, scale vec, color mgl32.Vec4) {
		entity := v.grid[index]
		t := st.Get(entity, world.TransformComponentID).(*world.Transform)
		t.Position, t.Scale = pos, scale
		st.Get(entity, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color = color
	}
	floor(0, vec{0, floorLevel - .031, 0}, vec{half, .025, half}, mgl32.Vec4{.036, .040, .044, 1})
	// The lines end 2 and 3 mm under floorLevel: a floor that lies there must
	// cover them, and the ones along X cover the ones along Z.
	for i := -gridRadius; i <= gridRadius; i++ {
		a := mgl32.Vec4{.12, .13, .14, 1}
		b := a
		if i == 0 && !s.HideAxes {
			a, b = mgl32.Vec4{.16, .34, .62, 1}, mgl32.Vec4{.62, .17, .14, 1}
		}
		j := 1 + 2*(i+gridRadius)
		x := float32(i) * spacing
		floor(j, vec{x, floorLevel - .006, 0}, vec{thickness, .003, half}, a)
		floor(j+1, vec{0, floorLevel - .005, x}, vec{half, .003, thickness}, b)
	}
	v.keepFloor(st)
	st.Touch()
	return nil
}
