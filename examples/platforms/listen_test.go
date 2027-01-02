package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

const arrivals = "testdata/scenarios/arrivals.json"

// The example game, heard through numbers: every arrival asks for a sound one
// tick after it happens, and six voices are too few for eight sounds.
func TestListen(t *testing.T) {
	data, err := os.ReadFile(arrivals)
	if err != nil {
		t.Fatal(err)
	}
	c, rec, err := listen(t.Context(), "arrivals", data)
	if err != nil || c.Failure != "" || c.Tick != 200 {
		t.Fatalf("%+v, %v", c, err)
	}
	rep, err := rec.Report(audioscan.View{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.EventSounds) != 18 || len(rep.Sounds) != 19 || len(rep.NoEvent) != 1 || rep.Sounds[rep.NoEvent[0]-1].Clip != "hum" {
		t.Fatalf("%d events, %d voices, %v without an event", len(rep.EventSounds), len(rep.Sounds), rep.NoEvent)
	}
	verdicts := map[string]int{}
	for _, e := range rep.EventSounds {
		verdicts[e.Verdict]++
		if e.By != audioscan.ByEntity || *e.StartLate != 1 {
			t.Errorf("%+v", e)
		}
	}
	if verdicts[audioscan.Heard] == 0 || verdicts[audioscan.VoiceLimit] == 0 || verdicts[audioscan.NoSound] != 0 {
		t.Errorf("verdicts %v", verdicts)
	}
	// The first chime plays alone over the hum, and the signal shows it too.
	first := rep.EventSounds[0]
	if first.Verdict != audioscan.Heard || first.Played != "chime" || *first.HeardLate < 16 || *first.HeardLate > 18 {
		t.Errorf("first arrival %+v", first)
	}
	// The hum starts with the run, and every group of arrivals after it.
	want := []uint64{1, 31, 61, 91, 121, 151, 181}
	if len(rep.Mix.Onsets) != len(want) {
		t.Fatalf("onsets %+v", rep.Mix.Onsets)
	}
	for i, o := range rep.Mix.Onsets {
		if o.Tick != want[i] {
			t.Errorf("onset %d at tick %d, want %d", i, o.Tick, want[i])
		}
	}
}

func TestListenIsDeterministic(t *testing.T) {
	var out [2]bytes.Buffer
	for i := range out {
		if err := printReport(arrivals, &out[i]); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(out[0].Bytes(), out[1].Bytes()) {
		t.Error("two runs differ")
	}
}

// A platform without a clip is the mistake a listener would notice.
func TestListenFindsMissingSound(t *testing.T) {
	data := []byte(`{"ticks": 100, "listener": [0, 1.6, 200]}`)
	_, rec, err := listen(t.Context(), "far", data)
	if err != nil {
		t.Fatal(err)
	}
	rec.Events = append(rec.Events, audioscan.Event{Tick: 40, Name: "door", Entity: testscene.EntityID(0)})
	var missing int
	for _, e := range rec.Match() {
		switch {
		case e.Name == "door" && e.Verdict == audioscan.NoSound:
			missing++
		case e.Name == "arrived" && e.Verdict != audioscan.TooQuiet:
			t.Errorf("heard from 200 m: %+v", e)
		}
	}
	if missing != 1 {
		t.Error("the silent door was not reported")
	}
}

func TestListenRejects(t *testing.T) {
	for _, bad := range []string{``, `{}`, `{"ticks": 1000000}`, `{"ticks": 5, "voices": 900}`, `{"ticks": 5, "speed": 1}`} {
		c, rec, err := listen(t.Context(), "bad", []byte(bad))
		if err != nil || rec != nil || c.Failure == "" {
			t.Errorf("%q: %+v, %v, %v", bad, c, rec, err)
		}
	}
	c, rec, err := listen(t.Context(), "few", []byte(`{"ticks": 40, "arrivals": 9, "listener": [0, 0, 0]}`))
	if err != nil || rec == nil || c.Failure == "" {
		t.Errorf("a failed run must keep its sound: %+v, %v, %v", c, rec, err)
	}
	if err := printReport(filepath.Join(t.TempDir(), "none.json"), &bytes.Buffer{}); err == nil {
		t.Error("a missing file was accepted")
	}
}
