package usd

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path"
	"slices"
	"sort"
	"strings"
)

type clipField struct {
	Value
	author opinion
}
type clipMetadata map[string]clipField

func (m clipMetadata) text(key string) string {
	if v := m[key].Strings; len(v) == 1 {
		return v[0]
	}
	return ""
}
func (m clipMetadata) number(key string, fallback float64) float64 {
	if v := m[key].Numbers; len(v) == 1 {
		return v[0]
	}
	return fallback
}

type clipInterval struct {
	start float64
	layer *Layer
}
type clipKnot struct {
	stage, local float64
	jump         bool
}

type clipSet struct {
	root, source string
	anchor       opinion
	manifest     *Layer
	active       []clipInterval
	knots        []clipKnot
	interpolate  bool
}

func (t clock) stage(local float64) float64 { return t.offset + local*t.scale }

// Clip metadata is a dictionary, so an overlay can replace just the clock
// without moving the files or changing the anchor's resolution strength.
func (c *composer) clips(p *Prim, specs group, parents []*clipSet) ([]*clipSet, error) {
	var defs map[string]clipMetadata
	for i := len(specs) - 1; i >= 0; i-- {
		s := specs[i]
		for name, set := range s.prim.Fields["clips"].Dict {
			if err := c.spend(1 + len(set.Dict)); err != nil {
				return nil, err
			}
			if defs == nil {
				defs = map[string]clipMetadata{}
			}
			if defs[name] == nil {
				defs[name] = clipMetadata{}
			}
			for k, v := range set.Dict {
				defs[name][k] = clipField{v, s}
			}
		}
	}
	if len(defs) == 0 {
		return parents, nil
	}
	var names []string
	for name := range defs {
		names = append(names, name)
	}
	slices.Sort(names)
	order := make([]entry, len(names))
	for i, name := range names {
		order[i].Item = Item{Target: name, Scale: 1}
	}
	order, err := c.editList(order, specs, "clipSets", false)
	if err != nil {
		return nil, err
	}
	var result []*clipSet
	for _, it := range order {
		m := defs[it.Target]
		if m == nil {
			continue
		}
		set, err := c.newClipSet(p.Path, m)
		if err != nil {
			return nil, fmt.Errorf("clip set %.128q: %w", it.Target, err)
		}
		if set != nil {
			result = append(result, set)
		}
	}
	return append(result, parents...), nil
}

func (c *composer) newClipSet(root string, m clipMetadata) (*clipSet, error) {
	assets, explicit := m["assetPaths"]
	if !explicit {
		var ok bool
		assets, ok = m["templateAssetPath"]
		if !ok {
			return nil, nil
		}
	}
	src := m.text("primPath")
	if len(src) < 2 || len(src) > 4096 || !path.IsAbs(src) || path.Clean(src) != src || strings.ContainsAny(src, ".{}[]") {
		return nil, errors.New("invalid clip primPath")
	}
	set := &clipSet{root: root, source: src, anchor: assets.author,
		interpolate: m.number("interpolateMissingClipValues", 0) != 0 || m.text("interpolateMissingClipValues") == "true"}
	if explicit {
		active := m["active"]
		if len(active.Numbers)%2 != 0 || len(assets.Strings) > 256 || len(active.Numbers) > 800000 {
			return nil, errors.New("invalid clip activation list")
		}
		if len(active.Numbers) == 0 {
			return nil, nil
		}
		if err := c.spend(len(active.Numbers)); err != nil {
			return nil, err
		}
		files := make([]*Layer, len(assets.Strings))
		for i := 0; i < len(active.Numbers); i += 2 {
			at, index := active.Numbers[i], active.Numbers[i+1]
			if index < 0 || index >= float64(len(files)) || index != math.Trunc(index) {
				return nil, errors.New("invalid clip asset index")
			}
			j := int(index)
			if files[j] == nil {
				_, l, err := c.Load(assets.author.file, assets.Strings[j])
				if err != nil {
					return nil, err
				}
				files[j] = l
			}
			set.active = append(set.active, clipInterval{active.author.time.stage(at), files[j]})
		}
		mapping := m["times"]
		if len(mapping.Numbers)%2 != 0 || len(mapping.Numbers) > 800000 {
			return nil, errors.New("invalid clip time mapping")
		}
		if err := c.spend(len(mapping.Numbers)); err != nil {
			return nil, err
		}
		for i := 0; i < len(mapping.Numbers); i += 2 {
			set.knots = append(set.knots, clipKnot{stage: mapping.author.time.stage(mapping.Numbers[i]), local: mapping.Numbers[i+1]})
		}
	} else if err := c.templateClips(set, m); err != nil {
		return nil, err
	}
	if len(set.active) == 0 {
		return nil, nil
	}
	sort.Slice(set.active, func(i, j int) bool { return set.active[i].start < set.active[j].start })
	for i, a := range set.active {
		if !validClipTime(a.start) || i > 0 && a.start == set.active[i-1].start {
			return nil, errors.New("invalid or duplicate clip activation time")
		}
	}
	if err := c.orderKnots(set.knots); err != nil {
		return nil, err
	}
	if manifest, ok := m["manifestAssetPath"]; ok {
		_, layer, err := c.Load(manifest.author.file, m.text("manifestAssetPath"))
		if err != nil {
			return nil, err
		}
		set.manifest = layer
	}
	return set, nil
}

func validClipTime(v float64) bool { return math.Abs(v) <= math.MaxFloat32 }

