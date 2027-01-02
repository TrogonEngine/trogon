package terrain

import "github.com/trogonengine/trogon/foundation/core"

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock ../schema.lock

// layers names the 32 collision layers, as in contracts/physics.
const layers = "layer_1|layer_2|layer_3|layer_4|layer_5|layer_6|layer_7|layer_8|" +
	"layer_9|layer_10|layer_11|layer_12|layer_13|layer_14|layer_15|layer_16|" +
	"layer_17|layer_18|layer_19|layer_20|layer_21|layer_22|layer_23|layer_24|" +
	"layer_25|layer_26|layer_27|layer_28|layer_29|layer_30|layer_31|layer_32"

// Terrain is the generated ground of a world, without an end on X and Z. A
// world has one: of several, that on the entity with the lowest stable ID
// counts. It lies in world space; the entity's own transform does not move
// it.
//
//god3:component name=worlds.terrain id=100 version=1
type Terrain struct {
	// Seed picks the terrain: the same seed and settings give the same one.
	Seed uint64 `god3:"id=1,name=seed,class=authored"`
	// PatchSize is the side of the squares the ground is made, drawn and
	// collided in: a power of two.
	PatchSize int32 `god3:"id=2,name=patch_size,class=authored,min=2,max=128,unit=m"`
	// ViewDistance is how far from the camera ground is drawn, at most 32
	// patches. At 0 none is.
	ViewDistance float32 `god3:"id=3,name=view_distance,class=authored,min=0,unit=m"`
	// PhysicsDistance is how far from every focus there is ground to stand
	// on, at most 8 patches. At 0 there is none.
	PhysicsDistance float32 `god3:"id=4,name=physics_distance,class=authored,min=0,unit=m"`
	// Layer is the collision layers the ground is on.
	Layer uint32 `god3:"id=5,name=layer,class=authored,flags=@layers"`
	// Roads joins a hub and landmarks near the origin by roads.
	Roads bool `god3:"id=6,name=roads,class=authored"`
	// Landmarks is how many landmarks the roads lead to from the hub.
	Landmarks int32 `god3:"id=7,name=landmarks,class=authored,min=1"`
	// PropSpacing spaces the trees on forest beside the roads; at 0 there
	// are none.
	PropSpacing int32 `god3:"id=8,name=prop_spacing,class=authored,min=0,unit=m"`
	// PathZ is where a raised path runs along X, from end to end.
	PathZ int32 `god3:"id=9,name=path_z,class=authored,unit=m"`
	// PathHeight is the height of that path.
	PathHeight int32 `god3:"id=10,name=path_height,class=authored,min=1,unit=cm"`

	// Props names the set of road props that was placed in the world, or is
	// 0. While it is right no prop is placed or removed, so one that
	// gameplay destroys stays gone.
	Props uint64 `god3:"id=11,name=props,class=runtime"`

	// Landscape holds ordered edits after Config.Landscape. Use EncodeLandscape and DecodeLandscape.
	Landscape core.Array `god3:"id=12,name=landscape,class=authored,element=text,items=2048"`
}

// DefaultTerrain is a new Terrain: 32 m patches drawn to 256 m and solid to
// 64 m on layer 1, with roads to five landmarks.
func DefaultTerrain() Terrain {
	empty, _ := core.NewTextArray(nil)
	return Terrain{Landscape: empty, Seed: 42, PatchSize: 32, ViewDistance: 256, PhysicsDistance: 64, Layer: 1,
		Roads: true, Landmarks: 5, PropSpacing: 3, PathHeight: 80}
}

// Focus marks an entity with a transform to keep solid ground around: a
// player, a vehicle, whatever walks or falls.
//
//god3:component name=worlds.terrain_focus id=101 version=1
type Focus struct {
	// Active turns it on; a focus that is off keeps no ground.
	Active bool `god3:"id=1,name=active,class=authored"`
}

// DefaultFocus is a new Focus, turned on.
func DefaultFocus() Focus { return Focus{Active: true} }
