package geometrypages

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"slices"
	"testing"
)

func TestFreezeCutAndColour(t *testing.T) {
	s := start(t, device(t, null.New(null.Config{})), fixture())
	s.SetDebug(Debug{Colour: ByPage})
	p := camera(-3, 0)
	st, err := s.Append(p, 5*patchBytes)
	if err != nil || st.Drawn != 3 || p.Instances[0].Color == p.Instances[1].Color {
		t.Fatal(st, err)
	}
	before := s.Selection(nil)
	if len(before) != 3 || before[0].Level != 2 {
		t.Fatal(before)
	}
	s.SetDebug(Debug{Freeze: true, Colour: ByLevel})
	q := camera(0, 100)
	in := gfx.Instance{Transform: mgl32.Translate3D(3, 0, 0), Color: mgl32.Vec4{1, 0, 0, .25}}
	st, err = s.AppendInstances(q, []gfx.Instance{in, in}, patchBytes)
	if err != nil || st.Drawn != 6 || st.UploadedBytes != 0 || !slices.Equal(before, s.Selection(nil)) {
		t.Fatal(st, err)
	}
	if q.Instances[0].Color != q.Instances[2].Color || q.Instances[0].Color[3] != .25 || q.Instances[0].Transform != in.Transform {
		t.Fatal("instance data lost")
	}
	s.SetDebug(Debug{})
	q = camera(0, 100)
	st, err = s.AppendInstances(q, []gfx.Instance{in}, patchBytes)
	if err != nil || st.Drawn != 1 || q.Instances[0].Color != in.Color {
		t.Fatal(st, err)
	}
}
