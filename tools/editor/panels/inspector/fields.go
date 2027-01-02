package inspector

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// ColourLane represents the sRGB picker above the precise linear channels.
const ColourLane = -1

// Field is one editable lane or a scalar. Keep no pointers into an archetype.
type Field struct {
	Array           core.Array // shared immutable list, copied only when opened
	Component       core.ComponentID
	Schema          core.FieldSchema
	Lane            int
	Label, Value    string
	Mixed           bool
	Linear          [4]float32 // original RGBA for the colour picker
	Bits, MixedBits uint64     // first value and per-bit disagreement for flags
}

func lanes(k core.ValueKind) int {
	switch k {
	case core.KindVec2:
		return 2
	case core.KindVec3, core.KindQuat:
		return 3
	case core.KindVec4:
		return 4
	}
	return 1
}

func channels(v core.Value) [4]float32 {
	switch v.Kind() {
	case core.KindVec2:
		x := v.Vec2()
		return [4]float32{x[0], x[1]}
	case core.KindVec3:
		x := v.Vec3()
		return [4]float32{x[0], x[1], x[2]}
	case core.KindVec4:
		return v.Vec4()
	case core.KindQuat:
		q := v.Quat()
		x := Degrees(mgl32.Quat{W: q[3], V: mgl32.Vec3{q[0], q[1], q[2]}})
		return [4]float32{x[0], x[1], x[2]}
	}
	return [4]float32{}
}

func display(v core.Value, i int) string {
	if lanes(v.Kind()) > 1 {
		return strconv.FormatFloat(float64(channels(v)[i]), 'g', -1, 32)
	}
	switch v.Kind() {
	case core.KindText:
		return v.Text().String()
	case core.KindUUID:
		return v.UUID().String()
	}
	return string(world.AppendJSONValue(nil, v))
}

// Common builds the intersection in stable component and field ID order.
// Only authored and editor data belong to the edit-world panel.
func Common(st world.Store, ids []uuid.UUID) []Field {
	if len(ids) == 0 {
		return nil
	}
	objects := make([]world.Entity, len(ids))
	for i, id := range ids {
		obj, ok := st.Lookup(id)
		if !ok {
			return nil
		}
		objects[i] = obj
	}
	var out []Field
	types := st.Types()
component:
	for i := 0; i < types.Len(); i++ {
		ct := types.At(i)
		schema := ct.Schema()
		for _, obj := range objects {
			if !st.Has(obj, schema.ID) {
				continue component
			}
		}
		for _, f := range schema.Fields {
			if !f.Class.Revisioned() {
				continue
			}
			first, _ := ct.GetField(st.Get(objects[0], schema.ID), f.ID)
			n := lanes(f.Kind)
			base := schema.Name + " / " + f.Name
			if f.Kind == core.KindArray {
				// Reference, colour and flag metadata describes the elements.
				a := first.Array()
				row := Field{Component: schema.ID, Schema: f, Label: base, Array: a, Value: fmt.Sprintf("%d / %d items", a.Len(), f.MaxItems)}
				for _, obj := range objects[1:] {
					other, _ := ct.GetField(st.Get(obj, schema.ID), f.ID)
					if first != other {
						row.Mixed = true
						break
					}
				}
				out = append(out, row)
				continue
			}
			if f.Colour {
				rgba := channels(first)
				if n == 3 {
					rgba[3] = 1
				}
				out = append(out, Field{Component: schema.ID, Schema: f, Label: base + " (sRGB)", Lane: ColourLane, Linear: rgba})
			}
			start := len(out)
			for j := range n {
				label := base
				if f.Colour {
					label += "." + string("rgba"[j]) + " (linear)"
				} else if n > 1 {
					label += "." + string("xyzw"[j])
				}
				unit := f.Unit
				if f.Kind == core.KindQuat {
					unit = "deg"
				}
				if unit != "" {
					label += " (" + unit + ")"
				}
				out = append(out, Field{Component: schema.ID, Schema: f, Lane: j, Label: label, Value: display(first, j)})
			}
			if f.Flags != "" {
				out[start].Bits = first.Uint()
			}
			for _, obj := range objects[1:] {
				other, _ := ct.GetField(st.Get(obj, schema.ID), f.ID)
				if first == other {
					continue
				}
				if n == 1 {
					out[start].Mixed = true
					if f.Flags != "" {
						out[start].MixedBits |= first.Uint() ^ other.Uint()
						continue
					}
					break
				}
				a, b := channels(first), channels(other)
				for j := range n {
					if a[j] != b[j] {
						out[start+j].Mixed = true
						if f.Colour {
							out[start-1].Mixed = true
						}
					}
				}
			}
		}
	}
	return out
}

