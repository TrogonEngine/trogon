package motion

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"slices"
)

// Event is delivered when playback enters Frame, including across loops.
type Event struct {
	Frame int
	Name  string
}

var identifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$`)

func (d Document) validateNames() error {
	seen := make(map[string]bool)
	for _, l := range d.Layers {
		if l.Parameter == "" {
			continue
		}
		if !identifier.MatchString(l.Parameter) || seen[l.Parameter] {
			return fmt.Errorf("expected a unique parameter name, got %q", l.Parameter)
		}
		seen[l.Parameter] = true
	}
	last := -1
	for _, e := range d.Events {
		if !identifier.MatchString(e.Name) || e.Frame <= last || e.Frame >= d.Frames {
			return fmt.Errorf("invalid event %q at frame %d", e.Name, e.Frame)
		}
		last = e.Frame
	}
	return nil
}

func (d Document) eventIndex(frame int) (int, bool) {
	return slices.BinarySearchFunc(d.Events, frame, func(e Event, f int) int { return cmp.Compare(e.Frame, f) })
}

// SetEvent sets one cue at a frame. An empty name removes it.
func (d *Document) SetEvent(frame int, name string) error {
	if frame < 0 || frame >= d.Frames || name != "" && !identifier.MatchString(name) {
		return fmt.Errorf("invalid event %q at frame %d", name, frame)
	}
	i, found := d.eventIndex(frame)
	if name == "" {
		if found {
			d.Events = slices.Delete(d.Events, i, i+1)
		}
	} else if found {
		d.Events[i].Name = name
	} else {
		d.Events = slices.Insert(d.Events, i, Event{Frame: frame, Name: name})
	}
	return nil
}

func (d Document) EventAt(frame int) string {
	if i, ok := d.eventIndex(frame); ok {
		return d.Events[i].Name
	}
	return ""
}

// MaxFileBytes bounds the composition itself, excluding project images.
const MaxFileBytes = 16 << 20

// Read reads an editable composition. Image files are relative to the project.
func Read(files fs.FS, name string) (Document, error) {
	var d Document
	f, err := files.Open(name)
	if err != nil {
		return d, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return d, err
	}
	if len(data) > MaxFileBytes {
		return d, errors.New("composition exceeds 16 MiB")
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return Document{}, err
	}
	return d, nil
}

// Load compiles the published document and its images once. The caller may
// close files after Load returns.
func Load(files fs.FS, name string) (*Canvas, error) {
	d, err := Read(files, name)
	if err != nil {
		return nil, err
	}
	return d.Compile(files)
}
