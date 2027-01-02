package audio

import (
	"encoding/binary"
	"math"
	"reflect"
	"testing"
)

func TestPCMBlob(t *testing.T) {
	c := &Clip{Format: Format{44100, 1}, PCM: []float32{0, -.5, 1}, LoopStart: 1, LoopEnd: 3}
	b, err := EncodePCM(c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodePCM(b)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatal(got, err)
	}
	for n := range len(b) {
		if _, err := DecodePCM(b[:n]); err == nil {
			t.Fatalf("accepted %d bytes", n)
		}
	}
	for offset, value := range map[int]uint32{0: 0, 4: 7999, 8: 3, 12: 3, 16: 4, 20: math.MaxUint32, 24: math.Float32bits(float32(math.NaN())), 28: math.Float32bits(float32(math.Inf(-1)))} {
		bad := append([]byte(nil), b...)
		binary.LittleEndian.PutUint32(bad[offset:], value)
		if _, err := DecodePCM(bad); err == nil {
			t.Fatalf("accepted corruption at %d", offset)
		}
	}
	c.LoopStart = 4
	if _, err := EncodePCM(c); err == nil {
		t.Fatal("accepted inverted loop")
	}
}
