package scene3d

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

// One span owns a fixed topology. Adjacent spans can change index arrays,
// point counts and material assignments without interpolating unlike data.
type usdSpan struct {
	start, end, last float64
	parts            []usdPart
}

type usdPointCache struct {
	// In the same order as usdBuilder.lookup.
	keys  [6]string
	times []float64
}

func usdMeshKeys(p *usd.Prim) [6]string {
	keys := [6]string{"points", "primvars:normals", "primvars:st", "primvars:st1", "primvars:displayColor", "primvars:displayOpacity"}
	has := func(key string) bool { v := p.Fields[key]; return len(v.Samples) > 0 || len(v.Numbers) > 0 }
	if !has(keys[1]) {
		keys[1] = "normals"
	}
	if !has(keys[2]) {
		if has("primvars:UVMap") {
			keys[2] = "primvars:UVMap"
		} else if has("primvars:uv") {
			keys[2] = "primvars:uv"
		}
	}
	return keys
}

func usdPointCount(p *usd.Prim) int {
	v := p.Fields["points"]
	if len(v.Samples) > 0 {
		return len(v.Samples[0].Numbers) / 3
	}
	return len(v.Numbers) / 3
}

// Restrict a numeric attribute to one topology interval. Include the
// bracketing keys to preserve interpolation when a change occurs between
// them. Arrays of unlike lengths hold the earlier value until the switch.
func (d *usdReader) usdInterval(v usd.Value, from, to float64) (usd.Value, error) {
	s := v.Samples
	if len(s) == 0 {
		return v, nil
	}
	lo := max(0, sort.Search(len(s), func(i int) bool { return s[i].Time > from })-1)
	hi := min(len(s)-1, sort.Search(len(s), func(i int) bool { return s[i].Time >= to }))
	if hi > lo && len(s[hi].Numbers) != len(s[lo].Numbers) {
		hi--
	}
	v.Samples = s[lo : hi+1]
	v.Numbers = s[lo].Numbers
	if len(v.Samples) == 1 || len(v.Numbers) == 0 {
		v.Samples = nil
		return v, nil
	}
	// Distinct USD times can collapse onto the same float32 key.
	// Check the whole slice before indexing a sample as a full row.
	for _, key := range v.Samples {
		if len(key.Numbers) != len(v.Numbers) {
			return v, errors.New("indistinguishable USD topology key times")
		}
	}
	l, h, u := usdTuple(v, from, 0, len(v.Numbers))
	if u == 1 {
		v.Numbers = h
	} else if u != 0 {
		d.sampleCorners += len(l)
		if d.sampleCorners > 24000000 {
			return v, errors.New("USD interpolation budget exceeded")
		}
		v.Numbers = make([]float64, len(l))
		for i, x := range l {
			v.Numbers[i] = x + (h[i]-x)*float64(u)
		}
	}
	return v, nil
}

func usdDiscrete(v usd.Value, from float64) usd.Value {
	if len(v.Samples) > 0 {
		v.Numbers = usdHeld(v, from).Numbers
		v.Samples = nil
	}
	return v
}

