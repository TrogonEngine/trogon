// Package locale selects the language forms used in catalogs and widgets.
package locale

import (
	"strconv"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Cardinal selects the CLDR cardinal form of an integer for the full
// language tag. The region matters, for example in European Portuguese.
func Cardinal(tag language.Tag, count int) plural.Form {
	// Convert before taking the magnitude so the most negative int works too.
	var buf [20]byte
	digits := strconv.AppendInt(buf[:0], int64(count), 10)
	if digits[0] == '-' {
		digits = digits[1:]
	}
	for i := range digits {
		digits[i] -= '0'
	}
	return plural.Cardinal.MatchDigits(tag, digits, len(digits), 0)
}
