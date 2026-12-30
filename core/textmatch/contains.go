// Package textmatch compares scene labels with a prepared search query.
package textmatch

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf8"
)

// Contains reports whether normalize(label) contains the already normalized
// query. normalize must lowercase ASCII and leave other ASCII bytes intact.
// Short ASCII labels need no temporary string. Normalize the entire label
// on the fallback path, since a match can cross a multibyte character.
func Contains(label, query string, normalize func(string) string) bool {
	const maxLabel = 128
	var lower [maxLabel]byte
	if len(label) > len(lower) {
		return strings.Contains(normalize(label), query)
	}
	i := 0
	for ; i+8 <= len(label); i += 8 {
		x := binary.LittleEndian.Uint64([]byte(label[i:]))
		const high = 0x8080808080808080
		if x&high != 0 {
			return strings.Contains(normalize(label), query)
		}
		binary.LittleEndian.PutUint64(lower[i:], lowerWord(x))
	}
	for ; i < len(label); i++ {
		c := label[i]
		if c >= utf8.RuneSelf {
			return strings.Contains(normalize(label), query)
		}
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		lower[i] = c
	}
	if len(query) >= len(label) {
		return string(lower[:len(label)]) == query
	}
	// Converting query to []byte can allocate for longer queries.
	var needle [maxLabel]byte
	copy(needle[:], query)
	return bytes.Contains(lower[:len(label)], needle[:len(query)])
}

// lowerWord sets bit 5 of the uppercase letters in eight ASCII bytes.
// Adding 128-'A' sets the high bit from 'A' onwards. The second sum
// does so just above 'Z'. Neither sum can carry out of an ASCII byte.
func lowerWord(x uint64) uint64 {
	const ones = 0x0101010101010101
	upper := ((x + ones*(128-'A')) ^ (x + ones*(127-'Z'))) & (ones << 7)
	return x | upper>>2
}
