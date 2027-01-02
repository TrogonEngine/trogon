package gamepreview

import (
	"context"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
)

type captureRequest struct {
	reply  chan captureResult
	resume <-chan struct{}
}

type captureResult struct {
	data []byte
	err  error
}

func (g *game) checkpoint(ctx context.Context, resume <-chan struct{}) ([]byte, error) {
	// A candidate can give up on a busy frame or slow callback without
	// killing the accepted game. Its pipe owner drains any reply in flight.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req := captureRequest{make(chan captureResult, 1), resume}
	select {
	case g.checkpoints <- req:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case result := <-req.reply:
		return result.data, result.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (g *game) capture(ctx context.Context, req captureRequest) {
	var result captureResult
	result.err = g.exchange(ctx, time.Second, func() error {
		var err error
		result.data, err = framepipe.Capture(g.in, g.out)
		return err
	})
	req.reply <- result
	select {
	case <-ctx.Done():
	case <-req.resume:
	}
}
