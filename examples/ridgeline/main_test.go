package main

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"testing"

	"github.com/trogonengine/trogon/switchyard"
)

func TestPartitionedGeneration(t *testing.T) {
	g, err := terrain()
	if err != nil {
		t.Fatal(err)
	}
	for seed := range uint64(100) {
		run := func(parts ...switchyard.Region) map[[2]int32][2]int64 {
			result := map[[2]int32][2]int64{}
			for _, part := range parts {
				err := g.Walk(t.Context(), seed, part, func(x, z int32, v []int64) error {
					key := [2]int32{x, z}
					if _, exists := result[key]; exists {
						t.Fatalf("duplicate %v", key)
					}
					if z == 0 && (v[0] != 80 || v[1] != path) {
						t.Fatalf("blocked path %d %v", seed, key)
					}
					result[key] = [2]int64{v[0], v[1]}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			return result
		}
		full := run(switchyard.Region{MinX: -32, MinZ: -10, MaxX: 32, MaxZ: 11})
		parts := run(
			switchyard.Region{MinX: 3, MinZ: -10, MaxX: 32, MaxZ: 11},
			switchyard.Region{MinX: -32, MinZ: -1, MaxX: 3, MaxZ: 11},
			switchyard.Region{MinX: -32, MinZ: -10, MaxX: 3, MaxZ: -1},
		)
		if len(full) != 1344 || !maps.Equal(full, parts) {
			t.Fatalf("partition mismatch at seed %d", seed)
		}
	}
}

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
			var got cell
			if err := dec.Decode(&got); err != nil {
				t.Fatal(err)
			}
			key := bytes.IndexByte([]byte("~.T^="), symbol)
			if key < 0 || got.X != int32(x-32) || got.Z != int32(z-10) || got.Material != materials[key] {
				t.Fatal(got)
			}
		}
	}
	if err := dec.Decode(&cell{}); err != io.EOF {
		t.Fatal(err)
	}
}
