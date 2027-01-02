package crowd_test

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
)

// tape is a sound card that the test turns by hand. It starts and ends in
// the goroutine of the mixer, so a channel hands the callback over.
type tape struct{ render chan func([]float32) }

func (d *tape) Start(_ audio.Format, render func([]float32)) error { d.render <- render; return nil }
func (*tape) Reconfigure(audio.Format) error                       { return nil }
func (*tape) Lost() bool                                           { return false }
func (*tape) Close() error                                         { return nil }

func startSpeech(t *testing.T) (*core.App, *crowd.Sound, func([]float32)) {
	t.Helper()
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
	app := core.NewApp(null.NewPlugin(null.Config{}), render.NewPlugin(render.Config{}), store.NewPlugin(),
		assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), scenerender.NewPlugin(scenerender.Config{World: crowd.WorldName, Width: 64, Height: 36}),
		terrain.NewPlugin(crowd.Terrain()), presence.NewPlugin(crowd.Characters(people)), crowd.NewPlugin(crowd.Config{Seed: 42, People: people}), sound)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return app, sound, <-card.render
}

// TestSpeechInTheGame runs the whole game in uneven frames, records what the
// sound card gets in the same time, and compares that with how far the mouth
// was open in each frame.
func TestSpeechInTheGame(t *testing.T) {
	t.Parallel()
	app, sound, render := startSpeech(t)
	people, _ := everyone()
	w, _ := app.World(crowd.WorldName)
	at, _ := w.Resource[*crowd.State]()
	cast, _ := presence.Of(w)

	const rate, window = 48000, 10 * time.Millisecond
	dice := rand.New(rand.NewPCG(5, 6))
	var loud, mouth []float64
	var now, frame time.Duration
	var face characters.Frame
	spoke := false
	block, open := make([]float32, 2*rate/100), 0.0
	for frames := 0; at.Scene.Act < crowd.ActLeave; {
		if frame <= now {
			// From 4 to 45 ms, and now and then one of 90.
			d := time.Duration((4 + 41*dice.Float64()) * float64(time.Millisecond))
			if frames++; frames%61 == 0 {
				d = 90 * time.Millisecond
			}
			if err := app.Frame(d); err != nil {
				t.Fatal(err)
			}
			if frame += d; frame > 2*time.Minute {
				t.Fatal("nobody speaks")
			}
			spoke = spoke || sound.Voice() != nil
			if open = 0; at.Scene.Act == crowd.ActSay && cast.Frame(crowd.PersonID(0), &face) {
				open = people.Opening(face.Weights)
			}
		}
		render(block)
		now += window
		if at.Scene.Act != crowd.ActSay {
			continue
		}
		sum := 0.0
		for _, v := range block {
			sum += float64(v) * float64(v)
		}
		loud = append(loud, max(10*math.Log10(sum/float64(len(block))+1e-12)+50, 0))
		mouth = append(mouth, open)
	}
	if len(loud) < 400 {
		t.Fatalf("only %d windows of speech", len(loud))
	}
	best, late := -1.0, 0
	for lag := -30; lag <= 30; lag++ {
		if c := correlation(loud, mouth, lag); c > best {
			best, late = c, lag
		}
	}
	t.Logf("in uneven frames the mouth is %v after the sound, correlation %.2f", time.Duration(late)*window, best)
	if off := time.Duration(late) * window; off.Abs() >= 50*time.Millisecond || best < .6 {
		t.Errorf("offset %v, want under 50 ms; correlation %.2f, want .6", off, best)
	}
	if !spoke || sound.Voice() != nil {
		t.Errorf("a voice in the close-up: %v, and after it: %v", spoke, sound.Voice() != nil)
	}
	if s := sound.Stats(); s.Starts != 1 || s.DeviceFrames == 0 {
		t.Errorf("the sound card: %+v", s)
	}
}

// correlation is that of a[i] with b[i+lag].
func correlation(a, b []float64, lag int) float64 {
	var n, sa, sb, saa, sbb, sab float64
	for i := range a {
		if j := i + lag; j >= 0 && j < len(b) {
			n, sa, sb, saa, sbb, sab = n+1, sa+a[i], sb+b[j], saa+a[i]*a[i], sbb+b[j]*b[j], sab+a[i]*b[j]
		}
	}
	return (n*sab - sa*sb) / math.Sqrt((n*saa-sa*sa)*(n*sbb-sb*sb))
}

// The mixer keeps running while the app holds its pose. A repeated frame
// must not restart a syllable in the middle of a vowel.
func TestPausedSpeech(t *testing.T) {
	app, sound, render := startSpeech(t)
	block := make([]float32, 2*480)
	frame := func() float32 {
		if err := app.Frame(10 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		render(block)
		var peak float32
		for _, v := range block {
			peak = max(peak, v, -v)
		}
		return peak
	}
	for range 12000 {
		frame()
		if v := sound.Voice(); v != nil && v.At() >= 520*time.Millisecond {
			app.Clock().SetPaused(true)
			frame()
			frame()
			at := v.At()
			for range 30 {
				if peak := frame(); peak != 0 || v.At() != at {
					t.Fatalf("paused at %v, got %v with peak %g", at, v.At(), peak)
				}
			}
			app.Clock().SetPaused(false)
			var peak float32
			for range 10 {
				peak = max(peak, frame())
			}
			if peak < .01 || sound.Voice() != v || (v.At()-at-80*time.Millisecond).Abs() > 25*time.Millisecond {
				t.Fatalf("resume from %v to %v with peak %g", at, v.At(), peak)
			}
			return
		}
	}
	t.Fatal("no speech")
}
