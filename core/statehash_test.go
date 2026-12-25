package core

import (
	"strings"
	"testing"
	"uuid"
)

func TestStringHashByteOrder(t *testing.T) {
	s := "\x00iris-013/texture β\xff\x00"
	for i := 0; i <= len(s); i++ {
		got := NewStateHasher(123)
		want := got
		got.String(s[:i])
		want.word(uint64(i))
		for j := 0; j < i; j += 8 {
			var w uint64
			for k := j; k < min(i, j+8); k++ {
				w |= uint64(s[k]) << (8 * (k - j))
			}
			want.word(w)
		}
		if got != want {
			t.Fatalf("hash changed at prefix %d", i)
		}
	}
}

func TestUUIDWordOrder(t *testing.T) {
	id := uuid.UUID{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	v := UUIDValue(id)
	if v.a != 0x0706050403020100 || v.b != 0x0f0e0d0c0b0a0908 || v.UUID() != id {
		t.Fatal("UUID word order changed")
	}
}

func BenchmarkStateWords(b *testing.B) {
	text := strings.Repeat("iris-013/texture β", 8)
	b.Run("String", func(b *testing.B) {
		for b.Loop() {
			h := NewStateHasher(123)
			h.String(text)
			h.Sum64()
		}
	})
	b.Run("UUID", func(b *testing.B) {
		id := uuid.UUID{1, 2, 3}
		for b.Loop() {
			id = UUIDValue(id).UUID()
		}
	})
}
