package main

import (
	"bytes"
	"testing"
)

func TestLift(t *testing.T) {
	var out bytes.Buffer
	if err := run(&out); err != nil {
		t.Fatal(err)
	}
	const expected = "tick  30   height 1.50 m\ntick  60   height 3.00 m\ntick  90   height 1.50 m\ntick 120   height 0.00 m\n"
	if out.String() != expected {
		t.Fatal(out.String())
	}
}
