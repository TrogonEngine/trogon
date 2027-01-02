package usd

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Composition's resolver returns parsed, immutable layers. All files,
// including those named by payloads, use the caller's package boundary.
type Composition struct {
	Load            func(base, asset string) (string, *Layer, error)
	Selections      map[string]map[string]string
	SkipPayloads    bool
	MaterialPurpose string
}

type composer struct {
	Composition
	ctx             context.Context
	layers          map[string]*Layer
	stacks          map[string]group
	out             *Layer
	work            int
	nextSite        int
	clipNumbers     int
	expressionSpecs map[*Prim]group
}

type clock struct{ offset, scale float64 }

func rate(p *Prim) float64 {
	return p.Float("timeCodesPerSecond", p.Float("framesPerSecond", 24))
}

func (t clock) then(offset, scale float64) (clock, error) {
	next := clock{t.offset + t.scale*offset, t.scale * scale}
	if !(next.scale > 0 && next.scale <= math.MaxFloat32 && math.Abs(next.offset) <= math.MaxFloat32) {
		return clock{}, errors.New("invalid USD layer offset or scale")
	}
	return next, nil
}

// A group combines the specs at a single site in a layer stack. Groups and
// their constituent opinions are always stored in decreasing strength order.
type group []opinion
type opinion struct {
	prim      *Prim
	site      int
	rank      int
	file      string
	stack     string
	from, to  string
	time      clock // local time codes to stage time codes
	stackTime clock // stack time codes to stage time codes
}

func (c *composer) spend(n int) error {
	c.work -= n
	if c.work < 0 {
		return errors.New("USD composition budget exceeded")
	}
	return c.ctx.Err()
}

func (opts Composition) Compose(ctx context.Context, file string, main *Layer) (*Layer, error) {
	c := composer{Composition: opts, ctx: ctx, layers: map[string]*Layer{}, stacks: map[string]group{}, out: newLayer(), work: 3000000, clipNumbers: 20000000}
	root, err := c.stack(file, main, 0)
	if err != nil {
		return nil, err
	}
	// Stage metadata, including the timeline, is taken from the root layer.
	for k, v := range main.Root.Fields {
		c.out.Root.Fields[k] = v
	}
	c.out.Root.Fields["timeCodesPerSecond"] = Value{Numbers: []float64{rate(main.Root)}}
	if err = c.children(c.out.Root, []group{root}, nil, 0); err != nil {
		return nil, err
	}
	if err := c.resolveMaterials(); err != nil {
		return nil, err
	}
	return c.out, nil
}

func (c *composer) stack(file string, l *Layer, depth int) (group, error) {
	if old, ok := c.stacks[file]; ok {
		if old == nil {
			return nil, fmt.Errorf("cyclic USD sublayer %.128q", file)
		}
		return old, nil
	}
	if depth > 124 || !(rate(l.Root) > 0) {
		return nil, errors.New("excessive layer depth or invalid USD frame rate")
	}
	c.layers[file] = l
	c.stacks[file] = nil
	root := opinion{prim: l.Root, file: file, stack: file, time: clock{scale: 1}, stackTime: clock{scale: 1}}
	specs := group{root}
	subs := l.Root.Fields["subLayers"]
	offsets := l.Root.Fields["subLayerOffsets"].Numbers
	var layers []Item
	if len(subs.Edits) > 0 {
		layers = subs.Edits[0].Items
	} else {
		if len(offsets) != 0 && len(offsets) != 2*len(subs.Strings) {
			return nil, errors.New("inconsistent sublayer offsets")
		}
		for i, name := range subs.Strings {
			item := Item{Asset: name, Scale: 1}
			if len(offsets) > 0 {
				item.Offset, item.Scale = offsets[2*i], offsets[2*i+1]
			}
			layers = append(layers, item)
		}
	}
	for _, it := range layers {
		if it.Asset == "" || it.Target != "" {
			return nil, errors.New("expected USD sublayer asset")
		}
		name, child, err := c.Load(file, it.Asset)
		if err != nil {
			return nil, err
		}
		sub, err := c.stack(name, child, depth+1)
		if err != nil {
			return nil, err
		}
		if len(sub)+len(specs) > 256 {
			return nil, errors.New("too many USD sublayers")
		}
		t, err := root.time.then(it.Offset, it.Scale*rate(l.Root)/rate(child.Root))
		if err != nil {
			return nil, err
		}
		for _, s := range sub {
			s.stack = file
			s.rank = len(specs)
			s.time, err = t.then(s.time.offset, s.time.scale)
			if err != nil {
				return nil, err
			}
			specs = append(specs, s)
		}
	}
	c.stacks[file] = specs
	return specs, nil
}

