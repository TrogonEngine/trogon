package worlds

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Edit records an absolute destination in metre cells. The generator
// supplies the height. A move preserves the source asset and rotation.
type Edit struct {
	ID       string          `json:"id"`
	Revision string          `json:"revision"`
	Action   string          `json:"action"`
	At       procedural.Cell `json:"at"`
	Asset    string          `json:"asset,omitempty"`
	Yaw      int32           `json:"yaw,omitzero"` // degrees for a new prop
}

const (
	Move   = "move"
	Delete = "delete"
	Add    = "add"
)

// Edits belongs to the project or save slot. Keep it across regeneration,
// including the entries for which the network reports a conflict.
type Edits []Edit

// LandmarkID names a road destination independently of the terrain seed.
func LandmarkID(name string) string { return "site:" + name }

// ExtraID names a user-added prop. Supply a persistent name unique to the world.
func ExtraID(name string) string { return "extra:" + name }

// PropID identifies a generated prop by its original scatter site, even
// after it moves. Different seeds have separate populations.
func (n *Network) PropID(i int) string {
	if n.propIDs != nil {
		return n.propIDs[i]
	}
	p := n.Props[i]
	return fmt.Sprintf("prop:%d:%s:%d:%d", n.Seed, p.Asset, p.X, p.Z)
}

// Revision fingerprints the unedited layout that supplied the IDs. All
// edited derivatives of the same generated output share its revision.
func (n *Network) Revision() string {
	if n.generated != "" {
		return n.generated
	}
	h := sha256.New()
	// Include road shoulders and clearance, even if the list of trees
	// happens to be unchanged. These values contain no maps or floats.
	enc := json.NewEncoder(h)
	_ = enc.Encode(n)
	_ = enc.Encode(n.stamps)
	_ = enc.Encode(n.reserved)
	return hex.EncodeToString(h.Sum(nil))
}

// EditConflict leaves the rejected record intact for repair or retry.
type EditConflict struct {
	Edit            Edit
	CurrentRevision string
	Reason          string
}

// Conflicts returns rejected edits in ID order.
func (n *Network) Conflicts() []EditConflict { return slices.Clone(n.conflicts) }

func (n *Network) reject(e Edit, reason string) {
	n.conflicts = append(n.conflicts, EditConflict{e, n.generated, reason})
}

// Canonical validates an edit layer without consulting a terrain. Two
// records for one source are ambiguous, regardless of input order.
func (edits Edits) Canonical() (Edits, error) {
	out := slices.Clone(edits)
	slices.SortFunc(out, func(a, b Edit) int { return cmp.Compare(a.ID, b.ID) })
	for i, e := range out {
		kind, name, ok := strings.Cut(e.ID, ":")
		if !ok || name == "" || !utf8.ValidString(e.ID) || !utf8.ValidString(e.Asset) {
			return nil, fmt.Errorf("invalid placement ID or asset %q", e.ID)
		}
		if i > 0 && e.ID == out[i-1].ID {
			return nil, fmt.Errorf("duplicate edit %q", e.ID)
		}
		if b, err := hex.DecodeString(e.Revision); err != nil || len(b) != sha256.Size {
			return nil, fmt.Errorf("edit %q needs its generator revision", e.ID)
		}
		switch e.Action {
		case Move:
			if (kind == "site" || kind == "prop") && e.Asset == "" && e.Yaw == 0 {
				continue
			}
		case Delete:
			if kind == "prop" && e.Asset == "" && e.Yaw == 0 && e.At == (procedural.Cell{}) {
				continue
			}
		case Add:
			if kind == "extra" && e.Asset != "" {
				continue
			}
		}
		return nil, fmt.Errorf("invalid %q edit for %q", e.Action, e.ID)
	}
	return out, nil
}

// Encode returns a deterministic JSON array for a project file or save slot.
func (edits Edits) Encode() ([]byte, error) {
	out, err := edits.Canonical()
	if err != nil {
		return nil, err
	}
	return jsonv2.Marshal(out)
}

