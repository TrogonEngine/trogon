package store

import (
	"encoding/binary"
	"slices"
	"testing"
	"uuid"
)

// Exercise both halves of the comparison, ties in the leading bytes, and
// the transition to the general-purpose sort. The trailing rank makes each
// ID unique even if every input byte is identical.
func FuzzSortEntries(f *testing.F) {
	f.Add(byte(0), []byte{9, 1, 3, 4, 2})
	f.Add(byte(13), []byte{255, 128, 1, 0})
	for _, n := range []int{128, 129, 1024, 1025} {
		digits := make([]byte, n)
		for i := range digits {
			digits[i] = byte(113 * i)
		}
		f.Add(byte(8), digits)
	}
	f.Fuzz(func(t *testing.T, pos byte, digits []byte) {
		if len(digits) > 2048 {
			t.Skip()
		}
		rows := make([]entry, len(digits))
		want := make([]uuid.UUID, len(digits))
		for i, v := range digits {
			want[i][pos%14] = v
			binary.BigEndian.PutUint16(want[i][14:], uint16(len(digits)-i))
			rows[i].id = want[i]
		}
		slices.SortFunc(want, uuid.UUID.Compare)
		sortEntries(rows)
		for i, row := range rows {
			if row.id != want[i] {
				t.Fatalf("row %d: got %s, want %s", i, row.id, want[i])
			}
		}
	})
}
