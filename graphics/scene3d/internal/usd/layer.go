// Package usd reads scene descriptions. Both text and crate layers use
// the same values so composition and rendering never depend on encoding.
package usd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

type Layer struct {
	MaterialPurposes []string
	Root             *Prim
	Paths            map[string]*Prim
}
type Prim struct {
	Kind, Name, Path, Specifier string
	Variants                    map[string]*Prim
	// Material is resolved for this exact path, including inherited
	// direct bindings and matching collection bindings.
	Material       string
	MaterialStrong bool
	Source         *Prim // Shared immutable leaf when geometry can be reused.
	Fields         map[string]Value
	Children       []*Prim
}

// Item holds a path, asset or variant set name in an authored list operation.
type Item struct {
	Asset, Target string
	Offset, Scale float64
}

type Edit struct {
	Op    string
	Items []Item
}

type Value struct {
	Dict           map[string]Value
	Type           string // Declared attribute type, used for clip interpolation.
	Edits          []Edit
	Origin         string // Authoring layer for relative assets.
	HasDefault     bool   // Keep manifest defaults separate from time-sampled blocks.
	Authored       bool   // An empty or blocked value also masks weaker values.
	ElementSize    int
	Weight         *float64 // Authored breakpoint of a blend shape in-between.
	IDs            []int64  // Integer identity must survive above 2^53.
	Numbers        []float64
	Strings        []string
	Interpolation  string
	BindMaterialAs string
	Samples        []Sample
}
type Sample struct {
	Token   string
	Blocked bool
	IDs     []int64
	Time    float64
	Numbers []float64
}

func (v Value) sample(t float64) Sample {
	s := Sample{Time: t, Numbers: v.Numbers, IDs: v.IDs}
	if len(v.Strings) > 0 {
		s.Token = v.Strings[0]
	}
	return s
}

func (v *Value) attributeMetadata(name string, value Value) error {
	switch name {
	case "bindMaterialAs":
		if len(value.Strings) > 0 {
			v.BindMaterialAs = value.Strings[0]
		}
	case "elementSize":
		if len(value.Numbers) != 1 {
			return errors.New("invalid primvar elementSize")
		}
		n := value.Numbers[0]
		if n < 1 || n > 6000000 || math.Trunc(n) != n {
			return errors.New("invalid primvar elementSize")
		}
		v.ElementSize = int(n)
	case "weight":
		if len(value.Numbers) != 1 {
			return errors.New("invalid blend shape weight")
		}
		v.Weight = &value.Numbers[0]
	case "interpolation":
		if len(value.Strings) > 0 {
			v.Interpolation = value.Strings[0]
		}
	}
	return nil
}

func (p *Prim) Text(key string) string {
	if s := p.Fields[key].Strings; len(s) > 0 {
		return s[0]
	}
	return ""
}
func (p *Prim) Float(key string, fallback float64) float64 {
	if n := p.Fields[key].Numbers; len(n) > 0 {
		return n[0]
	}
	return fallback
}
func (p *Prim) Bool(key string) bool {
	return p.Text(key) == "true" || p.Float(key, 0) != 0
}

func newLayer() *Layer {
	root := &Prim{Path: "/", Fields: map[string]Value{}}
	return &Layer{Root: root, Paths: map[string]*Prim{"/": root}}
}
func (l *Layer) add(parent *Prim, name, kind string) (*Prim, error) {
	if name == "" || strings.ContainsAny(name, "/.\x00") || len(name) > 4096 || len(l.Paths) >= 100000 {
		return nil, errors.New("invalid prim name or excessive prim count")
	}
	path := strings.TrimSuffix(parent.Path, "/") + "/" + name
	if len(path) > 4096 || l.Paths[path] != nil {
		return nil, fmt.Errorf("duplicate or oversized prim path %.128s", path)
	}
	p := &Prim{Name: name, Kind: kind, Path: path, Fields: map[string]Value{}}
	l.Paths[path] = p
	if strings.HasPrefix(name, "{") && strings.HasSuffix(name, "}") {
		if parent.Variants == nil {
			parent.Variants = map[string]*Prim{}
		}
		parent.Variants[name] = p
	} else {
		parent.Children = append(parent.Children, p)
	}
	return p, nil
}
func (v *Value) sortSamples() error {
	sort.Slice(v.Samples, func(i, j int) bool { return v.Samples[i].Time < v.Samples[j].Time })
	for i, s := range v.Samples {
		if math.IsNaN(s.Time) || math.IsInf(s.Time, 0) || i > 0 && v.Samples[i-1].Time >= s.Time {
			return errors.New("invalid time samples")
		}
	}
	if len(v.IDs) == 0 && len(v.Samples) > 0 {
		v.IDs = v.Samples[0].IDs
	}
	if len(v.Numbers) == 0 && len(v.Samples) > 0 {
		v.Numbers = v.Samples[0].Numbers
	}
	return nil
}

// Parse reads one layer without opening any of its references.
func Parse(ctx context.Context, b []byte) (*Layer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(b) > 64<<20 {
		return nil, errors.New("USD layer exceeds 64 MiB")
	}
	if bytes.HasPrefix(b, []byte("PXR-USDC")) {
		return readCrate(ctx, b)
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !bytes.HasPrefix(b, []byte("#usda 1.0")) {
		return nil, errors.New("expected USDA 1.0 or a binary USD crate")
	}
	p := parser{ctx: ctx, src: string(b), layer: newLayer()}
	p.next()
	p.metadata(p.layer.Root.Fields)
	p.body(p.layer.Root, 0)
	if p.err != nil {
		return nil, fmt.Errorf("USDA near byte %d: %w", p.pos, p.err)
	}
	return p.layer, nil
}