// A reference to a prim reads the selected subtree in its own layer stack.
// Internal arcs use the stack in which they were authored, including overs.
func (c *composer) arc(it entry, dst string) (group, error) {
	s := it.author
	stack := c.stacks[s.stack]
	if it.Asset != "" {
		file, l, err := c.Load(s.file, it.Asset)
		if err != nil {
			return nil, err
		}
		stack, err = c.stack(file, l, 0)
		if err != nil {
			return nil, err
		}
	}
	if err := c.spend(len(stack)); err != nil {
		return nil, err
	}
	target := it.Target
	if target == "" {
		target = stack[0].prim.Text("defaultPrim")
		if !strings.HasPrefix(target, "/") {
			target = "/" + target
		}
	}
	if len(target) < 2 || len(target) > 4096 || target[0] != '/' || strings.ContainsAny(target, ".{}[]") {
		return nil, fmt.Errorf("invalid USD composition target %.128q", target)
	}
	base, scale := s.stackTime, it.Scale
	if it.Asset != "" {
		base = s.time
		scale *= rate(c.layers[s.file].Root) / rate(stack[0].prim)
	}
	t, err := base.then(it.Offset, scale)
	if err != nil {
		return nil, err
	}
	c.nextSite++
	var specs group
	for _, v := range stack {
		v.site = c.nextSite
		p := c.layers[v.file].Paths[target]
		if p == nil {
			continue
		}
		v.prim = p
		v.from, v.to = target, dst
		v.stackTime = t
		v.time, err = t.then(v.time.offset, v.time.scale)
		if err != nil {
			return nil, err
		}
		specs = append(specs, v)
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("missing USD composition target %.128q", target)
	}
	return specs, nil
}

type primIndex struct {
	dst       string
	groups    []group
	specs     group
	selection map[string]string
	active    *bool
}

// Retain group boundaries while expanding arcs. An explicit list can clear
// weaker entries within its stack, but cannot clear arcs in a different stack.
func (c *composer) expand(index *primIndex, local group, depth int) error {
	if depth > 124 {
		return errors.New("cyclic or excessive USD composition")
	}
	if err := c.spend(len(local) + 1); err != nil {
		return err
	}
	index.groups = append(index.groups, local)
	index.specs = append(index.specs, local...)
	for _, s := range local {
		if err := c.spend(len(s.prim.Fields)); err != nil {
			return err
		}
		if _, ok := s.prim.Fields["active"]; ok && index.active == nil {
			a := s.prim.Bool("active")
			index.active = &a
		}
		for k := range s.prim.Fields {
			if set, ok := strings.CutPrefix(k, "variant:"); ok {
				if _, chosen := index.selection[set]; !chosen {
					if index.selection == nil {
						index.selection = map[string]string{}
					}
					index.selection[set] = s.prim.Text(k)
				}
			}
		}
	}
	if index.active != nil && !*index.active {
		return nil
	}
	for _, key := range []string{"inherits", "variantSets", "references", "payload", "specializes"} {
		if key == "payload" && c.SkipPayloads {
			continue
		}
		items, err := c.list(local, key, false)
		if err != nil {
			return err
		}
		for _, it := range items {
			var next group
			if key == "variantSets" {
				value := index.selection[it.Target]
				if chosen, ok := c.Selections[index.dst][it.Target]; ok {
					value = chosen
				}
				if index.selection == nil {
					index.selection = map[string]string{}
				}
				index.selection[it.Target] = value
				if value == "" {
					continue
				}
				if len(value)+len(it.Target) > 4096 {
					return errors.New("invalid variant selection")
				}
				name := "{" + it.Target + "=" + value + "}"
				for _, s := range local {
					if alt := s.prim.Variants[name]; alt != nil {
						s.prim = alt
						next = append(next, s)
					}
				}
			} else {
				next, err = c.arc(it, index.dst)
				if err != nil {
					return err
				}
			}
			if len(next) > 0 {
				if err = c.expand(index, next, depth+1); err != nil {
					return err
				}
				if index.active != nil && !*index.active {
					return nil
				}
			}
		}
	}
	return nil
}

