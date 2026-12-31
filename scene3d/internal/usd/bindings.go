package usd

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// A collection can include a parent and exclude a child, or name only a
// face subset. Resolve membership at the queried path after all references
// and property list operations have reached their final namespaces.
type materialResolver struct {
	*composer
	collections map[string]*collection
	purposes    map[string]bool
}

type binding struct {
	material string
	strong   bool
	members  *collection
}

type materialSite struct {
	direct      binding
	collections []binding
}

func (c *composer) resolveMaterials() error {
	r := materialResolver{composer: c, collections: map[string]*collection{}, purposes: map[string]bool{}}
	if err := r.walkMaterials(c.out.Root, nil); err != nil {
		return err
	}
	for purpose := range r.purposes {
		c.out.MaterialPurposes = append(c.out.MaterialPurposes, purpose)
	}
	slices.Sort(c.out.MaterialPurposes)
	return nil
}

func (r *materialResolver) walkMaterials(p *Prim, sites [][2]materialSite) error {
	if err := r.spend(len(p.Fields) + 1); err != nil {
		return err
	}
	var names []string
	for name := range p.Fields {
		if name == "material:binding" || strings.HasPrefix(name, "material:binding:") {
			if len(name) > 4096 {
				return errors.New("oversized material binding name")
			}
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		site, err := r.bindings(p, names)
		if err != nil {
			return fmt.Errorf("material bindings at %.128s: %w", p.Path, err)
		}
		sites = append(sites, site)
	}
	switch p.Kind {
	case "Cube", "Sphere", "Cone", "Cylinder", "Mesh", "BasisCurves", "Points", "GeomSubset", "PointInstancer":
		for purpose := range 2 {
			if purpose == 0 && r.MaterialPurpose == "" {
				continue
			}
			b, err := r.resolve(p, sites, purpose)
			if err != nil {
				return fmt.Errorf("material at %.128s: %w", p.Path, err)
			}
			if b.material != "" {
				p.Material, p.MaterialStrong = b.material, b.strong
				break
			}
		}
	}
	for _, child := range p.Children {
		if err := r.walkMaterials(child, sites); err != nil {
			return err
		}
	}
	return nil
}

func (r *materialResolver) resolve(p *Prim, sites [][2]materialSite, purpose int) (binding, error) {
	var winner binding
	if err := r.spend(len(sites)); err != nil {
		return winner, err
	}
	for i := len(sites) - 1; i >= 0; i-- {
		site := &sites[i][purpose]
		// A stronger direct binding first overrides any winner below it.
		// A collection on this same site can in turn replace that direct one.
		local := winner.material == "" || site.direct.strong
		if local {
			winner = site.direct
		}
		if err := r.spend(len(site.collections)); err != nil {
			return binding{}, err
		}
		for _, b := range site.collections {
			if !local && !b.strong {
				continue
			}
			ok, err := b.members.contains(r, p)
			if err != nil {
				return binding{}, err
			}
			if ok {
				winner = b
				break
			}
		}
	}
	return winner, nil
}

func (r *materialResolver) bindings(p *Prim, names []string) ([2]materialSite, error) {
	var sites [2]materialSite // requested purpose, then all-purpose fallback
	if len(names) > 1 {
		order := p.Fields["propertyOrder"].Strings
		if err := r.spend(len(order)); err != nil {
			return sites, err
		}
		rank := make(map[string]int, len(order))
		for i, name := range order {
			if _, seen := rank[name]; !seen {
				rank[name] = i + 1
			}
		}
		slices.SortFunc(names, func(a, b string) int {
			i, j := rank[a], rank[b]
			if i != j {
				if i == 0 {
					return 1
				}
				if j == 0 {
					return -1
				}
				return i - j
			}
			return dictionaryOrder(a, b)
		})
	}
	for _, name := range names {
		purpose := ""
		tag, group := strings.CutPrefix(name, "material:binding:collection:")
		if group {
			if before, after, ok := strings.Cut(tag, ":"); ok {
				purpose, tag = before, after
			}
			if tag == "" || strings.Contains(tag, ":") {
				continue
			}
		} else if name != "material:binding" {
			purpose = strings.TrimPrefix(name, "material:binding:")
		}
		v := p.Fields[name]
		if v.Type != "rel" || len(v.Strings) == 0 {
			continue
		}
		site := &sites[1]
		if purpose != "" {
			if strings.Contains(purpose, ":") {
				continue
			}
			r.purposes[purpose] = true
			if purpose != r.MaterialPurpose {
				continue
			}
			site = &sites[0]
		}
		targets, err := r.forward(v, nil, 0)
		if err != nil {
			return sites, err
		}
		strong := v.BindMaterialAs == "strongerThanDescendants"
		if !group {
			if len(targets) == 1 && !strings.Contains(targets[0], ".") {
				site.direct = binding{material: targets[0], strong: strong}
			}
			continue
		}
		if len(targets) != 2 {
			continue
		}
		set, mat := targets[0], targets[1]
		if strings.Contains(mat, ".collection:") {
			set, mat = mat, set
		}
		if !strings.Contains(set, ".collection:") || strings.Contains(mat, ".") {
			continue
		}
		members, err := r.collection(set, 0)
		if err != nil {
			return sites, err
		}
		site.collections = append(site.collections, binding{material: mat, strong: strong, members: members})
	}
	return sites, nil
}

// Relationships can forward through another relationship. Opaque collection
// attributes are ordinary final targets and must retain their property name.
func (r *materialResolver) forward(v Value, targets []string, depth int) ([]string, error) {
	if depth > 64 {
		return nil, errors.New("cyclic or excessive USD relationship forwarding")
	}
	if err := r.spend(len(v.Strings) + 1); err != nil {
		return nil, err
	}
	for _, name := range v.Strings {
		if owner, prop, ok := strings.Cut(name, "."); ok {
			if p := r.out.Paths[owner]; p != nil && p.Fields[prop].Type == "rel" {
				var err error
				targets, err = r.forward(p.Fields[prop], targets, depth+1)
				if err != nil {
					return nil, err
				}
				continue
			}
		}
		if len(targets) >= 100000 {
			return nil, errors.New("excessive USD relationship targets")
		}
		targets = append(targets, name)
	}
	return targets, nil
}

// Native property order compares digit runs by value, then prefers fewer
// leading zeroes. ASCII case breaks ties after the folded name compares equal.
func dictionaryOrder(a, b string) int {
	fold := func(c byte) byte {
		if 'A' <= c && c <= 'Z' {
			return c + 'a' - 'A'
		}
		return c
	}
	digits := func(s string) int {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	tie := 0
	for a != "" && b != "" {
		if x, y := digits(a), digits(b); x > 0 && y > 0 {
			u, v := strings.TrimLeft(a[:x], "0"), strings.TrimLeft(b[:y], "0")
			if len(u) != len(v) {
				return len(u) - len(v)
			}
			if n := strings.Compare(u, v); n != 0 {
				return n
			}
			if tie == 0 {
				tie = x - y
			}
			a, b = a[x:], b[y:]
		} else {
			if x, y := fold(a[0]), fold(b[0]); x != y {
				return int(x) - int(y)
			}
			if tie == 0 {
				tie = int(a[0]) - int(b[0])
			}
			a, b = a[1:], b[1:]
		}
	}
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return tie
}
