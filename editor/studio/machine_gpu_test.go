package studio

import (
	"image"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/editor/character"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/null"
)

type machineDevice struct{ *null.Device }

func (d machineDevice) Caps() gfx.Caps {
	c := d.Device.Caps()
	c.Backend = gfx.BackendVulkan
	return c
}

func TestMachineGPUSampling(t *testing.T) {
	a := hopTimeline(t)
	ed := a.s.char.ed
	machine := character.Machine{Entry: "jump", States: []character.MotionState{{Name: "jump", Line: "greet"}, {Name: "rest"}}, Transitions: []anim.Transition{{From: "jump", To: "rest", Exit: 90, Fade: 4}}}
	v, err := machine.Preview(ed.Preset(), ed.Assembly())
	if err != nil {
		t.Fatal(err)
	}
	dev := machineDevice{null.New(null.Config{SurfaceWidth: 640, SurfaceHeight: 480})}
	r, err := render.New(dev, render.Config{NoBackgroundPrewarm: true, AntiAliasing: render.AAOff})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	g := &machineGPU{owner: r, preview: v}
	defer g.release()
	if !g.load(a.s.root, ed.Assembly()) {
		t.Fatal("fixture must create a GPU preview")
	}
	var p gfx.FramePacket
	draw := func(compute bool) {
		t.Helper()
		p.Reset()
		if !g.draw(&p, image.Rect(0, 0, 500, 370), meshCamera{}, defaultMeshLighting()) {
			t.Fatal("failed to prepare packet")
		}
		if err := r.Render(&p); err != nil {
			t.Fatal(err)
		}
		stats := r.GPUAnimationStats()
		if stats.GPU != compute {
			t.Fatal(v.Tick, stats)
		}
	}
	draw(false)
	v.Step(nil)
	before := v.Checkpoint
	frames := [][]mgl32.Mat4{}
	v.SampleMotion(func(i int, pose *character.Audition) {
		m := make([]mgl32.Mat4, len(g.joints))
		g.sample(pose, m)
		frames = append(frames, m)
	})
	if v.Checkpoint != before || len(frames) < 2 {
		t.Fatal("baking moved the simulation or lost its samples")
	}
	current := make([]mgl32.Mat4, len(g.joints))
	for i := 0; i < 89; i++ {
		f, _, ok := v.MotionFrame()
		if !ok {
			t.Fatal(i)
		}
		g.sample(v.Pose, current)
		if !slices.Equal(current, frames[f]) {
			t.Fatal("palette differs from graph", i)
		}
		if i == 0 || i == 1 {
			draw(true)
			if i == 1 && r.GPUAnimationStats().ClipBytes != 0 {
				t.Fatal("reuploaded clip")
			}
		}
		v.Step(nil)
	}
	for v.State.Playing == 1 && v.Tick < 95 {
		v.Step(nil)
	}
	if v.State.Playing <= 1 {
		t.Fatal("expected a fade")
	}
	draw(false)
	g.sample(v.Pose, current)
	if !slices.Equal(p.Joints, current) {
		t.Fatal("lost blended pose")
	}
	g.release()
	p.Reset()
	if err := r.Render(&p); err != nil {
		t.Fatal("machine playback leaked to the world", err)
	}
}

func TestMachineGPUViewportLifecycle(t *testing.T) {
	a := hopTimeline(t)
	e := a.s
	ed := e.char.ed
	m := character.Machine{Entry: "jump", States: []character.MotionState{{Name: "jump", Line: "greet"}}}
	v, err := m.Preview(ed.Preset(), ed.Assembly())
	if err != nil {
		t.Fatal(err)
	}
	v.Step(nil)
	e.char.machine = &machineView{Machine: &m, ed: ed, preview: v}
	dev := machineDevice{null.New(null.Config{SurfaceWidth: 640, SurfaceHeight: 480})}
	r, err := render.New(dev, render.Config{NoBackgroundPrewarm: true, AntiAliasing: render.AAOff})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer e.machineLayer.release()
	panel := image.Rect(5, 6, 500, 370)
	var p gfx.FramePacket
	submit := func(want bool) {
		t.Helper()
		if got := e.renderMachinePreview(r, &p, panel); got != want || got != e.machineLayer.active {
			t.Fatal(got, want)
		}
		if err := r.Render(&p); err != nil {
			t.Fatal(err)
		}
		e.painted = image.Pt(640, 480)
		p.Reset()
	}
	submit(true)
	if e.machineChanged(core.FrameTime{}) {
		t.Fatal("paused machine kept redrawing")
	}
	e.char.mesh.camera.yaw = 15
	if !e.machineChanged(core.FrameTime{}) {
		t.Fatal("camera did not wake a paused preview")
	}
	submit(true)
	e.char.mesh.camera.joint = "hips"
	submit(false)
	e.char.mesh.camera.joint = ""
	submit(true)
	p.Views = []gfx.View{{Width: 64, Height: 64, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}}
	submit(false)
	submit(true)
	e.char.machine = nil
	if !e.machineChanged(core.FrameTime{}) {
		t.Fatal("leaving a paused machine did not restore the scene")
	}
	submit(false)
	if e.machineLayer.owner != nil || len(e.machineLayer.instances) != 0 {
		t.Fatal("retained preview handles")
	}
}
