package physics

import "github.com/trogonengine/trogon/core"

// Layer one is the low bit in both a membership and a collision mask.
const layers = "layer_1|layer_2|layer_3|layer_4|layer_5|layer_6|layer_7|layer_8|" +
	"layer_9|layer_10|layer_11|layer_12|layer_13|layer_14|layer_15|layer_16|" +
	"layer_17|layer_18|layer_19|layer_20|layer_21|layer_22|layer_23|layer_24|" +
	"layer_25|layer_26|layer_27|layer_28|layer_29|layer_30|layer_31|layer_32"

// DescribeField supplies the choices in Shape and Motion order.
func (Collider) DescribeField(f *core.FieldSchema) {
	switch f.ID {
	case 1:
		f.Enum = "box|sphere|capsule|mesh"
	case 6:
		f.Enum = "static|kinematic"
	case 8, 9:
		f.Flags = layers
	case 10:
		f.Reference = "asset:mesh"
	}
}

// DescribeField exposes the same layer names used by colliders.
func (CharacterBody) DescribeField(f *core.FieldSchema) {
	if f.ID == 6 || f.ID == 7 {
		f.Flags = layers
	}
}
