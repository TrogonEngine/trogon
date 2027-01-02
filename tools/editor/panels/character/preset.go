// Package character authors reusable digital humans: a .character preset
// that references glTF part assets by their stable part IDs, with morph
// values, attachment choices and dialogue lines. It assembles the preset
// with the characters module, swaps parts as single undo steps, and
// auditions a line on a copy of the character. It never writes a source
// asset, and it has no window or Studio dependency.
package character

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
)

// Preset is the saved form of a character.
type Preset struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	// Title is the name people see. Empty shows the ID.
	Title string `json:"title,omitempty"`
	// Group is where the roster lists the character: "main", the default,
	// or "minor".
	Group string `json:"group,omitempty"`
	// Version tells apart presets of one ID that try different rigs, from 1.
	Version int `json:"version,omitempty"`
	// Looks are alternative colours of materials. The stage tries them on
	// and an export bakes the chosen ones.
	Looks []Look `json:"looks,omitempty"`
	// Rig names the slots. A slot's Attach is the attachment choice: the
	// joint its parts must be skinned to or nested under. An optional slot
	// left empty, such as glasses, is an attachment not worn. BindPose is
	// the skeleton every part must share; empty adopts the first source's.
	Rig characters.Rig `json:"rig"`
	// Skeleton contains ordered, project-local edits to the source hierarchy.
	Skeleton []JointEdit `json:"skeleton,omitempty"`
	// Offsets adjust the shared base pose without rebinding any part.
	Offsets map[string]JointOffset `json:"joint_offsets,omitempty"`
	// Library is the project-relative folder of part sources the editor
	// offers for a swap.
	Library string `json:"library"`
	// Parts are stable part IDs, source#node, in rig slot order. Sources
	// are project-relative glTF or GLB files.
	Parts   []string           `json:"parts"`
	Weights map[string]float64 `json:"weights,omitempty"`
	// Faces stores three reusable facial expressions per character.
	Faces   map[int]map[string]float64 `json:"faces,omitempty"`
	Lines   []Line                     `json:"lines,omitempty"`
	Machine *Machine                   `json:"machine,omitempty"`
}

// Line is one dialogue line and its performance. Times are absolute from
// the start of the line, which stands for the speech audio cursor.
type Line struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// Audio is the project-relative Ogg Vorbis clip for Studio playback.
	Audio string `json:"audio,omitempty"`
	// FPS is the authored animation frame rate. Seek and pause keep the
	// lips within one such frame of the audio cursor.
	FPS    int               `json:"fps"`
	Length time.Duration     `json:"length_ns"`
	Script characters.Script `json:"script"`
	Clip   *BodyClip         `json:"clip,omitempty"`
	Body   []JointTrack      `json:"body,omitempty"`
}

// JointTrack animates one skeleton joint for a line, in radians, linear
// between keys and held outside them.
type JointTrack struct {
	Joint string     `json:"joint"`
	Keys  []JointKey `json:"keys"`
}

// JointKey is a joint rotation at a time.
type JointKey struct {
	At    time.Duration `json:"at_ns"`
	Yaw   float64       `json:"yaw"`
	Pitch float64       `json:"pitch"`
	Roll  float64       `json:"roll"`
}

// Parse reads a preset and checks its form. [Assemble] checks it against
// the part sources.
func Parse(data []byte) (*Preset, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	p := new(Preset)
	if err := dec.Decode(p); err != nil {
		return nil, fmt.Errorf("character preset: %w", err)
	}
	if err := p.check(); err != nil {
		return nil, fmt.Errorf("character preset: %w", err)
	}
	return p, nil
}

