package procgraph

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// BakedComponent is the opaque component a bake leaves on each entity it
// adds, naming the host and the instance key. While such an entity exists,
// the preview skips its key.
const BakedComponent = "procedural.baked"

// Attachment is the payload of the host's [Component].
type Attachment struct {
	Source    string              `json:"source"`
	Seed      uint64              `json:"seed"`
	Overrides map[string]Override `json:"overrides,omitempty"`
}

// Override is a hand edit of the generated instance with the same key.
// Asset and Yaw are copied from the instance when the edit is made.
type Override struct {
	Asset    string     `json:"asset"`
	Position [3]float32 `json:"position"`
	Yaw      int32      `json:"yaw"`
}

// ParseAttachment reads a host's payload.
func ParseAttachment(data []byte) (Attachment, error) {
	var a Attachment
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return a, fmt.Errorf("%s: %w", Component, err)
	}
	return a, CheckSource(a.Source)
}

// Marshal returns the payload with overrides in key order.
func (a Attachment) Marshal() ([]byte, error) {
	if len(a.Overrides) == 0 {
		a.Overrides = nil
	}
	return json.Marshal(a)
}

// Baked is the payload of [BakedComponent].
type Baked struct {
	Graph string `json:"graph"` // host entity ID
	Key   string `json:"key"`
}

// Placed is an instance as the preview shows it.
type Placed struct {
	Instance
	Overridden bool // a hand edit sets its position
	Orphan     bool // hand-edited, but the graph no longer generates it
}

// Compose applies the hand-edit rule to a run's instances:
//
//   - An instance whose key has an override keeps the override's position
//     across re-runs; the graph still sets its asset and yaw.
//   - An override whose key the graph no longer generates stays in the
//     preview as an orphan, with the asset, position and yaw it was edited
//     with, until the edit is released or the graph generates the key
//     again. A hand edit is never dropped by a re-run.
//   - Keys in baked are skipped: those instances are authored entities now.
//
// Generated instances come first in run order, then orphans in key order.
func Compose(run []Instance, a Attachment, baked map[string]bool) []Placed {
	out := make([]Placed, 0, len(run))
	made := make(map[string]bool, len(run))
	for _, in := range run {
		made[in.Key] = true
		if baked[in.Key] {
			continue
		}
		p := Placed{Instance: in}
		if o, ok := a.Overrides[in.Key]; ok {
			p.Position, p.Overridden = o.Position, true
		}
		out = append(out, p)
	}
	keys := make([]string, 0, len(a.Overrides))
	for k := range a.Overrides {
		if !made[k] && !baked[k] {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		o := a.Overrides[k]
		out = append(out, Placed{Instance: Instance{Key: k, Asset: o.Asset, Position: o.Position, Yaw: o.Yaw}, Overridden: true, Orphan: true})
	}
	return out
}

// PreviewID is the stable entity ID of a preview instance of host. A bake
// mints new IDs.
func PreviewID(host uuid.UUID, key string) uuid.UUID {
	sum := sha256.Sum256(append(host[:], key...))
	var id uuid.UUID
	copy(id[:], sum[:16])
	id[6] = id[6]&0x0f | 0x80 // version 8: custom
	id[8] = id[8]&0x3f | 0x80
	return id
}

// Rotation turns a yaw in degrees about +Y into a quaternion.
func Rotation(yaw int32) mgl32.Quat {
	return mgl32.QuatRotate(float32(yaw)*math.Pi/180, mgl32.Vec3{0, 1, 0})
}

// Spawns returns the components of the entities that baking placed adds:
// a name, a transform and the [BakedComponent] for each instance.
func Spawns(host uuid.UUID, placed []Placed) ([][]world.SceneComponent, error) {
	out := make([][]world.SceneComponent, 0, len(placed))
	for _, p := range placed {
		raw, err := json.Marshal(Baked{Graph: host.String(), Key: p.Key})
		if err != nil {
			return nil, err
		}
		name, err := core.NewText(p.Asset)
		if err != nil {
			return nil, err
		}
		q := Rotation(p.Yaw)
		out = append(out, []world.SceneComponent{
			{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(name)}}},
			{Name: "world.transform", Fields: []world.SceneField{
				{ID: 1, Value: core.Vec3Value(p.Position)},
				{ID: 2, Value: core.QuatValue([4]float32{q.V[0], q.V[1], q.V[2], q.W})},
			}},
			{Name: BakedComponent, Raw: raw},
		})
	}
	return out, nil
}
