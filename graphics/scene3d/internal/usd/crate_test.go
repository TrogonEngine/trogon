//go:build !js

package usd

import (
	"os"
	"testing"
)

func TestCrate(t *testing.T) {
	data, err := os.ReadFile("../../testdata/orrery.usdc")
	if err != nil {
		t.Fatal(err)
	}
	l, e := Parse(t.Context(), data)
	if e != nil {
		t.Fatal(e)
	}
	if l.Root.Text("defaultPrim") != "Orrery" {
		t.Fatal(l.Root.Fields)
	}
	p := l.Paths["/Orrery/Band"]
	if p == nil || p.Text("material:binding") != "/Orrery/Looks/Stripe" || p.Fields["primvars:st"].Interpolation != "faceVarying" || len(p.Fields["faceVertexIndices"].Numbers) != 1152 {
		t.Fatal("missing mesh data")
	}
	for _, size := range []int{0, 8, 32, len(data) / 2, len(data) - 1} {
		if _, e = Parse(t.Context(), data[:size]); e == nil {
			t.Fatal("truncated crate accepted")
		}
	}
}
