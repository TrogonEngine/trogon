package main

import (
	"slices"
	"testing"
)

func TestRequired(t *testing.T) {
	in := []byte(`{"Action":"pass","Test":"A"}
{"Action":"skip","Test":"B"}
{"Action":"pass","Test":"C/case"}
{"Action":"fail","Test":"C"}
{"Action":"pass"}
`)
	names := []string{"A", "B", "C", "Absent"}
	left, err := missing(in, names)
	if err != nil || !slices.Equal(left, names[1:]) || names[0] != "A" {
		t.Fatal(left, err)
	}
	if _, err := missing([]byte("bad"), names); err == nil {
		t.Fatal("invalid event")
	}
}
