package studio

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A tool operates on value copies of the local transforms. It cannot invoke
// game actions or inspect objects outside the selected roots.
type transformScript struct {
	name    string
	builtin bool
	source  []byte
	program *scripting.Program
	params  scripting.Values
}

func compileTool(name string, builtin bool, source []byte) (*transformScript, error) {
	input := scripting.Field{ReadOnly: true}
	out := scripting.Field{Min: -math.MaxFloat64, Max: math.MaxFloat64}
	program, err := scripting.Compile(source, scripting.API{"move": {
		"index": input, "count": input, "firstX": input, "firstY": input, "firstZ": input,
		"x": out, "y": out, "z": out, "sx": out, "sy": out, "sz": out, "yaw": out,
	}})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &transformScript{name: name, builtin: builtin, source: source, program: program, params: program.Initial()}, nil
}

// transformObjects orders roots by scene traversal. Keep its topology intact
// for propagation and use the order in which the user picked the roots here.
func (tool *transformScript) evaluate(edit *transformEdit, ids []uuid.UUID) error {
	rank := make(map[uuid.UUID]int, len(ids))
	for i, id := range ids {
		rank[id] = i
	}
	order := make([]int, len(edit.roots))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int { return cmp.Compare(rank[edit.roots[i].id], rank[edit.roots[j].id]) })
	if len(order) == 0 {
		return errors.New("select an object first")
	}
	first := edit.roots[order[0]].from.Position
	v := scripting.Values{"count": float64(len(order)), "firstX": float64(first[0]), "firstY": float64(first[1]), "firstZ": float64(first[2])}
	state := tool.program.Initial()
	next := make([]world.Transform, len(order))
	for i, j := range order {
		tr := edit.roots[j].from
		v["index"], v["yaw"] = float64(i+1), 0
		v["x"], v["y"], v["z"] = float64(tr.Position[0]), float64(tr.Position[1]), float64(tr.Position[2])
		v["sx"], v["sy"], v["sz"] = float64(tr.Scale[0]), float64(tr.Scale[1]), float64(tr.Scale[2])
		// Private variables act as adjustable defaults, reset for each object.
		for name, value := range tool.params {
			state[name] = value
		}
		if _, err := tool.program.Run("move", v, state); err != nil {
			return fmt.Errorf("object %d: %w", i+1, err)
		}
		for _, key := range []string{"x", "y", "z", "sx", "sy", "sz", "yaw"} {
			if math.Abs(v[key]) > 1e7 {
				return fmt.Errorf("object %d: %s exceeds the transform limit", i+1, key)
			}
		}
		tr.Position = vec{float32(v["x"]), float32(v["y"]), float32(v["z"])}
		tr.Scale = vec{float32(v["sx"]), float32(v["sy"]), float32(v["sz"])}
		if yaw := math.Mod(v["yaw"], 360); yaw != 0 {
			q := mgl32.QuatRotate(mgl32.DegToRad(float32(yaw)), vec{0, 1, 0})
			tr.Rotation = tr.Rotation.Mul(q).Normalize()
		}
		next[j] = tr
	}
	for i, tr := range next {
		edit.roots[i].to = tr
	}
	return nil
}