// Replace edits one lane without round-tripping any other lanes through
// display precision. Integer literals keep all 64 bits.
func (f Field) Replace(old core.Value, s string) (core.Value, error) {
	fs := f.Schema
	if old.Kind() != fs.Kind || f.Lane < 0 || f.Lane >= lanes(fs.Kind) {
		return old, fmt.Errorf("field changed")
	}
	if s == display(old, f.Lane) {
		return old, nil
	}
	switch fs.Kind {
	case core.KindText:
		t, err := core.NewText(s)
		if err != nil {
			return old, err
		}
		return core.TextValue(t), nil
	case core.KindUUID:
		// A declared reference is bound through a typed picker. A UUID with
		// no declared meaning is plain data: accept a canonical UUID, or an
		// empty text for the nil UUID.
		if fs.Reference != "" {
			return old, fmt.Errorf("reference requires a typed picker")
		}
		if strings.TrimSpace(s) == "" {
			return core.UUIDValue(uuid.UUID{}), nil
		}
		id, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil {
			return old, fmt.Errorf("expected a UUID such as 6ba7b810-9dad-11d1-80b4-00c04fd430c8")
		}
		return core.UUIDValue(id), nil
	case core.KindBool, core.KindInt, core.KindUint:
		return world.ParseJSONValue(&fs, []byte(s))
	}
	lo, hi := -math.MaxFloat64, math.MaxFloat64
	if fs.Kind != core.KindFloat64 {
		lo, hi = -math.MaxFloat32, math.MaxFloat32
	}
	if fs.Kind != core.KindQuat {
		if fs.HasMin {
			lo = fs.Min
		}
		if fs.HasMax {
			hi = fs.Max
		}
	}
	n, err := number64(s, lo, hi, fs.Unit)
	if err != nil {
		return old, err
	}
	if fs.Kind == core.KindFloat64 {
		return core.Float64Value(n), nil
	}
	if fs.Kind == core.KindFloat32 {
		return core.Float32Value(float32(n)), nil
	}
	v := channels(old)
	if v[f.Lane] == float32(n) {
		return old, nil
	}
	v[f.Lane] = float32(n)
	switch fs.Kind {
	case core.KindVec2:
		return core.Vec2Value([2]float32(v[:2])), nil
	case core.KindVec3:
		return core.Vec3Value([3]float32(v[:3])), nil
	case core.KindVec4:
		return core.Vec4Value(v), nil
	case core.KindQuat:
		q := Rotation(mgl32.Vec3(v[:3]))
		return core.QuatValue([4]float32{q.X(), q.Y(), q.Z(), q.W}), nil
	}
	return old, fmt.Errorf("unknown kind %s", fs.Kind)
}

// OffsetText computes a numeric preview without converting large integer
// values to floating point. Replace validates the result on commit.
func (f Field) OffsetText(text string, delta float64) (string, error) {
	bits := 32
	switch f.Schema.Kind {
	case core.KindInt, core.KindUint:
		n, ok := new(big.Int).SetString(text, 10)
		if !ok || delta != math.Trunc(delta) || math.Abs(delta) > math.MaxInt32 {
			return "", fmt.Errorf("invalid integer step")
		}
		return n.Add(n, big.NewInt(int64(delta))).String(), nil
	case core.KindFloat64:
		bits = 64
	case core.KindFloat32, core.KindVec2, core.KindVec3, core.KindVec4, core.KindQuat:
	default:
		return "", fmt.Errorf("expected a numeric field")
	}
	n, err := strconv.ParseFloat(text, bits)
	if err != nil {
		return "", err
	}
	return strconv.FormatFloat(n+delta, 'g', -1, bits), nil
}

// Offset applies the drag to this object's own starting value.
func (f Field) Offset(old core.Value, delta float64) (core.Value, error) {
	if old.Kind() != f.Schema.Kind || f.Lane < 0 || f.Lane >= lanes(old.Kind()) {
		return old, fmt.Errorf("field changed")
	}
	text, err := f.OffsetText(display(old, f.Lane), delta)
	if err != nil {
		return old, err
	}
	return f.Replace(old, text)
}