func (p *Preset) check() error {
	switch {
	case p.SchemaVersion != 1:
		return fmt.Errorf("schema_version %d, expected 1", p.SchemaVersion)
	case p.ID == "":
		return errors.New("no id")
	case p.Library != "" && !fs.ValidPath(p.Library):
		return fmt.Errorf("library %q is not a project-relative folder", p.Library)
	}
	if p.Group != "" && p.Group != GroupMain && p.Group != GroupMinor {
		return fmt.Errorf("group %q is not main or minor", p.Group)
	}
	if p.Version < 0 || p.Version > 99 {
		return fmt.Errorf("version %d out of range", p.Version)
	}
	if err := checkLooks(p.Looks); err != nil {
		return err
	}
	for _, index := range slices.Sorted(maps.Keys(p.Faces)) {
		weights := p.Faces[index]
		if index < 1 || index > 3 || len(weights) == 0 {
			return fmt.Errorf("invalid face preset %d", index)
		}
		for _, name := range slices.Sorted(maps.Keys(weights)) {
			if v := weights[name]; name == "" || !(v >= 0 && v <= 1) {
				return fmt.Errorf("invalid face %d morph %q", index, name)
			}
		}
	}
	for _, id := range p.Parts {
		if _, _, err := SplitPart(id); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, l := range p.Lines {
		switch {
		case l.ID == "" || seen[l.ID]:
			return fmt.Errorf("line %q: missing or duplicate id", l.ID)
		case l.FPS <= 0 || l.FPS > 1000:
			return fmt.Errorf("line %q: fps %d out of range", l.ID, l.FPS)
		case l.Length <= 0:
			return fmt.Errorf("line %q: length must be positive", l.ID)
		}
		seen[l.ID] = true
		joints := map[string]bool{}
		for _, tr := range l.Body {
			if tr.Joint == "" || joints[tr.Joint] || len(tr.Keys) == 0 {
				return fmt.Errorf("line %q: empty or duplicate body track %q", l.ID, tr.Joint)
			}
			joints[tr.Joint] = true
			for j, k := range tr.Keys {
				if k.At < 0 || j > 0 && k.At <= tr.Keys[j-1].At {
					return fmt.Errorf("line %q: body key %d of %q is negative or out of order", l.ID, j, tr.Joint)
				}
			}
		}
	}
	return nil
}

// SplitPart splits a part ID into its source path and node name.
func SplitPart(id string) (source, node string, err error) {
	source, node, ok := strings.Cut(id, "#")
	if !ok || node == "" || !fs.ValidPath(source) || source == "." || !IsSource(source) {
		return "", "", fmt.Errorf("part %q is not source.gltf#node or source.glb#node", id)
	}
	return source, node, nil
}

// IsSource reports whether a path names a glTF or GLB file.
func IsSource(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".gltf" || ext == ".glb"
}

// Marshal is the preset's file form: indented JSON with a final newline.
// Parse then Marshal reproduces a marshalled preset byte for byte.
func (p *Preset) Marshal() ([]byte, error) {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Digest is the SHA-256 of the file form.
func (p *Preset) Digest() ([32]byte, error) {
	data, err := p.Marshal()
	return sha256.Sum256(data), err
}

// Clone returns a deep copy.
func (p *Preset) Clone() *Preset {
	data, err := json.Marshal(p)
	if err != nil {
		panic(err) // a parsed preset always marshals
	}
	c := new(Preset)
	if err := json.Unmarshal(data, c); err != nil {
		panic(err)
	}
	return c
}

// Line returns the line with the ID.
func (p *Preset) Line(id string) (Line, bool) {
	i := slices.IndexFunc(p.Lines, func(l Line) bool { return l.ID == id })
	if i < 0 {
		return Line{}, false
	}
	return p.Lines[i], true
}

// sources lists the distinct sources of the preset's parts in part order.
func (p *Preset) sources() []string {
	var out []string
	for _, id := range p.Parts {
		src, _, _ := SplitPart(id)
		if !slices.Contains(out, src) {
			out = append(out, src)
		}
	}
	return out
}

// sortedWeights lists the morph names that have a value.
func (p *Preset) sortedWeights() []string { return slices.Sorted(maps.Keys(p.Weights)) }
