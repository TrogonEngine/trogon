package main

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/trogonengine/worlds"
)

func TestPreviewAndJSON(t *testing.T) {
	var a, b, c bytes.Buffer
	for dst, seed := range map[*bytes.Buffer]uint64{&a: 42, &b: 42, &c: 43} {
		if err := render(dst, seed, true); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) || bytes.Equal(a.Bytes(), c.Bytes()) {
		t.Fatal("unexpected seed behavior")
	}
	var preview bytes.Buffer
	if err := render(&preview, 42, false); err != nil {
		t.Fatal(err)
	}
	fields := bytes.Fields(preview.Bytes())
	if len(fields) != 21 {
		t.Fatal(len(fields))
	}
	dec := json.NewDecoder(&a)
	for z, row := range fields {
		if len(row) != 64 {
			t.Fatal(len(row))
		}
		for x, symbol := range row {
			var got worlds.Cell
			if err := dec.Decode(&got); err != nil {
				t.Fatal(err)
			}
			key := bytes.IndexByte([]byte("~.T^="), symbol)
			if key < 0 || got.X != int32(x-32) || got.Z != int32(z-10) || symbols[got.Material] != symbol {
				t.Fatal(got)
			}
		}
	}
	if err := dec.Decode(&worlds.Cell{}); err != io.EOF {
		t.Fatal(err)
	}
}
