package crowd_test

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/characters/presence"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/wgpu"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
)

func TestDistanceSweep(t *testing.T) {
	for _, shot := range []struct {
		name   string
		detail float32
	}{{"default", 0}, {"all-joints", -1}} {
		t.Run(shot.name, func(t *testing.T) {
			const width, height = 1920, 1080
			g := start(t, setup{seed: 42, device: wgpu.NewPlugin(wgpu.Config{}), width: width, height: height, free: true, detail: shot.detail})
			r := g.app.MustResource[gfx.Renderer]()
			for g.at.Scene.Act != crowd.ActSay {
				g.tick()
				if g.at.Tick > 2200 {
					t.Fatal("speaker missing")
				}
			}
			dir := os.Getenv("TROGON_SWEEP")
			out, err := os.Create(filepath.Join(dir, shot.name+".jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			enc := json.NewEncoder(out)
			cmd := exec.Command("ffmpeg", "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", "1920x1080", "-r", "24", "-i", "pipe:0", "-c:v", "libx264", "-threads", "4", "-crf", "14", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-movflags", "+faststart", filepath.Join(dir, shot.name+".mp4"))
			cmd.Stderr = os.Stderr
			pipe, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := pipe.Close(); err != nil {
					t.Error(err)
				}
				if err := cmd.Wait(); err != nil {
					t.Error(err)
				}
			}()
			pixels := image.NewRGBA(image.Rect(0, 0, width, height))
			root := g.place(0).Position
			away := g.at.Scene.Eye.Sub(root)
			away[1] = 0
			away = away.Normalize()
			presence.TraceSubject = crowd.PersonID(0)
			presence.TracePose = func(p uint32) { render.TracePalette = p }
			defer func() { presence.TracePose = nil }()
			previous := 0
			inRange := true
			for i := range 361 {
				d := float32(1.5) + float32(i)*.2
				if i > 270 {
					d = 55.5 + float32(i-270)*1.6
				}
				aim := root.Add(mgl32.Vec3{0, 1.45 - min(.55, (d-1.5)*.15), 0})
				eye := aim.Add(away.Mul(d))
				eye[1] += .15 + max(0, d-2)*.42
				g.look(eye, aim, .7)
				render.TracePalette, render.TraceTriangles, render.TraceCasters = 0, 0, 0
				clear(render.TraceParts)
				presence.TraceUpdated = false
				g.tick()
				packet, ok := g.app.MustResource[*gfx.Packets]().Front()
				if !ok || packet.Tick != g.at.Tick || g.at.Scene.Act != crowd.ActSay || render.TracePalette == 0 || render.TraceTriangles == 0 || len(packet.Palettes) != 100 {
					t.Fatalf("incomplete frame %d, palette=%d triangles=%d", i, render.TracePalette, render.TraceTriangles)
				}
				if err := r.ReadView(0, pixels.Pix); err != nil {
					t.Fatal(err)
				}
				if _, err := pipe.Write(pixels.Pix); err != nil {
					t.Fatal(err)
				}
				depth := -packet.Views[0].View.Mul4x1(root.Vec4(1))[2]
				inside := depth <= render.TraceSplit
				changed := inRange != inside
				inRange = inside
				if i == 0 || i == 60 || i == 145 || changed || i == 200 || i == 270 || i == 360 {
					g.picture(fmt.Sprintf("%s-%03d", shot.name, i), width, height)
				}
				stats := r.Stats()
				if stats.JointOverflows > 0 {
					t.Fatal("joint overflow")
				}
				var mem runtime.MemStats
				runtime.ReadMemStats(&mem)
				row := map[string]any{
					"frame": i, "tick": g.at.Tick, "state": fmt.Sprintf("%016x", g.w.StateHash()),
					"distance_m": eye.Sub(root).Len(), "eye": eye, "focus": aim, "joints": presence.TraceJoints,
					"updated": presence.TraceUpdated, "period": presence.TraceEvery, "triangles": render.TraceTriangles,
					"caster_tests_passed": render.TraceCasters, "view_z_m": depth, "last_split_m": render.TraceSplit,
					"vulkan_bytes": stats.Device.HeapUsage, "heap_bytes": mem.HeapAlloc,
				}
				if previous != presence.TraceJoints || i == 360 || changed || i == 321 {
					raw, err := exec.Command("nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits").Output()
					if err != nil {
						t.Fatal(err)
					}
					used, err := strconv.Atoi(strings.TrimSpace(string(raw)))
					if err != nil {
						t.Fatal(err)
					}
					row["board_used_mib"] = used
					previous = presence.TraceJoints
				}
				if err := enc.Encode(row); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