// Children introduced by weaker specs retain their order. Stronger specs
// append new names and contribute overrides to existing children in place.
func (c *composer) children(parent *Prim, groups []group, inherited []*clipSet, depth int) error {
	if depth > 124 {
		return errors.New("cyclic or excessive USD hierarchy")
	}
	names := []string{}
	byName := map[string][]group{}
	for i := len(groups) - 1; i >= 0; i-- {
		g := groups[i]
		local := map[string]group{}
		for j := len(g) - 1; j >= 0; j-- {
			s := g[j]
			if err := c.spend(len(s.prim.Children)); err != nil {
				return err
			}
			for _, child := range s.prim.Children {
				if _, seen := byName[child.Name]; !seen && local[child.Name] == nil {
					names = append(names, child.Name)
				}
				v := s
				v.prim = child
				local[child.Name] = append(local[child.Name], v)
			}
		}
		for name, stack := range local {
			slices.Reverse(stack)
			byName[name] = append(byName[name], stack)
		}
	}
	for _, name := range names {
		p, err := c.out.add(parent, name, "")
		if err != nil {
			return err
		}
		index := primIndex{dst: p.Path}
		branches := byName[name]
		for i := len(branches) - 1; i >= 0; i-- {
			// Selected variants introduce local opinions at descendant
			// paths. Apply them before any arcs authored on that child.
			local := branches[i]
			for i > 0 && branches[i-1][0].site == local[0].site {
				i--
				local = append(local, branches[i]...)
			}
			if err = c.expand(&index, local, 0); err != nil {
				return fmt.Errorf("%.128s: %w", p.Path, err)
			}
			if index.active != nil && !*index.active {
				break
			}
		}
		if index.active != nil && !*index.active {
			p.Fields["active"] = Value{Numbers: []float64{0}}
			continue
		}
		if err = c.fields(p, index.specs); err != nil {
			return fmt.Errorf("%.128s: %w", p.Path, err)
		}
		// Predicates see the same selection used to expand this prim.
		for set, value := range index.selection {
			if _, ok := c.Selections[index.dst][set]; ok {
				p.Fields["variant:"+set] = Value{Authored: true, Strings: []string{value}}
			}
		}
		sets, err := c.clips(p, index.specs, inherited)
		if err != nil {
			return fmt.Errorf("%.128s: %w", p.Path, err)
		}
		if len(sets) > 0 {
			if err = c.resolveClips(p, index.specs, sets); err != nil {
				return fmt.Errorf("%.128s: %w", p.Path, err)
			}
		}
		if err = c.children(p, index.groups, sets, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (c *composer) fields(p *Prim, specs group) error {
	var lists map[string]bool
	var strengths map[string]string
	for i := len(specs) - 1; i >= 0; i-- {
		s := specs[i]
		if s.prim.Kind != "" {
			p.Kind = s.prim.Kind
		}
		if d := s.prim.Specifier; d == "def" || d == "class" {
			p.Specifier = d
		}
		for key, v := range s.prim.Fields {
			switch key {
			case "inherits", "references", "payload", "specializes", "variantSets", "clips", "clipSets", "primChildren", "typeName":
				continue
			}
			if v.BindMaterialAs != "" {
				if strengths == nil {
					strengths = map[string]string{}
				}
				strengths[key] = v.BindMaterialAs
			}
			if strings.HasPrefix(key, "collection:") && strings.HasSuffix(key, ":membershipExpression") {
				if c.expressionSpecs == nil {
					c.expressionSpecs = map[*Prim]group{}
				}
				c.expressionSpecs[p] = specs
			}
			if len(v.Edits) > 0 {
				if lists == nil {
					lists = map[string]bool{}
				}
				lists[key] = true
				continue
			}
			old := p.Fields[key]
			if !v.Authored {
				if v.Type != "" {
					old.Type = v.Type
				}
				if v.Interpolation != "" {
					old.Interpolation = v.Interpolation
				}
				if v.ElementSize != 0 {
					old.ElementSize = v.ElementSize
				}
				if v.Weight != nil {
					old.Weight = v.Weight
				}
				p.Fields[key] = old
				continue
			}
			v.Origin = s.file
			if v.Interpolation == "" {
				v.Interpolation = old.Interpolation
			}
			if v.ElementSize == 0 {
				v.ElementSize = old.ElementSize
			}
			if v.Weight == nil {
				v.Weight = old.Weight
			}
			if len(v.Samples) > 0 && s.time != (clock{scale: 1}) {
				if err := c.spend(len(v.Samples)); err != nil {
					return err
				}
				v.Samples = slices.Clone(v.Samples)
				for j := range v.Samples {
					v.Samples[j].Time = s.time.offset + v.Samples[j].Time*s.time.scale
				}
				if err := v.sortSamples(); err != nil {
					return err
				}
			}
			p.Fields[key] = v
		}
	}
	for key := range lists {
		if err := c.spend(len(specs)); err != nil {
			return err
		}
		items, err := c.list(specs, key, key != "apiSchemas")
		if err != nil {
			return err
		}
		v := Value{Authored: true, BindMaterialAs: strengths[key]}
		if key != "apiSchemas" && !strings.HasSuffix(key, ".connect") {
			v.Type = "rel"
		}
		for _, it := range items {
			v.Strings = append(v.Strings, it.Target)
		}
		p.Fields[key] = v
	}
	if p.Specifier != "def" {
		p.Fields["abstract"] = Value{Strings: []string{"true"}}
	}
	p.Source = geometrySource(p, specs)
	return nil
}

// Only reuse a leaf if stronger specs affect placement or appearance alone.
// Retiming a static mesh does not change its buffers. Subsets and shape
// targets depend on the composed namespace and stay instance-specific.
func geometrySource(p *Prim, specs group) *Prim {
	base := specs[len(specs)-1]
	if p.Kind != base.prim.Kind || len(p.Fields["skel:blendShapeTargets"].Strings) != 0 {
		return nil
	}
	for i, s := range specs {
		if len(s.prim.Children) > 0 {
			return nil
		}
		for key, v := range s.prim.Fields {
			switch key {
			case "references", "payload", "typeName", "material:binding", "apiSchemas", "displayName", "instanceable", "xformOpOrder", "doubleSided", "visibility":
				continue
			}
			if strings.HasPrefix(key, "xformOp:") || strings.HasPrefix(key, "material:binding:") || strings.HasPrefix(key, "collection:") || key == "propertyOrder" {
				continue
			}
			if i != len(specs)-1 || len(v.Samples) > 0 && s.time != (clock{scale: 1}) {
				return nil
			}
		}
	}
	return base.prim
}

// Identity is suitable for immutable geometry only. Transforms, materials
// and joint objects belong to the composed prim's namespace.
func (p *Prim) Identity() *Prim {
	if p != nil && p.Source != nil {
		return p.Source
	}
	return p
}
