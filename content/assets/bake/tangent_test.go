package bake

import "testing"

// An upright picture gives the frame that glTF exporters write.
func TestGeneratedTangentsMatchAuthored(t *testing.T) {
	verts := []vertex{{p: [3]float32{0, 0, 0}, uv: [2]float32{0, 1}}, {p: [3]float32{1, 0, 0}, uv: [2]float32{1, 1}}, {p: [3]float32{0, 1, 0}, uv: [2]float32{0, 0}}}
	for i := range verts {
		verts[i].n = [3]float32{0, 0, 1}
	}
	for _, mirrored := range []bool{false, true} {
		want := [4]float32{1, 0, 0, 1}
		if mirrored {
			for i := range verts {
				verts[i].uv[0] *= -1
			}
			want = [4]float32{-1, 0, 0, -1}
		}
		generateTangents(verts, []uint32{0, 1, 2}, false)
		for _, v := range verts {
			if v.t != want {
				t.Errorf("mirrored %v: tangent %v, want %v", mirrored, v.t, want)
			}
		}
	}
}
