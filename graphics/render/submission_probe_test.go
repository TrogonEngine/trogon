package render

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestSubmissionProbe(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	p := shadowScene(t, r, 2)
	p.Frame = 51
	var phases []string
	r.SetSubmissionProbe(func(id uint64, phase string) {
		if id != 51 {
			t.Errorf("unexpected frame %d", id)
		}
		phases = append(phases, phase)
	})
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	r.SetSubmissionProbe(nil)
	p.Frame++
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(phases, []string{"throttle", "encode", "submit", "submitted"}) {
		t.Fatal(phases)
	}
}
