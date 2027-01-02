package studio

import (
	"image"
	"maps"
	"math"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestProjectProfilesReviewAndRevert(t *testing.T) {
	e, click := projectPanel(t)
	before := digests(t, e.root)
	click("project")
	click("settings/light")
	click("project/backdrop/add")
	click("settings/cube")
	click("project/grid3d/add")
	click("project/profiles")
	click("project/profile-name")
	for _, r := range "Art" {
		e.searchText(r)
	}
	click("project/capture")
	d := e.draft
	if d.values.Profiles["Art"].Preview.Backdrop != 1 {
		t.Fatal("did not capture")
	}
	click("settings/light")
	click("project/backdrop/add")
	click("project/profiles")
	click("project/compare")
	changes := e.projectChanges()
	if len(changes) != 1 || changes[0].id != "backdrop" || changes[0].before != "Sky" || changes[0].after != "Slate" {
		t.Fatal(changes)
	}
	click("project/back")
	click("project/load")
	if d.values.Preview.Backdrop != 2 {
		t.Fatal("first click overwrote draft")
	}
	click("project/load")
	if d.values.Preview.Backdrop != 1 || d.mode != "review" {
		t.Fatal("profile not loaded")
	}
	click("project/revert/grid3d")
	click("project/revert/backdrop")
	if len(e.projectChanges()) != 1 || d.values.Profiles["Art"].Preview.Backdrop != 1 || string(d.values.Profiles["Art"].Studio["grid3d"]) != "false" {
		t.Fatal("revert modified snapshot")
	}
	if !maps.Equal(before, digests(t, e.root)) {
		t.Fatal("draft changed files")
	}
	click("project/apply")
	named, err := project.ReadProfile(e.root, "Art")
	if err != nil || named.Values.Preview.Backdrop != 1 || !e.options().Grid3D {
		t.Fatal(named, err)
	}
	click("project")
	click("project/profiles")
	click("project/delete")
	click("project/delete")
	click("project/review")
	click("project/revert/profile/Art")
	if len(e.projectChanges()) != 0 {
		t.Fatal("did not restore deleted profile")
	}
	click("project/profiles")
	click("project/replace")
	click("project/replace")
	if d := e.draft; d.values.Profiles["Art"].Preview.Backdrop != 0 {
		t.Fatal("replace did not use current draft")
	}
	click("project/cancel")
	f, err := project.ReadProfile(e.root, "Art")
	if err != nil || f.Values.Preview.Backdrop != 1 {
		t.Fatal("cancel overwrote Art", err)
	}
}

func TestProjectReviewAllControls(t *testing.T) {
	e, click := projectPanel(t)
	click("project")
	d := e.draft
	for _, section := range d.sections(e) {
		for _, row := range section.rows {
			c := row.control
			if c.text != nil {
				*c.text = "org.example.test"
			} else if len(c.choices) > 1 {
				c.set((c.index + 1) % len(c.choices))
			}
		}
	}
	click("project/review")
	n := len(e.projectChanges())
	if n < 57 {
		t.Fatal("missing changes", n)
	}
	click("project/review/1")
	e.execute(platform.KeyLeft, false)
	for i := 0; i < n; i++ {
		list := e.projectChanges()
		if len(list) != n-i {
			t.Fatal("revert count", len(list), n-i)
		}
		list[0].revert()
	}
	if len(e.projectChanges()) != 0 {
		t.Fatal("review still has changes")
	}
	if len(d.values.Studio) == 0 {
		d.values.Studio = nil
	}
	if !reflect.DeepEqual(d.values, project.DefaultSettings()) {
		t.Fatalf("wrong reset %#v", d.values)
	}
}

func TestProjectPreviewCameraAndGrid(t *testing.T) {
	e, click := projectPanel(t)
	before := digests(t, e.root)
	click("project")
	e.draft.values.Preview = project.PreviewSettings{Backdrop: 2, SunColor: 1, SunDirection: 3, Ambient: 35, ShadowDistance: 50, Elevation: 45, Heading: 90, Near: 25, GridSpacing: 5, HideAxes: true}
	click("project/apply")
	v := &e.view
	st, _ := world.StoreOf(v.w)
	sun := st.Get(v.light, gfx.SunComponentID).(*gfx.Sun)
	camera := st.Get(v.camera, gfx.CameraComponentID).(*gfx.Camera)
	if sun.Color != lightColors[1] || sun.Ambient != .35 || sun.ShadowDistance != 50 || camera.Clear != backdrops[2] || camera.Near != .25 || v.yaw != float32(math.Pi/2) || v.pitch != float32(math.Pi/4) {
		t.Fatal("preview values", sun, camera, v.pitch, v.yaw)
	}
	if len(v.grid) != 403 || st.Get(v.grid[0], world.TransformComponentID).(*world.Transform).Scale[0] < 5 {
		t.Fatal("fine grid shrank", len(v.grid))
	}
	r := image.Rect(0, 0, 640, 400)
	if hit := v.pick(e.nodes, r, center(r)); hit != e.selected {
		t.Fatal("rendered selection and picking disagree", hit)
	}
	v.yaw = 1.25
	click("project")
	click("settings/light")
	click("settings/section-reset")
	click("project/apply")
	if v.yaw != 1.25 || sun.Color != lightColors[0] {
		t.Fatal("lighting reset moved camera")
	}
	click("project")
	click("settings/grid")
	click("settings/section-reset")
	click("project/apply")
	if len(v.grid) != 43 || v.yaw != .56 || v.pitch != .48 || v.near != .05 {
		t.Fatal("preview reset", v.yaw, v.pitch, v.near)
	}
	after := digests(t, e.root)
	delete(after, filepath.Join(e.root, project.SettingsFile))
	if !maps.Equal(before, after) {
		t.Fatal("preview changed authored files")
	}
}
