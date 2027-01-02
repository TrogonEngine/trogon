package world

import (
	"encoding/hex"
	"errors"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Keys are the lowercase hexadecimal digits after the radix point of a
// fraction in (0,1). Forbidding trailing zeros gives a unique spelling and
// makes byte order numeric order. Empty means no explicit key.
const siblingDigits = "0123456789abcdef"

func validSiblingValue(v core.Value) bool {
	return v.Kind() == core.KindText && validSiblingKey(v.Text().String())
}

func validSiblingKey(key string) bool {
	if len(key) > core.MaxTextLen || strings.HasSuffix(key, "0") {
		return false
	}
	for i := range len(key) {
		if strings.IndexByte(siblingDigits, key[i]) < 0 {
			return false
		}
	}
	return true
}

// SiblingKey returns the sort key for a child. Break ties by stable ID.
// Existing scenes use a virtual key in UUID order, without a file edit.
// A final 8 keeps every virtual key canonical even for IDs ending in 0.
func SiblingKey(id uuid.UUID, order *SiblingOrder) string {
	if order != nil && order.Key != 0 {
		return order.Key.String()
	}
	return hex.EncodeToString(id[:]) + "8"
}

// BetweenSiblingKeys returns a key strictly between its arguments.
// Empty left and right denote the start and end of the sibling list.
// At the text limit an exhausted interval must be rebalanced explicitly.
func BetweenSiblingKeys(left, right string) (string, error) {
	if !validSiblingKey(left) || !validSiblingKey(right) || right != "" && left >= right {
		return "", errors.New("invalid sibling key interval")
	}
	var key [core.MaxTextLen]byte
	for i := range key {
		lo, hi := 0, len(siblingDigits)
		if i < len(left) {
			lo = strings.IndexByte(siblingDigits, left[i])
		}
		if right != "" {
			hi = strings.IndexByte(siblingDigits, right[i])
		}
		if hi-lo > 1 {
			key[i] = siblingDigits[(lo+hi)/2]
			return string(key[:i+1]), nil
		}
		key[i] = siblingDigits[lo]
		if lo < hi {
			// Adjacent digits: continuing the lower prefix is now
			// strictly below the right endpoint, for any suffix.
			right = ""
		}
	}
	return "", errors.New("sibling key interval exhausted")
}