// DecodeEdits rejects unknown fields and duplicate members or placement IDs.
func DecodeEdits(data []byte) (Edits, error) {
	// Distinguish an explicitly placed origin from a missing position.
	var records []struct {
		Edit
		At *struct{ X, Z *int32 } `json:"at"`
	}
	if err := jsonv2.Unmarshal(data, &records, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if records == nil {
		return nil, errors.New("expected an array of world edits")
	}
	out := make(Edits, len(records))
	for i, r := range records {
		out[i] = r.Edit
		if r.At == nil && r.Action == Delete {
			continue
		}
		if r.At == nil || r.At.X == nil || r.At.Z == nil {
			return nil, fmt.Errorf("edit %q needs both X and Z", r.ID)
		}
		out[i].At = procedural.Cell{X: *r.At.X, Z: *r.At.Z}
	}
	return out.Canonical()
}

// GenerateEdited resolves saved IDs against the current generation. A
// changed revision rechecks each placement. Valid edits survive unrelated
// generator changes. Conflicts never consume the input edits.
func (g *Roads) GenerateEdited(ctx context.Context, seed uint64, workers int, edits Edits) (*Network, error) {
	ordered, err := edits.Canonical()
	if err != nil {
		return nil, err
	}
	base, err := g.Generate(ctx, seed, workers)
	if err != nil || len(ordered) == 0 {
		return base, err
	}
	base.generated = base.Revision()
	n := base
	var moves []Edit
	for _, e := range ordered {
		if strings.HasPrefix(e.ID, "site:") {
			moves = append(moves, e)
		}
	}
	if len(moves) > 0 {
		// Re-run routing, grading, walk checks and scatter. The original
		// network is kept as a fallback if the new road system is invalid.
		var accepted []Edit
		next, err := g.generate(ctx, seed, workers, func(raw *ground, sites []Landmark) {
			accepted = g.relocate(base, raw, sites, moves)
		})
		if err != nil {
			var blocked *Unreachable
			if !errors.As(err, &blocked) {
				return nil, err
			}
			for _, e := range accepted {
				base.reject(e, blocked.Error())
			}
		} else {
			n = next
			n.generated, n.conflicts = base.generated, base.conflicts
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n.applyProps(ordered)
	slices.SortFunc(n.conflicts, func(a, b EditConflict) int { return cmp.Compare(a.Edit.ID, b.Edit.ID) })
	return n, nil
}

func (g *Roads) relocate(base *Network, raw *ground, sites []Landmark, moves []Edit) []Edit {
	ids := make(map[string]int, len(sites))
	taken := make(map[procedural.Cell]bool, len(sites))
	for i, l := range sites {
		ids[LandmarkID(l.Name)] = i
		taken[l.Cell] = true
	}
	reached := raw.flood([]int32{raw.at(sites[0].Cell)}, g.roadRule(raw))
	var steps []placement
	for _, e := range moves {
		i, found := ids[e.ID]
		at, inside := raw.index(e.At)
		switch {
		case !found:
			base.reject(e, "missing landmark")
		case e.At == sites[i].Cell:
			continue
		case !inside || !g.site(raw, at) || !reached[at]:
			base.reject(e, "unreachable destination")
		default:
			delete(taken, sites[i].Cell)
			steps = append(steps, placement{Edit: e, index: i, from: sites[i].Cell})
		}
	}
	var applied []Edit
	for _, s := range place(steps, taken) {
		if s.refused {
			base.reject(s.Edit, "occupied landmark cell")
			continue
		}
		sites[s.index].Cell = s.At
		applied = append(applied, s.Edit)
	}
	return applied
}

// placement is an edit that puts something into a cell which suits it.
type placement struct {
	Edit
	index   int             // what moves
	from    procedural.Cell // where it was, unless it is an addition
	refused bool
}

// place makes all steps at once, so that one can go where another leaves, and
// two can change places. taken holds the cells of all that stays. It refuses
// a step into one of those, and all but the first into the same cell. What is
// refused stays where it was, which can refuse the step into that cell too.
func place(steps []placement, taken map[procedural.Cell]bool) []placement {
	into := make(map[procedural.Cell]int, len(steps))
	for i := range steps {
		at := steps[i].At
		if _, claimed := into[at]; !claimed && !taken[at] {
			into[at] = i
			continue
		}
		for refused, ok := i, true; ok; {
			s := &steps[refused]
			s.refused = true
			if s.Action == Add {
				break
			}
			taken[s.from] = true
			if refused, ok = into[s.from]; ok {
				delete(into, s.from)
			}
		}
	}
	return steps
}

func (n *Network) applyProps(edits Edits) {
	ids := make([]string, len(n.Props))
	index := make(map[string]int, len(ids))
	taken := make(map[procedural.Cell]bool, len(ids))
	for i, p := range n.Props {
		ids[i] = n.PropID(i)
		index[ids[i]] = i
		taken[procedural.Cell{X: p.X, Z: p.Z}] = true
	}
	// Deletions vacate their cells before any additions are evaluated.
	for _, e := range edits {
		if e.Action != Delete {
			continue
		}
		i, ok := index[e.ID]
		if !ok {
			n.reject(e, "missing prop")
			continue
		}
		p := n.Props[i]
		delete(taken, procedural.Cell{X: p.X, Z: p.Z})
		ids[i] = ""
	}
	var steps []placement
	for _, e := range edits {
		if e.Action == Delete || strings.HasPrefix(e.ID, "site:") {
			continue
		}
		var from procedural.Cell
		i, found := index[e.ID]
		if e.Action == Move {
			if !found {
				n.reject(e, "missing prop")
				continue
			}
			p := n.Props[i]
			from = procedural.Cell{X: p.X, Z: p.Z}
			if from == e.At {
				continue
			}
		}
		_, b, ok := n.Ground(e.At)
		switch {
		case !ok:
			n.reject(e, "outside region")
		case n.Reserved(e.At):
			n.reject(e, "road corridor")
		case b == Water:
			n.reject(e, "underwater")
		default:
			if e.Action == Move {
				delete(taken, from)
			}
			steps = append(steps, placement{Edit: e, index: i, from: from})
		}
	}
	for _, s := range place(steps, taken) {
		if s.refused {
			n.reject(s.Edit, "occupied prop cell")
			continue
		}
		if s.Action == Add {
			s.index = len(n.Props)
			n.Props = append(n.Props, procedural.Instance{Asset: s.Asset, Point: procedural.Point{Yaw: s.Yaw}})
			ids = append(ids, s.ID)
		}
		p := &n.Props[s.index]
		p.X, p.Z = s.At.X, s.At.Z
		p.Y, _, _ = n.Ground(s.At)
	}
	k := 0
	for i, id := range ids {
		if id != "" {
			n.Props[k], ids[k] = n.Props[i], id
			k++
		}
	}
	n.Props, n.propIDs = n.Props[:k], ids[:k]
}
