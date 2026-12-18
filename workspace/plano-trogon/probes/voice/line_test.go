package crowd_test

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	assetsplugin "github.com/trogonengine/assets"
	"github.com/trogonengine/characters"
	"github.com/trogonengine/characters/presence"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/world"
	worldplugin "github.com/trogonengine/core/world"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/null"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/cmd/internal/crowd/speech"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/worlds/terrain"
)

// TestLineCapture keeps the sound card running at 48 kHz, even during a pause.
// The mixer callback and frame loop run here on one thread in virtual time.
func TestLineCapture(t *testing.T) {
	for _, condition := range []string{"regular", "uneven", "paused"} {
		t.Run(condition, func(t *testing.T) {
			people, err := everyone()
			if err != nil {
				t.Fatal(err)
			}
			src := assetsplugin.NewMemSource()
			for _, b := range append(tour.Assets(), people.Assets...) {
				if err := src.Put(b); err != nil {
					t.Fatal(err)
				}
			}
			card := &tape{make(chan func([]float32), 1)}
			sound := crowd.NewSound(crowd.SoundConfig{Device: card})
			app := core.NewApp(null.NewPlugin(null.Config{}), render.NewPlugin(render.Config{}), worldplugin.New(),
				assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), scenerender.New(scenerender.Config{World: crowd.WorldName, Width: 64, Height: 36}),
				terrain.New(crowd.Terrain()), presence.New(crowd.Characters(people)), crowd.New(crowd.Config{Seed: 42, People: people}), sound)
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := app.Shutdown(); err != nil {
					t.Error(err)
				}
			}()
			w, _ := app.World(crowd.WorldName)
			at, _ := w.Resource[*crowd.State]()
			cast, _ := presence.Of(w)
			render := <-card.render

			store, _ := world.StoreOf(w)
			line := speech.Greeting()
			type sample struct {
				AudioUS       int64
				Cursor        uint64
				Frame, Paused bool
				MouthMM       float64
			}
			type marker struct {
				Kind string
				US   int64
			}
			var trace struct {
				Samples                   []sample
				Markers                   []marker
				SpeechTicks, FinalAdvance uint64
			}
			var started uint64
			for _, cue := range line.Cues {
				if cue.At > 0 {
					trace.Markers = append(trace.Markers, marker{"lip", (cue.At + speech.Blend/2).Microseconds()})
				}
			}
			for _, b := range line.Beats {
				trace.Markers = append(trace.Markers, marker{"stress", b.Microseconds()})
			}
			for _, b := range line.Words {
				trace.Markers = append(trace.Markers, marker{"phrase", b.Microseconds()})
			}
			dice := rand.New(rand.NewPCG(5, 6))
			var pcm []int16
			block := make([]float32, 96)
			var face characters.Frame
			var row sample
			var frame, previous time.Duration
			var count, pauseEnd int
			stops := []uint64{33, 128, 326}
			for ms := 0; ms < 120000; ms++ {
				now := time.Duration(ms) * time.Millisecond
				row.Frame = now >= frame
				if row.Frame {
					if condition == "paused" && len(stops) > 0 && row.Cursor >= stops[0] {
						pauseEnd = ms + 300
						stops = stops[1:]
					}
					row.Paused = ms < pauseEnd
					app.Clock().SetPaused(row.Paused)
					before := at.Tick
					if err := app.Frame(frame - previous); err != nil {
						t.Fatal(err)
					}
					previous = frame
					count++
					frame = time.Second * time.Duration(count) / 60
					if condition == "uneven" {
						d := time.Duration((4 + 41*dice.Float64()) * float64(time.Millisecond))
						if count%61 == 0 {
							d = 90 * time.Millisecond
						}
						frame = previous + d
					}
					if at.Scene.Act >= crowd.ActLeave {
						// A long frame can run the last speech tick and the
						// transition to walking before drawing another pose.
						// The entry tick selects the new script at cursor zero.
						trace.SpeechTicks = at.Tick - at.Scene.Since - started - 1
						trace.FinalAdvance = at.Tick - before
						break
					}
					if at.Scene.Act == crowd.ActSay && started == 0 {
						started = at.Tick - at.Scene.Since
					}
					if sound.Voice() != nil {
						id := crowd.PersonID(0)
						e, ok := store.Lookup(id)
						if !ok || !cast.Frame(id, &face) {
							t.Fatal("missing speaker")
						}
						row.Cursor = store.Get(e, presence.CharacterComponentID).(*presence.Character).Cursor
						if row.Cursor != at.Tick-started {
							t.Fatal("speech clock diverged from the character")
						}
						row.MouthMM = people.Opening(face.Weights) * 1000
					}
				}
				render(block)
				if v := sound.Voice(); v != nil {
					row.AudioUS = v.At().Microseconds()
					trace.Samples = append(trace.Samples, row)
					for _, x := range block {
						if math.IsNaN(float64(x)) || math.Abs(float64(x)) > 1 {
							t.Fatalf("bad sample %g", x)
						}
						pcm = append(pcm, int16(math.Round(float64(x)*32767)))
					}
				}
			}
			if at.Scene.Act != crowd.ActLeave || len(pcm) == 0 || app.Time().TickRate != 60 || sound.Voice() != nil {
				t.Fatal("incomplete scene")
			}
			path := filepath.Join(os.Getenv("TROGON_LINE_OUT"), condition)
			data, err := json.Marshal(trace)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path+".json", data, 0644); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(path + ".pcm")
			if err != nil {
				t.Fatal(err)
			}
			if err := binary.Write(f, binary.LittleEndian, pcm); err != nil {
				t.Error(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			t.Logf("%d markers in %d ms", len(trace.Markers), len(trace.Samples))
		})
	}
}
