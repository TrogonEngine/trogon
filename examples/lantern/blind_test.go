//go:build agentapi

package main

import (
	"os"
	"testing"
	"time"
)

// Without a window the game heeds -level and -seconds too.
func TestBlindFlags(t *testing.T) {
	dir, err := os.MkdirTemp("", "lantern") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := runBlind(99, dir, dir, time.Millisecond); err == nil {
		t.Error("started at level 99")
	}
	done := make(chan error, 1)
	go func() { done <- runBlind(3, dir, dir, 50*time.Millisecond) }()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("still running after the time limit")
	}
}
