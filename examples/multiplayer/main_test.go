package main

import "testing"

func TestReplayAfterReconnect(t *testing.T) {
	first, err := run()
	if err != nil {
		t.Fatal(err)
	}
	second, err := run()
	if err != nil {
		t.Fatal(err)
	}
	if first.Tick != 480 || first != second {
		t.Fatalf("confirmed state changed across runs: %v and %v", first, second)
	}
}
