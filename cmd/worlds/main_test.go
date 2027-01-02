package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/environment/worlds"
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

func TestRoadMap(t *testing.T) {
	var a, b bytes.Buffer
	if err := renderRoads(&a, 42); err != nil {
		t.Fatal(err)
	}
	if err := renderRoads(&b, 42); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("unexpected seed behavior", err)
	}
	rows := strings.Fields(a.String())
	if len(rows) != 128 {
		t.Fatal(len(rows))
	}
	for _, row := range rows {
		if len(row) != 128 || strings.Trim(row, "~.,^=T@01234") != "" {
			t.Fatal(row)
		}
	}
	for _, mark := range "@01234" {
		if strings.Count(a.String(), string(mark)) != 1 {
			t.Fatalf("%c is not on the map once", mark)
		}
	}
}
