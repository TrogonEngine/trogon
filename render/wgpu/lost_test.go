package wgpu

import (
	"errors"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// The queue is gone after Close, and every call still returns.
func TestCallsAfterClose(t *testing.T) {
	d := openTest(t)
	idx, err := d.Submit(&gfx.CommandList{})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if got := d.Completed(); got < idx {
		t.Errorf("submission %d is completed, want %d after Close", got, idx)
	}
	if err := d.Wait(idx); !errors.Is(err, gfx.ErrClosed) {
		t.Errorf("Wait: %v", err)
	}
	if _, err := d.Submit(&gfx.CommandList{}); !errors.Is(err, gfx.ErrClosed) {
		t.Errorf("Submit: %v", err)
	}
	if _, _, err := d.SubmitFrameTime(&gfx.CommandList{}); !errors.Is(err, gfx.ErrClosed) {
		t.Errorf("SubmitFrameTime: %v", err)
	}
}
