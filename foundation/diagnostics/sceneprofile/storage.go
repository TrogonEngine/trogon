package sceneprofile

import (
	"cmp"
	"reflect"
	"runtime"
	"slices"
)

// Addresses are ephemeral keys only. Keep the decoded assets alive until
// the sweep finishes. No address, slice or asset survives in the report.
type span struct{ start, end uintptr }

func (p *sharedPayload) add(v reflect.Value, n uintptr) {
	if n == 0 {
		return
	}
	p.blocks.add(v)
	start := v.Pointer()
	p.spans = append(p.spans, span{start, start + n})
}

// Skip entire numeric buffers (including vertex and animation data).
func hasStorage(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Array:
		return hasStorage(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if hasStorage(t.Field(i).Type) {
				return true
			}
		}
	case reflect.Pointer, reflect.Slice, reflect.String, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return true
	}
	return false
}

// Built-in asset types have acyclic schemas. Count pointees, strings and
// accessible slice storage. Struct fields, inline arrays and slice headers
// are already included in the containing region. Map internals are opaque.
func (p *sharedPayload) trace(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			p.add(v, v.Type().Elem().Size())
			p.trace(v.Elem())
		}
	case reflect.String:
		p.add(v, uintptr(v.Len()))
	case reflect.Struct:
		for i := range v.NumField() {
			p.trace(v.Field(i))
		}
	case reflect.Slice, reflect.Array:
		elem := v.Type().Elem()
		if v.Kind() == reflect.Slice {
			p.add(v, uintptr(v.Cap())*elem.Size())
		}
		if v.Len() > 0 && hasStorage(elem) {
			for i := range v.Len() {
				p.trace(v.Index(i))
			}
		}
	case reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		if !v.IsNil() {
			p.item.Partial = true
		}
	}
}

type edge struct {
	at   uintptr
	item *sharedPayload
	open bool
}

// Merge aliases within an asset first. Baked buffers and mip levels often
// use overlapping subslices of a single allocation.
func (p *sharedPayload) edges(dst []edge) []edge {
	slices.SortFunc(p.spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	for i := 0; i < len(p.spans); {
		s := p.spans[i]
		i++
		for i < len(p.spans) && p.spans[i].start <= s.end {
			s.end = max(s.end, p.spans[i].end)
			i++
		}
		p.item.RAM += uint64(s.end - s.start)
		dst = append(dst, edge{s.start, p, true}, edge{s.end, p, false})
	}
	return dst
}

// Each segment belongs to one or more resources. Charge its full size to
// each distinct object and just once to the scene, regardless of link order.
// The usual case (one resource) batches all its segments before visiting
// potentially thousands of owners.
func (s *Snapshot) sweep(events []edge) {
	slices.SortFunc(events, func(a, b edge) int { return cmp.Compare(a.at, b.at) })
	active := make(map[*sharedPayload]bool)
	owners := make(map[int]bool)
	var last uintptr
	for _, e := range events {
		if last != e.at && len(active) > 0 {
			n := uint64(e.at - last)
			if len(active) == 1 {
				for p := range active {
					p.alone += n
				}
			} else {
				clear(owners)
				asset := false
				for p := range active {
					asset = asset || p.item.Asset != ""
					for _, i := range p.owners {
						owners[i] = true
					}
				}
				s.SceneRAM += n
				if asset {
					s.AssetBytes += n
				}
				if len(owners) > 1 {
					s.SharedBytes += n
				}
				for i := range owners {
					s.Objects[i].charge(n, len(owners) > 1)
				}
			}
		}
		if e.open {
			active[e.item] = true
		} else {
			delete(active, e.item)
		}
		last = e.at
	}
}

func (o *Object) charge(n uint64, shared bool) {
	o.RAM += n
	if shared {
		o.SharedRAM += n
	} else {
		o.ExclusiveRAM += n
	}
}

func (m *sceneMemory) finish(r Snapshot) Snapshot {
	objects := r.Objects
	var resources []*sharedPayload
	var edges []edge
	for i, links := range m.links {
		o := &r.Objects[i]
		r.ComponentBytes += o.ComponentBytes
		o.charge(o.ComponentBytes, false)
		for _, p := range links {
			if p.owners[0] != i {
				continue
			}
			resources = append(resources, p)
			edges = p.edges(edges)
			// Interned arrays own immutable element sequences, keyed by their
			// core.Array handles. They cannot alias an asset or another array.
			if len(p.spans) == 0 {
				p.alone = p.item.RAM
			}
		}
	}
	r.SceneRAM = r.ComponentBytes
	r.sweep(edges)
	for _, p := range resources {
		x := p.item
		r.SceneRAM += p.alone
		if x.Owners > 1 {
			r.SharedBytes += p.alone
		}
		if x.Asset != "" {
			r.AssetBytes += p.alone
			r.Assets = append(r.Assets, x)
			r.UploadBytes += x.GPU
			if x.Missing {
				r.MissingAssets++
			}
			if x.Partial {
				r.PartialAssets++
			}
		}
		for _, i := range p.owners {
			o := &objects[i]
			o.charge(p.alone, x.Owners > 1)
			o.GPU += x.GPU
			o.Triangles += p.triangles
			r.Triangles += p.triangles
			if x.Missing {
				o.MissingAssets++
			}
			if x.Partial {
				o.PartialAssets++
			}
		}
	}
	for i, links := range m.links {
		for _, p := range links {
			objects[i].Resources = append(objects[i].Resources, p.item)
		}
	}
	r.SceneMB, r.SharedMB = mb(r.SceneRAM), mb(r.SharedBytes)
	r.ComponentMB, r.AssetMB, r.UploadMB = mb(r.ComponentBytes), mb(r.AssetBytes), mb(r.UploadBytes)
	runtime.KeepAlive(resources)
	return r
}
