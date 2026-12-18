package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Only the private-display launcher supplies this project. Observe the
// actual present counters without changing the editor's draw policy.
func TestViewportWindow(t *testing.T) {
	project := os.Getenv("TROGON_VIEWPORT_COPY")
	if project == "" {
		t.Skip("run viewport_window.py")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	e := &studio{root: project, path: "scenes/marker.scene"}
	if _, err := os.Stat(filepath.Join(project, "assets/gate.gltf")); err == nil {
		lib, err := openLibrary(project, nil, slog.Default())
		if err != nil {
			t.Fatal(err)
		}
		m, err := lib.model(ctx, "gate.gltf")
		if err = errors.Join(err, lib.close()); err != nil {
			t.Fatal(err)
		}
		if len(m.Nodes) != 1 || m.Nodes[0].Mesh.IsZero() {
			t.Fatal("expected a single mesh")
		}
		path := filepath.Join(project, e.path)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, bytes.ReplaceAll(src, []byte("GATE_MESH"), []byte(m.Nodes[0].Mesh.String())), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("TROGON_VIEWPORT_PLAIN") == "1" {
		opts := DefaultSettings()
		opts.Grid3D, opts.Highlight, opts.PreviewShadows = false, false, false
		e.prefs = &opts
	}
	inspect := os.Getenv("TROGON_FIELD_PROBE") == "1"
	var once sync.Once
	var monitors sync.WaitGroup
	e.access.publish = func(s AccessibilitySnapshot) {
		if inspect {
			controls := map[string][2]int{}
			for _, b := range e.buttons {
				name := b.field
				if strings.HasPrefix(name, "source/") {
					name = "source/" + b.name
				}
				if b.name == "Undo" {
					name = "undo"
				}
				if name != "" {
					at := toPixels(image.Pt((b.bounds.Min.X+b.bounds.Max.X)/2, (b.bounds.Min.Y+b.bounds.Max.Y)/2), e.size, e.painted)
					controls[name] = [2]int{at.X, at.Y}
				}
			}
			snapshot, err := e.scene.Document.Snapshot()
			if err != nil {
				panic(err)
			}
			n := e.current()
			state := map[string]any{"at": time.Now().UnixNano(), "controls": controls, "scene": fmt.Sprintf("%x", sha256.Sum256(snapshot)),
				"position": n.local, "colour": n.mesh.Color, "material": n.mesh.Material.String(), "drag": e.drag != nil, "status": e.status, "scale": e.win.ScaleFactor()}
			line, err := json.Marshal(state)
			if err != nil {
				panic(err)
			}
			fmt.Printf("FIELDS %s\n", line)
		}
		r := e.panel(e.painted.X, e.painted.Y)
		for _, state := range e.view.meshes.loaded {
			if state.ok {
				fmt.Printf("LOADED %v\n", state.half)
			}
		}
		if e.failed != "" {
			fmt.Println("ERROR", e.failed)
		}
		fmt.Printf("PAINT %d %d %d %d %d %s %s\n", time.Now().UnixNano(), e.painted.X, e.painted.Y, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, e.current().name, e.current().id)
		once.Do(func() {
			w := e.win
			monitors.Go(func() {
				tick := time.NewTicker(5 * time.Millisecond)
				defer tick.Stop()
				var previous uint64
				for {
					select {
					case <-ctx.Done():
						return
					case now := <-tick.C:
						stats := w.Stats()
						if stats.Presents != previous {
							fmt.Printf("PRESENT %d %d %d %d %g %d\n", stats.LastPresent.UnixNano(), stats.Presents, stats.SurfaceW, stats.SurfaceH, stats.Scale, stats.Draws)
							previous = stats.Presents
						}
						if stats.Updates%10 == 0 {
							fmt.Printf("TICK %d %d %d %d\n", now.UnixNano(), stats.Updates, stats.Draws, stats.Presents)
						}
						if _, err := os.Stat(project + "/stop"); err == nil {
							cancel()
							return
						}
					}
				}
			})
		})
	}
	err := e.run(ctx)
	cancel()
	monitors.Wait()
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
