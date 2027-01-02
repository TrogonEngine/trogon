package render

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// mixedCast has actors of a two-joint clip and heroes with skeletons of their
// own. Their joints are in the packet, as is the pose of an actor in a fade.
type mixedCast struct {
	clip   *PoseClip
	tracks []PoseTrack
	heroes []int // joints of each
}

// fill writes the palettes. In place of what a clip plays, the packet gets
// that pose if posed, and a matrix that must not be used if not.
func (c *mixedCast) fill(p *gfx.FramePacket, posed bool) {
	p.Palettes, p.Joints = p.Palettes[:0], p.Joints[:0]
	tick := float32(p.Tick)
	for i, t := range c.tracks {
		_, joints := p.AddPalette(2)
		switch {
		case t.Packet:
			joints[0], joints[1] = mgl32.Ident4(), mgl32.Translate3D(-.2, .1*tick, 0)
		case posed:
			c.clip.sampleActor(p, t, joints)
		default:
			joints[0], joints[1] = mgl32.Translate3D(99, float32(i), 0), mgl32.Translate3D(99, float32(i), 0)
		}
	}
	for _, n := range c.heroes {
		_, joints := p.AddPalette(n)
		for j := range joints {
			joints[j] = mgl32.Translate3D(.05*tick, -.02*float32(j%5), 0)
		}
	}
}

func TestMixedPosesOnCPU(t *testing.T) {
	for _, gpu := range []bool{false, true} {
		r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAOff})
		if gpu {
			r.dev = &playbackDevice{Device: d}
		}
		p := posedShadowScene(t, r, 4)
		c := mixedCast{clip: playbackClip(t), tracks: []PoseTrack{{FramesPerTick: 1}, {Packet: true}, {Frame: 2}}, heroes: []int{3}}
		if err := r.SetPosePlayback(c.clip, c.tracks); err != nil {
			t.Fatal(err)
		}
		draw := func(tick uint64) GPUAnimationStats {
			t.Helper()
			p.Tick = tick
			c.fill(p, true)
			want := slices.Clone(p.Joints)
			c.fill(p, false)
			given := slices.Clone(p.Joints)
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(given, p.Joints) {
				t.Fatal("changed the packet")
			}
			got := make([]mgl32.Mat4, len(want))
			for i, pal := range p.Palettes {
				r.animation.samplePalette(p, i, got[pal.First:])
			}
			if !slices.Equal(got, want) || !gpu && !slices.Equal(r.animation.scratch, want) {
				t.Fatalf("tick %d: poses %v, want %v", tick, got, want)
			}
			s := r.GPUAnimationStats()
			if s.GPU != gpu || s.Actors != 3 || s.Joints != uint32(len(want)) {
				t.Fatalf("%+v", s)
			}
			return s
		}
		if s := draw(1); s.Packet != 2 || gpu && s.PacketBytes != 5*jointStride {
			t.Fatalf("%+v", s)
		}
		pose := func(palette uint32) rayClipPose { return r.animation.rayPose(palette) }
		if gpu {
			actor, held, hero := pose(2), pose(3), pose(4)
			if s := draw(1); s.PacketBytes != 0 || pose(2) != actor || pose(4) != hero {
				t.Fatalf("unchanged joints: %+v", s)
			}
			if s := draw(2); s.PacketBytes != 5*jointStride || pose(2) == actor || pose(4) == hero || pose(3) != held {
				t.Fatalf("changed joints: %+v", s)
			}
			for palette, want := range []bool{true, true, false, true} {
				if got := r.animation.changedPalette(p, uint32(palette+1)); got != want {
					t.Fatal("palette", palette+1, "changed:", got)
				}
			}
		}
		// The fade ends, and the last actor leaves with the clip in place.
		c.tracks[1] = PoseTrack{Frame: 1}
		if err := r.SetPosePlayback(c.clip, c.tracks); err != nil {
			t.Fatal(err)
		}
		if s := draw(3); s.Packet != 1 || s.ClipBytes != 0 {
			t.Fatalf("%+v", s)
		}
		// A hero with more joints than there was room for.
		c.heroes = []int{3, 100}
		if s := draw(4); s.Packet != 2 || gpu && s.PacketBytes != 103*jointStride {
			t.Fatalf("%+v", s)
		}
		c.heroes, p.Instances = nil, p.Instances[:3]
		if s := draw(5); s.Packet != 0 {
			t.Fatalf("%+v", s)
		}
		closeAll(t, r, d)
	}
}

