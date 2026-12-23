package gfx

// SceneImpostor draws the gfx.mesh_instance of the same entity as a flat
// picture of itself where it is far from the camera. The scene renderer
// makes the pictures after the mesh loads, and draws the mesh until then.
// Skinned, morphing and transparent meshes always draw as they are.
//
//god3:component name=gfx.impostor id=20 version=1
type SceneImpostor struct {
	// Distance is how far from the camera the picture starts to replace
	// the mesh. It has replaced it a tenth further away. 0 draws the mesh
	// at every distance.
	Distance float32 `god3:"id=1,name=distance,class=authored,min=0,unit=m"`
}

// DefaultSceneImpostor is a new SceneImpostor.
func DefaultSceneImpostor() SceneImpostor { return SceneImpostor{Distance: 50} }
