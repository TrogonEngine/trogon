// Package textmatch compares scene labels with a prepared search query.
package textmatch

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// Contains reports whether normalize(label) contains the already normalized
// query. normalize must lowercase ASCII and leave other ASCII bytes intact.
// Short ASCII labels need no temporary string. Normalize the entire label
// on the fallback path, since a match can cross a multibyte character.
func Contains(label, query string, normalize func(string) string) bool {
	var lower [128]byte
	if len(label) <= len(lower) {
		for i := 0; i < len(label); i++ {
			c := label[i]
			if c >= utf8.RuneSelf {
				return strings.Contains(normalize(label), query)
			}
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			lower[i] = c
		}
		return bytes.Contains(lower[:len(label)], []byte(query))
	}
	return strings.Contains(normalize(label), query)
}
