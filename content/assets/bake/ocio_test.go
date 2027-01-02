package bake

import (
	"os"
	"testing"
)

func TestOCIOTransform(t *testing.T) {
	o := OCIOTransform{Python: os.Getenv("TROGON_OCIO_PYTHON"), Config: os.Getenv("TROGON_OCIO_CONFIG"), Input: "Linear Rec.709", Target: "Linear Rec.709", Size: 5}
	bad := o
	bad.Display = "display"
	if _, err := bad.Bake(t.Context()); err == nil {
		t.Fatal("accepted conflicting transform")
	}
	if o.Config == "" {
		t.Skip("set TROGON_OCIO_CONFIG to a Blender config")
	}
	c, err := o.Bake(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Cube) != 125 || c.Cube[62][1] < .499 || c.Cube[62][1] > .501 {
		t.Fatal("bad identity cube")
	}
}
