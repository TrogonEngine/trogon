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
	got, want := NewStateHasher(37), NewStateHasher(37)
	got.UUID(id)
	want.Value(v)
	if got != want {
		t.Fatal("stable ID and UUID field hash differently")
	}
}

func TestStateHashCanonicalPayload(t *testing.T) {
	// Include signed zeros, NaNs, infinities, and nonzero unused lanes.
	words := [...]uint64{0, 0x8000000080000000, 0xff8000017f800000, 0x8000000000000000, 0x7ff0123456789abc, 0x123456789abcdef0}
	for k := ValueKind(0); k < kindCount; k++ {
		if k == KindArray || k == KindText {
			continue
		}
		for _, a := range words {
			for _, b := range words {
				v := Value{kind: k, a: a, b: b}
				got := NewStateHasher(101)
				want := got
				got.Value(v)
				c := v.canonical()
				want.word(uint64(k))
				if k.size() > 0 {
					want.word(c.a)
				}
				if k.size() > 8 {
					want.word(c.b)
				}
				if got != want {
					t.Fatalf("noncanonical hash for %v with words %x %x", k, a, b)
				}
			}
		}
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