// Templates enumerate bounded, zero-padded frame numbers. Only genuine
// missing files are holes. A malformed layer or denied path is an error.
func (c *composer) templateClips(set *clipSet, m clipMetadata) error {
	template := m.text("templateAssetPath")
	if len(template) > 4096 {
		return errors.New("oversized clip template")
	}
	first, last := strings.IndexByte(template, '#'), strings.LastIndexByte(template, '#')
	if first < 1 || template[first-1] != '.' || last+1 >= len(template) || template[last+1] != '.' {
		return errors.New("invalid clip template")
	}
	pattern := strings.Split(template[first:last+1], ".")
	if len(pattern) > 2 {
		return errors.New("invalid clip frame pattern")
	}
	for _, s := range pattern {
		if len(s) < 1 || len(s) > 16 || strings.Trim(s, "#") != "" {
			return errors.New("invalid clip frame padding")
		}
	}
	start, end := m.number("templateStartTime", math.NaN()), m.number("templateEndTime", math.NaN())
	stride, offset := m.number("templateStride", 1), m.number("templateActiveOffset", 0)
	if !(math.Abs(start) <= 1e12 && math.Abs(end) <= 1e12 && start <= end && stride > 0 && math.Abs(offset) <= stride && (end-start)/stride < 256) {
		return errors.New("invalid or excessive clip template range")
	}
	t := set.anchor.time
	add := func(at float64) { set.knots = append(set.knots, clipKnot{stage: t.stage(at), local: at}) }
	if offset != 0 {
		add(start - math.Abs(offset))
	}
	for i := 0; i <= int(math.Floor((end-start)/stride+1e-9)); i++ {
		if err := c.spend(1); err != nil {
			return err
		}
		frame := start + float64(i)*stride
		digits := fmt.Sprintf("%0*d", len(pattern[0]), int64(frame))
		if len(pattern) == 2 {
			n := len(pattern[1])
			digits = fmt.Sprintf("%0*.*f", len(pattern[0])+1+n, n, frame)
		}
		asset := template[:first] + digits + template[last+1:]
		_, l, err := c.Load(set.anchor.file, asset)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		set.active = append(set.active, clipInterval{t.stage(frame + offset), l})
		add(frame)
	}
	if offset != 0 {
		add(end + math.Abs(offset))
	}
	return nil
}

// Value clips can supply data for declared properties or schema attributes,
// never new prims, relationships, material bindings or transform operations.
func schemaAttribute(kind, key string) bool {
	if key == "visibility" {
		return true
	}
	switch kind {
	case "Mesh", "Points", "BasisCurves":
		switch key {
		case "points", "normals", "primvars:displayColor", "primvars:displayOpacity":
			return true
		case "faceVertexCounts", "faceVertexIndices", "holeIndices":
			return kind == "Mesh"
		case "curveVertexCounts":
			return kind == "BasisCurves"
		case "ids":
			return kind == "Points"
		}
	case "PointInstancer":
		switch key {
		case "positions", "orientations", "orientationsf", "scales", "protoIndices", "ids", "invisibleIds":
			return true
		}
	case "SkelAnimation":
		switch key {
		case "translations", "rotations", "scales", "blendShapeWeights":
			return true
		}
	}
	return false
}

func (c *composer) resolveClips(p *Prim, specs group, sets []*clipSet) error {
	if err := c.spend(len(sets)); err != nil {
		return err
	}
	var resolved map[string]bool
	for _, set := range sets {
		src := set.source + strings.TrimPrefix(p.Path, set.root)
		fields := map[string]Value{}
		if set.manifest != nil {
			if prim := set.manifest.Paths[src]; prim != nil {
				if err := c.spend(len(prim.Fields)); err != nil {
					return err
				}
				for k, v := range prim.Fields {
					if v.Type != "" && v.Type != "rel" {
						fields[k] = v
					}
				}
			}
		} else {
			if err := c.spend(len(set.active)); err != nil {
				return err
			}
			for _, part := range set.active {
				if prim := part.layer.Paths[src]; prim != nil {
					if err := c.spend(len(prim.Fields)); err != nil {
						return err
					}
					for key, v := range prim.Fields {
						if len(v.Samples) > 0 {
							fields[key] = Value{Type: v.Type}
						}
					}
				}
			}
		}
		for key, manifest := range fields {
			if resolved[key] {
				continue
			}
			dst, declared := p.Fields[key]
			if !declared && !schemaAttribute(p.Kind, key) || declared && (dst.Type == "" || dst.Type == "rel") || strings.HasSuffix(key, ".connect") {
				continue
			}
			if err := c.spend(len(specs)); err != nil {
				return err
			}
			if resolved == nil {
				resolved = map[string]bool{}
			}
			resolved[key] = true
			// An authored local value in the anchor layer or above it wins.
			strong := false
			for _, s := range specs {
				if s.prim.Fields[key].Authored {
					strong = s.site < set.anchor.site || s.site == set.anchor.site && s.rank <= set.anchor.rank
					break
				}
			}
			if strong {
				continue
			}
			samples, err := c.clipSamples(set, src, key, manifest)
			if err != nil {
				return fmt.Errorf("clip attribute %.128s: %w", key, err)
			}
			if len(samples) == 0 {
				continue
			}
			dst.Numbers, dst.IDs, dst.Strings = nil, nil, nil
			dst.Samples = samples
			dst.Authored = true
			if err = dst.sortSamples(); err != nil {
				return err
			}
			p.Fields[key] = dst
			p.Source = nil
		}
	}
	return nil
}
