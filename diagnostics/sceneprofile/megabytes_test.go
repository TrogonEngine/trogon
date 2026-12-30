package sceneprofile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecimalMB(t *testing.T) {
	for n, want := range map[uint64]string{0: "0", 1: "0.000001", 9000: "0.009", 999999: "0.999999", 1000000: "1", 1048576: "1.048576", ^uint64(0): "18446744073709.551615"} {
		if got := Megabytes(n); got != want {
			t.Fatalf("%d: %q", n, got)
		}
	}
	s := snapshotWith([]Object{{ComponentBytes: 1}}, nil)
	s.Objects[0].Heap = HeapBlocks{Bytes: 1048576, SharedBytes: 32}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"scene_ram_mb":0.000001`, `"ram_mb":0.000001`, `"block_mb":1.048576`, `"block_bytes":1048576`, `"shared_block_mb":0.000032`} {
		if !strings.Contains(string(data), want) {
			t.Fatal(want, string(data))
		}
	}
}
