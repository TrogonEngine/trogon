package livego

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestNativeWithoutPreview(t *testing.T) {
	t.Setenv("TROGON_LIVE_FUNCTIONS", "")
	stop := errors.New("limit")
	step, err := Bind("step", func(n int64) int64 { return n + 1 }, func(n int64) error {
		if n > 42 {
			return stop
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if workers, err := Attach(core.NewApp(), step); err != nil || len(workers) != 0 {
		t.Fatalf("unexpected workers %v, %v", workers, err)
	}
	if n, err := step.Step(t.Context(), 41); n != 42 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := step.Step(t.Context(), 42); n != 42 || !errors.Is(err, stop) {
		t.Fatal(n, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if n, err := step.Step(ctx, 0); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatal(n, err)
	}
}

func TestStateTransfer(t *testing.T) {
	type motion struct {
		X    [2]float64
		Left bool
	}
	host, err := newCodec[motion]()
	if err != nil {
		t.Fatal(err)
	}
	state := motion{[2]float64{.125, -.25}, true}
	data, err := host.encodeInto(nil, state)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := host.decode(data); err != nil || got != state {
		t.Fatalf("%+v %v", got, err)
	}
	state.Left = false
	again, err := host.encodeInto(data, state)
	if err != nil || &again[0] != &data[0] {
		t.Fatalf("second step lost the request buffer: %v", err)
	}
	if got, err := host.decode(again); err != nil || got != state {
		t.Fatalf("second step returned %+v, %v", got, err)
	}
	if _, err := host.decode(data[:len(data)-1]); err == nil {
		t.Fatal("accepted short state")
	}
	changed, err := newCodec[struct {
		Y    [2]float64
		Left bool
	}]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := changed.decode(data); err == nil {
		t.Fatal("accepted same-size state with changed schema")
	}
	if _, err := newCodec[struct{ hidden int64 }](); err == nil {
		t.Fatal("accepted hidden state")
	}
	if _, err := newCodec[struct{ Handles [2]*int }](); err == nil {
		t.Fatal("accepted pointer")
	}
}

func TestUnsupportedDeclarations(t *testing.T) {
	file := filepath.Join(t.TempDir(), "move.go")
	for _, bad := range []string{
		"func Other() {}",
		"func Move() {}; func Move() {}",
		"import . \"math\"; func Move() {}",
		"import _ \"math\"; func Move() {}",
		"func Move() {}; var Counter int",
		"func Move() {}; func init() {}",
		"func (s State) Move() {}",
		"func Move[T any](s T) T {return s}",
	} {
		if err := os.WriteFile(file, []byte("package rules\n"+bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := program(t.Context(), file, "Move"); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
