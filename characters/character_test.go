package characters

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func fixture() (Rig, []Part, Preset) {
	r := Rig{"base", "pose", []Slot{{ID: "face"}, {ID: "hat", Optional: true}, {ID: "eyes"}}}
	p := []Part{
		{"eyes", "eyes", "base", "pose", "eye data", "synthetic", []string{"blink"}},
		{"face", "face", "base", "pose", "face data", "synthetic", []string{"smile", "blink", "aa"}},
	}
	return r, p, Preset{"guide", []string{"eyes", "face"}, map[string]float64{"smile": 0.3}}
}

func TestPresetRoundTrip(t *testing.T) {
	r, parts, preset := fixture()
	c, err := Assemble(r, parts, preset)
	if err != nil {
		t.Fatal(err)
	}
	// Neither input slices nor exported views can change an existing snapshot.
	parts[1].Morphs[0] = "oops"
	preset.Parts[0] = "oops"
	preset.Weights["smile"] = 1
	c.Parts()[0].Morphs[0] = "oops"
	c.Preset().Parts[0] = "oops"
	c.Preset().Weights["smile"] = 0
	if got := c.Preset(); !slices.Equal(got.Parts, []string{"face", "eyes"}) || got.Weights["smile"] != 0.3 {
		t.Fatal(got)
	}
	if got := c.Parts(); got[0].ID != "face" || got[0].Morphs[0] != "smile" {
		t.Fatal(got)
	}
	data, err := json.Marshal(c.Preset())
	if err != nil {
		t.Fatal(err)
	}
	var decoded Preset
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	r, parts, _ = fixture()
	slices.Reverse(parts)
	got, err := Assemble(r, parts, decoded)
	if err != nil || !reflect.DeepEqual(c, got) {
		t.Fatalf("round trip = %+v, err = %v", got, err)
	}
}

func TestRejectInvalidPreset(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		mutate     func(*Rig, []Part, *Preset)
	}{
		{"empty rig", "invalid rig", func(r *Rig, _ []Part, _ *Preset) { r.ID = " " }},
		{"empty preset", "invalid or empty", func(_ *Rig, _ []Part, p *Preset) { p.ID = "" }},
		{"repeated slot", "duplicate slot", func(r *Rig, _ []Part, _ *Preset) { r.Slots[0].ID = "eyes" }},
		{"duplicate asset", "duplicate part", func(_ *Rig, p []Part, _ *Preset) { p[0].ID = "face" }},
		{"missing asset", "unknown part", func(_ *Rig, _ []Part, p *Preset) { p.Parts[0] = "lost" }},
		{"missing slot", "missing part", func(_ *Rig, _ []Part, p *Preset) { p.Parts = p.Parts[:1] }},
		{"bad slot", "unknown slot", func(_ *Rig, p []Part, _ *Preset) { p[0].Slot = "feet" }},
		{"occupied slot", "compete", func(_ *Rig, p []Part, _ *Preset) { p[0].Slot = "face" }},
		{"wrong rig", "rig", func(_ *Rig, p []Part, _ *Preset) { p[0].Rig = "variant" }},
		{"wrong pose", "bind pose", func(_ *Rig, p []Part, _ *Preset) { p[1].BindPose = "different" }},
		{"no source", "source", func(_ *Rig, p []Part, _ *Preset) { p[1].Source = "" }},
		{"no rights", "rights", func(_ *Rig, p []Part, _ *Preset) { p[1].Rights = "  " }},
		{"duplicate control", "duplicate morph", func(_ *Rig, p []Part, _ *Preset) { p[1].Morphs[0] = "aa" }},
		{"unknown control", "unknown morph", func(_ *Rig, _ []Part, p *Preset) { p.Weights["absent"] = 1 }},
		{"NaN", "invalid weight", func(_ *Rig, _ []Part, p *Preset) { p.Weights["smile"] = math.NaN() }},
		{"infinite", "invalid weight", func(_ *Rig, _ []Part, p *Preset) { p.Weights["smile"] = math.Inf(1) }},
		{"negative", "invalid weight", func(_ *Rig, _ []Part, p *Preset) { p.Weights["smile"] = -1 }},
		{"too high", "invalid weight", func(_ *Rig, _ []Part, p *Preset) { p.Weights["smile"] = 1.01 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, parts, p := fixture()
			tc.mutate(&r, parts, &p)
			got, err := Assemble(r, parts, p)
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func TestSeekPauseAndReuse(t *testing.T) {
	c, err := Assemble(fixture())
	if err != nil {
		t.Fatal(err)
	}
	const ms = time.Millisecond
	tracks := []Track{{"blink", []Key{{0, 0.1}}}, {"aa", []Key{{10 * ms, 0}, {110 * ms, 1}, {210 * ms, 0}}}}
	clip, err := c.Compile(tracks)
	if err != nil {
		t.Fatal(err)
	}
	tracks[1].Keys[1].Value = 0
	var pose []Weight
	for _, tc := range []struct {
		at   time.Duration
		want float64
	}{
		{-ms, 0}, {10 * ms, 0}, {60 * ms, .5}, {110 * ms, 1}, {160 * ms, .5}, {220 * ms, 0}, {60 * ms, .5}, {60 * ms, .5},
	} {
		pose = clip.Sample(tc.at, pose)
		if !slices.Equal(pose, []Weight{{"aa", tc.want}, {"blink", 0.1}, {"smile", 0.3}}) {
			t.Fatalf("%v: %v", tc.at, pose)
		}
		pose[0].Value = 500
	}
	if got := testing.AllocsPerRun(100, func() { pose = clip.Sample(75*ms, pose) }); got != 0 {
		t.Errorf("%g allocations per sample", got)
	}
}

func TestInvalidTracks(t *testing.T) {
	c, err := Assemble(fixture())
	if err != nil {
		t.Fatal(err)
	}
	good := Track{"aa", []Key{{0, 0}}}
	for _, bad := range [][]Track{
		{{"unknown", good.Keys}}, {good, good}, {{"aa", nil}},
		{{"aa", []Key{{-1, 0}}}}, {{"aa", []Key{{1, .3}, {1, .4}}}}, {{"aa", []Key{{1, 0}, {0, .3}}}},
		{{"aa", []Key{{1, math.NaN()}}}}, {{"aa", []Key{{0, 1.1}}}},
	} {
		if clip, err := c.Compile(bad); clip != nil || err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
