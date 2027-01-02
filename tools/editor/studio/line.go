package studio

import (
	"fmt"
	"image"
	"slices"
	"unicode"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A lineEdit is one line of text being typed. It starts with its text
// selected, so that typing replaces it and an arrow key keeps it.
type lineEdit struct {
	text    string
	caret   int // in characters
	all     bool
	touched bool // without this, Enter changes nothing
}

func startLine(s string) lineEdit {
	return lineEdit{text: s, caret: len([]rune(s)), all: s != ""}
}

func (l *lineEdit) insert(s string, limit int) error {
	v := []rune(l.text)
	if l.all {
		v, l.caret, l.all = nil, 0, false
	}
	l.touched = true
	var err error
	for _, r := range s {
		if !unicode.IsPrint(r) {
			continue
		}
		if len(v) >= limit {
			err = fmt.Errorf("Input exceeds %d characters", limit)
			break
		}
		v = slices.Insert(v, l.caret, r)
		l.caret++
	}
	l.text = string(v)
	return err
}

// key moves the caret or deletes, and reports whether it knew the key.
func (l *lineEdit) key(k platform.Key) bool {
	v := []rune(l.text)
	switch k {
	case platform.KeyHome:
		l.caret = 0
	case platform.KeyEnd:
		l.caret = len(v)
	case platform.KeyLeft:
		if !l.all {
			l.caret--
		} else {
			l.caret = 0
		}
	case platform.KeyRight:
		if !l.all {
			l.caret++
		}
	case platform.KeyBackspace, platform.KeyDelete:
		l.touched = true
		switch {
		case l.all:
			v, l.caret = nil, 0
		case k == platform.KeyBackspace && l.caret > 0:
			l.caret--
			v = slices.Delete(v, l.caret, l.caret+1)
		case k == platform.KeyDelete && l.caret < len(v):
			v = slices.Delete(v, l.caret, l.caret+1)
		}
		l.text = string(v)
	default:
		return false
	}
	l.all, l.caret = false, max(0, min(len(v), l.caret))
	return true
}

// lineKey also knows the keys of the clipboard. It reports whether the text
// may have changed.
func (e *studio) lineKey(l *lineEdit, k platform.Key, ctrl bool, limit int) (changed bool, err error) {
	if !ctrl {
		return l.key(k), nil
	}
	switch k {
	case platform.KeyA:
		l.all = l.text != ""
	case platform.KeyC, platform.KeyX:
		if e.win == nil {
			return false, nil
		}
		if err := e.win.ClipboardWrite(l.text); err != nil || k == platform.KeyC {
			return false, err
		}
		l.text, l.caret, l.all, l.touched = "", 0, false, true
		return true, nil
	case platform.KeyV:
		if e.win == nil {
			return false, nil
		}
		text, err := e.win.ClipboardRead()
		if err != nil {
			return false, err
		}
		return true, l.insert(text, limit)
	}
	return false, nil
}

// shown is the text with its caret, for the access tree and for painting.
func (l *lineEdit) shown() string {
	if l.all {
		return l.text
	}
	v := []rune(l.text)
	return string(v[:l.caret]) + "|" + string(v[l.caret:])
}

// line draws a text being typed in r and keeps its caret in sight.
func (p painter) line(r image.Rectangle, l *lineEdit) {
	p.lineAs(r, l, theme.Small, false)
}

func (p painter) lineAs(r image.Rectangle, l *lineEdit, size int, bold bool) {
	v := []rune(l.text)
	if l.all {
		w := min(r.Dx(), p.width(l.text, size, bold)+4)
		mid := (r.Min.Y + r.Max.Y) / 2
		p.box(image.Rect(r.Min.X-2, mid-size*3/4, r.Min.X-2+w, mid+size*3/4), 2, theme.Selected, theme.Selected)
		p.text(r, l.text, size, theme.Bright, bold)
		return
	}
	head := v[:l.caret]
	for len(head) > 0 && p.width(string(head)+"|", size, bold) > r.Dx() {
		head = head[1:]
	}
	p.text(r, string(head)+"|"+string(v[l.caret:]), size, theme.Bright, bold)
}
