package character

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/actors/characters"
)

// Groups of the roster.
const (
	GroupMain  = "main"
	GroupMinor = "minor"
)

// Look recolours materials by their glTF name. Looks of one Group replace
// each other, such as eye colours, and looks of different groups add up.
type Look struct {
	Group  string            `json:"group"`
	Name   string            `json:"name"`
	Colors map[string]string `json:"colors"` // material to #rrggbb, sRGB
}

func checkLooks(looks []Look) error {
	seen := map[[2]string]bool{}
	for _, l := range looks {
		key := [2]string{l.Group, l.Name}
		if l.Group == "" || l.Name == "" || len(l.Colors) == 0 || seen[key] {
			return fmt.Errorf("look %q of %q is empty or repeated", l.Name, l.Group)
		}
		seen[key] = true
		for material, c := range l.Colors {
			if _, err := parseColor(c); material == "" || err != nil {
				return fmt.Errorf("look %q: material %q needs a color such as #aabbcc", l.Name, material)
			}
		}
	}
	return nil
}

func parseColor(s string) (uint32, error) {
	hex, ok := strings.CutPrefix(s, "#")
	if !ok || len(hex) != 6 {
		return 0, errors.New("invalid color")
	}
	v, err := strconv.ParseUint(hex, 16, 24)
	return uint32(v), err
}

// LookGroups lists the groups in the order they first appear.
func (p *Preset) LookGroups() []string {
	var out []string
	for _, l := range p.Looks {
		if !slices.Contains(out, l.Group) {
			out = append(out, l.Group)
		}
	}
	return out
}

// LookColors resolves chosen looks, by group, to packed sRGB colours by
// material. A group without a choice, or with one that is gone, keeps the
// materials as they are.
func (p *Preset) LookColors(chosen map[string]string) map[string]uint32 {
	out := map[string]uint32{}
	for _, l := range p.Looks {
		if chosen[l.Group] != l.Name {
			continue
		}
		for material, c := range l.Colors {
			out[material], _ = parseColor(c)
		}
	}
	return out
}

// Name is the title, or the ID made readable.
func (p *Preset) Name() string {
	if p.Title != "" {
		return p.Title
	}
	s := strings.ReplaceAll(strings.ReplaceAll(p.ID, "_", " "), "-", " ")
	if s == "" {
		return s
	}
	first, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(first)) + s[n:]
}

// Entry is one character of a project.
type Entry struct {
	Path, ID, Name, Group string
	Version               int
	Problem               error // why the file does not parse
}

const maxRoster = 256

// Roster lists the .character files under root in path order, for choosing.
// Hidden folders are skipped.
func Roster(root string) ([]Entry, error) {
	var out []Entry
	err := fs.WalkDir(os.DirFS(root), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && name != "." {
				return fs.SkipDir
			}
			return err
		}
		if d.IsDir() {
			if name != "." && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if path.Ext(name) != ".character" || !d.Type().IsRegular() {
			return nil
		}
		if len(out) == maxRoster {
			return fs.SkipAll
		}
		en := Entry{Path: name, ID: strings.TrimSuffix(path.Base(name), ".character"), Group: GroupMain, Version: 1}
		en.Name = en.ID
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err == nil {
			var p *Preset
			if p, err = Parse(data); err == nil {
				en.ID, en.Name = p.ID, p.Name()
				if p.Group != "" {
					en.Group = p.Group
				}
				en.Version = max(1, p.Version)
			}
		}
		en.Problem = err
		out = append(out, en)
		return nil
	})
	return out, err
}

// Cast is a character ready to perform. It has no journal: use it to look at
// a character without opening it for editing.
type Cast struct {
	root     string
	Path     string
	Preset   *Preset
	Assembly *Assembly
}

// LoadCast reads and assembles a preset of the project at root.
func LoadCast(root, name string) (*Cast, error) {
	if filepath.Ext(name) != ".character" || !filepath.IsLocal(name) {
		return nil, errors.New("expected a project-relative .character path")
	}
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		return nil, err
	}
	p, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	asm, err := Assemble(os.DirFS(root), p)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &Cast{root: root, Path: filepath.ToSlash(name), Preset: p, Assembly: asm}, nil
}

// Cast is the edited character as it is now.
func (e *Editor) Cast() *Cast {
	return &Cast{root: e.root, Path: filepath.ToSlash(e.name), Preset: e.preset, Assembly: e.asm}
}

// Kinds of motion.
const (
	KindMove    = "Walks & runs"
	KindIdle    = "Idles"
	KindGesture = "Gestures"
)

var (
	moveNames = regexp.MustCompile(`(?i)\b(walk|run|jog|sprint|stroll|march|sneak|strut|tiptoe|shuffle|dash|skip|crawl)`)
	idleNames = regexp.MustCompile(`(?i)\b(idle|breath|stand|wait|rest|relax|sway|bored)`)
)

// Kind sorts a clip by its name.
func (c ClipChoice) Kind() string {
	name := strings.NewReplacer("_", " ", "-", " ", ".", " ").Replace(c.Name)
	switch {
	case idleNames.MatchString(name):
		return KindIdle
	case moveNames.MatchString(name):
		return KindMove
	}
	return KindGesture
}

const motionFPS = 30

// Perform plays a line, a motion or both. The motion replaces the line's own
// clip and starts over for as long as the performance lasts. Without a line
// the performance runs for at least a minute, so that the caller can loop it
// without a visible seam, and the character blinks if it can. Without either
// the character stands in its base pose.
func (c *Cast) Perform(line string, clip *BodyClip) (*Audition, error) {
	if c.Assembly == nil {
		return nil, errors.New("the character does not assemble")
	}
	var period time.Duration
	if clip != nil {
		period = clip.Duration()
	}
	var l Line
	if line != "" {
		var ok bool
		if l, ok = c.Preset.Clone().Line(line); !ok {
			return nil, fmt.Errorf("no line %q", line)
		}
		if clip != nil {
			l.Clip = clip
		}
	} else {
		l = Line{ID: "motion", FPS: motionFPS, Length: time.Minute, Clip: clip}
		if period > 0 {
			l.Length = (time.Minute + period - 1) / period * period
		}
		for _, w := range c.Assembly.Controls() {
			if strings.EqualFold(w.Morph, "blink") {
				l.Script.Blink = characters.Blink{Morph: w.Morph, Close: 70 * time.Millisecond, Open: 130 * time.Millisecond}
				// Uneven gaps, the same every time.
				for i, at := 0, 1400*time.Millisecond; at < l.Length-time.Second; i++ {
					l.Script.Blink.Starts = append(l.Script.Blink.Starts, at)
					at += time.Duration(2300+i*1370%2600) * time.Millisecond
				}
			}
		}
	}
	a, err := performLine(c.Assembly, c.Preset, l)
	if err != nil {
		return nil, err
	}
	if a.clip != nil && clip != nil {
		a.clip.loop = period
		a.sample()
	}
	return a, nil
}

// Fits reports whether the skeleton has every joint that the clip moves.
func (c *BodyClip) Fits(a *Assembly) bool {
	if c == nil || a == nil {
		return false
	}
	return !slices.ContainsFunc(c.Channels, func(ch ClipChannel) bool { return !slices.Contains(a.Joints, ch.Joint) })
}
