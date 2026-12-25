package uiscreen

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing/fstest"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/text"
)

// Message is what a catalogue has for a key.
type Message struct {
	Found bool     // the catalogue has the key
	Text  string   // the text, if it is a plain one
	Forms []string // the plural forms, such as "one", if it has some
}

// ErrMessageChanged means that the text of a key is no longer the one that
// was read.
var ErrMessageChanged = errors.New("another program changed this text")

// ReadMessage reads one text of a catalogue, relative to root, as it is on the
// disk now.
func ReadMessage(root, file, key string) (Message, error) {
	_, all, err := readCatalogue(root, file)
	if err != nil {
		return Message{}, err
	}
	m := all.find(key)
	if m == nil {
		return Message{}, nil
	}
	return m.message, nil
}

// WriteMessage gives a key of a catalogue another text. A now that is not
// Found takes the key out. Every other byte of the file stays as it is,
// also what another program has written since was was read. If that program has
// changed this very text, nothing is written and the error wraps
// [ErrMessageChanged].
func WriteMessage(root, file, key string, was, now Message) error {
	path, name := filepath.Join(root, file), filepath.Base(file)
	info, err := os.Lstat(path)
	if err != nil {
		return cannotRead(name, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is a link or not a file, so it cannot be changed here", name)
	}
	data, all, err := readCatalogue(root, file)
	if err != nil {
		return err
	}
	at := all.find(key)
	var there Message
	if at != nil {
		there = at.message
	}
	if there.Found != was.Found || there.Text != was.Text || len(there.Forms) != len(was.Forms) {
		return fmt.Errorf("%w in %s", ErrMessageChanged, name)
	}
	if len(there.Forms) > 0 || len(now.Forms) > 0 {
		return fmt.Errorf("%s has plural forms for this text: change them there", name)
	}
	if now.Found && now.Text == "" {
		return errors.New("a translated text cannot be empty")
	}
	var next []byte
	if now.Found {
		value, err := jsontext.AppendQuote(nil, now.Text)
		if err != nil {
			return errors.New("this text has characters that cannot be saved")
		}
		if at != nil {
			next = splice(data, at.value, at.end, value)
		} else if next, err = all.add(data, key, value); err != nil {
			return err
		}
	} else if at != nil {
		next = all.remove(data, at)
	} else {
		return nil
	}
	if err := loads(name, next, key, now); err != nil {
		return err
	}
	if err := core.WriteFileAtomicChecked(path, next, func() error {
		disk, err := os.ReadFile(path)
		if err != nil {
			return cannotRead(name, err)
		}
		if !bytes.Equal(disk, data) {
			return fmt.Errorf("%s changed just now: try again", name)
		}
		return nil
	}); err != nil {
		return err
	}
	// The new file starts out private to the user, and the old one may have
	// been for a team. The text is safe already, so a file system without
	// permissions is no error.
	_ = os.Chmod(path, info.Mode().Perm())
	return nil
}

// loads makes sure that games can still read the catalogue, with the limits of
// package text, and that they find the new text in it.
func loads(name string, data []byte, key string, now Message) error {
	locale := strings.TrimSuffix(name, ".json")
	files := fstest.MapFS{"en.json": {Data: []byte("{}")}}
	files[name] = &fstest.MapFile{Data: data}
	c, err := text.Load(files, locale, false, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	if now.Found && now.Text != key && c.Format(key, 0, nil) == key {
		return fmt.Errorf("games do not read %s: its name is not that of a language, such as pt-BR.json", name)
	}
	return nil
}

func cannotRead(name string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is no longer there", name)
	}
	return err
}

// member is an entry of a catalogue with its place in the file.
type member struct {
	key                      string
	start, colon, value, end int // of the key, after the key, of the value, after it
	message                  Message
}

type members struct {
	all         []member
	open, close int // after the first brace, and before the last
}

// find returns the entry that counts: of two with one key, that is the last.
func (m *members) find(key string) *member {
	for i := len(m.all) - 1; i >= 0; i-- {
		if m.all[i].key == key {
			return &m.all[i]
		}
	}
	return nil
}

func readCatalogue(root, file string) ([]byte, *members, error) {
	name := filepath.Base(file)
	if !filepath.IsLocal(file) {
		return nil, nil, errors.New("expected a language file of the project")
	}
	path := filepath.Join(root, file)
	if info, err := os.Stat(path); err != nil {
		return nil, nil, cannotRead(name, err)
	} else if info.Size() > text.MaxCatalogBytes {
		return nil, nil, fmt.Errorf("%s is too large", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, cannotRead(name, err)
	}
	m, err := scan(data)
	if err != nil {
		line := ""
		if bad, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
			at := min(max(0, int(bad.ByteOffset)), len(data))
			line = fmt.Sprintf(" in line %d", 1+bytes.Count(data[:at], []byte("\n")))
		}
		return nil, nil, fmt.Errorf("%s has a mistake%s: correct it there first", name, line)
	}
	return data, m, nil
}

var errCatalogue = errors.New("not a message catalogue")

// scan finds the entries of a catalogue. It takes what package text takes.
func scan(data []byte) (*members, error) {
	d := jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowDuplicateNames(true))
	t, err := d.ReadToken()
	if err != nil {
		return nil, err
	}
	if t.Kind() != '{' {
		return nil, errCatalogue
	}
	m := &members{open: int(d.InputOffset())}
	for d.PeekKind() != '}' {
		t, err := d.ReadToken()
		if err != nil {
			return nil, err
		}
		e := member{key: t.String(), colon: int(d.InputOffset())}
		// Blanks and the comma stand between the last value and this key.
		e.start = m.open
		if n := len(m.all); n > 0 {
			e.start = m.all[n-1].end
		}
		e.start += bytes.IndexByte(data[e.start:], '"')
		v, err := d.ReadValue()
		if err != nil {
			return nil, err
		}
		e.end = int(d.InputOffset())
		e.value = e.end - len(v)
		if e.message, err = messageOf(v); err != nil {
			return nil, err
		}
		m.all = append(m.all, e)
	}
	if _, err := d.ReadToken(); err != nil {
		return nil, err
	}
	m.close = int(d.InputOffset()) - 1
	if len(bytes.TrimSpace(data[m.close+1:])) > 0 {
		return nil, errCatalogue
	}
	return m, nil
}

