package core

import (
	"fmt"
	"sync"
	"unicode/utf8"
)

// Text is a short string as a component field holds it: a handle into the
// process-wide text table. It keeps text fields pointer-free, like every
// other field, so ECS columns, command buffers and snapshots that hold text
// cost the collector nothing (blueprint §4.3). Equal strings have equal
// handles, so Text and Value compare with ==.
//
// Handles are issued in the order strings are first seen, which differs
// from run to run. They never appear in hashes, encodings or orderings:
// those use the string ([Text.String]).
//
// The zero Text is the empty string.
type Text uint64

// MaxTextLen is the longest text a field can hold, in bytes.
const MaxTextLen = 256

// ErrText reports a string a text field cannot hold: longer than
// [MaxTextLen] bytes, or not valid UTF-8.
const ErrText Error = "core: bad text"

// texts is the text table. It only grows: a string stays in it until the
// process exits, so it holds names and labels, which are few and set
// rarely, never text that changes every frame.
var texts = struct {
	mu   sync.RWMutex
	ids  map[string]Text
	strs []string // indexed by Text; strs[0] is ""
}{ids: map[string]Text{"": 0}, strs: []string{""}}

// NewText returns the handle of s, adding s to the text table if it is new.
// It fails with [ErrText] (code CodeInvalid) for a string longer than
// [MaxTextLen] bytes or not valid UTF-8, without adding it. Check untrusted
// input with it before anything else, so rejected strings do not grow the
// table.
func NewText(s string) (Text, error) {
	if len(s) > MaxTextLen {
		return 0, &CodedError{Code: CodeInvalid, Msg: fmt.Sprintf("%s: %d bytes, the limit is %d", ErrText, len(s), MaxTextLen), Err: ErrText}
	}
	if !utf8.ValidString(s) {
		return 0, &CodedError{Code: CodeInvalid, Msg: string(ErrText) + ": not valid UTF-8", Err: ErrText}
	}
	texts.mu.RLock()
	t, ok := texts.ids[s]
	texts.mu.RUnlock()
	if ok {
		return t, nil
	}
	texts.mu.Lock()
	defer texts.mu.Unlock()
	if t, ok := texts.ids[s]; ok {
		return t, nil
	}
	s = string([]byte(s)) // own the bytes: s may share a large buffer
	t = Text(len(texts.strs))
	texts.strs = append(texts.strs, s)
	texts.ids[s] = t
	return t, nil
}

// MustText is [NewText] for strings known to be valid, such as literals.
// It panics on an invalid string.
func MustText(s string) Text {
	t, err := NewText(s)
	if err != nil {
		panic(err)
	}
	return t
}

// String returns the text. A handle that was never issued (only possible
// by converting an arbitrary number) returns "".
func (t Text) String() string {
	texts.mu.RLock()
	defer texts.mu.RUnlock()
	if uint64(t) >= uint64(len(texts.strs)) {
		return ""
	}
	return texts.strs[t]
}

// TextTableLen returns the number of strings in the text table, the empty
// string included. Tests and perf.stats use it to watch the table's growth.
func TextTableLen() int {
	texts.mu.RLock()
	defer texts.mu.RUnlock()
	return len(texts.strs)
}
