package characters

import (
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// A skin may name an accessor with more matrices than it has joints.
func TestImportGLTFSpareBindMatrices(t *testing.T) {
	want := importHuman(t, humanDoc(1.6), importRig(), nil)
	doc := humanDoc(1.6)
	a := doc.Skins[0].InverseBindMatrices
	mats, err := modeler.ReadInverseBindMatrices(doc, doc.Accessors[*a], nil)
	if err != nil {
		t.Fatal(err)
	}
	doc.Skins[0].InverseBindMatrices = gltf.Index(modeler.WriteInverseBindMatrices(doc, append(mats, [4][4]float32{})))
	if got := importHuman(t, doc, importRig(), nil); len(got.Parts) != len(want.Parts) || got.Parts[0].BindPose != want.Parts[0].BindPose {
		t.Errorf("parts %+v, want %+v", got.Parts, want.Parts)
	}
}
