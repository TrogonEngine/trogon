package render

import (
	"errors"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

type fenceDevice struct {
	*null.Device
	backend       gfx.Backend
	phase, waited string
	err           error
}

func (d *fenceDevice) Caps() gfx.Caps {
	c := d.Device.Caps()
	c.Backend = d.backend
	return c
}

func (d *fenceDevice) Wait(i gfx.SubmissionIndex) error {
	d.waited = d.phase
	if d.err != nil {
		return d.err
	}
	return d.Device.Wait(i)
}

func TestSubmissionFence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		backend gfx.Backend
		limit   int
		wait    string
	}{
		{"overlap", gfx.BackendVulkan, 2, "submit"},
		{"serial", gfx.BackendVulkan, 1, "throttle"},
		{"other", gfx.BackendNull, 2, "throttle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, dev := newRenderer(t, null.Config{Lag: 100}, Config{FramesInFlight: tc.limit})
			defer closeAll(t, r, dev)
			d := &fenceDevice{Device: dev, backend: tc.backend}
			r.dev = d
			r.SetSubmissionProbe(func(_ uint64, phase string) { d.phase = phase })
			p := packet(nil, 0)
			for range tc.limit {
				if err := r.Render(p); err != nil {
					t.Fatal(err)
				}
			}
			if d.waited != "" || dev.Counts().Pending != gfx.SubmissionIndex(tc.limit) {
				t.Fatalf("premature wait %q, pending %d", d.waited, dev.Counts().Pending)
			}

			// A failed wait cannot consume the oldest submission or publish
			// the pending frame. The next call has to wait again.
			before := dev.Stats().Submits
			fail := errors.New("injected fence failure")
			d.err = fail
			err := r.Render(p)
			d.err = nil
			if !errors.Is(err, fail) || d.waited != tc.wait || dev.Stats().Submits != before {
				t.Fatalf("wait %q, error %v, submitted %d", d.waited, err, dev.Stats().Submits-before)
			}
			for range 4 {
				d.waited = ""
				if err := r.Render(p); err != nil {
					t.Fatal(err)
				}
				if d.waited != tc.wait || dev.Counts().Pending != gfx.SubmissionIndex(tc.limit) {
					t.Fatalf("wait %q, pending %d", d.waited, dev.Counts().Pending)
				}
			}
		})
	}
}