func (d *usdReader) meshSpans(l *usdLayer, p *usd.Prim) ([]usdSpan, error) {
	if p.Kind != "Mesh" && p.Kind != "Points" && p.Kind != "BasisCurves" {
		parts, err := d.buildParts(l, p, usdPointCache{})
		if len(parts) == 0 {
			return nil, err
		}
		return []usdSpan{{parts: parts}}, err
	}
	keys := usdMeshKeys(p)
	var times []float64
	changes := map[float64]bool{}
	discrete := []string{"faceVertexCounts", "faceVertexIndices", "holeIndices", "curveVertexCounts"}
	for _, key := range keys[1:] {
		discrete = append(discrete, key+":indices")
	}
	scan := func(v usd.Value, held bool) {
		for i, s := range v.Samples {
			times = append(times, s.Time)
			if i > 0 {
				prev := v.Samples[i-1].Numbers
				if len(s.Numbers) != len(prev) || held && !slices.Equal(s.Numbers, prev) {
					changes[s.Time] = true
				}
			}
		}
	}
	for _, key := range keys {
		scan(p.Fields[key], false)
	}
	for _, key := range discrete {
		scan(p.Fields[key], true)
	}
	for _, child := range p.Children {
		if child.Kind == "GeomSubset" {
			scan(child.Fields["indices"], true)
		}
	}
	if len(times) == 0 {
		parts, err := d.buildParts(l, p, usdPointCache{keys: keys})
		return []usdSpan{{parts: parts}}, err
	}
	times, _, err := d.animation.sampleTimes(times)
	if err != nil {
		return nil, err
	}
	// Long clips are paged so glTF's dense key-by-target matrix stays
	// bounded. At a page boundary both meshes evaluate the same endpoint.
	page := maxStoredMorphs
	if len(times) > page+1 {
		page = 64
	}
	var spans []usdSpan
	for first := 0; first < len(times); {
		if err := d.ctx.Err(); err != nil {
			return nil, err
		}
		last := first
		for last+1 < len(times) && last-first < page {
			last++
			if changes[times[last]] {
				break
			}
		}
		from, to := times[first], times[last]
		final := last == len(times)-1 && (first == last || !changes[to])
		d.spanWork += len(p.Fields) + len(p.Children) + 1
		if d.spanWork > 2000000 || len(spans) >= 100000 {
			return nil, errors.New("too many USD topology changes")
		}
		src := *p
		src.Fields = maps.Clone(p.Fields)
		src.Children = slices.Clone(p.Children)
		c := usdPointCache{keys: keys}
		for i, key := range keys {
			v, err := d.usdInterval(p.Fields[key], from, to)
			if err != nil {
				return nil, err
			}
			width := [6]int{3, 3, 2, 2, 3, 1}[i]
			if len(v.Numbers)%width != 0 {
				return nil, fmt.Errorf("invalid %s tuple count", key)
			}
			if len(v.Samples) > 1 && first < last {
				c.times = times[first : last+1]
			}
			src.Fields[key] = v
		}
		for _, key := range discrete {
			src.Fields[key] = usdDiscrete(p.Fields[key], from)
		}
		for i, child := range p.Children {
			if child.Kind != "GeomSubset" || len(child.Fields["indices"].Samples) == 0 {
				continue
			}
			subset := *child
			subset.Fields = maps.Clone(child.Fields)
			subset.Fields["indices"] = usdDiscrete(child.Fields["indices"], from)
			src.Children[i] = &subset
		}
		span := usdSpan{start: from, end: to, last: times[len(times)-1]}
		empty := len(src.Fields["points"].Numbers) == 0
		if empty && len(p.Fields["points"].Samples) == 0 {
			return nil, errors.New("missing USD points")
		}
		if p.Kind == "Mesh" && len(src.Fields["faceVertexCounts"].Numbers) == 0 && len(src.Fields["faceVertexIndices"].Numbers) == 0 && len(p.Fields["faceVertexCounts"].Samples) > 0 {
			empty = true
		} else if empty && !usdHeld(p.Fields["points"], from).Blocked && (len(src.Fields["faceVertexIndices"].Numbers) > 0 || len(src.Fields["curveVertexCounts"].Numbers) > 0) {
			return nil, errors.New("topology references missing USD points")
		}
		if !empty {
			span.parts, err = d.buildParts(l, &src, c)
			if err != nil {
				return nil, err
			}
		}
		spans = append(spans, span)
		if final {
			break
		}
		first = last
	}
	return spans, nil
}

// Scale switches are separate from the source transform and from morph
// weights. Only four keys are needed even if a clip changes topology often.
func (a *usdAnimation) spanNode(node *Object, s usdSpan, final bool) (*Object, error) {
	times := slices.Compact([]float64{a.start, s.start, s.end, s.last})
	states := make([][]int, len(times))
	for i, t := range times {
		state := 0
		if t >= s.start && (t < s.end || final) {
			state = 1
		}
		states[i] = []int{state}
	}
	return a.switchNode(node, times, states, 0, 1)
}
