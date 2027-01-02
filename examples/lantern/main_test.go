package main

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestPrepare(t *testing.T) {
	g, err := newGame()
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp()
	for _, level := range []int{-1, len(g.done.Best) + 1} {
		if err := prepare(app, g, level, 0); err == nil {
			t.Errorf("there is a level %d", level)
		}
	}
	if err := prepare(app, g, 0, 0); err != nil || g.screen != title {
		t.Errorf("without a level: %v, screen %v", err, g.screen)
	}
	if err := prepare(app, g, 3, 0); err != nil || g.screen != playing || g.level != 2 {
		t.Errorf("level 3: %v, screen %v, level index %d", err, g.screen, g.level)
	}
}
