package core_test

import (
	"bytes"
	"errors"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func sampleHeader() core.ReplayHeader {
	h := core.ReplayHeader{
		EngineVersion: "v0.1.0", BuildID: "abc123+dirty", GOOS: "linux", GOARCH: "amd64", ArchLevel: "v3",
		SystemSetHash: 0x1111, SchemaHash: 0x2222, Plugins: []string{"window", "render", "world"},
		TickRate: 60, Seed: 42, StartTick: 7, StateHashInterval: 60,
	}
	h.PakHash[0], h.PakHash[31] = 0xAB, 0xCD
	return h
}

// TestReplayHeaderRoundTrip checks that a header survives encoding, both
// whole and read from the start of a longer stream.
func TestReplayHeaderRoundTrip(t *testing.T) {
	for _, h := range []core.ReplayHeader{sampleHeader(), {}} {
		data, err := h.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		var got core.ReplayHeader
		if err := got.UnmarshalBinary(data); err != nil {
			t.Fatal(err)
		}
		if len(h.Plugins) == 0 {
			h.Plugins = nil
		}
		if !reflect.DeepEqual(got, h) {
			t.Errorf("round trip\n got %+v\nwant %+v", got, h)
		}
		stream := bytes.NewReader(append(data, "rest of the replay"...))
		if got, err := core.ReadReplayHeader(stream); err != nil || !reflect.DeepEqual(got, h) {
			t.Errorf("ReadReplayHeader: %+v %v", got, err)
		}
		if rest := stream.Len(); rest != len("rest of the replay") {
			t.Errorf("ReadReplayHeader left %d bytes, want the rest of the stream", rest)
		}
	}
}

func TestReplayHeaderRejects(t *testing.T) {
	h := sampleHeader()
	data, _ := h.MarshalBinary()
	newer := bytes.Clone(data)
	newer[8] = core.ReplayFormatVersion + 1
	huge := bytes.Clone(data)
	huge[10], huge[11], huge[12], huge[13] = 0xff, 0xff, 0xff, 0x7f
	cases := map[string][]byte{
		"empty":         nil,
		"bad magic":     append([]byte("NOTMAGIC"), data[8:]...),
		"newer version": newer,
		"huge length":   huge,
		"truncated":     data[:len(data)-3],
		"trailing":      append(bytes.Clone(data), 0),
	}
	for name, b := range cases {
		var got core.ReplayHeader
		if err := got.UnmarshalBinary(b); !errors.Is(err, core.ErrReplayFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.Plugins = []string{strings.Repeat("x", 5000)}
	if _, err := h.MarshalBinary(); !errors.Is(err, core.ErrReplayFormat) {
		t.Errorf("over-long string: %v", err)
	}
}

func FuzzReadReplayHeader(f *testing.F) {
	h := sampleHeader()
	data, _ := h.MarshalBinary()
	f.Add(data)
	f.Fuzz(func(t *testing.T, b []byte) {
		var got core.ReplayHeader
		if got.UnmarshalBinary(b) != nil {
			return
		}
		again, err := got.MarshalBinary()
		if err != nil || !bytes.Equal(again, b) {
			t.Errorf("a decoded header does not re-encode to its input: %v", err)
		}
	})
}

// TestReplayHeaderVerifiable checks the "unverifiable, not failed" rule:
// informational fields never block verification, and every field the
// results depend on does.
func TestReplayHeaderVerifiable(t *testing.T) {
	rec := sampleHeader()
	cur := sampleHeader()
	cur.BuildID, cur.GOOS, cur.EngineVersion, cur.Plugins, cur.Seed = "other", "windows", "v9", nil, 1
	if err := rec.Verifiable(&cur); err != nil {
		t.Errorf("informational differences: %v", err)
	}
	cur = sampleHeader()
	cur.GOARCH, cur.ArchLevel, cur.SystemSetHash, cur.SchemaHash, cur.TickRate = "arm64", "v8.0", 1, 2, 30
	cur.PakHash[5] = 1
	err := rec.Verifiable(&cur)
	var ue *core.UnverifiableError
	if !errors.Is(err, core.ErrUnverifiable) || !errors.As(err, &ue) || len(ue.Reasons) != 6 {
		t.Errorf("Verifiable: %v", err)
	}
}

// TestNewReplayHeader checks a header filled from a running App.
func TestNewReplayHeader(t *testing.T) {
	st := newStore(entA)
	app, w := worldApp(t, core.WorldPlay, st)
	if err := (core.ManualDriver{}).Step(app); err != nil {
		t.Fatal(err)
	}
	h := core.NewReplayHeader(app, w)
	if h.GOARCH != runtime.GOARCH || h.TickRate != 60 || h.Seed != 42 || h.StartTick != 1 ||
		h.StateHashInterval != core.DefaultStateHashInterval || h.SchemaHash != app.Schemas().Hash() ||
		h.SystemSetHash != app.SystemSetHash() || !reflect.DeepEqual(h.Plugins, []string{"world"}) {
		t.Errorf("header %+v", h)
	}
	if runtime.GOARCH == "amd64" && h.ArchLevel == "" {
		t.Error("no GOAMD64 level recorded")
	}
	if err := h.Verifiable(&h); err != nil {
		t.Error(err)
	}
	ws, err := app.CreateWorld(core.WorldConfig{Name: "ws", Mode: core.WorldPlay, StepOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if h := core.NewReplayHeader(app, ws); h.StartTick != 0 {
		t.Errorf("a new world that counts its own ticks starts after tick %d", h.StartTick)
	}
}