func TestPoseTracksKeepTheClip(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAOff})
	defer closeAll(t, r, d)
	r.dev = &playbackDevice{Device: d}
	p := posedShadowScene(t, r, 3)
	clip := playbackClip(t)
	tracks := []PoseTrack{{Frame: 1}, {Frame: 2}, {Frame: 3}}
	play := func() GPUAnimationStats {
		t.Helper()
		if err := r.SetPosePlayback(clip, tracks); err != nil {
			t.Fatal(err)
		}
		checkViewSubmit(t, r, p, 1, true)
		return r.GPUAnimationStats()
	}
	play()
	tracks[1].Frame = 0
	if s := play(); s.ClipBytes != 0 || s.ControlBytes != 16*4 || r.animation.changedPalette(p, 1) || !r.animation.changedPalette(p, 2) {
		t.Fatalf("one new frame: %+v", s)
	}
	checkViewSubmit(t, r, p, 1, false)
	tracks[2].FramesPerTick = 1
	play()
	p.Tick++
	checkViewSubmit(t, r, p, 1, true)
	tracks = tracks[:2]
	p.Palettes, p.Joints, p.Instances = p.Palettes[:2], p.Joints[:4], p.Instances[:2]
	if s := play(); s.ClipBytes != 0 || s.Actors != 2 {
		t.Fatalf("one actor less: %+v", s)
	}
}

func TestMixedPoseErrors(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAOff})
	defer closeAll(t, r, d)
	wave, err := NewProceduralPose(4, []PoseOscillator{{Rest: mgl32.Ident4()}, {Rest: mgl32.Ident4()}})
	if err != nil {
		t.Fatal(err)
	}
	for _, clip := range []*PoseClip{wave, programRig(t, 2)} {
		if r.SetPosePlayback(clip, []PoseTrack{{Packet: true}}) == nil {
			t.Fatal("a pose program took packet joints")
		}
		if err := r.SetPosePlayback(clip, []PoseTrack{{}}); err != nil {
			t.Fatal(err)
		}
		p := posedShadowScene(t, r, 2)
		if r.Render(p) == nil {
			t.Fatal("a pose program accepted a palette without a track")
		}
	}
	if err := r.SetPosePlayback(playbackClip(t), []PoseTrack{{}}); err != nil {
		t.Fatal(err)
	}
	for _, spoil := range []func(p *gfx.FramePacket){
		func(p *gfx.FramePacket) { p.Palettes[1].First-- },
		func(p *gfx.FramePacket) { p.Palettes[1].Count = 0 },
		func(p *gfx.FramePacket) { p.Joints = append(p.Joints, mgl32.Ident4()) },
		func(p *gfx.FramePacket) { p.Palettes = p.Palettes[:0] },
	} {
		p := posedShadowScene(t, r, 2)
		spoil(p)
		if r.Render(p) == nil {
			t.Fatal("accepted", p.Palettes)
		}
	}
}

func TestVulkanMixedPoses(t *testing.T) { checkMixedPoses(t, gfx.BackendVulkan) }
func TestDX12MixedPoses(t *testing.T)   { checkMixedPoses(t, gfx.BackendDX12) }
func TestMetalMixedPoses(t *testing.T)  { checkMixedPoses(t, gfx.BackendMetal) }

// A frame with played and own poses looks the same as one with all matrices
// in the packet, in pixels, shadows and motion.
func checkMixedPoses(t *testing.T, backend gfx.Backend) {
	const w, h = 192, 96
	for _, mode := range []struct {
		name string
		cfg  Config
		rays bool
	}{
		{"shadows", Config{AntiAliasing: AAOff, GPUInstances: true, GPUShadowCulling: true, GPUShadowInvalidation: true, Cascades: 2, NoBackgroundPrewarm: true}, false},
		{"motion", Config{AntiAliasing: AATemporal, NoBackgroundPrewarm: true}, false},
		{"rays", Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true}, true},
		{"hardware rays", Config{AntiAliasing: AATemporal, HardwareRayQueries: true, NoBackgroundPrewarm: true}, true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			frames := func(playback bool) (out [][]byte) {
				s, d := newPoseStage(t, backend, w, h, mode.cfg)
				r, p := s.r, s.p
				c := mixedCast{clip: playbackClip(t), heroes: []int{3, 70}}
				for i := range 5 {
					c.tracks = append(c.tracks, PoseTrack{Frame: float32(i), FramesPerTick: .25, Packet: i == 1})
				}
				cube := func(joint uint16) gfx.MeshID {
					m := shapes.CubeMesh()
					m.Skin = make([]gfx.Influence, len(m.Vertices)/m.Format.Floats())
					for i := range m.Skin {
						m.Skin[i] = gfx.Influence{Joints: [4]uint16{joint}, Weights: [4]float32{1}}
					}
					return s.mesh(m)
				}
				actor, hero := cube(1), cube(2)
				p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 3, 5}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
				p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.4, -1, -.3}.Normalize(), Color: mgl32.Vec3{2, 2, 2}, Ambient: .2, Shadows: true}
				p.Environment.RayTracing = mode.rays
				p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), MotionID: 9, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, -1.5, 0).Mul4(mgl32.Scale3D(12, .2, 12))}}
				for i := range 7 {
					in := gfx.Instance{Mesh: actor, Palette: uint32(i + 1), MotionID: uint64(i + 1), Color: mgl32.Vec4{1, .5, .25, 1},
						Transform: mgl32.Translate3D(float32(i)-3, -.2, 0).Mul4(mgl32.Scale3D(.4, .4, .4))}
					if i >= 5 {
						in.Mesh = hero
					}
					p.Instances = append(p.Instances, in)
				}
				if err := r.PrewarmBuiltins(); err != nil {
					t.Fatal(err)
				}
				for i := range 7 {
					p.Frame, p.Tick = uint64(i), uint64(i)
					switch i {
					case 3: // one fade ends as another starts
						c.tracks[1].Packet, c.tracks[3].Packet = false, true
					case 5: // a held pose jumps
						c.tracks[4] = PoseTrack{Frame: 1}
					}
					c.fill(p, !playback)
					if playback {
						if err := r.SetPosePlayback(c.clip, c.tracks); err != nil {
							t.Fatal(err)
						}
					}
					s.draw()
					if playback {
						if got := r.GPUAnimationStats(); !got.GPU || got.Packet != 3 || (got.ClipBytes != 0) != (i == 0) {
							t.Fatalf("frame %d: %+v", i, got)
						}
						want := gfx.FramePacket{Tick: p.Tick}
						c.fill(&want, true)
						joints := make([]mgl32.Mat4, len(want.Joints))
						if err := d.ReadBuffer(r.shared.joints, 0, uploadBytes(joints)); err != nil {
							t.Fatal(err)
						}
						if !slices.Equal(joints, want.Joints) {
							t.Fatalf("frame %d: joints differ on the card", i)
						}
					}
					out = append(out, s.read().Pix)
					if mode.cfg.AntiAliasing == AATemporal && i > 0 {
						velocity := make([]byte, w*h*8)
						if err := d.ReadTextureRegion(r.views[0].taa.velocity, w, h, velocity); err != nil {
							t.Fatal(err)
						}
						out = append(out, velocity)
					}
				}
				return out
			}
			want, got := frames(false), frames(true)
			if bytes.Equal(want[0], want[len(want)-1]) {
				t.Fatal("nothing moved")
			}
			for i := range want {
				if !bytes.Equal(want[i], got[i]) {
					t.Errorf("result %d of %d differs", i, len(want))
				}
			}
		})
	}
}