func messageOf(v jsontext.Value) (Message, error) {
	switch v.Kind() {
	case '"':
		s, err := jsontext.AppendUnquote(nil, v)
		return Message{Found: true, Text: string(s)}, err
	case '{':
		d := jsontext.NewDecoder(bytes.NewReader(v), jsontext.AllowDuplicateNames(true))
		_, err := d.ReadToken()
		m := Message{Found: true}
		for err == nil && d.PeekKind() != '}' {
			var t jsontext.Token
			if t, err = d.ReadToken(); err == nil {
				m.Forms = append(m.Forms, t.String())
				err = d.SkipValue()
			}
		}
		if len(m.Forms) == 0 {
			err = errors.Join(err, errCatalogue)
		}
		return m, err
	}
	return Message{}, errCatalogue
}

// splice puts something else in the place of a part of the data.
func splice(data []byte, from, to int, with []byte) []byte {
	out := make([]byte, 0, len(data)-(to-from)+len(with))
	return append(append(append(out, data[:from]...), with...), data[to:]...)
}

// add puts a new entry at the end, set apart like the ones before it.
func (m *members) add(data []byte, key string, value []byte) ([]byte, error) {
	entry, err := jsontext.AppendQuote(nil, key)
	if err != nil {
		return nil, errors.New("this key has characters that cannot be saved")
	}
	n := len(m.all)
	if n == 0 {
		inner := data[m.open:m.close]
		out := append(append([]byte("\n  "), entry...), ": "...)
		out = append(out, value...)
		if !bytes.Contains(inner, []byte("\n")) {
			out, inner = append(out, '\n'), nil
		}
		return splice(data, m.open, m.close, append(out, inner...)), nil
	}
	last := m.all[n-1]
	between := append([]byte(","), data[m.open:m.all[0].start]...)
	if n > 1 {
		between = bytes.Clone(data[m.all[n-2].end:last.start])
	}
	out := append(between, entry...)
	out = append(out, data[last.colon:last.value]...)
	return splice(data, last.end, last.end, append(out, value...)), nil
}

// remove takes an entry out, with one comma.
func (m *members) remove(data []byte, e *member) []byte {
	i := 0
	for &m.all[i] != e {
		i++
	}
	switch {
	case i > 0:
		return splice(data, m.all[i-1].end, e.end, nil)
	case len(m.all) > 1:
		return splice(data, e.start, m.all[1].start, nil)
	}
	return splice(data, m.open, m.close, nil)
}

// Placeholders returns the names in braces of a text, for which a game puts
// in values.
func Placeholders(s string) []string {
	var all []string
	for {
		_, rest, ok := strings.Cut(s, "{")
		if !ok {
			return all
		}
		name, tail, ok := strings.Cut(rest, "}")
		if !ok {
			return all
		}
		all, s = append(all, name), tail
	}
}