// BenchmarkVulkanCrowdWithHero has 512 actors of 64 joints that get their
// frame from the simulation in each tick, a tenth of them in a fade, next to a
// hero with a pose of its own.
func BenchmarkVulkanCrowdWithHero(b *testing.B) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		b.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	for _, mode := range []string{"packet", "playback"} {
		b.Run(mode, func(b *testing.B) {
			const actors, joints, ticks = 512, 64, 32
			s := newStage(b, 256, 128, Config{AntiAliasing: AAOff, GPUInstances: true, NoBackgroundPrewarm: true})
			p := s.p
			m := motionTriangle(true)
			for i := range m.Skin {
				m.Skin[i].Joints[0] = joints - 1
			}
			mesh := s.mesh(m)
			samples := make([]mgl32.Mat4, joints*ticks)
			for i := range samples {
				samples[i] = mgl32.Translate3D(0, float32(i/joints)/ticks, float32(i%joints)/joints)
			}
			clip, err := NewPoseClip(joints, samples)
			if err != nil {
				b.Fatal(err)
			}
			for i := range actors + 1 {
				p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Palette: uint32(i + 1), Color: mgl32.Vec4{1, 1, 1, 1},
					Transform: mgl32.Translate3D(float32(i%32)-16, float32(i/32)-8, -21)})
			}
			tracks := make([]PoseTrack, actors)
			draw := func() {
				p.Tick++
				p.Palettes, p.Joints = p.Palettes[:0], p.Joints[:0]
				for i := range tracks {
					frame := float32((p.Tick*uint64(1+i%3) + uint64(i*7)) % ticks)
					tracks[i] = PoseTrack{Frame: frame, Packet: i%10 == 0}
					_, out := p.AddPalette(joints)
					if mode == "packet" || tracks[i].Packet {
						copy(out, samples[int(frame)*joints:])
						out[joints-1][12] = float32(i) / actors // all differ
					}
				}
				_, hero := p.AddPalette(80)
				for i := range hero {
					hero[i] = mgl32.Translate3D(0, float32(p.Tick%ticks)/ticks, 0)
				}
				if mode == "playback" {
					if err := s.r.SetPosePlayback(clip, tracks); err != nil {
						b.Fatal(err)
					}
				}
				if err := s.r.Render(p); err != nil {
					b.Fatal(err)
				}
			}
			for range 12 {
				draw()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				draw()
			}
			if err := s.r.dev.Wait(s.r.last); err != nil {
				b.Fatal(err)
			}
			b.StopTimer()
			if got := s.r.GPUAnimationStats(); mode == "playback" {
				b.ReportMetric(float64(got.PacketBytes+got.ControlBytes), "upload-B/frame")
			} else {
				b.ReportMetric(float64(len(p.Joints)*jointStride), "upload-B/frame")
			}
		})
	}
}
